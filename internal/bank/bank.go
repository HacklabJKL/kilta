// Package bank is what Kilta knows of a bank statement, whichever bank or
// file format it came from.
//
// A format (internal/importer/holvi, and later others) reads its own files
// into a Statement. Everything after that — storing transactions, crediting
// members, the finance pages — works on Statements only, so supporting
// another bank is a parser and nothing else.
package bank

import (
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Statement is one file's worth of a bank account's transactions.
type Statement struct {
	// Source names where the transactions came from ("holvi"). Together
	// with a transaction's SourceID it identifies the transaction for good:
	// the same file, or an overlapping one, imported again adds nothing.
	Source string
	// The account holder's Business ID, when the file says. A lab's first
	// statement that has one pins it, and a statement for another is
	// refused.
	BusinessID string
	// The days the file covers, both included; "" when it does not say.
	// With them, transactions stored for those days that the file no longer
	// lists can be pointed out.
	From, To     date.Date
	Transactions []Transaction
	// What is wrong with the file. Any one stops it being imported.
	Problems []Problem
}

// Transaction is one movement on the account.
type Transaction struct {
	// Row is where it is in the file, from 1, for people to find it.
	Row int
	// SourceID is the format's own id for it: the bank's id if it has one,
	// otherwise one the format derives from the row so that it is the same
	// every time the row is read.
	SourceID  string
	BookedOn  date.Date
	ValueDate *date.Date
	// Positive is money in.
	Amount money.Cents
	// The bank's own type for it ("iban_payment", "invoice", …); optional.
	Kind         string
	Counterparty string
	Description  string
	// Reference is the payment reference, normalised, when it has one.
	Reference string
	Message   string
	// Category is the bank's bookkeeping category, "" when it has none.
	Category string
	// PayoutOf is set when this is a payment provider paying out what
	// members paid through it: the provider's Source. Those settle what the
	// provider owed rather than crediting anyone.
	PayoutOf string
}

// Problem is one thing wrong with a file. Codes belong to the format that
// found them; internal/i18n has words for each.
type Problem struct {
	Code string `json:"code"`
	Row  int    `json:"row,omitempty"`  // 0 when it is about the whole file
	Text string `json:"text,omitempty"` // the offending value, when there is one
}

// ProviderStatement is a payment provider's report of what members paid
// through it: Epassi, and other benefit providers like it. The provider
// collects the payments and later pays the lab what it collected, less its
// commission, in one transfer that shows up on the bank statement.
type ProviderStatement struct {
	// Source names the provider in the books ("epassi"); with a payment's
	// SourceID it identifies the payment for good.
	Source string
	// Name is the provider's name as people know it ("ePassi").
	Name     string
	Payments []ProviderPayment
	// Rows that are not payments (labels, totals) and were left out.
	Skipped  int
	Problems []Problem
}

// ProviderPayment is one payment a member made through a provider.
type ProviderPayment struct {
	Row      int
	SourceID string // the provider's own id for it
	PaidOn   date.Date
	// What the member paid, and the provider's commission. The member is
	// credited Gross; the lab receives Gross - Fee.
	Gross, Fee money.Cents
	// The payment reference the payer gave, normalised; "" when none.
	Reference string
	// Whatever else the provider says that helps a person match it.
	Message string
}
