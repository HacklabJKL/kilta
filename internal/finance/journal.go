package finance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
)

// Posting says what a payment does in the books.
type Posting int

const (
	NotPosted     Posting = iota // money out, or before the day members are credited from
	AlreadyPosted                // posted by an earlier import
	ToMember                     // a member's reference, current or old
	ToInvoice                    // an invoice's reference
	ToSuspense                   // nobody's: the board matches it later
	ToProvider                   // Epassi paying out what members paid through it
)

// Counts is how many payments go where, and how much.
type Counts struct {
	N      [ToProvider + 1]int
	Amount [ToProvider + 1]money.Cents
}

func (c *Counts) add(p Posting, a money.Cents) { c.N[p]++; c.Amount[p] += a }

// Posted is how many payments a file posts or would post.
func (c Counts) Posted() int {
	return c.N[ToMember] + c.N[ToInvoice] + c.N[ToSuspense] + c.N[ToProvider]
}

// MissingRow is a stored transaction that a journal of its period no longer
// lists.
type MissingRow struct {
	BookedOn     date.Date
	Amount       money.Cents
	Counterparty string
}

// JournalPlan is what importing a Holvi journal would do.
type JournalPlan struct {
	FileName string
	Data     []byte
	Journal  holvi.Journal
	// The day members are credited from, stored or proposed; nil if neither.
	CreditFrom *date.Date
	Blockers   []Issue
	Warnings   []Issue

	Fresh, Known  int         // rows not stored yet, and already stored
	In, Out       money.Cents // the fresh rows' money in and out
	Recategorised int         // stored rows whose category Holvi has changed
	NewCategories []string
	Missing       []MissingRow
	Payments      Counts
}

// Importable reports whether nothing stops the plan.
func (p JournalPlan) Importable() bool { return len(p.Blockers) == 0 }

// PlanJournal works out what importing a journal would do. proposed is the
// day to credit members from when the lab has none yet.
func PlanJournal(ctx context.Context, q *labdb.Queries, name string, data []byte, proposed *date.Date) (JournalPlan, error) {
	j, err := holvi.Parse(data)
	if err != nil {
		return JournalPlan{}, err
	}
	p := JournalPlan{FileName: name, Data: data, Journal: j}
	if len(j.Problems) > 0 {
		p.Blockers = append(p.Blockers, Issue{Code: FileProblems, N: len(j.Problems)})
	}
	s, err := LoadSetting(ctx, q)
	if err != nil {
		return p, err
	}
	if s.BusinessID != "" && j.BusinessID != "" && j.BusinessID != s.BusinessID {
		p.Blockers = append(p.Blockers, Issue{Code: OtherBusiness, Text: s.BusinessID})
	}
	if err := planCreditFrom(ctx, q, s, proposed, &p.CreditFrom, &p.Blockers); err != nil {
		return p, err
	}

	inFile := map[string]bool{}
	newCategories := map[string]bool{}
	before := 0
	for _, t := range j.Transactions {
		inFile[t.SourceID] = true
		stored, err := q.FinanceTransactionBySource(ctx, labdb.FinanceTransactionBySourceParams{Source: holvi.Source, SourceID: t.SourceID})
		switch {
		case errors.Is(err, sql.ErrNoRows):
			p.Fresh++
			if t.Amount > 0 {
				p.In += t.Amount
			} else {
				p.Out += t.Amount
			}
		case err != nil:
			return p, err
		default:
			p.Known++
			if current, err := categoryOf(ctx, q, stored.CategoryID); err != nil {
				return p, err
			} else if current != t.Category {
				p.Recategorised++
			}
		}
		if t.Category != "" {
			if n, err := q.FinanceCategoryExists(ctx, t.Category); err != nil {
				return p, err
			} else if n == 0 {
				newCategories[t.Category] = true
			}
		}
		if t.Amount <= 0 {
			continue
		}
		if p.CreditFrom == nil || t.BookedOn < *p.CreditFrom {
			before++
			continue
		}
		posting, err := journalPosting(ctx, q, t)
		if err != nil {
			return p, err
		}
		p.Payments.add(posting, t.Amount)
	}
	for c := range newCategories {
		p.NewCategories = append(p.NewCategories, c)
	}
	slices.Sort(p.NewCategories)
	if before > 0 && p.CreditFrom != nil {
		p.Warnings = append(p.Warnings, Issue{Code: BeforeCreditFrom, N: before, Date: *p.CreditFrom})
	}

	if j.From != "" {
		stored, err := q.FinanceStoredBetween(ctx, labdb.FinanceStoredBetweenParams{Source: holvi.Source, FromDate: j.From, ToDate: j.To})
		if err != nil {
			return p, err
		}
		for _, r := range stored {
			if !inFile[r.SourceID] {
				p.Missing = append(p.Missing, MissingRow{BookedOn: r.BookedOn, Amount: r.AmountCents, Counterparty: r.Counterparty.String})
			}
		}
		if len(p.Missing) > 0 {
			p.Warnings = append(p.Warnings, Issue{Code: Missing, N: len(p.Missing)})
		}
	}
	return p, nil
}

