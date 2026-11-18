package registry

import (
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/money"
)

// IssueCode says what is wrong with a file, or what to look at. The words
// for each are in internal/i18n, so the review page speaks the board's
// language and the command line speaks English.
type IssueCode string

// Problems reading a file. Each one stops the import.
const (
	NotUTF8       IssueCode = "not-utf8"
	NoSeparator   IssueCode = "no-separator"    // no "--" line before the ledger
	BadJoinDate   IssueCode = "bad-join-date"   // Text: the value
	BadFee        IssueCode = "bad-fee"         // Text: the value
	BadID         IssueCode = "bad-id"          // Text: the value
	BadLedgerLine IssueCode = "bad-ledger-line" // Text: the line
	NotWholeEuros IssueCode = "not-whole-euros" // Text: the line
	ZeroAmount    IssueCode = "zero-amount"     // Text: the line
)

// What else stops an import.
const (
	NoName            IssueCode = "no-name"
	NoID              IssueCode = "no-id"
	NoJoinDate        IssueCode = "no-join-date"
	NoFee             IssueCode = "no-fee"
	IDTaken           IssueCode = "id-taken"            // Member: who has it
	DifferentVersion  IssueCode = "different-version"   // Member: imported before from another version
	ReferenceTaken    IssueCode = "reference-taken"     // Text: the reference; Member: who has it
	OldReferenceTaken IssueCode = "old-reference-taken" // Text: the reference; Member: who has it
	TwoCharges        IssueCode = "two-charges"         // Date: the month
	KeyTaken          IssueCode = "key-taken"           // Member: who has it
	BadEndMonth       IssueCode = "bad-end-month"       // Text: what was given
	EndBeforeJoin     IssueCode = "end-before-join"
	SameIDInBatch     IssueCode = "same-id-in-batch"        // Text: the other file
	SameRefInBatch    IssueCode = "same-reference-in-batch" // Text: the other file
	SameKeyInBatch    IssueCode = "same-key-in-batch"       // Text: the other file
)

// Warnings: worth a look, but they do not stop the import.
const (
	NoRefLine       IssueCode = "no-ref-line" // Text: the reference the member gets
	OnlyOneName     IssueCode = "only-one-name"
	UnknownLanguage IssueCode = "unknown-language"  // Text: the file's lang
	SeveralFees     IssueCode = "several-fees"      // N: how many; Amount: the one imported
	OddFee          IssueCode = "odd-fee"           // Amount: the fee, not 5, 10, 15 or 20 €
	FeeChangesLater IssueCode = "fee-changes-later" // Date: when; Amount: to what
	Adjustments     IssueCode = "adjustments"       // N: how many
	NotAKey         IssueCode = "not-a-key"         // Text: the start of the line
	UnknownLines    IssueCode = "unknown-lines"     // Text: the lines
	SkippedMonths   IssueCode = "skipped-months"    // Months
	TrailingCharges IssueCode = "trailing-charges"  // Months; Amount: their total
	ChargedAfterEnd IssueCode = "charged-after-end" // Date: the last charge
)

// Notes: what the import does with a file, for the record.
const (
	DoorByHand  IssueCode = "door-by-hand" // N: how many keys; no door access
	DoorGranted IssueCode = "door-granted" // Date: from; Until: revoked on, if ended
)

// Issue is one thing wrong with a file, or worth a look, with what its
// message needs.
type Issue struct {
	Code   IssueCode
	Text   string
	N      int
	Member int64
	Date   date.Date
	Months []date.Period
	Amount money.Cents
	Until  *date.Date
}
