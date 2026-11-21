// Package ledger describes journal entries and refuses ones that do not
// balance. It does no I/O; labdb.Post writes what it accepts.
//
// The vocabulary is ordinary double-entry bookkeeping. A journal entry is a
// dated transaction made of lines; each line debits or credits one account;
// an entry's debits equal its credits. From the lab's side:
//
//	membership fee   debit  member receivables   credit membership income
//	bank payment     debit  bank                 credit member receivables
//	unmatched money  debit  bank                 credit suspense
//	bad debt         debit  credit losses        credit member receivables
//
// A member's receivable (debits minus credits on their receivables lines) is
// what they owe. Pages show its opposite as the member's balance, the way a
// bank shows an account: negative means they owe.
package ledger

import (
	"errors"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Account roles: the accounts Kilta itself posts to. A lab names and numbers
// them as it likes.
const (
	Receivables      = "receivables"
	Bank             = "bank"
	Suspense         = "suspense"
	MembershipIncome = "membership_income"
	CreditLosses     = "credit_losses"
)

// Roles lists every role, for checking and for setting up a lab.
var Roles = []string{Receivables, Bank, Suspense, MembershipIncome, CreditLosses}

// Roles of accounts Kilta creates when it first needs them, so a lab that
// never uses them never has them.
const (
	// What payment providers (Epassi) owe the lab: members' payments
	// through them, less their commission, until they pay them out to the
	// bank.
	ProviderReceivable = "provider_receivable"
	// Payment providers' commissions: the lab's cost, not the member's debt.
	ProviderFees = "provider_fees"
	// Money in that nobody owed: what the board takes out of suspense as not
	// a member's payment.
	OtherIncome = "other_income"
	// The other side of members' opening balances: what they owed, or had
	// paid in advance, on the day Kilta took over their accounts.
	OpeningBalances = "opening_balances"
)

// Entry is a journal entry to post.
type Entry struct {
	Date        date.Date
	Description string
	Lines       []Line

	// For one period of a recurring charge.
	RecurringChargeID int64
	Period            *date.Date
	// For an imported transaction: where from, and its id there.
	Source, SourceID string
	// What the bank said about a payment.
	Reference, Counterparty, Message string
	// The entry this one undoes.
	Reverses int64
	// The entry this one is about without undoing it: the fee a discount is
	// for, the payment a refund gives back.
	RelatesTo int64
	CreatedBy string
}

// Line debits or credits one account. Exactly one of Debit and Credit is set.
type Line struct {
	AccountID int64
	MemberID  int64 // whose receivable, if anyone's
	InvoiceID int64 // which invoice, if any
	Debit     money.Cents
	Credit    money.Cents
	// Optional, for when one entry has several kinds of line.
	Description string
}

// Debit is a debit line.
func Debit(account int64, amount money.Cents) Line { return Line{AccountID: account, Debit: amount} }

// Credit is a credit line.
func Credit(account int64, amount money.Cents) Line { return Line{AccountID: account, Credit: amount} }

// For says whose receivable a line is.
func (l Line) For(member int64) Line { l.MemberID = member; return l }

// On says which invoice a line belongs to.
func (l Line) On(invoice int64) Line { l.InvoiceID = invoice; return l }

// ErrUnbalanced means an entry's debits and credits differ.
var ErrUnbalanced = errors.New("debits and credits do not balance")

// Validate checks an entry before it is posted.
func (e Entry) Validate() error {
	if _, err := date.Parse(string(e.Date)); err != nil {
		return err
	}
	if e.Description == "" {
		return errors.New("a journal entry needs a description")
	}
	if len(e.Lines) < 2 {
		return errors.New("a journal entry needs at least two lines")
	}
	if (e.RecurringChargeID == 0) != (e.Period == nil) {
		return errors.New("a recurring charge's entry needs both its id and its period")
	}
	var debits, credits money.Cents
	for i, l := range e.Lines {
		if l.AccountID == 0 {
			return fmt.Errorf("line %d has no account", i+1)
		}
		if l.Debit < 0 || l.Credit < 0 || (l.Debit > 0) == (l.Credit > 0) {
			return fmt.Errorf("line %d must debit or credit a positive amount, not both", i+1)
		}
		if l.InvoiceID != 0 && l.MemberID == 0 {
			return fmt.Errorf("line %d is on an invoice but has no member", i+1)
		}
		debits += l.Debit
		credits += l.Credit
	}
	if debits != credits {
		return fmt.Errorf("%w: debits %s, credits %s", ErrUnbalanced, debits, credits)
	}
	return nil
}

// Reversal is an entry that undoes e on a given day: the same lines with
// debits and credits swapped.
func (e Entry) Reversal(id int64, on date.Date, description, by string) Entry {
	lines := make([]Line, len(e.Lines))
	for i, l := range e.Lines {
		l.Debit, l.Credit = l.Credit, l.Debit
		lines[i] = l
	}
	return Entry{Date: on, Description: description, Lines: lines, Reverses: id, CreatedBy: by}
}