// planCreditFrom picks the day members are credited from: the lab's, or the
// one proposed, checked against the registry import.
func planCreditFrom(ctx context.Context, q *labdb.Queries, s Setting, proposed *date.Date, into **date.Date, blockers *[]Issue) error {
	switch {
	case s.CreditFrom != nil:
		*into = s.CreditFrom
	case proposed == nil:
		*blockers = append(*blockers, Issue{Code: NoCreditFrom})
	default:
		issue, err := CheckCreditFrom(ctx, q, *proposed)
		if err != nil {
			return err
		}
		if issue != nil {
			*blockers = append(*blockers, *issue)
		} else {
			*into = proposed
		}
	}
	return nil
}

func categoryOf(ctx context.Context, q *labdb.Queries, id sql.NullInt64) (string, error) {
	if !id.Valid {
		return "", nil
	}
	cats, err := q.FinanceCategories(ctx)
	if err != nil {
		return "", err
	}
	for _, c := range cats {
		if c.ID == id.Int64 {
			return c.Name, nil
		}
	}
	return "", nil
}

// IsProviderPayout reports whether money in is Epassi paying the lab what
// members paid through it. Those carry no reference and name Epassi.
func IsProviderPayout(t holvi.Transaction) bool {
	return t.Amount > 0 && t.Reference == "" && strings.Contains(strings.ToLower(t.Counterparty), "epassi")
}

// journalPosting is what posting a journal's money in does, without posting.
func journalPosting(ctx context.Context, q *labdb.Queries, t holvi.Transaction) (Posting, error) {
	if n, err := q.FinanceEntryExists(ctx, labdb.FinanceEntryExistsParams{Source: optional(holvi.Source), SourceID: optional(t.SourceID)}); err != nil {
		return 0, err
	} else if n != 0 {
		return AlreadyPosted, nil
	}
	if IsProviderPayout(t) {
		return ToProvider, nil
	}
	return whose(ctx, q, t.Reference)
}

