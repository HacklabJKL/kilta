package finance_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
)

func past(t *testing.T, q *labdb.Queries, member int64, on string, amount money.Cents, sourceID string) finance.PastResult {
	t.Helper()
	p := finance.PastEntry{MemberID: member, On: date.Must(on), Amount: amount, By: "script", Language: "fi"}
	if sourceID != "" {
		p.Source, p.SourceID = "vanha", sourceID
	}
	r, err := finance.PostPastEntry(ctx, q, p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func linkedRow(t *testing.T, q *labdb.Queries, entry int64) int64 {
	t.Helper()
	id, err := q.BankTransactionOfEntry(ctx, sql.NullInt64{Int64: entry, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Past entries are the member's account as another system kept it, and the
// opening balance is only what they leave unexplained, so the balance on the
// day Kilta takes over is the one given whatever the history lacks. None of
// it reaches the bank or income.
func TestPastEntriesComeBeforeAnOpeningBalanceThatTheyPartlyExplain(t *testing.T) {
	conn, q := open(t)
	past(t, q, 1, "2024-02-01", -2000, "c1")
	past(t, q, 1, "2024-02-03", 2000, "p1")
	past(t, q, 1, "2024-03-01", -2000, "c2")
	if again := past(t, q, 1, "2024-03-01", -2000, "c2"); again.Posted {
		t.Error("the same source id was posted twice")
	}
	if b := balanceOf(t, q, 1); b != -2000 {
		t.Fatalf("balance after the past entries %s", b)
	}

	id, err := finance.PostOpeningBalance(ctx, q, finance.OpeningBalance{MemberID: 1, On: "2024-12-31", Balance: -2500, Language: "fi"})
	if err != nil || id == 0 {
		t.Fatalf("opening balance %d %v", id, err)
	}
	if b := balanceOf(t, q, 1); b != -2500 {
		t.Errorf("balance %s, want the opening balance", b)
	}
	acc, _ := labdb.LoadMemberAccount(ctx, q, 1)
	if last := acc.Lines[len(acc.Lines)-1]; last.DebitCents != 500 {
		t.Errorf("the opening balance posted %s, want what the past entries leave: 5,00", last.DebitCents)
	}

	// The opening balance counts everything before it, so past entries come
	// first; a migration that runs again is told they are there.
	if _, err := finance.PostPastEntry(ctx, q, finance.PastEntry{MemberID: 1, On: "2024-04-01", Amount: 100}); !errors.Is(err, labdb.ErrConflict) {
		t.Errorf("a past entry after the opening balance: %v", err)
	}
	if again := past(t, q, 1, "2024-02-03", 2000, "p1"); again.Posted {
		t.Error("a past entry ran again after the opening balance was posted")
	}

	for _, role := range []string{ledger.Bank, ledger.MembershipIncome} {
		if n := accountBalance(t, conn, role); n != 0 {
			t.Errorf("%s moved by %s", role, n)
		}
	}
	if from, _ := finance.AutoCreditFrom(ctx, q); from == nil || *from != "2025-01-01" {
		t.Errorf("bank data would credit members from %v", from)
	}
}

func TestPastEntriesThatExplainEverythingNeedNoOpeningBalance(t *testing.T) {
	_, q := open(t)
	past(t, q, 1, "2024-02-01", -2000, "")
	if id, err := finance.PostOpeningBalance(ctx, q, finance.OpeningBalance{MemberID: 1, On: "2024-12-31", Balance: -2000}); err != nil || id != 0 {
		t.Errorf("posted %d %v", id, err)
	}
	if b := balanceOf(t, q, 1); b != -2000 {
		t.Errorf("balance %s", b)
	}
}

func TestAPastEntryComesBeforeTheDayBankDataCreditsFrom(t *testing.T) {
	conn, q := open(t)
	if _, err := importIt(conn, journal(t, rows, holvitest.Options{}), day("2025-01-01")); err != nil {
		t.Fatal(err)
	}
	if _, err := finance.PostPastEntry(ctx, q, finance.PastEntry{MemberID: 1, On: "2025-01-01", Amount: -2000}); !errors.Is(err, labdb.ErrConflict) {
		t.Errorf("a past entry on the day bank data credits from: %v", err)
	}
}

// The other system's history and the bank's files may come in either order:
// a past payment and the stored row for the same money end up linked, and
// counted once.
func TestAPastPaymentAndItsBankRowAreLinkedWhicheverComesFirst(t *testing.T) {
	t.Run("past entries first", func(t *testing.T) {
		conn, q := open(t)
		paid := past(t, q, 1, "2025-01-02", 2000, "")
		if paid.BankTransactionID != 0 {
			t.Fatal("linked to a row that is not there")
		}
		out, err := importIt(conn, journal(t, rows, holvitest.Options{}), nil)
		if err != nil {
			t.Fatal(err)
		}
		if out.LinkedToPast != 1 || linkedRow(t, q, paid.EntryID) == 0 {
			t.Errorf("outcome %+v", out)
		}
		if b := balanceOf(t, q, 1); b != 2000 {
			t.Errorf("balance %s: counted twice?", b)
		}
	})
	t.Run("bank data first", func(t *testing.T) {
		conn, q := open(t)
		if _, err := importIt(conn, journal(t, rows, holvitest.Options{}), day("2025-02-01")); err != nil {
			t.Fatal(err)
		}
		paid := past(t, q, 1, "2025-01-02", 2000, "")
		if paid.BankTransactionID == 0 || linkedRow(t, q, paid.EntryID) != paid.BankTransactionID {
			t.Errorf("not linked: %+v", paid)
		}
		if b := balanceOf(t, q, 1); b != 2000 {
			t.Errorf("balance %s", b)
		}
		u, err := finance.UnmatchedPast(ctx, q)
		if err != nil || len(u.PastPayments) != 0 || len(u.BankPayments) != 0 {
			t.Errorf("unmatched %+v %v", u, err)
		}
	})
}

// Two payments alike in member, day and amount cannot be told apart, and
// need not be: they are linked in order. What is left on either side, or
// differs, is listed for a person.
func TestAlikePaymentsAreLinkedInOrderAndTheRestListed(t *testing.T) {
	conn, q := open(t)
	if _, err := importIt(conn, statement(t, januaryStatement), day("2025-02-01")); err != nil {
		t.Fatal(err)
	}
	first := past(t, q, 1, "2025-01-02", 2000, "")
	second := past(t, q, 1, "2025-01-02", 2000, "")
	third := past(t, q, 1, "2025-01-02", 2000, "")
	wrong := past(t, q, 1, "2025-01-05", 1000, "")
	if first.BankTransactionID == 0 || second.BankTransactionID == 0 || first.BankTransactionID == second.BankTransactionID {
		t.Errorf("the two alike rows: %d and %d", first.BankTransactionID, second.BankTransactionID)
	}
	if third.BankTransactionID != 0 || wrong.BankTransactionID != 0 {
		t.Errorf("linked with nothing left to link: %d, %d", third.BankTransactionID, wrong.BankTransactionID)
	}
	u, err := finance.UnmatchedPast(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(u.PastPayments) != 2 || u.PastPayments[0].EntryID != third.EntryID || u.PastPayments[1].EntryID != wrong.EntryID {
		t.Errorf("past payments left %+v", u.PastPayments)
	}
	// The 15,00 on 5 January; the gift on the 3rd carries nobody's reference.
	if len(u.BankPayments) != 1 || u.BankPayments[0].AmountCents != 1500 || u.BankPayments[0].MemberID != 1 {
		t.Errorf("bank payments left %+v", u.BankPayments)
	}
}

// A payment the other system recorded on its value date is still the bank's.
func TestAPastPaymentMatchesTheValueDateToo(t *testing.T) {
	conn, q := open(t)
	if _, err := importIt(conn, statement(t, []holvitest.StatementRow{
		{Booked: "3 Jan 2025", Value: "2 Jan 2025", Amount: "20", Counterparty: "JÄSEN TESTI", Reference: member1, FilingID: "v1"},
	}), day("2025-02-01")); err != nil {
		t.Fatal(err)
	}
	if paid := past(t, q, 1, "2025-01-02", 2000, ""); paid.BankTransactionID == 0 {
		t.Error("not linked by its value date")
	}
}

// A positive opening balance is a credit against the same account as a past
// payment, but no bank row is its.
func TestAnOpeningBalanceIsNotAPastPayment(t *testing.T) {
	conn, q := open(t)
	if _, err := finance.PostOpeningBalance(ctx, q, finance.OpeningBalance{MemberID: 1, On: "2025-01-02", Balance: 2000}); err != nil {
		t.Fatal(err)
	}
	out, err := importIt(conn, journal(t, rows, holvitest.Options{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.LinkedToPast != 0 {
		t.Errorf("linked %d rows to the opening balance", out.LinkedToPast)
	}
	if u, _ := finance.UnmatchedPast(ctx, q); len(u.PastPayments) != 0 {
		t.Errorf("the opening balance listed as a past payment: %+v", u.PastPayments)
	}
}
