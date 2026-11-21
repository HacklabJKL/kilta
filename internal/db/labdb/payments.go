package labdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
)

// Payment is money that came in.
type Payment struct {
	Date   date.Date
	Amount money.Cents // positive
	// Where it came from ('holvi', 'epassi', 'cash') and that system's id for
	// it. With an id, the same payment is only ever recorded once.
	Source, SourceID string
	// What the bank said: the reference is what matches it to a member or an
	// invoice; the rest is kept so a person can match it if that fails.
	Reference, Counterparty, Message string
	// Whose payment it is, when a person already knows (cash at the lab).
	// Zero to match by reference.
	MemberID int64
	// The invoice it pays, when a person already knows. It must be the
	// member's. Zero to go by the reference: an invoice's own reference
	// credits that invoice even when MemberID is set, if it is theirs.
	InvoiceID int64
	// The asset account the money arrived in; the bank account if zero.
	AccountID int64
	// What a payment provider kept of Amount as its commission, debited to
	// FeeAccountID: the member is credited all of Amount, and Amount - Fee
	// arrives in AccountID.
	Fee          money.Cents
	FeeAccountID int64
	Description  string
	CreatedBy    string
}

// PaymentResult says what a payment was matched to.
type PaymentResult struct {
	EntryID int64 // the receipt number
	// False when the payment had been recorded before; nothing was posted.
	Posted    bool
	MemberID  int64 // zero if nobody matched: it went to suspense
	InvoiceID int64 // the invoice its reference was for, if any
}

// RecordPayment posts a payment. A reference of an invoice credits that
// invoice (anything more than it still owes goes to the member's account); a
// member's reference, current or from before, credits the member's account;
// anything else goes to the suspense account until a person matches it.
func RecordPayment(ctx context.Context, db *sql.DB, p Payment) (PaymentResult, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PaymentResult{}, err
	}
	defer tx.Rollback()
	res, err := recordPayment(ctx, New(tx), p)
	if err != nil {
		return PaymentResult{}, err
	}
	return res, tx.Commit()
}

func recordPayment(ctx context.Context, q *Queries, p Payment) (PaymentResult, error) {
	if p.Amount <= 0 {
		return PaymentResult{}, fmt.Errorf("a payment must be positive, got %s", p.Amount)
	}
	if p.Fee < 0 || p.Fee >= p.Amount || (p.Fee > 0 && p.FeeAccountID == 0) {
		return PaymentResult{}, fmt.Errorf("a payment's fee must be less than the payment and have an account, got %s of %s", p.Fee, p.Amount)
	}
	accounts, err := LoadAccounts(ctx, q)
	if err != nil {
		return PaymentResult{}, err
	}

	res := PaymentResult{MemberID: p.MemberID, InvoiceID: p.InvoiceID}
	if p.InvoiceID != 0 {
		inv, err := q.GetInvoice(ctx, p.InvoiceID)
		if err != nil {
			return PaymentResult{}, fmt.Errorf("invoice %d: %w", p.InvoiceID, err)
		}
		if p.MemberID != 0 && inv.MemberID != p.MemberID {
			return PaymentResult{}, fmt.Errorf("invoice %d is not member %d's", p.InvoiceID, p.MemberID)
		}
		res.MemberID = inv.MemberID
	} else if p.Reference != "" {
		ref := reference.Normalise(p.Reference)
		inv, err := q.InvoiceByReference(ctx, optional(ref))
		switch {
		case err == nil:
			// When a person said whose payment it is, the reference only
			// picks one of their own invoices.
			if res.MemberID == 0 || res.MemberID == inv.MemberID {
				res.MemberID, res.InvoiceID = inv.MemberID, inv.ID
			}
		case !errors.Is(err, sql.ErrNoRows):
			return PaymentResult{}, err
		case res.MemberID == 0:
			id, err := q.MemberByReference(ctx, optional(ref))
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return PaymentResult{}, err
			}
			res.MemberID = id
		}
	}

	into := p.AccountID
	if into == 0 {
		into = accounts[ledger.Bank]
	}
	description := p.Description
	if description == "" {
		description = "Payment"
	}
	entry := ledger.Entry{
		Date: p.Date, Description: description,
		Source: p.Source, SourceID: p.SourceID,
		Reference: p.Reference, Counterparty: p.Counterparty, Message: p.Message,
		CreatedBy: p.CreatedBy,
		Lines:     []ledger.Line{ledger.Debit(into, p.Amount-p.Fee)},
	}
	if p.Fee > 0 {
		entry.Lines = append(entry.Lines, ledger.Debit(p.FeeAccountID, p.Fee))
	}
	entry.Lines = append(entry.Lines, creditLines(ctx, q, accounts, res, p.Amount)...)

	id, posted, err := Post(ctx, q, entry)
	if err != nil {
		return PaymentResult{}, err
	}
	res.EntryID, res.Posted = id, posted
	return res, nil
}

