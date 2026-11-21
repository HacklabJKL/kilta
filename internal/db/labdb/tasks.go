package labdb

// The board's money tasks, in its own terms: cancel these fees, write off
// what is open on this invoice, refund this payment. Each is an ordinary
// journal entry underneath, a reversal or an adjustment against the account
// its intent names, and each records what it is about (relates_to_id or the
// invoice) so a page can show it beside the original and allocation sets it
// against that.
//
// All of them take Queries on a transaction the caller already has, such as
// the one ChangeMember opens.

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Intent is why the board changes what a member owes. It decides which way
// the amount goes and the account on the other side.
type Intent string

const (
	// IntentDiscount: they need not pay part of a charge. Against income.
	IntentDiscount Intent = "discount"
	// IntentCancel: they should never have been charged it. Against income.
	IntentCancel Intent = "cancel"
	// IntentCharge: something extra to pay, a course or a locker.
	IntentCharge Intent = "charge"
	// IntentWriteOff: they will not pay and the lab stops asking.
	IntentWriteOff Intent = "writeoff"
	// IntentRefund: the lab paid money back to them.
	IntentRefund Intent = "refund"
)

// posting is the role of the account on the other side, and whether the
// amount is in the member's favour.
func (i Intent) posting() (role string, favour, ok bool) {
	switch i {
	case IntentDiscount, IntentCancel:
		return ledger.MembershipIncome, true, true
	case IntentCharge:
		return ledger.MembershipIncome, false, true
	case IntentWriteOff:
		return ledger.CreditLosses, true, true
	case IntentRefund:
		return ledger.Bank, false, true
	}
	return "", false, false
}

// The descriptions entries get when the board gives no reason. Pages name
// these entries in their own words and show only a reason someone typed.
const (
	DescribeDiscount = "Discount"
	DescribeWriteOff = "Written off"
	DescribeCancel   = "Cancelled"
	DescribeRefund   = "Refund"
	DescribeMoved    = "Payment moved"
)

// Defaults is every description above, for a page to recognise.
var Defaults = []string{DescribeDiscount, DescribeWriteOff, DescribeCancel, DescribeRefund, DescribeMoved}

// What a task can refuse, for a page to explain in its own words.
var (
	ErrNothingPicked  = errors.New("nothing was picked")
	ErrNothingOwed    = errors.New("nothing is owed on it")
	ErrNothingLeft    = errors.New("nothing is left of it")
	ErrMoreThanLeft   = errors.New("more than is left of it")
	ErrNotACharge     = errors.New("not one of the member's charges")
	ErrNotAPayment    = errors.New("not one of the member's payments")
	ErrSameMember     = errors.New("the payment is already this member's")
	ErrNoSuchMember   = errors.New("no such member")
	ErrAlreadyMatched = errors.New("the payment has already been matched")
)

func or(why, def string) string {
	if why == "" {
		return def
	}
	return why
}

// lineOf is the member's line of an entry, if it has one off any invoice.
func lineOf(acc MemberAccount, entry int64) (StatementOfMemberRow, bool) {
	for _, l := range acc.Lines {
		if l.EntryID == entry {
			return l, true
		}
	}
	return StatementOfMemberRow{}, false
}

// Charge reports whether an entry is one of the member's charges that the
// board can act on: a fee or an extra charge, not on an invoice, not
// undone, and not itself an undo or about another entry.
func (a MemberAccount) Charge(entry int64) bool {
	l, ok := lineOf(a, entry)
	return ok && l.DebitCents > 0 && !l.InvoiceID.Valid && !l.ReversesID.Valid && !l.RelatesToID.Valid &&
		a.UndoneBy[entry] == 0
}

// Payment reports whether an entry is money the member paid that the board
// can act on, in the same way.
func (a MemberAccount) Payment(entry int64) bool {
	l, ok := lineOf(a, entry)
	// Money came in from the bank, out of suspense, from another member's
	// account, or from an account with no role (cash, say); a discount or a
	// write-off is not a payment.
	return ok && l.CreditCents > 0 && !l.ReversesID.Valid && a.UndoneBy[entry] == 0 &&
		(l.CounterRole == ledger.Bank || l.CounterRole == ledger.Suspense || l.CounterRole == "")
}

