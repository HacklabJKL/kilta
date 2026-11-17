package labdb

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
)

// NewInvoice is an invoice to send a member for one or more items.
type NewInvoice struct {
	MemberID int64
	IssuedOn date.Date
	DueOn    date.Date
	// True to give the invoice its own payment reference, so a payment for it
	// is credited to it and gets its own receipt. False when the lab has
	// members pay everything with their member reference.
	OwnReference bool
	Items        []InvoiceItem
	Note         string
	CreatedBy    string
}

// InvoiceItem is one thing on an invoice.
type InvoiceItem struct {
	Description string
	Amount      money.Cents
	// The income account it is credited to; membership income if zero.
	IncomeAccountID int64
}

// DefaultDueDays is how long a member has to pay an invoice Kilta makes on
// its own, for a recurring charge.
//
// TODO: a lab setting.
const DefaultDueDays = 14

// CreateInvoice records an invoice and posts its items: each debits the
// member's receivable on the invoice and credits an income account.
func CreateInvoice(ctx context.Context, db *sql.DB, inv NewInvoice) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	q := New(tx)
	accounts, err := LoadAccounts(ctx, q)
	if err != nil {
		return 0, err
	}
	id, err := issueInvoice(ctx, q, accounts, inv)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func issueInvoice(ctx context.Context, q *Queries, accounts Accounts, inv NewInvoice) (int64, error) {
	if len(inv.Items) == 0 {
		return 0, errors.New("an invoice needs at least one item")
	}
	id, err := q.CreateInvoice(ctx, CreateInvoiceParams{
		MemberID: inv.MemberID, IssuedOn: inv.IssuedOn, DueOn: inv.DueOn, Note: optional(inv.Note),
	})
	if err != nil {
		return 0, err
	}
	if inv.OwnReference {
		if err := q.SetInvoiceReference(ctx, SetInvoiceReferenceParams{
			Reference: optional(reference.ForInvoice(id)), ID: id,
		}); err != nil {
			return 0, err
		}
	}
	entry := ledger.Entry{Date: inv.IssuedOn, CreatedBy: inv.CreatedBy}
	var names []string
	for _, item := range inv.Items {
		income := item.IncomeAccountID
		if income == 0 {
			income = accounts[ledger.MembershipIncome]
		}
		debit := ledger.Debit(accounts[ledger.Receivables], item.Amount).For(inv.MemberID).On(id)
		credit := ledger.Credit(income, item.Amount)
		debit.Description, credit.Description = item.Description, item.Description
		entry.Lines = append(entry.Lines, debit, credit)
		names = append(names, item.Description)
	}
	entry.Description = strings.Join(names, ", ")
	if _, _, err := Post(ctx, q, entry); err != nil {
		return 0, err
	}
	return id, nil
}

// Invoices lists a member's invoices with what is still open on each.
func Invoices(ctx context.Context, q *Queries, memberID int64) ([]InvoicesOfMemberRow, error) {
	return q.InvoicesOfMember(ctx, memberID)
}