// creditLines credits a payment: to an invoice up to what it still owes and
// the rest to the member's account, or all to the member, or to suspense.
func creditLines(ctx context.Context, q *Queries, accounts Accounts, res PaymentResult, amount money.Cents) []ledger.Line {
	receivables := accounts[ledger.Receivables]
	switch {
	case res.InvoiceID != 0:
		open, err := q.OpenOnInvoice(ctx, optionalID(res.InvoiceID))
		if err != nil || open <= 0 {
			open = 0
		}
		toInvoice := min(amount, open)
		var lines []ledger.Line
		if toInvoice > 0 {
			lines = append(lines, ledger.Credit(receivables, toInvoice).For(res.MemberID).On(res.InvoiceID))
		}
		if rest := amount - toInvoice; rest > 0 {
			lines = append(lines, ledger.Credit(receivables, rest).For(res.MemberID))
		}
		return lines
	case res.MemberID != 0:
		return []ledger.Line{ledger.Credit(receivables, amount).For(res.MemberID)}
	}
	return []ledger.Line{ledger.Credit(accounts[ledger.Suspense], amount)}
}

// ResolveSuspense moves a payment that went to suspense to the member it
// belongs to, and to one of their invoices if invoiceID is set. Each payment
// can only be resolved once.
func ResolveSuspense(ctx context.Context, db *sql.DB, paymentEntryID, memberID, invoiceID int64, on date.Date, by string) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := ResolveSuspenseIn(ctx, New(tx), paymentEntryID, memberID, invoiceID, on, by)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// ResolveSuspenseIn is ResolveSuspense within a transaction the caller has,
// so the change can be recorded with it.
func ResolveSuspenseIn(ctx context.Context, q *Queries, paymentEntryID, memberID, invoiceID int64, on date.Date, by string) (int64, error) {
	accounts, err := LoadAccounts(ctx, q)
	if err != nil {
		return 0, err
	}
	lines, err := q.LinesOfEntry(ctx, paymentEntryID)
	if err != nil {
		return 0, err
	}
	var amount money.Cents
	for _, l := range lines {
		if l.AccountID == accounts[ledger.Suspense] {
			amount += l.CreditCents - l.DebitCents
		}
	}
	if amount <= 0 {
		return 0, fmt.Errorf("entry %d put nothing in suspense", paymentEntryID)
	}
	credit := ledger.Credit(accounts[ledger.Receivables], amount).For(memberID)
	if invoiceID != 0 {
		credit = credit.On(invoiceID)
	}
	id, posted, err := Post(ctx, q, ledger.Entry{
		Date: on, Description: fmt.Sprintf("Unallocated receipt %d matched", paymentEntryID),
		Source: SuspenseSource, SourceID: strconv.FormatInt(paymentEntryID, 10), CreatedBy: by,
		Lines: []ledger.Line{ledger.Debit(accounts[ledger.Suspense], amount), credit},
	})
	if err != nil {
		return 0, err
	}
	if !posted {
		return 0, fmt.Errorf("entry %d has already been matched", paymentEntryID)
	}
	return id, nil
}

// SuspenseSource marks the entries that match a payment out of suspense; the
// source id is the payment's entry.
const SuspenseSource = "kilta-suspense"
