package finance_test

import (
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
)

func TestBalancesComeFromRecordedOnesAndCheckEachOther(t *testing.T) {
	conn, q := open(t)
	if _, err := importIt(conn, journal(t, rows, holvitest.Options{}), day("2025-01-01")); err != nil {
		t.Fatal(err)
	}
	in := money.Cents(2000 + 2550)
	if err := finance.RecordBalance(ctx, q, "2024-12-31", 100000, "tester"); err != nil {
		t.Fatal(err)
	}
	if b, ok, _ := finance.BalanceAt(ctx, q, "2025-01-31"); !ok || b.Amount != 100000+2000-30000 || b.From != "2024-12-31" {
		t.Errorf("31.1.: %+v", b)
	}
	// Backwards from a later recorded balance, too.
	if b, ok, _ := finance.BalanceAt(ctx, q, "2024-12-01"); !ok || b.Amount != 100000-500 {
		t.Errorf("1.12.: %+v", b)
	}
	finance.RecordBalance(ctx, q, "2025-12-31", 100000+in-60000-100, "tester")
	recorded, err := finance.RecordedBalances(ctx, q)
	if err != nil || len(recorded) != 2 || recorded[0].Expected != nil || recorded[1].Difference() != -100 {
		t.Errorf("recorded %+v %v", recorded, err)
	}

	r, err := finance.Report(ctx, q, 2025)
	if err != nil {
		t.Fatal(err)
	}
	if r.InTotal != in || r.OutTotal != -60000 || r.Start.Amount != 100000 || r.End.Amount != 100000+in-60000-100 {
		t.Errorf("report %+v", r)
	}
	if len(r.Spending) != 1 || r.Spending[0].Name != "Vuokrakulut – Rental expenses" || r.Spending[0].Count != 2 {
		t.Errorf("spending %+v", r.Spending)
	}
	if *r.FirstOn != "2025-01-02" || *r.LastOn != "2025-02-15" {
		t.Errorf("span %s–%s", *r.FirstOn, *r.LastOn)
	}
}

func TestTheBoardMatchesWhatIsInSuspense(t *testing.T) {
	conn, q := open(t)
	st := journal(t, []holvitest.Row{
		{Booked: "05/01/2025", Type: "income", Payee: "JÄSEN TESTI MARIA", Description: "jäsenmaksu", Total: "10"},
		{Booked: "06/01/2025", Type: "income", Payee: "Lahjoittaja", Description: "lahja", Total: "50"},
	}, holvitest.Options{})
	if _, err := importIt(conn, st, day("2025-01-01")); err != nil {
		t.Fatal(err)
	}
	items, err := finance.Suspense(ctx, q)
	if err != nil || len(items) != 2 {
		t.Fatalf("%+v %v", items, err)
	}
	if items[0].Suggested != 1 || items[1].Suggested != 0 {
		t.Errorf("suggestions %d %d", items[0].Suggested, items[1].Suggested)
	}
	if !strings.Contains(items[0].Message.String, "jäsenmaksu") {
		t.Errorf("the description is not kept for matching: %q", items[0].Message.String)
	}
	if _, err := finance.Resolve(ctx, conn, items[0].ID, 1, 0, "2025-02-01", "tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := finance.Resolve(ctx, conn, items[0].ID, 1, 0, "2025-02-01", "tester"); err == nil {
		t.Error("resolved twice")
	}
	if _, err := finance.Resolve(ctx, conn, items[1].ID, 99, 0, "2025-02-01", "tester"); err == nil {
		t.Error("resolved to nobody")
	}
	if _, err := finance.Dismiss(ctx, conn, items[1].ID, "2025-02-01", "tester", "fi"); err != nil {
		t.Fatal(err)
	}
	if left, _ := finance.Suspense(ctx, q); len(left) != 0 {
		t.Errorf("still in suspense: %+v", left)
	}
	if balanceOf(t, q, 1) != 1000 || accountBalance(t, conn, ledger.Suspense) != 0 || accountBalance(t, conn, ledger.OtherIncome) != -5000 {
		t.Error("not where it belongs")
	}
	// Recorded in the member's history, without raising their version.
	var n, version int
	conn.QueryRow(`SELECT COUNT(*) FROM member_change WHERE member_id = 1 AND action = ?`, finance.SuspenseChange).Scan(&n)
	conn.QueryRow(`SELECT version FROM member WHERE id = 1`).Scan(&version)
	if n != 1 || version != 1 {
		t.Errorf("%d changes logged, version %d", n, version)
	}
	txs, _ := finance.Transactions(ctx, q, finance.Filter{Year: 2025})
	if txs[1].MemberID != 1 || txs[1].InSuspense != 0 {
		t.Errorf("the transaction does not link to the member it was matched to: %+v", txs[1])
	}
}

func TestNamesMatchInAnyOrderWithoutAccents(t *testing.T) {
	for _, c := range []struct {
		member, payer string
		want          bool
	}{
		{"Aino Virtanen", "VIRTANEN AINO MARIA", true},
		{"Äijä Öljy", "aija oljy", true},
		{"Aino Maria Virtanen", "Aino Virtanen", false},
		{"Aino Virtanen", "", false},
	} {
		if got := finance.NameMatches(c.member, c.payer); got != c.want {
			t.Errorf("%q / %q = %v", c.member, c.payer, got)
		}
	}
}
