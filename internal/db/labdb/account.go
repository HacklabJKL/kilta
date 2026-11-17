package labdb

import (
	"context"

	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
)

// MemberAccount is a member's account as a whole: every line on their
// receivable, their invoices, and which payments settled which debts.
type MemberAccount struct {
	Lines     []StatementOfMemberRow
	Invoices  []InvoiceStatus
	Allocated ledger.Allocated
	Balance   money.Cents // credits minus debits: negative means they owe
}

// InvoiceStatus is an invoice and what is still open on it after allocation.
type InvoiceStatus struct {
	InvoicesOfMemberRow
	Open money.Cents
}

// LoadMemberAccount reads a member's account and allocates their payments to
// their debts, oldest first (see ledger.Allocate).
func LoadMemberAccount(ctx context.Context, q *Queries, memberID int64) (MemberAccount, error) {
	lines, err := q.StatementOfMember(ctx, memberID)
	if err != nil {
		return MemberAccount{}, err
	}
	invoices, err := q.InvoicesOfMember(ctx, memberID)
	if err != nil {
		return MemberAccount{}, err
	}

	var debts []ledger.Debt
	var payments []ledger.Payment
	onInvoice := map[int64]int{} // invoice id → its index in debts
	acc := MemberAccount{Lines: lines}
	for _, l := range lines {
		acc.Balance += l.CreditCents - l.DebitCents
		inv := l.InvoiceID.Int64
		switch {
		case l.CreditCents > 0:
			payments = append(payments, ledger.Payment{
				EntryID: l.EntryID, InvoiceID: inv, Date: l.EntryDate, Amount: l.CreditCents,
			})
		case inv == 0:
			debts = append(debts, ledger.Debt{EntryID: l.EntryID, Date: l.EntryDate, Amount: l.DebitCents})
		default:
			// An invoice's items are one debt, due from its first line.
			if i, ok := onInvoice[inv]; ok {
				debts[i].Amount += l.DebitCents
			} else {
				onInvoice[inv] = len(debts)
				debts = append(debts, ledger.Debt{
					EntryID: l.EntryID, InvoiceID: inv, Date: l.EntryDate, Amount: l.DebitCents,
				})
			}
		}
	}
	acc.Allocated = ledger.Allocate(debts, payments)
	for _, inv := range invoices {
		acc.Invoices = append(acc.Invoices, InvoiceStatus{
			InvoicesOfMemberRow: inv, Open: acc.Allocated.OpenOnInvoice(inv.ID),
		})
	}
	return acc, nil
}
