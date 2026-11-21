package finance

// A payment provider's report (Epassi, and benefit providers like it).
//
// A member is credited what they paid, the gross. The provider's commission
// is the lab's cost: crediting only what the provider pays out would leave
// every one of its payers a few per cent in debt that does not exist. In the
// books:
//
//	debit  provider receivable   what the provider will pay out
//	debit  provider fees         its commission
//	credit the member            the gross (or an invoice, or suspense)
//
// When the provider pays out, the bank statement's row for it moves the
// money from the provider receivable to the bank (ImportStatement).
//
// Providers rarely carry a Finnish payment reference, and never a payer
// Kilta could match, only a reference when the payer typed one. So most of
// their payments go to suspense for the board to match: an honest state
// rather than a guess.

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/ledger"
)

// PlanProvider works out what importing a provider's report would do.
// proposed is the day to credit members from when the lab has none yet.
// Fresh and Known count payments not posted yet and posted before; InCents
// and FeeCents are the gross and commission of the fresh ones on or after
// the day.
func PlanProvider(ctx context.Context, q *labdb.Queries, name, format string, ps bank.ProviderStatement, proposed *date.Date) (Plan, error) {
	p := Plan{FileName: name, Format: format, Provider: &ps, Payments: Counts{},
		Blockers: []Issue{}, Warnings: []Issue{}, NewCategories: []string{}, Missing: []MissingRow{}}
	if len(ps.Problems) > 0 {
		p.Blockers = append(p.Blockers, Issue{Code: FileProblems, N: len(ps.Problems)})
	}
	s, err := LoadSetting(ctx, q)
	if err != nil {
		return p, err
	}
	if err := planCreditFrom(ctx, q, s, proposed, &p.CreditFrom, &p.Blockers); err != nil {
		return p, err
	}
	before := 0
	for _, pay := range ps.Payments {
		posting, err := providerPosting(ctx, q, ps.Source, pay)
		if err != nil {
			return p, err
		}
		if posting == AlreadyPosted {
			p.Known++
		} else {
			p.Fresh++
		}
		if p.CreditFrom == nil || pay.PaidOn < *p.CreditFrom {
			before++
			continue
		}
		p.Payments.add(posting, pay.Gross)
		if posting != AlreadyPosted {
			p.InCents += pay.Gross
			p.FeeCents += pay.Fee
		}
	}
	if before > 0 && p.CreditFrom != nil {
		p.Warnings = append(p.Warnings, Issue{Code: BeforeCreditFrom, N: before, Date: *p.CreditFrom})
	}
	return p, nil
}

func providerPosting(ctx context.Context, q *labdb.Queries, source string, pay bank.ProviderPayment) (Posting, error) {
	if n, err := q.BankEntryExists(ctx, labdb.BankEntryExistsParams{Source: optional(source), SourceID: optional(pay.SourceID)}); err != nil {
		return "", err
	} else if n != 0 {
		return AlreadyPosted, nil
	}
	return whose(ctx, q, pay.Reference)
}

// ImportProvider posts a report's payments on or after the day members are
// credited from, each once, in one transaction. proposed, when given and the
// lab has none, becomes that day. Payments before it are not stored at all:
// the bank statement has the provider's payout for them.
func ImportProvider(ctx context.Context, db *sql.DB, name, format string, ps bank.ProviderStatement, proposed *date.Date, by string, words Words) (Outcome, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback()
	q := labdb.New(tx)
	p, err := PlanProvider(ctx, q, name, format, ps, proposed)
	if err != nil {
		return Outcome{}, err
	}
	if !p.Importable() {
		return Outcome{}, fmt.Errorf("%s cannot be imported: %s", name, p.Blockers[0].Code)
	}
	if err := SetCreditFrom(ctx, q, *p.CreditFrom, by); err != nil {
		return Outcome{}, err
	}
	out := Outcome{Payments: Counts{}}
	var receivable, fees int64
	for _, pay := range ps.Payments {
		if pay.PaidOn < *p.CreditFrom {
			continue
		}
		if receivable == 0 {
			if receivable, err = EnsureAccount(ctx, q, ledger.ProviderReceivable, words.Language); err != nil {
				return out, err
			}
			if fees, err = EnsureAccount(ctx, q, ledger.ProviderFees, words.Language); err != nil {
				return out, err
			}
		}
		description := ps.Name
		if words.ProviderPayment != nil {
			description = words.ProviderPayment(ps.Name)
		}
		res, err := labdb.PostPayment(ctx, q, labdb.Payment{
			Date: pay.PaidOn, Amount: pay.Gross, Fee: pay.Fee, FeeAccountID: fees, AccountID: receivable,
			Source: ps.Source, SourceID: pay.SourceID, Reference: pay.Reference, Counterparty: ps.Name,
			Message: pay.Message, Description: description, CreatedBy: by,
		})
		if err != nil {
			return out, err
		}
		switch {
		case !res.Posted:
			out.Payments.add(AlreadyPosted, pay.Gross)
		case res.InvoiceID != 0:
			out.Payments.add(ToInvoice, pay.Gross)
		case res.MemberID != 0:
			out.Payments.add(ToMember, pay.Gross)
		default:
			out.Payments.add(ToSuspense, pay.Gross)
		}
	}
	return out, tx.Commit()
}
