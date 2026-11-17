package ledger

import (
	"errors"
	"testing"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/money"
)

const (
	receivables = 1
	bank        = 2
	income      = 3
)

func TestABalancedEntryIsAccepted(t *testing.T) {
	e := Entry{Date: "2026-03-01", Description: "Membership fee", Lines: []Line{
		Debit(receivables, money.Euros(20)).For(7),
		Credit(income, money.Euros(20)),
	}}
	if err := e.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestAnEntryWithSeveralLinesBalancesInTotal(t *testing.T) {
	// One invoice for a course and a locker, credited to two income accounts.
	e := Entry{Date: "2026-03-01", Description: "Invoice 12", Lines: []Line{
		Debit(receivables, money.Euros(35)).For(7).On(12),
		Credit(income, money.Euros(20)),
		Credit(4, money.Euros(15)),
	}}
	if err := e.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestEntriesThatCannotBePostedAreRefused(t *testing.T) {
	cases := map[string]Entry{
		"unbalanced": {Date: "2026-03-01", Description: "x", Lines: []Line{
			Debit(receivables, 2000).For(7), Credit(income, 1999)}},
		"one line": {Date: "2026-03-01", Description: "x", Lines: []Line{Debit(bank, 1)}},
		"both sides": {Date: "2026-03-01", Description: "x", Lines: []Line{
			{AccountID: bank, Debit: 1, Credit: 1}, Credit(income, 0)}},
		"negative": {Date: "2026-03-01", Description: "x", Lines: []Line{
			Debit(bank, -5), Credit(income, -5)}},
		"no account": {Date: "2026-03-01", Description: "x", Lines: []Line{
			Debit(0, 5), Credit(income, 5)}},
		"invoice without member": {Date: "2026-03-01", Description: "x", Lines: []Line{
			Debit(receivables, 5).On(3), Credit(income, 5)}},
		"no description": {Date: "2026-03-01", Lines: []Line{Debit(bank, 5), Credit(income, 5)}},
		"bad date":       {Date: "2026-02-30", Description: "x", Lines: []Line{Debit(bank, 5), Credit(income, 5)}},
	}
	for name, e := range cases {
		if err := e.Validate(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	err := cases["unbalanced"].Validate()
	if !errors.Is(err, ErrUnbalanced) {
		t.Errorf("unbalanced: %v", err)
	}
}

func TestAReversalUndoesTheEntry(t *testing.T) {
	e := Entry{Date: "2026-03-01", Description: "Payment", Lines: []Line{
		Debit(bank, 2000), Credit(receivables, 2000).For(7),
	}}
	r := e.Reversal(42, "2026-03-05", "Payment was for another lab", "treasurer")
	if r.Reverses != 42 || r.Lines[0].Credit != 2000 || r.Lines[1].Debit != 2000 || r.Lines[1].MemberID != 7 {
		t.Errorf("reversal = %+v", r)
	}
	if err := r.Validate(); err != nil {
		t.Error(err)
	}
}

func dateOf(s string) date.Date { return date.Must(s) }
