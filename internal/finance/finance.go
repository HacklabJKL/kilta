// Package finance is the lab's bank account as a whole: the bank's
// statements stored as they are, with the bank's categories, and members
// credited from the payments on them.
//
// It works on bank.Statement only. Which bank or file format a statement came
// from is internal/importer's business.
//
// Bank data credits members: a payment carrying a member's reference is that
// member's payment, through labdb's payment posting, as one of Kilta's own
// would be. That makes one rule essential. An opening balance (an entry with
// source RegistrySource) already counts every payment up to its day, and a
// past entry (past.go) is one, so a payment on or before them must never be
// credited again. So a lab may have a day from which bank payments credit
// members (Setting.CreditFrom): it comes after every opening balance and
// past entry, and once set it never moves. Nobody has to choose it: the
// first import after them sets it to the day after the latest one, and a lab
// with none credits every payment. Rows before it are stored for the finance
// view and never posted, though a past payment may be linked to one.
package finance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
)

// RegistrySource marks opening balances (PostOpeningBalance): entries that
// already count every fee and payment up to their day. Nothing else may post
// with it.
const RegistrySource = "registry"

// Setting is how the lab's bank data is imported.
type Setting struct {
	// The Business ID and the IBAN whose account this is; "" until a
	// statement names them.
	BusinessID string
	IBAN       string
	// Bank payments on or after this day credit members; nil until an
	// import after an opening balance sets it.
	CreditFrom *date.Date
	SetBy      string
}

// LoadSetting reads the lab's setting.
func LoadSetting(ctx context.Context, q *labdb.Queries) (Setting, error) {
	s, err := q.BankSetting(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return Setting{}, nil
	}
	if err != nil {
		return Setting{}, err
	}
	return Setting{BusinessID: s.BusinessID.String, IBAN: s.Iban.String, CreditFrom: s.CreditFromDate, SetBy: s.CreditFromSetBy.String}, nil
}

// IssueCode says what stops a statement, or is worth a look. The words for
// each are in internal/i18n.
type IssueCode string

// What stops a statement.
const (
	// The statement is for another Business ID than the lab's. Text: the
	// lab's.
	OtherBusiness IssueCode = "other-business"
	// The statement is for another account than the lab's. Text: the lab's
	// IBAN.
	OtherAccount IssueCode = "other-account"
	// The day given is not after the latest opening balance or past entry.
	// Date: that entry's day.
	CreditFromTooEarly IssueCode = "credit-from-too-early"
	// The file itself has problems; they are listed with it. N.
	FileProblems IssueCode = "file-problems"
)

// Worth a look.
const (
	// Rows stored for the statement's period that it no longer lists. N.
	Missing IssueCode = "missing"
	// Money in before the day members are credited from: stored only. N,
	// Date: that day.
	BeforeCreditFrom IssueCode = "before-credit-from"
)

// Issue is one thing about a statement.
type Issue struct {
	Code IssueCode `json:"code"`
	N    int       `json:"n,omitempty"`
	Text string    `json:"text,omitempty"`
	Date date.Date `json:"date,omitempty"`
}

// CheckCreditFrom refuses a day to credit members from that is not after
// every opening balance and past entry. It returns the blocking issue, or
// nil.
func CheckCreditFrom(ctx context.Context, q *labdb.Queries, from date.Date) (*Issue, error) {
	last, err := q.BankLastOpeningEntry(ctx)
	if err != nil {
		return nil, err
	}
	if last != nil && from <= *last {
		return &Issue{Code: CreditFromTooEarly, Date: *last}, nil
	}
	return nil, nil
}

// AutoCreditFrom is the day members are credited from when nobody gave
// one: the day after the latest opening balance or past entry, or nil, every
// payment, if there are none.
func AutoCreditFrom(ctx context.Context, q *labdb.Queries) (*date.Date, error) {
	last, err := q.BankLastOpeningEntry(ctx)
	if err != nil || last == nil {
		return nil, err
	}
	d := date.DaysAfter(*last, 1)
	return &d, nil
}

// SetCreditFrom sets the day members are credited from, once. Setting it
// again to the same day is fine; to another day is an error.
func SetCreditFrom(ctx context.Context, q *labdb.Queries, from date.Date, by string) error {
	s, err := LoadSetting(ctx, q)
	if err != nil {
		return err
	}
	if s.CreditFrom != nil {
		if *s.CreditFrom != from {
			return fmt.Errorf("members are already credited from bank data from %s", *s.CreditFrom)
		}
		return nil
	}
	if issue, err := CheckCreditFrom(ctx, q, from); err != nil {
		return err
	} else if issue != nil {
		return fmt.Errorf("bank data cannot credit members from %s: an opening balance or past entry is dated %s", from, issue.Date)
	}
	return q.BankSetCreditFrom(ctx, labdb.BankSetCreditFromParams{CreditFromDate: &from, SetBy: optional(by)})
}

// Words are the lab's words for what an import writes into its books.
type Words struct {
	BankPayment string // a payment from the bank: "Pankkimaksu"
	// A payment through a provider, by the provider's name ("ePassi-maksu"),
	// and a provider paying out, by its source.
	ProviderPayment func(name string) string
	ProviderPayout  func(source string) string
	Language        string // for the names of accounts an import creates
}

func or(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

func optional(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
