package finance_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
	"github.com/HacklabJKL/kilta/internal/importer/registry"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
)

var ctx = context.Background()

var words = finance.Words{BankPayment: "Pankkimaksu", EpassiPayment: "ePassi-maksu", EpassiPayout: "ePassi-tilitys", Language: "fi"}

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
	if _, err := labdb.AddMember(ctx, conn, labdb.NewMember{FirstNames: "Testi", LastName: "Jäsen", JoinedOn: &joined}); err != nil {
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

var member1 = reference.ForMember(1)

var rows = []holvitest.Row{
	{Booked: "20/12/2024", Type: "income", Category: "Luokittelemattomat", Payee: "Myöhäinen Maksaja", Description: "lahja", Total: "5"},
	{Booked: "02/01/2025", Type: "income", Category: "Jäsenmaksutulot", Payee: "Jäsen Testi", Description: member1, Total: "20"},
	{Booked: "15/01/2025", Type: "expense", Category: "Vuokrakulut &#8211; Rental expenses", Payee: "Vuokranantaja Oy", Description: "tammikuu", Total: "-300"},
	{Booked: "03/02/2025", Type: "income", Category: "Luokittelemattomat", Payee: "Tuntematon", Description: "RF18 5390 0754 7034", Total: "25.5"},
	{Booked: "10/02/2025", Type: "income", Category: "Luokittelemattomat", Payee: "Epassi Finland Oy", Description: "", Total: "47.03"},
	{Booked: "15/02/2025", Type: "expense", Category: "Vuokrakulut &#8211; Rental expenses", Payee: "Vuokranantaja Oy", Description: "helmikuu", Total: "-300"},
}

func TestAJournalCreditsMembersFromTheDaySet(t *testing.T) {
	conn, q := open(t)
	data := holvitest.Journal(rows, holvitest.Options{})

	p, err := finance.PlanJournal(ctx, q, "journal.xlsx", data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Importable() || p.Blockers[0].Code != finance.NoCreditFrom {
		t.Fatalf("a journal can be imported without the day to credit from: %+v", p.Blockers)
	}

	p, err = finance.PlanJournal(ctx, q, "journal.xlsx", data, day("2025-01-01"))
	if err != nil || !p.Importable() {
		t.Fatalf("%+v %v", p.Blockers, err)
	}
	if p.Fresh != 6 || p.Known != 0 || p.Payments.N[finance.ToMember] != 1 || p.Payments.N[finance.ToSuspense] != 1 ||
		p.Payments.N[finance.ToProvider] != 1 || len(p.NewCategories) != 2 {
		t.Errorf("plan: %+v", p)
	}
	if len(p.Warnings) != 1 || p.Warnings[0].Code != finance.BeforeCreditFrom || p.Warnings[0].N != 1 {
		t.Errorf("warnings: %+v", p.Warnings)
	}

	out, err := finance.ImportJournal(ctx, conn, "journal.xlsx", data, day("2025-01-01"), "tester", words)
	if err != nil {
		t.Fatal(err)
	}
	if out.Added != 6 || out.Payments.Posted() != 3 {
		t.Errorf("outcome %+v", out)
	}
	if b := balanceOf(t, q, 1); b != money.Euros(20) {
		t.Errorf("member 1 balance %s", b)
	}
	if s := accountBalance(t, conn, ledger.Suspense); s != -2550 {
		t.Errorf("suspense %s", s)
	}
	// The Epassi payout settles what Epassi owed; the gift before the day
	// and the rent are not in Kilta's books at all.
	if b := accountBalance(t, conn, ledger.Bank); b != 2000+2550+4703 {
		t.Errorf("bank %s", b)
	}
	if b := accountBalance(t, conn, ledger.ProviderReceivable); b != -4703 {
		t.Errorf("Epassi receivable %s", b)
	}
	s, _ := finance.LoadSetting(ctx, q)
	if s.BusinessID != holvitest.BusinessID || s.CreditFrom == nil || *s.CreditFrom != "2025-01-01" || s.SetBy != "tester" {
		t.Errorf("setting %+v", s)
	}

	// Again: nothing added, nothing posted twice. A later day proposed now
	// changes nothing: the day is set once.
	out, err = finance.ImportJournal(ctx, conn, "journal.xlsx", data, day("2025-06-01"), "tester", words)
	if err != nil {
		t.Fatal(err)
	}
	if out.Added != 0 || out.Payments.Posted() != 0 || out.Payments.N[finance.AlreadyPosted] != 3 {
		t.Errorf("second import %+v", out)
	}
	if b := balanceOf(t, q, 1); b != money.Euros(20) {
		t.Errorf("member 1 balance after a second import %s", b)
	}
}

func TestAReimportFollowsHolvisCategoriesAndReportsWhatIsMissing(t *testing.T) {
	conn, q := open(t)
	if _, err := finance.ImportJournal(ctx, conn, "j", holvitest.Journal(rows, holvitest.Options{}), day("2025-01-01"), "tester", words); err != nil {
		t.Fatal(err)
	}
	changed := append([]holvitest.Row(nil), rows[1:]...)
	changed[0].Category = "Luokittelemattomat"       // back to none
	changed[2].Category = "Lahjoitukset – Donations" // newly categorised
	p, err := finance.PlanJournal(ctx, q, "j", holvitest.Journal(changed, holvitest.Options{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Fresh != 0 || p.Known != 5 || p.Recategorised != 2 || len(p.Missing) != 1 || p.Missing[0].BookedOn != "2024-12-20" {
		t.Errorf("plan %+v", p)
	}
	out, err := finance.ImportJournal(ctx, conn, "j", holvitest.Journal(changed, holvitest.Options{}), nil, "tester", words)
	if err != nil || out.Recategorised != 2 {
		t.Fatalf("%+v %v", out, err)
	}
	cats, _ := q.FinanceCategories(ctx)
	var names []string
	for _, c := range cats {
		names = append(names, c.Name)
	}
	// Jäsenmaksutulot is no longer used, so it is gone.
	if strings.Join(names, "|") != "Lahjoitukset – Donations|Vuokrakulut – Rental expenses" {
		t.Errorf("categories %q", names)
	}
}

func TestAJournalForAnotherBusinessIsRefused(t *testing.T) {
	conn, q := open(t)
	if _, err := finance.ImportJournal(ctx, conn, "j", holvitest.Journal(rows, holvitest.Options{}), day("2025-01-01"), "tester", words); err != nil {
		t.Fatal(err)
	}
	other := holvitest.Journal(rows, holvitest.Options{BusinessID: "7654321-0"})
	p, err := finance.PlanJournal(ctx, q, "j", other, nil)
	if err != nil || p.Importable() || p.Blockers[0].Code != finance.OtherBusiness || p.Blockers[0].Text != holvitest.BusinessID {
		t.Errorf("%+v %v", p.Blockers, err)
	}
	if _, err := finance.ImportJournal(ctx, conn, "j", other, nil, "tester", words); err == nil {
		t.Error("imported")
	}
}

// registryPayment posts a payment the way the registry import does.
func registryPayment(t *testing.T, q *labdb.Queries, on date.Date) {
	t.Helper()
	accounts, err := labdb.LoadAccounts(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := labdb.Post(ctx, q, ledger.Entry{
		Date: on, Description: "Maksu", Source: registry.Source, SourceID: "1:" + string(on),
		Lines: []ledger.Line{ledger.Debit(accounts[ledger.Bank], 2000), ledger.Credit(accounts[ledger.Receivables], 2000).For(1)},
	}); err != nil {
		t.Fatal(err)
	}
}

// The registry import credited payments up to the day its files were last
// updated. Bank data must start after that, and the registry import cannot
// add payments after bank data starts, so the same payment is never
// credited twice whatever order things are imported in.
func TestBankDataAndTheRegistryNeverOverlap(t *testing.T) {
	conn, q := open(t)
	registryPayment(t, q, "2025-01-02")
	if d, _ := finance.SuggestCreditFrom(ctx, q, "2026-11-18"); d != "2025-01-03" {
		t.Errorf("suggested %s", d)
	}
	data := holvitest.Journal(rows, holvitest.Options{})
	p, err := finance.PlanJournal(ctx, q, "j", data, day("2025-01-02"))
	if err != nil || p.Importable() || p.Blockers[0].Code != finance.CreditFromTooEarly || p.Blockers[0].Date != "2025-01-02" {
		t.Fatalf("%+v %v", p.Blockers, err)
	}
	if _, err := finance.ImportJournal(ctx, conn, "j", data, day("2025-01-03"), "tester", words); err != nil {
		t.Fatal(err)
	}
	// The journal's payment on 2 January is the registry's: stored, not posted.
	if b := balanceOf(t, q, 1); b != money.Euros(20) {
		t.Errorf("member 1 balance %s: credited twice?", b)
	}

	// A registry file paid on or after the day is refused.
	plan := &registry.Plan{Entries: []registry.Entry{
		{Kind: registry.Payment, Line: registry.Line{Date: "2025-01-02", Amount: 2000}},
		{Kind: registry.Payment, Line: registry.Line{Date: "2025-01-03", Amount: 2000}},
	}}
	if err := finance.CheckRegistryPlan(ctx, q, plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Blockers) != 1 || plan.Blockers[0].Code != finance.RegistryPaidOnOrAfterStart {
		t.Errorf("blockers %+v", plan.Blockers)
	}
	early := &registry.Plan{Entries: []registry.Entry{{Kind: registry.Payment, Line: registry.Line{Date: "2025-01-02", Amount: 2000}}}}
	finance.CheckRegistryPlan(ctx, q, early)
	if len(early.Blockers) != 0 {
		t.Errorf("an earlier file is blocked: %+v", early.Blockers)
	}
}

func TestAnOldReferenceAndAnInvoiceAreCredited(t *testing.T) {
	conn, q := open(t)
	if err := q.ImportAddPaymentAlias(ctx, labdb.ImportAddPaymentAliasParams{MemberID: 1, Kind: "reference", Value: "201704118"}); err != nil {
		t.Fatal(err)
	}
	inv, err := q.CreateInvoice(ctx, labdb.CreateInvoiceParams{MemberID: 1, IssuedOn: "2025-01-01", DueOn: "2025-01-14"})
	if err != nil {
		t.Fatal(err)
	}
	invRef := reference.ForInvoice(inv)
	if err := q.SetInvoiceReference(ctx, labdb.SetInvoiceReferenceParams{Reference: sql.NullString{String: invRef, Valid: true}, ID: inv}); err != nil {
		t.Fatal(err)
	}
	data := holvitest.Journal([]holvitest.Row{
		{Booked: "05/01/2025", Type: "income", Payee: "Testi Jäsen", Description: "00 2017 04118", Total: "10"},
		{Booked: "06/01/2025", Type: "income", Payee: "Testi Jäsen", Description: invRef, Total: "15"},
	}, holvitest.Options{})
	out, err := finance.ImportJournal(ctx, conn, "j", data, day("2025-01-01"), "tester", words)
	if err != nil {
		t.Fatal(err)
	}
	if out.Payments.N[finance.ToMember] != 1 || out.Payments.N[finance.ToInvoice] != 1 || balanceOf(t, q, 1) != 2500 {
		t.Errorf("%+v, balance %s", out, balanceOf(t, q, 1))
	}
	txs, err := finance.Transactions(ctx, q, finance.Filter{})
	if err != nil || len(txs) != 2 || txs[0].MemberID != 1 || txs[1].MemberID != 1 {
		t.Errorf("transactions %+v %v", txs, err)
	}
}

func TestEpassiCreditsTheMemberGross(t *testing.T) {
	conn, q := open(t)
	data := holvitest.Epassi([]holvitest.EpassiRow{
		{When: "31.12.2024 10:00", Gross: "20", Fee: "1.275", Net: "18.725", ID: "900000001"},
		{When: "13.02.2025 08:30", Gross: "30", Fee: "1.912665", Net: "28.087335", ID: "900000002", OCR: member1},
		{When: "14.02.2025 08:30", Gross: "20", Fee: "1.275", Net: "18.725", ID: "900000003", Code: "ABC123"},
	}, false)
	p, err := finance.PlanEpassi(ctx, q, "e.xlsx", data, day("2025-01-01"))
	if err != nil || !p.Importable() {
		t.Fatalf("%+v %v", p.Blockers, err)
	}
	if p.Gross != 5000 || p.Payments.N[finance.ToMember] != 1 || p.Payments.N[finance.ToSuspense] != 1 || p.Warnings[0].N != 1 {
		t.Errorf("plan %+v", p)
	}
	out, err := finance.ImportEpassi(ctx, conn, "e.xlsx", data, day("2025-01-01"), "tester", words)
	if err != nil {
		t.Fatal(err)
	}
	if out.Posted() != 2 {
		t.Errorf("posted %+v", out)
	}
	if b := balanceOf(t, q, 1); b != money.Euros(30) {
		t.Errorf("member credited %s, not the gross", b)
	}
	if fee := accountBalance(t, conn, ledger.ProviderFees); fee != 191+127 {
		t.Errorf("fees %s", fee)
	}
	if owed := accountBalance(t, conn, ledger.ProviderReceivable); owed != 2809+1873 {
		t.Errorf("Epassi owes %s", owed)
	}
	again, err := finance.ImportEpassi(ctx, conn, "e.xlsx", data, nil, "tester", words)
	if err != nil || again.Posted() != 0 || again.N[finance.AlreadyPosted] != 2 {
		t.Errorf("again %+v %v", again, err)
	}
}

func TestBalancesComeFromRecordedOnesAndCheckEachOther(t *testing.T) {
	conn, q := open(t)
	if _, err := finance.ImportJournal(ctx, conn, "j", holvitest.Journal(rows, holvitest.Options{}), day("2025-01-01"), "tester", words); err != nil {
		t.Fatal(err)
	}
	in := money.Cents(2000 + 2550 + 4703)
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
	data := holvitest.Journal([]holvitest.Row{
		{Booked: "05/01/2025", Type: "income", Payee: "JÄSEN TESTI MARIA", Description: "jäsenmaksu", Total: "10"},
		{Booked: "06/01/2025", Type: "income", Payee: "Lahjoittaja", Description: "lahja", Total: "50"},
	}, holvitest.Options{})
	if _, err := finance.ImportJournal(ctx, conn, "j", data, day("2025-01-01"), "tester", words); err != nil {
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
	if _, err := finance.Dismiss(ctx, conn, items[1].ID, "2025-02-01", "tester", "fi"); err != nil {
		t.Fatal(err)
	}
	if left, _ := finance.Suspense(ctx, q); len(left) != 0 {
		t.Errorf("still in suspense: %+v", left)
	}
	if balanceOf(t, q, 1) != 1000 || accountBalance(t, conn, ledger.Suspense) != 0 || accountBalance(t, conn, ledger.OtherIncome) != -5000 {
		t.Error("not where it belongs")
	}
	var n int
	conn.QueryRow(`SELECT COUNT(*) FROM member_change WHERE member_id = 1 AND action = ?`, finance.SuspenseChange).Scan(&n)
	if n != 1 {
		t.Errorf("%d changes logged", n)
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
