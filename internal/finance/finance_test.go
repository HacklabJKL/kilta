package finance_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
)

var ctx = context.Background()

var words = finance.Words{BankPayment: "Pankkimaksu", Language: "fi"}

// open is a lab with one member, Testi Jäsen, id 1, and checks when the test
// ends that every entry balances.
func open(t *testing.T) (*sql.DB, *labdb.Queries) {
	t.Helper()
	conn, err := db.Open(ctx, filepath.Join(t.TempDir(), "lab.db"), labdb.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := labdb.SetUpAccounts(ctx, conn, "fi"); err != nil {
		t.Fatal(err)
	}
	joined := date.Must("2024-01-01")
	if _, err := labdb.AddMember(ctx, conn, labdb.NewMember{
		FirstNames: "Testi", LastName: "Jäsen", JoinedOn: &joined, ReferenceAliases: []string{"00 2017 04118"},
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bad, err := labdb.New(conn).UnbalancedEntries(ctx)
		if err != nil || len(bad) > 0 {
			t.Errorf("unbalanced entries %v %v", bad, err)
		}
	})
	return conn, labdb.New(conn)
}

func day(s string) *date.Date { d := date.Must(s); return &d }

func balanceOf(t *testing.T, q *labdb.Queries, member int64) money.Cents {
	t.Helper()
	acc, err := labdb.LoadMemberAccount(ctx, q, member)
	if err != nil {
		t.Fatal(err)
	}
	return acc.Balance
}

// accountBalance is debits minus credits on the account with a role.
func accountBalance(t *testing.T, conn *sql.DB, role string) money.Cents {
	t.Helper()
	var n int64
	err := conn.QueryRow(`SELECT COALESCE(SUM(l.debit_cents) - SUM(l.credit_cents), 0)
		FROM journal_line l JOIN account a ON a.id = l.account_id WHERE a.role = ?`, role).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return money.Cents(n)
}

func journal(t *testing.T, rows []holvitest.Row, o holvitest.Options) bank.Statement {
	t.Helper()
	st, err := holvi.Parse(holvitest.Journal(rows, o))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func plan(t *testing.T, q *labdb.Queries, st bank.Statement, proposed *date.Date) finance.Plan {
	t.Helper()
	p, err := finance.PlanStatement(ctx, q, "journal.xlsx", holvi.Format, st, proposed)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func importIt(conn *sql.DB, st bank.Statement, proposed *date.Date) (finance.Outcome, error) {
	return finance.ImportStatement(ctx, conn, "journal.xlsx", holvi.Format, st, proposed, "tester", words)
}

var member1 = reference.ForMember(1)

var rows = []holvitest.Row{
	{Booked: "20/12/2024", Type: "income", Category: "Luokittelemattomat", Payee: "Myöhäinen Maksaja", Description: "lahja", Total: "5"},
	{Booked: "02/01/2025", Type: "income", Category: "Jäsenmaksutulot", Payee: "Jäsen Testi", Description: member1, Total: "20"},
	{Booked: "15/01/2025", Type: "expense", Category: "Vuokrakulut &#8211; Rental expenses", Payee: "Vuokranantaja Oy", Description: "tammikuu", Total: "-300"},
	{Booked: "03/02/2025", Type: "income", Category: "Luokittelemattomat", Payee: "Tuntematon", Description: "RF18 5390 0754 7034", Total: "25.5"},
	{Booked: "15/02/2025", Type: "expense", Category: "Vuokrakulut &#8211; Rental expenses", Payee: "Vuokranantaja Oy", Description: "helmikuu", Total: "-300"},
}

func TestAStatementCreditsMembersFromTheDaySet(t *testing.T) {
	conn, q := open(t)
	st := journal(t, rows, holvitest.Options{})

	p := plan(t, q, st, day("2025-01-01"))
	if !p.Importable() {
		t.Fatalf("%+v", p.Blockers)
	}
	if p.Fresh != 5 || p.Known != 0 || p.Payments[finance.ToMember].N != 1 || p.Payments[finance.ToSuspense].N != 1 || len(p.NewCategories) != 2 {
		t.Errorf("plan: %+v", p)
	}
	if len(p.Warnings) != 1 || p.Warnings[0].Code != finance.BeforeCreditFrom || p.Warnings[0].N != 1 {
		t.Errorf("warnings: %+v", p.Warnings)
	}

	out, err := importIt(conn, st, day("2025-01-01"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Added != 5 || out.Payments.Posted() != 2 {
		t.Errorf("outcome %+v", out)
	}
	if b := balanceOf(t, q, 1); b != money.Euros(20) {
		t.Errorf("member 1 balance %s", b)
	}
	if s := accountBalance(t, conn, ledger.Suspense); s != -2550 {
		t.Errorf("suspense %s", s)
	}
	// The gift before the day and the rent are not in Kilta's books at all.
	if b := accountBalance(t, conn, ledger.Bank); b != 2000+2550 {
		t.Errorf("bank %s", b)
	}
	s, _ := finance.LoadSetting(ctx, q)
	if s.BusinessID != holvitest.BusinessID || s.CreditFrom == nil || *s.CreditFrom != "2025-01-01" || s.SetBy != "tester" {
		t.Errorf("setting %+v", s)
	}

	// Again: nothing added, nothing posted twice. A later day proposed now
	// changes nothing: the day is set once.
	out, err = importIt(conn, st, day("2025-06-01"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Added != 0 || out.Payments.Posted() != 0 || out.Payments[finance.AlreadyPosted].N != 2 {
		t.Errorf("second import %+v", out)
	}
	if b := balanceOf(t, q, 1); b != money.Euros(20) {
		t.Errorf("member 1 balance after a second import %s", b)
	}
}

// With no opening balances there is nothing to choose: every payment
// credits, and no day is set, so an older statement imported later credits
// too.
func TestWithoutOpeningBalancesEveryPaymentCredits(t *testing.T) {
	conn, q := open(t)
	st := journal(t, rows, holvitest.Options{})
	p := plan(t, q, st, nil)
	if !p.Importable() || p.CreditFrom != nil || len(p.Warnings) != 0 || p.Payments[finance.ToMember].N != 1 || p.Payments[finance.ToSuspense].N != 2 {
		t.Fatalf("plan %+v", p)
	}
	out, err := importIt(conn, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Added != 5 || out.Payments.Posted() != 3 {
		t.Errorf("outcome %+v", out)
	}
	if s, _ := finance.LoadSetting(ctx, q); s.CreditFrom != nil {
		t.Errorf("a day was set: %s", *s.CreditFrom)
	}
}

func TestAReimportFollowsTheBanksCategoriesAndReportsWhatIsMissing(t *testing.T) {
	conn, q := open(t)
	if _, err := importIt(conn, journal(t, rows, holvitest.Options{}), day("2025-01-01")); err != nil {
		t.Fatal(err)
	}
	changed := append([]holvitest.Row(nil), rows[1:]...)
	changed[0].Category = "Luokittelemattomat"       // back to none
	changed[2].Category = "Lahjoitukset – Donations" // newly categorised
	st := journal(t, changed, holvitest.Options{})
	p := plan(t, q, st, nil)
	if p.Fresh != 0 || p.Known != 4 || p.Recategorised != 2 || len(p.Missing) != 1 || p.Missing[0].BookedOn != "2024-12-20" {
		t.Errorf("plan %+v", p)
	}
	out, err := importIt(conn, st, nil)
	if err != nil || out.Recategorised != 2 {
		t.Fatalf("%+v %v", out, err)
	}
	cats, _ := q.BankCategories(ctx)
	var names []string
	for _, c := range cats {
		names = append(names, c.Name)
	}
	// Jäsenmaksutulot is no longer used, so it is gone.
	if strings.Join(names, "|") != "Lahjoitukset – Donations|Vuokrakulut – Rental expenses" {
		t.Errorf("categories %q", names)
	}
}

func TestAStatementForAnotherBusinessIsRefused(t *testing.T) {
	conn, q := open(t)
	if _, err := importIt(conn, journal(t, rows, holvitest.Options{}), day("2025-01-01")); err != nil {
		t.Fatal(err)
	}
	other := journal(t, rows, holvitest.Options{BusinessID: "7654321-0"})
	if p := plan(t, q, other, nil); p.Importable() || p.Blockers[0].Code != finance.OtherBusiness || p.Blockers[0].Text != holvitest.BusinessID {
		t.Errorf("%+v", p.Blockers)
	}
	if _, err := importIt(conn, other, nil); err == nil {
		t.Error("imported")
	}
}

// openingBalance posts an opening balance: an adjustment marked as one, dated
// the day it counts payments up to.
func openingBalance(t *testing.T, q *labdb.Queries, on date.Date) {
	t.Helper()
	if _, _, err := labdb.PostAdjustment(ctx, q, 1, labdb.Adjustment{
		Date: on, Amount: 2000, Description: "Alkusaldo",
		Source: finance.RegistrySource, SourceID: "1/opening", CreatedBy: "script",
	}); err != nil {
		t.Fatal(err)
	}
}

// The opening balance already counts every payment up to the day it was
// brought over, so bank data must start after it: the same payment is never
// credited twice.
func TestBankDataStartsAfterTheOpeningBalances(t *testing.T) {
	conn, q := open(t)
	openingBalance(t, q, "2025-01-02")
	st := journal(t, rows, holvitest.Options{})
	if p := plan(t, q, st, day("2025-01-02")); p.Importable() || p.Blockers[0].Code != finance.CreditFromTooEarly || p.Blockers[0].Date != "2025-01-02" {
		t.Fatalf("%+v", p.Blockers)
	}
	// Nobody gives a day: it is the day after the opening balance.
	if p := plan(t, q, st, nil); !p.Importable() || p.CreditFrom == nil || *p.CreditFrom != "2025-01-03" {
		t.Fatalf("automatic day: %+v", p)
	}
	if _, err := importIt(conn, st, nil); err != nil {
		t.Fatal(err)
	}
	if s, _ := finance.LoadSetting(ctx, q); s.CreditFrom == nil || *s.CreditFrom != "2025-01-03" {
		t.Errorf("setting %+v", s)
	}
	// The journal's payment on 2 January is in the opening balance: stored,
	// not posted.
	if b := balanceOf(t, q, 1); b != money.Euros(20) {
		t.Errorf("member 1 balance %s: credited twice?", b)
	}
}

func TestAnOldReferenceAndAnInvoiceAreCredited(t *testing.T) {
	conn, q := open(t)
	inv, err := labdb.CreateInvoice(ctx, conn, labdb.NewInvoice{
		MemberID: 1, IssuedOn: "2025-01-01", DueOn: "2025-01-14", OwnReference: true,
		Items: []labdb.InvoiceItem{{Description: "Kurssi", Amount: money.Euros(15)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	st := journal(t, []holvitest.Row{
		{Booked: "05/01/2025", Type: "income", Payee: "Testi Jäsen", Description: "00 2017 04118", Total: "10"},
		{Booked: "06/01/2025", Type: "income", Payee: "Testi Jäsen", Description: reference.ForInvoice(inv), Total: "15"},
	}, holvitest.Options{})
	out, err := importIt(conn, st, day("2025-01-01"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Payments[finance.ToMember].N != 1 || out.Payments[finance.ToInvoice].N != 1 || balanceOf(t, q, 1) != 1000 {
		t.Errorf("%+v, balance %s", out, balanceOf(t, q, 1))
	}
}