// ChargeTask is what the board does to some of a member's charges.
type ChargeTask struct {
	Intent  Intent      // IntentCancel, IntentDiscount or IntentWriteOff
	Amount  money.Cents // a discount on each charge, or
	Percent int64       // a discount of this many percent of each
	Date    date.Date
	Why, By string
}

// Each is what the task takes off one charge, given what is left of it and
// what is still owed on it.
func (t ChargeTask) Each(left, owed money.Cents) money.Cents {
	switch t.Intent {
	case IntentCancel:
		return left
	case IntentWriteOff:
		return owed
	case IntentDiscount:
		n := t.Amount
		if t.Percent > 0 {
			n = left * money.Cents(t.Percent) / 100
		}
		return min(n, left)
	}
	return 0
}

// OnCharges does a task to some of a member's charges: cancels them (each is
// reversed, so a fee is never charged again), gives a discount on each
// against the income it was charged to, or writes off what is still owed on
// each. It returns the entries posted and what they took off in all.
func OnCharges(ctx context.Context, q *Queries, memberID int64, entries []int64, t ChargeTask) ([]int64, money.Cents, error) {
	if len(entries) == 0 {
		return nil, 0, ErrNothingPicked
	}
	acc, err := LoadMemberAccount(ctx, q, memberID)
	if err != nil {
		return nil, 0, err
	}
	var posted []int64
	var total money.Cents
	for _, e := range entries {
		if !acc.Charge(e) {
			return nil, 0, fmt.Errorf("entry %d: %w", e, ErrNotACharge)
		}
		n := t.Each(-acc.Left[e], acc.OwedOn(e))
		if n <= 0 {
			continue
		}
		var id int64
		switch t.Intent {
		case IntentCancel:
			id, err = ReverseMemberEntry(ctx, q, memberID, e, t.Date, or(t.Why, DescribeCancel), t.By)
		case IntentDiscount, IntentWriteOff:
			a := Adjustment{Date: t.Date, Amount: n, Intent: t.Intent, RelatesTo: e, CreatedBy: t.By}
			if t.Intent == IntentDiscount {
				a.Description = or(t.Why, DescribeDiscount)
				// Back from the income it was charged to.
				if a.AccountID, err = counterAccount(ctx, q, e); err != nil {
					return nil, 0, err
				}
			} else {
				a.Description = or(t.Why, DescribeWriteOff)
			}
			id, _, err = PostAdjustment(ctx, q, memberID, a)
		default:
			return nil, 0, invalid("there is no task %q for charges", t.Intent)
		}
		if err != nil {
			return nil, 0, err
		}
		posted = append(posted, id)
		total += n
	}
	if len(posted) == 0 {
		if t.Intent == IntentWriteOff {
			return nil, 0, ErrNothingOwed
		}
		return nil, 0, ErrNothingLeft
	}
	return posted, total, nil
}

// counterAccount is the account on the other side of an entry made for a
// member: the income a charge went to.
func counterAccount(ctx context.Context, q *Queries, entry int64) (int64, error) {
	lines, err := q.LinesOfEntry(ctx, entry)
	if err != nil {
		return 0, err
	}
	for _, l := range lines {
		if !l.MemberID.Valid {
			return l.AccountID, nil
		}
	}
	return 0, nil
}

// RefundPayment records money the lab paid back to the member out of the
// bank, against one of their payments: all that is left of it if amount is
// zero, or no more than that.
func RefundPayment(ctx context.Context, q *Queries, memberID, payment int64, amount money.Cents, on date.Date, why, by string) (int64, error) {
	acc, err := LoadMemberAccount(ctx, q, memberID)
	if err != nil {
		return 0, err
	}
	if !acc.Payment(payment) {
		return 0, fmt.Errorf("entry %d: %w", payment, ErrNotAPayment)
	}
	left := acc.Left[payment]
	switch {
	case left <= 0:
		return 0, ErrNothingLeft
	case amount == 0:
		amount = left
	case amount < 0 || amount > left:
		return 0, ErrMoreThanLeft
	}
	accounts, err := LoadAccounts(ctx, q)
	if err != nil {
		return 0, err
	}
	// Out of the bank, and back off the invoice each part of it paid.
	lines := append(acc.takeBack(payment, amount, accounts[ledger.Receivables], memberID),
		ledger.Credit(accounts[ledger.Bank], amount))
	id, _, err := Post(ctx, q, ledger.Entry{
		Date: on, Description: or(why, DescribeRefund), RelatesTo: payment, CreatedBy: by, Lines: lines,
	})
	return id, err
}