// whose is what labdb.RecordPayment does with a reference.
func whose(ctx context.Context, q *labdb.Queries, ref string) (Posting, error) {
	if ref == "" {
		return ToSuspense, nil
	}
	ref = reference.Normalise(ref)
	if _, err := q.InvoiceByReference(ctx, optional(ref)); err == nil {
		return ToInvoice, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if _, err := q.MemberByReference(ctx, optional(ref)); err == nil {
		return ToMember, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return ToSuspense, nil
}

// JournalOutcome is what importing a journal did.
type JournalOutcome struct {
	Added, Recategorised int
	Payments             Counts
}

// ImportJournal imports a journal in one transaction: new rows are stored,
// stored rows take Holvi's category as the journal has it now, and money in
// on or after the day members are credited from is posted, once. The first
// journal pins the lab's Business ID, and proposed, when given and the lab
// has none, becomes the day members are credited from. Importing the same
// journal, an overlapping one or an older one is always safe.
func ImportJournal(ctx context.Context, db *sql.DB, name string, data []byte, proposed *date.Date, by string, words Words) (JournalOutcome, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return JournalOutcome{}, err
	}
	defer tx.Rollback()
	q := labdb.New(tx)
	p, err := PlanJournal(ctx, q, name, data, proposed)
	if err != nil {
		return JournalOutcome{}, err
	}
	if !p.Importable() {
		return JournalOutcome{}, fmt.Errorf("%s cannot be imported: %s", name, p.Blockers[0].Code)
	}
	if err := SetCreditFrom(ctx, q, *p.CreditFrom, by); err != nil {
		return JournalOutcome{}, err
	}
	if err := q.FinancePinBusinessID(ctx, optional(p.Journal.BusinessID)); err != nil {
		return JournalOutcome{}, err
	}
	accounts, err := labdb.LoadAccounts(ctx, q)
	if err != nil {
		return JournalOutcome{}, err
	}

	var out JournalOutcome
	for _, t := range p.Journal.Transactions {
		var category sql.NullInt64
		if t.Category != "" {
			id, err := q.FinanceEnsureCategory(ctx, t.Category)
			if err != nil {
				return out, err
			}
			category = sql.NullInt64{Int64: id, Valid: true}
		}
		stored, err := q.FinanceTransactionBySource(ctx, labdb.FinanceTransactionBySourceParams{Source: holvi.Source, SourceID: t.SourceID})
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if err := q.FinanceAddTransaction(ctx, labdb.FinanceAddTransactionParams{
				Source: holvi.Source, SourceID: t.SourceID, BookedOn: t.BookedOn, ValueDate: t.ValueDate,
				Type: t.Type, Subtype: optional(t.Subtype), AmountCents: t.Amount,
				Counterparty: optional(t.Counterparty), Description: optional(t.Description),
				Reference: optional(t.Reference), Message: optional(t.Message),
				CategoryID: category, ImportedBy: optional(by),
			}); err != nil {
				return out, err
			}
			out.Added++
		case err != nil:
			return out, err
		default:
			if stored.CategoryID != category {
				out.Recategorised++
				if err := q.FinanceSetCategory(ctx, labdb.FinanceSetCategoryParams{CategoryID: category, ID: stored.ID}); err != nil {
					return out, err
				}
			}
		}

		if t.Amount <= 0 || t.BookedOn < *p.CreditFrom {
			continue
		}
		posting, err := journalPosting(ctx, q, t)
		if err != nil || posting == AlreadyPosted {
			if err != nil {
				return out, err
			}
			out.Payments.add(AlreadyPosted, t.Amount)
			continue
		}
		if posting == ToProvider {
			clearing, err := EnsureAccount(ctx, q, ledger.ProviderReceivable, words.Language)
			if err != nil {
				return out, err
			}
			if _, _, err := labdb.Post(ctx, q, ledger.Entry{
				Date: t.BookedOn, Description: or(words.EpassiPayout, "Epassi payout"),
				Source: holvi.Source, SourceID: t.SourceID, Counterparty: t.Counterparty, Message: t.Message,
				CreatedBy: by,
				Lines:     []ledger.Line{ledger.Debit(accounts[ledger.Bank], t.Amount), ledger.Credit(clearing, t.Amount)},
			}); err != nil {
				return out, err
			}
			out.Payments.add(ToProvider, t.Amount)
			continue
		}
		res, err := labdb.RecordPaymentIn(ctx, q, labdb.Payment{
			Date: t.BookedOn, Amount: t.Amount, Source: holvi.Source, SourceID: t.SourceID,
			Reference: t.Reference, Counterparty: t.Counterparty, Message: bankMessage(t),
			Description: or(words.BankPayment, "Bank payment"), CreatedBy: by,
		})
		if err != nil {
			return out, err
		}
		switch {
		case res.InvoiceID != 0:
			out.Payments.add(ToInvoice, t.Amount)
		case res.MemberID != 0:
			out.Payments.add(ToMember, t.Amount)
		default:
			out.Payments.add(ToSuspense, t.Amount)
		}
	}
	if err := q.FinanceDeleteUnusedCategories(ctx); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// bankMessage is what a person needs to match a payment: the description
// when it is not the reference, and the additional info.
func bankMessage(t holvi.Transaction) string {
	parts := []string{}
	if t.Reference == "" && t.Description != "" {
		parts = append(parts, t.Description)
	}
	if t.Message != "" {
		parts = append(parts, t.Message)
	}
	return strings.Join(parts, " · ")
}
