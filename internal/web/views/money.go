package views

import (
	"context"
	"strconv"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/money"
)

// MoneySummary is what the summary says about money: who owes whom, since
// when, how far the fees are paid and what comes next.
type MoneySummary struct {
	Balance        money.Cents // negative: owes; positive: paid in advance
	UnpaidSince    date.Date   // empty if nothing is owed
	PaidThrough    date.Period // empty if no fee was ever paid
	NextFee        date.Date   // empty if nothing more will be charged
	NextFeeAmount  money.Cents
	NextFeeCovered bool // credit already pays it
}

// What a line of the statement is. Lines name themselves from this, so the
// page never says "debit" or "credit".
const (
	LineFee       = "fee"       // a period of a recurring charge
	LineCharge    = "charge"    // an extra charge
	LineInvoice   = "invoice"   // an item on an invoice
	LinePayment   = "payment"   // money in: from the bank, by hand, out of suspense
	LineDiscount  = "discount"  // part of a charge let off
	LineWriteOff  = "writeoff"  // a debt the lab stopped asking for
	LineCancelled = "cancelled" // what was open on an invoice, cancelled
	LineRefund    = "refund"    // money the lab paid back
	LineMovedOut  = "movedout"  // a payment moved to another member
	LineMovedIn   = "movedin"   // a payment moved here from another member
	LineCancel    = "cancel"    // the reversal of a fee or charge
	LineUndo      = "undo"      // the reversal of anything else
	LineOther     = "other"     // the treasurer's own entry
)

// LedgerLine is one line of the member's account.
type LedgerLine struct {
	Entry int64 // the journal entry; for a payment, the receipt number
	Date  date.Date
	Kind  string // one of the Line kinds
	// The fee's name and period, a charge's or an invoice item's own words,
	// the other member for a moved payment, or what an undo undid.
	Name    string
	About   string // the line a discount, write-off or refund is for
	Reason  string // why, if someone wrote it
	How     string // a payment's own description: "Bank transfer"
	Invoice int64
	Amount  money.Cents // positive: in the member's favour
	After   money.Cents // the balance after it
	Owed    money.Cents // still owed on a fee or charge
	Undone  bool
	Notes   []LineNote // what has been done to it since
	// What the board can do with it.
	Charge   bool // cancel, write off or give a discount on it
	Payment  bool // refund it, undo it or move it to another member
	Undoable bool // undo it
	Left     money.Cents
}

// LineNote is something done to a line later: undone, written off,
// refunded.
type LineNote struct {
	Kind   string // LineUndo, LineCancel, LineDiscount, LineWriteOff, LineRefund, LineMovedOut
	Amount money.Cents
	Date   date.Date
	Name   string // for a move, whose it became
}

// Title is what a line is called on the statement.
func (l LedgerLine) Title(ctx context.Context) string {
	t := i18n.T(ctx)
	switch l.Kind {
	case LinePayment:
		return t.PaymentReceived
	case LineDiscount:
		return t.DiscountLine
	case LineWriteOff:
		return t.WrittenOffLine
	case LineCancelled:
		return t.CancelledLine
	case LineRefund:
		return t.RefundLine
	case LineMovedOut:
		return t.MovedTo(l.Name)
	case LineMovedIn:
		return t.MovedFrom(l.Name)
	case LineCancel:
		return t.CancelOf(l.Name)
	case LineUndo:
		return t.UndoOf(l.Name)
	}
	return l.Name
}

// Details is the small print under a line's title.
func (l LedgerLine) Details(ctx context.Context) []string {
	t := i18n.T(ctx)
	var out []string
	if l.How != "" {
		out = append(out, l.How)
	}
	if l.Kind == LinePayment || l.Kind == LineMovedIn {
		out = append(out, t.Receipt(strconv.FormatInt(l.Entry, 10)))
	}
	if l.Invoice != 0 {
		out = append(out, t.InvoiceNo(strconv.FormatInt(l.Invoice, 10)))
	}
	if l.About != "" {
		out = append(out, t.About(l.About))
	}
	if l.Reason != "" {
		out = append(out, l.Reason)
	}
	for _, n := range l.Notes {
		day, amount := i18n.Date(ctx, n.Date), i18n.Money(ctx, n.Amount)
		switch n.Kind {
		case LineUndo:
			out = append(out, t.NoteUndone(day))
		case LineCancel, LineCancelled:
			out = append(out, t.NoteCancelled(day))
		case LineDiscount:
			out = append(out, t.NoteDiscount(amount, day))
		case LineWriteOff:
			out = append(out, t.NoteWrittenOff(amount, day))
		case LineRefund:
			out = append(out, t.NoteRefunded(amount, day))
		case LineMovedOut:
			out = append(out, t.NoteMoved(n.Name, day))
		}
	}
	return out
}

// balanceWords says a balance as words: "owes 60.00", "20.00 ahead".
func balanceWords(ctx context.Context, c money.Cents) string {
	switch {
	case c < 0:
		return i18n.T(ctx).OwesAfter(i18n.Money(ctx, -c))
	case c > 0:
		return i18n.T(ctx).AheadAfter(i18n.Money(ctx, c))
	}
	return i18n.T(ctx).PaidUp
}

// UnmatchedLine is a payment waiting in suspense for someone to say whose
// it is.
type UnmatchedLine struct {
	Entry                 int64
	Date                  date.Date
	Amount                money.Cents
	Payer, Message, Refer string
}

// The tasks that act on lines of the statement, and the ones that act on an
// invoice.
func lineTask(do string) bool {
	switch do {
	case DoCancel, DoWriteOff, DoDiscount, DoRefund, DoUndo, DoMove:
		return true
	}
	return false
}

func chargeTask(do string) bool { return do == DoCancel || do == DoWriteOff || do == DoDiscount }

func invoiceTask(do string) bool { return do == DoCancelInvoice || do == DoWriteOffInvoice }