// MovePayment moves what is left of a payment from one member to another,
// for one recorded on the wrong member: their receivables are debited and
// the other's credited, in one entry about the payment. The bank side is
// untouched, as the money did arrive.
func MovePayment(ctx context.Context, q *Queries, from, to, payment int64, on date.Date, why, by string) (int64, error) {
	if from == to {
		return 0, ErrSameMember
	}
	acc, err := LoadMemberAccount(ctx, q, from)
	if err != nil {
		return 0, err
	}
	if !acc.Payment(payment) {
		return 0, fmt.Errorf("entry %d: %w", payment, ErrNotAPayment)
	}
	left := acc.Left[payment]
	if left <= 0 {
		return 0, ErrNothingLeft
	}
	fromM, err := q.GetMember(ctx, from)
	if err != nil {
		return 0, err
	}
	toM, err := q.GetMember(ctx, to)
	if err != nil {
		return 0, ErrNoSuchMember
	}
	accounts, err := LoadAccounts(ctx, q)
	if err != nil {
		return 0, err
	}
	r := accounts[ledger.Receivables]
	// Off the invoice each part of it paid, so that invoice is open again.
	lines := acc.takeBack(payment, left, r, from)
	for i := range lines {
		lines[i].Description = DisplayName(toM.FirstNames, toM.LastName)
	}
	credit := ledger.Credit(r, left).For(to)
	credit.Description = DisplayName(fromM.FirstNames, fromM.LastName)
	id, _, err := Post(ctx, q, ledger.Entry{
		Date: on, Description: or(why, DescribeMoved), RelatesTo: payment, CreatedBy: by,
		Lines: append(lines, credit),
	})
	return id, err
}

// OnInvoice cancels or writes off what is still open on one of the member's
// invoices: a credit on the invoice against income or credit losses.
func OnInvoice(ctx context.Context, q *Queries, memberID, invoice int64, intent Intent, on date.Date, why, by string) (int64, money.Cents, error) {
	if intent != IntentCancel && intent != IntentWriteOff {
		return 0, 0, invalid("there is no task %q for invoices", intent)
	}
	acc, err := LoadMemberAccount(ctx, q, memberID)
	if err != nil {
		return 0, 0, err
	}
	open := acc.Allocated.OpenOnInvoice(invoice)
	if open <= 0 {
		return 0, 0, ErrNothingOwed
	}
	def := DescribeCancel
	if intent == IntentWriteOff {
		def = DescribeWriteOff
	}
	// About the invoice's first charge, so it is set against the invoice
	// rather than counted as money paid.
	var about int64
	for _, l := range acc.Lines {
		if l.InvoiceID.Int64 == invoice && l.DebitCents > 0 && !l.ReversesID.Valid {
			about = l.EntryID
			break
		}
	}
	id, _, err := PostAdjustment(ctx, q, memberID, Adjustment{
		Date: on, Amount: open, Intent: intent, InvoiceID: invoice, RelatesTo: about,
		Description: or(why, def), CreatedBy: by,
	})
	return id, open, err
}

// MatchSuspense moves a payment that went to suspense to the member it
// belongs to, and to one of their invoices if invoiceID is set. Each payment
// can only be matched once.
func MatchSuspense(ctx context.Context, q *Queries, paymentEntryID, memberID, invoiceID int64, on date.Date, by string) (int64, error) {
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
		RelatesTo: paymentEntryID,
		Lines:     []ledger.Line{ledger.Debit(accounts[ledger.Suspense], amount), credit},
	})
	if err != nil {
		return 0, err
	}
	if !posted {
		return 0, ErrAlreadyMatched
	}
	return id, nil
}
