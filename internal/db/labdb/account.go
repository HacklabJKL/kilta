package labdb

import (
	"context"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/membership"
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
	// Left is what is left of each entry on the member's account once its
	// reversal and the entries about it (a discount on a fee, a refund of a
	// payment) are set against it: positive in the member's favour.
	Left map[int64]money.Cents
	// parts is what is left of each entry on each invoice it was on.
	parts []part
}

// OwedOn is what is still owed on a charge that is not on an invoice.
func (a MemberAccount) OwedOn(entry int64) money.Cents {
	for _, o := range a.Allocated.Open {
		if o.EntryID == entry && o.InvoiceID == 0 {
			return o.Owed
		}
	}
	return 0
}

// takeBack is the lines that take amount back from what is left of a
// payment, each on the invoice that part of it paid, so an invoice it paid
// is open again: what went to no invoice first. It takes no more than is
// left.
func (a MemberAccount) takeBack(entry int64, amount money.Cents, receivables, memberID int64) []ledger.Line {
	var lines []ledger.Line
	for _, onInvoice := range []bool{false, true} {
		for _, p := range a.parts {
			if p.entry != entry || (p.invoice != 0) != onInvoice || p.amount <= 0 || amount <= 0 {
				continue
			}
			n := min(amount, p.amount)
			lines = append(lines, ledger.Debit(receivables, n).For(memberID).On(p.invoice))
			amount -= n
		}
	}
	return lines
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
// settled, and a reversed payment is not a new debt. An entry about another
// one (relates_to_id) is then set against it as far as it goes: a write-off
// of a fee settles that fee, not the oldest debt, and a refund takes from
// the payment it gives back. The balance is the same either way; what was
// charged, what was paid and which debts are still open are not.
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
	// Each reversal cancels what it reverses, on the same invoice; then what
	// is about another entry is set against that. Reversals first, so that
	// an undone discount gives nothing back to the fee it was on.
	for _, about := range []func(StatementOfMemberRow) int64{
		func(l StatementOfMemberRow) int64 { return l.ReversesID.Int64 },
		func(l StatementOfMemberRow) int64 { return l.RelatesToID.Int64 },
	} {
		for _, l := range lines {
			t := about(l)
			if t == 0 {
				continue
			}
			this, ok1 := at[key{l.EntryID, l.InvoiceID.Int64}]
			that, ok2 := at[key{t, l.InvoiceID.Int64}]
			if ok1 && ok2 {
				cancel(&parts[that], &parts[this])
			}
		}
	}
	acc.parts = parts
	acc.Left = map[int64]money.Cents{}
	for _, p := range parts {
		acc.Left[p.entry] += p.amount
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

// Summary answers what the board and the member ask first: is anything
// owed, since when, how far are the fees paid, and what comes next.
type Summary struct {
	Balance money.Cents // negative: owes; positive: paid in advance
	// The day the oldest debt still open was charged; empty if none is.
	UnpaidSince date.Date
	// The last month the fees are paid for, counting credit that will pay
	// the next ones; empty if no fee was ever charged or paid ahead.
	PaidThrough date.Period
	// The next day a recurring charge falls on, and what falls due then;
	// empty when nothing more will be charged.
	NextFee       date.Date
	NextFeeAmount money.Cents
	// Whether credit already on the account pays the next fee.
	NextFeeCovered bool
}

// Summarise works out a member's Summary on day today from their account
// and recurring charges. charging says whether their charges are being
// posted at all: not for an applicant, a paused or a former member.
func (a MemberAccount) Summarise(recurring []membership.Recurring, today date.Date, charging bool) Summary {
	s := Summary{Balance: a.Balance}
	if len(a.Allocated.Open) > 0 {
		s.UnpaidSince = a.Allocated.Open[0].Date
	}
	every := map[int64]int{}
	for _, r := range recurring {
		every[r.ID] = r.EveryMonths
	}
	// Paid through the month before the oldest fee still owed, or, with
	// none owed, the end of the last one charged. A fee on an invoice is
	// owed while the invoice is open.
	var firstOwed, firstFee date.Period
	for _, l := range a.Lines {
		if l.Period == nil || l.DebitCents == 0 || a.UndoneBy[l.EntryID] != 0 {
			continue
		}
		p := date.PeriodOf(*l.Period)
		if firstFee == "" || p < firstFee {
			firstFee = p
		}
		owed := a.OwedOn(l.EntryID) > 0 || l.InvoiceID.Valid && a.Allocated.OpenOnInvoice(l.InvoiceID.Int64) > 0
		if owed {
			if firstOwed == "" || p < firstOwed {
				firstOwed = p
			}
			continue
		}
		if end := date.AddMonths(p, max(every[l.RecurringChargeID.Int64], 1)-1); end > s.PaidThrough {
			s.PaidThrough = end
		}
	}
	if firstOwed != "" {
		s.PaidThrough = ""
		if firstOwed > firstFee {
			s.PaidThrough = date.AddMonths(firstOwed, -1)
		}
	}
	monthly := membership.MonthlyFee(recurring, today)
	if charging {
		tomorrow := date.DaysAfter(today, 1)
		for _, r := range recurring {
			if r.Amount == 0 {
				continue
			}
			d, ok := r.NextOnOrAfter(tomorrow)
			switch {
			case !ok:
			case s.NextFee == "" || d < s.NextFee:
				s.NextFee, s.NextFeeAmount = d, r.Amount
			case d == s.NextFee:
				s.NextFeeAmount += r.Amount
			}
		}
		s.NextFeeCovered = s.NextFee != "" && a.Allocated.Unused >= s.NextFeeAmount
	}
	if monthly > 0 && a.Allocated.Unused >= monthly && s.UnpaidSince == "" {
		from := s.PaidThrough
		if from == "" {
			from = date.AddMonths(date.PeriodOf(today), 0)
		}
		s.PaidThrough = date.AddMonths(from, int(a.Allocated.Unused/monthly))
	}
	return s
}
