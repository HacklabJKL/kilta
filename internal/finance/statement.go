package finance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
)

// Posting says what a payment does in the books.
type Posting string

const (
	AlreadyPosted Posting = "already-posted" // posted by an earlier import
	ToMember      Posting = "member"         // a member's reference, current or old
	ToInvoice     Posting = "invoice"        // an invoice's reference
	ToSuspense    Posting = "suspense"       // nobody's: the board matches it later
	ToProvider    Posting = "provider"       // a provider paying out what members paid through it
)

// Postings lists every Posting, in the order pages show them.
var Postings = []Posting{ToMember, ToInvoice, ToSuspense, ToProvider, AlreadyPosted}

// Tally is how many payments, and how much.
type Tally struct {
	N           int         `json:"n"`
	AmountCents money.Cents `json:"amountCents"`
}

// Counts is how many payments go where.
type Counts map[Posting]Tally

func (c Counts) add(p Posting, a money.Cents) {
	t := c[p]
	t.N++
	t.AmountCents += a
	c[p] = t
}

// Posted is how many payments a statement posts or would post.
func (c Counts) Posted() int {
	n := 0
	for p, t := range c {
		if p != AlreadyPosted {
			n += t.N
		}
	}
	return n
}

// MissingRow is a stored transaction that a statement of its period no
// longer lists.
type MissingRow struct {
	BookedOn     date.Date   `json:"bookedOn"`
	AmountCents  money.Cents `json:"amountCents"`
	Counterparty string      `json:"counterparty,omitempty"`
}

// Plan is what importing a statement would do.
type Plan struct {
	FileName string `json:"fileName"`
	Format   string `json:"format"`
	// What was read: a bank statement, or else a provider's report.
	Statement bank.Statement          `json:"-"`
	Provider  *bank.ProviderStatement `json:"-"`
	// The day members are credited from: stored, proposed or automatic; nil
	// when every payment credits.
	CreditFrom *date.Date `json:"creditFrom,omitempty"`
	Blockers   []Issue    `json:"blockers"`
	Warnings   []Issue    `json:"warnings"`

	Fresh         int          `json:"fresh"`    // rows not stored yet
	Known         int          `json:"known"`    // rows already stored
	Paired        int          `json:"paired"`   // rows stored from another of the bank's files
	InCents       money.Cents  `json:"inCents"`  // the fresh rows' money in
	OutCents      money.Cents  `json:"outCents"` // and out
	FeeCents      money.Cents  `json:"feeCents"` // a provider's commission on them
	Recategorised int          `json:"recategorised"`
	NewCategories []string     `json:"newCategories"`
	Missing       []MissingRow `json:"missing"`
	Payments      Counts       `json:"payments"`
}

// Importable reports whether nothing stops the plan.
func (p Plan) Importable() bool { return len(p.Blockers) == 0 }

// PlanStatement works out what importing a statement would do, against the
// database as it is now. proposed is the day to credit members from when the
// lab has none yet.
func PlanStatement(ctx context.Context, q *labdb.Queries, name, format string, st bank.Statement, proposed *date.Date) (Plan, error) {
	p, _, err := planStatement(ctx, q, name, format, st, proposed)
	return p, err
}

// planStatement is PlanStatement, with what each transaction is among those
// stored.
func planStatement(ctx context.Context, q *labdb.Queries, name, format string, st bank.Statement, proposed *date.Date) (Plan, []match, error) {
	p := Plan{FileName: name, Format: format, Statement: st, Payments: Counts{},
		Blockers: []Issue{}, Warnings: []Issue{}, NewCategories: []string{}, Missing: []MissingRow{}}
	if len(st.Problems) > 0 {
		p.Blockers = append(p.Blockers, Issue{Code: FileProblems, N: len(st.Problems)})
	}
	s, err := LoadSetting(ctx, q)
	if err != nil {
		return p, nil, err
	}
	if s.BusinessID != "" && st.BusinessID != "" && st.BusinessID != s.BusinessID {
		p.Blockers = append(p.Blockers, Issue{Code: OtherBusiness, Text: s.BusinessID})
	}
	if s.IBAN != "" && st.IBAN != "" && st.IBAN != s.IBAN {
		p.Blockers = append(p.Blockers, Issue{Code: OtherAccount, Text: s.IBAN})
	}
	if err := planCreditFrom(ctx, q, s, proposed, &p.CreditFrom, &p.Blockers); err != nil {
		return p, nil, err
	}
	matches, err := matchAll(ctx, q, st)
	if err != nil {
		return p, nil, err
	}

	listed := map[int64]bool{}
	newCategories := map[string]bool{}
	early := 0
	for i, t := range st.Transactions {
		m := matches[i]
		switch {
		case m.row == nil:
			p.Fresh++
			if t.Amount > 0 {
				p.InCents += t.Amount
			} else {
				p.OutCents += t.Amount
			}
		case m.paired:
			p.Paired++
			listed[m.row.ID] = true
		default:
			p.Known++
			listed[m.row.ID] = true
			if st.Categories {
				if current, err := categoryName(ctx, q, m.row.CategoryID); err != nil {
					return p, nil, err
				} else if current != t.Category {
					p.Recategorised++
				}
			}
		}
		if st.Categories && t.Category != "" {
			if n, err := q.BankCategoryExists(ctx, t.Category); err != nil {
				return p, nil, err
			} else if n == 0 {
				newCategories[t.Category] = true
			}
		}
		if t.Amount <= 0 {
			continue
		}
		if before(p.CreditFrom, t.BookedOn) {
			early++
			continue
		}
		posting, err := postingOf(ctx, q, t, m)
		if err != nil {
			return p, nil, err
		}
		p.Payments.add(posting, t.Amount)
	}
	for c := range newCategories {
		p.NewCategories = append(p.NewCategories, c)
	}
	slices.Sort(p.NewCategories)
	if early > 0 {
		p.Warnings = append(p.Warnings, Issue{Code: BeforeCreditFrom, N: early, Date: *p.CreditFrom})
	}

	if st.From != "" {
		stored, err := q.BankStoredBetween(ctx, labdb.BankStoredBetweenParams{Source: st.Source, FromDate: st.From, ToDate: st.To})
		if err != nil {
			return p, nil, err
		}
		for _, r := range stored {
			if !listed[r.ID] {
				p.Missing = append(p.Missing, MissingRow{BookedOn: r.BookedOn, AmountCents: r.AmountCents, Counterparty: r.Counterparty.String})
			}
		}
		if len(p.Missing) > 0 {
			p.Warnings = append(p.Warnings, Issue{Code: Missing, N: len(p.Missing)})
		}
	}
	return p, matches, nil
}

