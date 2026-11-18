package labdb

import (
	"context"

	"github.com/HacklabJKL/kilta/internal/date"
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
	// What the member was charged and what they paid, leaving out every
	// entry that was undone together with the entry that undid it.
	Charged, Paid money.Cents
	// UndoneBy is, for each entry that was reversed, the entry that did it.
	UndoneBy map[int64]int64
}

// InvoiceStatus is an invoice and what is still open on it after allocation.
type InvoiceStatus struct {
	InvoicesOfMemberRow
	Open money.Cents
}

// part is what one entry did to the member's account, on one invoice or on
// none: positive is in the member's favour.
type part struct {
	entry, invoice int64
	date           date.Date
	amount         money.Cents
}

// LoadMemberAccount reads a member's account and allocates their payments to
// their debts, oldest first (see ledger.Allocate).
//
// An entry and the entry that reverses it cancel out before anything is
// added up or allocated: a reversed charge is not a debt that some payment
// settled, and a reversed payment is not a new debt. The balance is the same
// either way; what was charged, what was paid and which debts are still
// open are not.
func LoadMemberAccount(ctx context.Context, q *Queries, memberID int64) (MemberAccount, error) {
	lines, err := q.StatementOfMember(ctx, memberID)
	if err != nil {
		return MemberAccount{}, err
	}
	invoices, err := q.InvoicesOfMember(ctx, memberID)
	if err != nil {
		return MemberAccount{}, err
	}

	acc := MemberAccount{Lines: lines, UndoneBy: map[int64]int64{}}
	type key struct{ entry, invoice int64 }
	var parts []part
	at := map[key]int{}
	for _, l := range lines {
		acc.Balance += l.CreditCents - l.DebitCents
		k := key{l.EntryID, l.InvoiceID.Int64}
		i, ok := at[k]
		if !ok {
			i = len(parts)
			at[k] = i
			parts = append(parts, part{entry: k.entry, invoice: k.invoice, date: l.EntryDate})
		}
		parts[i].amount += l.CreditCents - l.DebitCents
		if r := l.ReversesID.Int64; r != 0 {
			acc.UndoneBy[r] = l.EntryID
		}
	}
	// Each reversal cancels what it reverses, on the same invoice.
	for _, l := range lines {
		r := l.ReversesID.Int64
		if r == 0 {
			continue
		}
		rev, ok1 := at[key{l.EntryID, l.InvoiceID.Int64}]
		orig, ok2 := at[key{r, l.InvoiceID.Int64}]
		if ok1 && ok2 {
			cancel(&parts[orig], &parts[rev])
		}
	}

	var debts []ledger.Debt
	var payments []ledger.Payment
	onInvoice := map[int64]int{} // invoice id → its index in debts
	for _, p := range parts {
		switch {
		case p.amount > 0:
			acc.Paid += p.amount
			payments = append(payments, ledger.Payment{EntryID: p.entry, InvoiceID: p.invoice, Date: p.date, Amount: p.amount})
		case p.amount < 0:
			acc.Charged -= p.amount
			if p.invoice == 0 {
				debts = append(debts, ledger.Debt{EntryID: p.entry, Date: p.date, Amount: -p.amount})
			} else if i, ok := onInvoice[p.invoice]; ok {
				// An invoice's items are one debt, due from its first line.
				debts[i].Amount -= p.amount
			} else {
				onInvoice[p.invoice] = len(debts)
				debts = append(debts, ledger.Debt{EntryID: p.entry, InvoiceID: p.invoice, Date: p.date, Amount: -p.amount})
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

// cancel nets two parts of opposite sign against each other, as far as they
// go: what is left stays on the larger one.
func cancel(a, b *part) {
	if (a.amount > 0) == (b.amount > 0) || a.amount == 0 || b.amount == 0 {
		return
	}
	sum := a.amount + b.amount
	if (sum > 0) == (a.amount > 0) && sum != 0 {
		a.amount, b.amount = sum, 0
	} else {
		a.amount, b.amount = 0, sum
	}
}
