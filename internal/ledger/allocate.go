package ledger

import (
	"cmp"
	"slices"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Allocation answers which of a member's credits paid which of their debts.
// It is worked out from the journal whenever it is needed, never stored: the
// journal holds what happened, and this is a rule applied to it. Reversing an
// old payment just changes the answer.
//
// The rule is oldest first. A credit made on an invoice (a payment with the
// invoice's own reference, a credit note) goes to that invoice. Every other
// credit (a payment with the member's reference, whatever was paid on top of
// an invoice) pays the member's oldest open debts first, whether they are on
// an invoice or not. Credit left over pays debts that come later.
//
// A lab that wants invoices settled only by their own reference would skip
// the second step; that would be a setting passed to Allocate.

// Debt is something the member owes: a charge not on an invoice, or an
// invoice as a whole.
type Debt struct {
	EntryID   int64 // the charge's entry; for an invoice, its first
	InvoiceID int64 // zero for a charge not on an invoice
	Date      date.Date
	Amount    money.Cents
}

// Payment is a credit to the member's account.
type Payment struct {
	EntryID   int64
	InvoiceID int64 // the invoice it was made on, if any
	Date      date.Date
	Amount    money.Cents
}

// Settled is part of a payment paying part of a debt.
type Settled struct {
	Payment int64 // the payment's entry: its receipt
	Debt    Debt
	Amount  money.Cents
}

// Allocated is the outcome.
type Allocated struct {
	Settled []Settled
	// What is still owed on each debt, in the order they fell due.
	Open []Open
	// Credit nothing has used yet: paid in advance.
	Unused money.Cents
}

// Open is a debt and what is still owed on it.
type Open struct {
	Debt
	Owed money.Cents
}

// OpenOnInvoice is what is still owed on an invoice after allocation.
func (a Allocated) OpenOnInvoice(id int64) money.Cents {
	for _, o := range a.Open {
		if o.InvoiceID == id {
			return o.Owed
		}
	}
	return 0
}

// Allocate settles a member's debts with their payments, oldest first.
func Allocate(debts []Debt, payments []Payment) Allocated {
	debts = slices.Clone(debts)
	slices.SortStableFunc(debts, func(a, b Debt) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.EntryID, b.EntryID))
	})
	payments = slices.Clone(payments)
	slices.SortStableFunc(payments, func(a, b Payment) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.EntryID, b.EntryID))
	})

	owed := make([]money.Cents, len(debts))
	for i, d := range debts {
		owed[i] = d.Amount
	}
	var out Allocated
	settle := func(p int64, i int, amount money.Cents) {
		owed[i] -= amount
		out.Settled = append(out.Settled, Settled{Payment: p, Debt: debts[i], Amount: amount})
	}

	// First, credits made on an invoice go to it. What is left of them joins
	// the general credit.
	free := make([]Payment, 0, len(payments))
	for _, p := range payments {
		left := p.Amount
		if p.InvoiceID != 0 {
			for i, d := range debts {
				if d.InvoiceID == p.InvoiceID && owed[i] > 0 && left > 0 {
					n := min(left, owed[i])
					settle(p.EntryID, i, n)
					left -= n
				}
			}
		}
		if left > 0 {
			p.Amount = left
			free = append(free, p)
		}
	}

	// Then everything else pays the oldest debts first.
	i := 0
	for _, p := range free {
		left := p.Amount
		for left > 0 && i < len(debts) {
			if owed[i] <= 0 {
				i++
				continue
			}
			n := min(left, owed[i])
			settle(p.EntryID, i, n)
			left -= n
		}
		out.Unused += left
	}

	for i, d := range debts {
		if owed[i] > 0 {
			out.Open = append(out.Open, Open{Debt: d, Owed: owed[i]})
		}
	}
	return out
}
