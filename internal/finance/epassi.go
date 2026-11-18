package finance

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/importer/epassi"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
)

// EpassiPlan is what importing an Epassi export would do.
//
// A member is credited what they paid, the gross. Epassi's commission is
// the lab's cost: crediting only what Epassi pays out would leave every
// Epassi payer a few per cent in debt that does not exist. In the books:
//
//	debit  Epassi receivable   what Epassi will pay out
//	debit  provider fees       Epassi's commission
//	credit the member          the gross (or suspense, or an invoice)
//
// When Epassi pays out, the Holvi journal's row for it moves the money from
// the Epassi receivable to the bank (ImportJournal).
type EpassiPlan struct {
	FileName   string
	Data       []byte
	Export     epassi.Export
	CreditFrom *date.Date
	Blockers   []Issue
	Warnings   []Issue
	// Of the payments on or after the day members are credited from.
	Gross, Net, Fee money.Cents
	Payments        Counts
}

// Importable reports whether nothing stops the plan.
func (p EpassiPlan) Importable() bool { return len(p.Blockers) == 0 }

// PlanEpassi works out what importing an export would do. proposed is the
// day to credit members from when the lab has none yet.
//
// Epassi carries no Finnish payment reference and no payer, only OCR when
// the payer typed one, so most payments go to suspense for the board to
// match: an honest state rather than a guess.
func PlanEpassi(ctx context.Context, q *labdb.Queries, name string, data []byte, proposed *date.Date) (EpassiPlan, error) {
	e, err := epassi.Parse(data)
	if err != nil {
		return EpassiPlan{}, err
	}
	p := EpassiPlan{FileName: name, Data: data, Export: e}
	if len(e.Problems) > 0 {
		p.Blockers = append(p.Blockers, Issue{Code: FileProblems, N: len(e.Problems)})
	}
	s, err := LoadSetting(ctx, q)
	if err != nil {
		return p, err
	}
	if err := planCreditFrom(ctx, q, s, proposed, &p.CreditFrom, &p.Blockers); err != nil {
		return p, err
	}
	before := 0
	for _, pay := range e.Payments {
		if p.CreditFrom == nil || pay.Date < *p.CreditFrom {
			before++
			continue
		}
		posting, err := epassiPosting(ctx, q, pay)
		if err != nil {
			return p, err
		}
		p.Payments.add(posting, pay.Gross)
		if posting != AlreadyPosted {
			p.Gross += pay.Gross
			p.Net += pay.Net
			p.Fee += pay.Fee
		}
	}
	if before > 0 && p.CreditFrom != nil {
		p.Warnings = append(p.Warnings, Issue{Code: BeforeCreditFrom, N: before, Date: *p.CreditFrom})
	}
	return p, nil
}

func epassiPosting(ctx context.Context, q *labdb.Queries, pay epassi.Payment) (Posting, error) {
	if n, err := q.FinanceEntryExists(ctx, labdb.FinanceEntryExistsParams{Source: optional(epassi.Source), SourceID: optional(pay.ID)}); err != nil {
		return 0, err
	} else if n != 0 {
		return AlreadyPosted, nil
	}
	return whose(ctx, q, pay.Reference)
}

// ImportEpassi posts an export's payments on or after the day members are
// credited from, each once, in one transaction. proposed, when given and the
// lab has none, becomes that day.
func ImportEpassi(ctx context.Context, db *sql.DB, name string, data []byte, proposed *date.Date, by string, words Words) (Counts, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Counts{}, err
	}
	defer tx.Rollback()
	q := labdb.New(tx)
	p, err := PlanEpassi(ctx, q, name, data, proposed)
	if err != nil {
		return Counts{}, err
	}
	if !p.Importable() {
		return Counts{}, fmt.Errorf("%s cannot be imported: %s", name, p.Blockers[0].Code)
	}
	if err := SetCreditFrom(ctx, q, *p.CreditFrom, by); err != nil {
		return Counts{}, err
	}
	var out Counts
	var clearing, fees int64
	for _, pay := range p.Export.Payments {
		if pay.Date < *p.CreditFrom {
			continue
		}
		if clearing == 0 {
			if clearing, err = EnsureAccount(ctx, q, ledger.ProviderReceivable, words.Language); err != nil {
				return out, err
			}
			if fees, err = EnsureAccount(ctx, q, ledger.ProviderFees, words.Language); err != nil {
				return out, err
			}
		}
		message := pay.Code
		if pay.Service != "" {
			message += " · " + pay.Service
		}
		res, err := labdb.RecordPaymentIn(ctx, q, labdb.Payment{
			Date: pay.Date, Amount: pay.Gross, Fee: pay.Fee, FeeAccountID: fees, AccountID: clearing,
			Source: epassi.Source, SourceID: pay.ID, Reference: pay.Reference, Counterparty: "Epassi",
			Message: message, Description: or(words.EpassiPayment, "Epassi payment"), CreatedBy: by,
		})
		if err != nil {
			return out, err
		}
		switch {
		case !res.Posted:
			out.add(AlreadyPosted, pay.Gross)
		case res.InvoiceID != 0:
			out.add(ToInvoice, pay.Gross)
		case res.MemberID != 0:
			out.add(ToMember, pay.Gross)
		default:
			out.add(ToSuspense, pay.Gross)
		}
	}
	return out, tx.Commit()
}