// planCreditFrom picks the day members are credited from: the lab's, the
// one proposed, checked against the opening balances, or else the automatic
// one.
func planCreditFrom(ctx context.Context, q *labdb.Queries, s Setting, proposed *date.Date, into **date.Date, blockers *[]Issue) error {
	switch {
	case s.CreditFrom != nil:
		*into = s.CreditFrom
	case proposed == nil:
		auto, err := AutoCreditFrom(ctx, q)
		if err != nil {
			return err
		}
		*into = auto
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

// before reports whether a payment on a day comes before the day members are
// credited from, nil being no such day.
func before(from *date.Date, on date.Date) bool { return from != nil && on < *from }

func categoryName(ctx context.Context, q *labdb.Queries, id sql.NullInt64) (string, error) {
	if !id.Valid {
		return "", nil
	}
	name, err := q.BankCategoryName(ctx, id.Int64)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// postingOf is what posting a statement's money in does, without posting.
func postingOf(ctx context.Context, q *labdb.Queries, t bank.Transaction, m match) (Posting, error) {
	if m.row != nil && m.row.EntryID.Valid {
		return AlreadyPosted, nil
	}
	if t.PayoutOf != "" {
		return ToProvider, nil
	}
	ref := t.Reference
	if ref == "" && m.row != nil {
		ref = m.row.Reference.String
	}
	return whose(ctx, q, ref)
}

// whose is what posting a payment does with its reference.
func whose(ctx context.Context, q *labdb.Queries, ref string) (Posting, error) {
	if ref == "" {
		return ToSuspense, nil
	}
	ref = reference.Normalise(ref)
	if _, err := q.InvoiceByReference(ctx, optional(ref)); err == nil {
		return ToInvoice, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if _, err := q.MemberByReference(ctx, optional(ref)); err == nil {
		return ToMember, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	return ToSuspense, nil
}

// Outcome is what importing a statement did.
type Outcome struct {
	Added int `json:"added"`
	// Stored already from another of the bank's files, and recognised.
	Paired        int    `json:"paired,omitempty"`
	Recategorised int    `json:"recategorised"`
	Payments      Counts `json:"payments"`
	// Stored rows from before the day members are credited from that were
	// linked to members' past payments (LinkPastPayments).
	LinkedToPast int `json:"linkedToPast"`
}

// ImportStatement imports a statement in one transaction: new rows are
// stored, rows another of the bank's files stored are paired with theirs,
// stored rows take the bank's category as the statement has it now (if it
// has categories), and money in on or after the day members are credited
// from is posted, once, and earlier rows are linked to the past payments
// they are. The first statement that names a Business ID, or an IBAN, pins
// it, and proposed, when given and the lab has none, becomes the day members
// are credited from. Importing the same statement, an
// overlapping one, an older one or another file of the same account is
// always safe.
func ImportStatement(ctx context.Context, db *sql.DB, name, format string, st bank.Statement, proposed *date.Date, by string, words Words) (Outcome, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback()
	q := labdb.New(tx)
	p, matches, err := planStatement(ctx, q, name, format, st, proposed)
	if err != nil {
		return Outcome{}, err
	}
	if !p.Importable() {
		return Outcome{}, fmt.Errorf("%s cannot be imported: %s", name, p.Blockers[0].Code)
	}
	if p.CreditFrom != nil {
		if err := SetCreditFrom(ctx, q, *p.CreditFrom, by); err != nil {
			return Outcome{}, err
		}
	}
	if st.BusinessID != "" {
		if err := q.BankPinBusinessID(ctx, optional(st.BusinessID)); err != nil {
			return Outcome{}, err
		}
	}
	if st.IBAN != "" {
		if err := q.BankPinIBAN(ctx, optional(st.IBAN)); err != nil {
			return Outcome{}, err
		}
	}

	out := Outcome{Payments: Counts{}}
	for i, t := range st.Transactions {
		m := matches[i]
		var category sql.NullInt64
		if st.Categories && t.Category != "" {
			id, err := q.BankEnsureCategory(ctx, t.Category)
			if err != nil {
				return out, err
			}
			category = sql.NullInt64{Int64: id, Valid: true}
		}
		var rowID int64
		switch {
		case m.row == nil:
			rowID, err = q.BankAddTransaction(ctx, labdb.BankAddTransactionParams{
				Source: st.Source, BankID: optional(t.BankID), ComputedID: optional(t.ComputedID),
				BookedOn: t.BookedOn, ValueDate: t.ValueDate, AmountCents: t.Amount, Kind: optional(t.Kind),
				Counterparty: optional(t.Counterparty), Description: optional(t.Description),
				Reference: optional(t.Reference), Message: optional(t.Message),
				CategoryID: category, ImportedBy: optional(by),
			})
			if err != nil {
				return out, err
			}
			out.Added++
		default:
			rowID = m.row.ID
			if m.paired {
				if err := q.BankUpdateTransaction(ctx, merged(*m.row, t, st.Categories)); err != nil {
					return out, err
				}
				out.Paired++
			}
			if st.Categories && m.row.CategoryID != category {
				if !m.paired {
					out.Recategorised++
				}
				if err := q.BankSetCategory(ctx, labdb.BankSetCategoryParams{CategoryID: category, ID: rowID}); err != nil {
					return out, err
				}
			}
		}

		if t.Amount <= 0 || before(p.CreditFrom, t.BookedOn) {
			continue
		}
		posting, err := postingOf(ctx, q, t, m)
		if err != nil {
			return out, err
		}
		sourceID := or(t.BankID, t.ComputedID)
		var entry int64
		switch posting {
		case AlreadyPosted:
			out.Payments.add(AlreadyPosted, t.Amount)
			continue
		case ToProvider:
			if entry, err = postPayout(ctx, q, st.Source, sourceID, t, by, words); err != nil {
				return out, err
			}
			out.Payments.add(ToProvider, t.Amount)
		default:
			ref := t.Reference
			if ref == "" && m.row != nil {
				ref = m.row.Reference.String
			}
			res, err := labdb.PostPayment(ctx, q, labdb.Payment{
				Date: t.BookedOn, Amount: t.Amount, Source: st.Source, SourceID: sourceID,
				Reference: ref, Counterparty: t.Counterparty, Message: paymentMessage(t),
				Description: or(words.BankPayment, "Bank payment"), CreatedBy: by,
			})
			if err != nil {
				return out, err
			}
			entry = res.EntryID
			switch {
			case res.InvoiceID != 0:
				out.Payments.add(ToInvoice, t.Amount)
			case res.MemberID != 0:
				out.Payments.add(ToMember, t.Amount)
			default:
				out.Payments.add(ToSuspense, t.Amount)
			}
		}
		if err := q.BankSetEntry(ctx, labdb.BankSetEntryParams{EntryID: sql.NullInt64{Int64: entry, Valid: entry != 0}, ID: rowID}); err != nil {
			return out, err
		}
	}
	if out.LinkedToPast, err = LinkPastPayments(ctx, q, 0); err != nil {
		return out, err
	}
	if err := q.BankDeleteUnusedCategories(ctx); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// postPayout moves a provider's payout from what it owed to the bank. It
// returns the entry.
func postPayout(ctx context.Context, q *labdb.Queries, source, sourceID string, t bank.Transaction, by string, words Words) (int64, error) {
	accounts, err := labdb.LoadAccounts(ctx, q)
	if err != nil {
		return 0, err
	}
	receivable, err := EnsureAccount(ctx, q, ledger.ProviderReceivable, words.Language)
	if err != nil {
		return 0, err
	}
	description := t.Counterparty
	if words.ProviderPayout != nil {
		description = words.ProviderPayout(t.PayoutOf)
	}
	id, _, err := labdb.Post(ctx, q, ledger.Entry{
		Date: t.BookedOn, Description: or(description, "Payout"),
		Source: source, SourceID: sourceID, Counterparty: t.Counterparty, Message: t.Message, CreatedBy: by,
		Lines: []ledger.Line{ledger.Debit(accounts[ledger.Bank], t.Amount), ledger.Credit(receivable, t.Amount)},
	})
	return id, err
}

// paymentMessage is what a person needs to match a payment: the description
// when it is not the reference, and the message.
func paymentMessage(t bank.Transaction) string {
	parts := []string{}
	if t.Reference == "" && t.Description != "" {
		parts = append(parts, t.Description)
	}
	if t.Message != "" && !slices.Contains(parts, t.Message) {
		parts = append(parts, t.Message)
	}
	return strings.Join(parts, " · ")
}
