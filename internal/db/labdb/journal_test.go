package labdb_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
)

func balance(t *testing.T, conn *sql.DB, member int64) money.Cents {
	t.Helper()
	rows, err := labdb.New(conn).ListMembers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == member {
			return r.BalanceCents
		}
	}
	t.Fatalf("no member %d", member)
	return 0
}

func invoicesOf(t *testing.T, conn *sql.DB, member int64) []labdb.InvoiceStatus {
	t.Helper()
	acc, err := labdb.LoadMemberAccount(context.Background(), labdb.New(conn), member)
	if err != nil {
		t.Fatal(err)
	}
	return acc.Invoices
}

func pay(t *testing.T, conn *sql.DB, p labdb.Payment) labdb.PaymentResult {
	t.Helper()
	if p.Date == "" {
		p.Date = "2026-02-03"
	}
	res, err := labdb.RecordPayment(context.Background(), conn, p)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestANewLabHasTheAccountsKiltaPostsTo(t *testing.T) {
	conn := open(t)
	accounts, err := labdb.LoadAccounts(context.Background(), labdb.New(conn))
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != len(ledger.Roles) {
		t.Errorf("accounts = %v", accounts)
	}
}

// Jyväskylä's way: one reference per member, everything into one balance.
func TestAPaymentWithTheMemberReferenceCreditsTheirAccount(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	labdb.Accrue(ctx, conn, id, "2026-03-01", "test")
	if b := balance(t, conn, id); b != money.Euros(-40) {
		t.Fatalf("balance after two charges = %d", b)
	}
	res := pay(t, conn, labdb.Payment{Amount: money.Euros(40), Reference: "RF20 1000 10", Source: "holvi", SourceID: "a1"})
	if res.MemberID != id || res.InvoiceID != 0 || !res.Posted {
		t.Errorf("result = %+v", res)
	}
	if b := balance(t, conn, id); b != 0 {
		t.Errorf("balance after paying = %d", b)
	}
}

func TestAReferenceFromBeforeStillFindsTheMember(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	if _, err := conn.ExecContext(ctx, `INSERT INTO payment_alias (member_id, kind, value) VALUES (?, 'reference', '12345')`, id); err != nil {
		t.Fatal(err)
	}
	if res := pay(t, conn, labdb.Payment{Amount: 1000, Reference: "00000012345"}); res.MemberID != id {
		t.Errorf("result = %+v", res)
	}
}

// Another lab's way: each invoice has its own reference and gets its own
// receipt.
func TestAPaymentWithAnInvoiceReferenceSettlesThatInvoice(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	q := labdb.New(conn)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	inv, err := labdb.CreateInvoice(ctx, conn, labdb.NewInvoice{
		MemberID: id, IssuedOn: "2026-02-01", DueOn: "2026-02-15", OwnReference: true,
		Items: []labdb.InvoiceItem{
			{Description: "Arduino class", Amount: money.Euros(30)},
			{Description: "Kit", Amount: money.Euros(15)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	invoices := invoicesOf(t, conn, id)
	if len(invoices) != 1 || invoices[0].TotalCents != money.Euros(45) || invoices[0].Open != money.Euros(45) {
		t.Fatalf("invoices = %+v", invoices)
	}
	ref := invoices[0].Reference.String
	if ref != reference.ForInvoice(inv) {
		t.Errorf("invoice reference = %q", ref)
	}

	// Paying 50 against a 45 invoice: 45 settles it, 5 is credit on account.
	res := pay(t, conn, labdb.Payment{Amount: money.Euros(50), Reference: ref, Source: "holvi", SourceID: "b1"})
	if res.MemberID != id || res.InvoiceID != inv {
		t.Fatalf("result = %+v", res)
	}
	invoices = invoicesOf(t, conn, id)
	if invoices[0].Open != 0 {
		t.Errorf("invoice still open: %d", invoices[0].Open)
	}
	if b := balance(t, conn, id); b != money.Euros(5) {
		t.Errorf("balance = %d, want 5 euros in credit", b)
	}
	// The payment's entry is the receipt, and says what it paid.
	lines, _ := q.LinesOfEntry(ctx, res.EntryID)
	var onInvoice money.Cents
	for _, l := range lines {
		if l.InvoiceID.Int64 == inv {
			onInvoice += l.CreditCents
		}
	}
	if onInvoice != money.Euros(45) {
		t.Errorf("receipt credits %d to the invoice", onInvoice)
	}
}

func TestInvoicedRecurringChargesGetAnInvoiceEachPeriod(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	m := jyvaskyla(t, conn, "2026-01-15", 20)
	m.Subscriptions[0].PlanID = plan(t, conn, labdb.NewPlan{Name: "Laskulla", Price: money.Euros(20), Invoiced: true})
	id, _ := labdb.AddMember(ctx, conn, m)
	if n, err := labdb.Accrue(ctx, conn, id, "2026-03-01", "test"); err != nil || n != 2 {
		t.Fatalf("posted %d, %v", n, err)
	}
	invoices := invoicesOf(t, conn, id)
	if len(invoices) != 2 || invoices[0].DueOn != "2026-02-15" || invoices[0].Open != money.Euros(20) {
		t.Fatalf("invoices = %+v", invoices)
	}
	pay(t, conn, labdb.Payment{Amount: money.Euros(20), Reference: invoices[1].Reference.String})
	invoices = invoicesOf(t, conn, id)
	if invoices[0].Open != money.Euros(20) || invoices[1].Open != 0 {
		t.Errorf("paying March's reference should settle March only: %+v", invoices)
	}
}

// A payment with the member reference settles the oldest open debts first,
// whether they are on an invoice or not.
func TestAMemberReferencePaymentSettlesOpenInvoicesOldestFirst(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	labdb.Accrue(ctx, conn, id, "2026-02-01", "test") // February's fee, 20
	course, _ := labdb.CreateInvoice(ctx, conn, labdb.NewInvoice{
		MemberID: id, IssuedOn: "2026-02-10", DueOn: "2026-02-24", OwnReference: true,
		Items: []labdb.InvoiceItem{{Description: "Arduino class", Amount: money.Euros(30)}},
	})
	labdb.Accrue(ctx, conn, id, "2026-03-01", "test") // March's fee, 20

	// 40 with the member reference: February's fee, then 20 of the course.
	pay(t, conn, labdb.Payment{Amount: money.Euros(40), Reference: "RF20100010", Date: "2026-03-05"})
	inv := invoicesOf(t, conn, id)
	if inv[0].ID != course || inv[0].Open != money.Euros(10) {
		t.Fatalf("course invoice = %+v, want 10 euros open", inv[0])
	}
	// 30 more: the rest of the course, then March's fee.
	pay(t, conn, labdb.Payment{Amount: money.Euros(30), Reference: "RF20100010", Date: "2026-03-20"})
	if inv := invoicesOf(t, conn, id); inv[0].Open != 0 {
		t.Errorf("course still open: %d", inv[0].Open)
	}
	if b := balance(t, conn, id); b != 0 {
		t.Errorf("balance = %d", b)
	}
}

// An invoice already settled by account credit, then paid with its own
// reference as well: nothing is lost. The invoice-reference payment settles
// the invoice, and the credit it had used becomes credit on the account.
func TestPayingAnInvoiceAlreadyCoveredByCreditLeavesTheMoneyOnTheAccount(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, labdb.NewMember{FirstNames: "Testi", JoinedOn: day("2026-01-15")})
	inv, _ := labdb.CreateInvoice(ctx, conn, labdb.NewInvoice{
		MemberID: id, IssuedOn: "2026-02-01", DueOn: "2026-02-15", OwnReference: true,
		Items: []labdb.InvoiceItem{{Description: "Arduino class", Amount: money.Euros(30)}},
	})
	first := pay(t, conn, labdb.Payment{Amount: money.Euros(30), MemberID: id, Date: "2026-02-03"})
	if open := invoicesOf(t, conn, id)[0].Open; open != 0 {
		t.Fatalf("account credit should settle the invoice; %d open", open)
	}

	ref := invoicesOf(t, conn, id)[0].Reference.String
	second := pay(t, conn, labdb.Payment{Amount: money.Euros(30), Reference: ref, Date: "2026-02-10"})
	if second.InvoiceID != inv {
		t.Fatalf("payment not matched to the invoice: %+v", second)
	}
	acc, _ := labdb.LoadMemberAccount(ctx, labdb.New(conn), id)
	if acc.Balance != money.Euros(30) || acc.Allocated.Unused != money.Euros(30) {
		t.Errorf("balance %d, unused %d; want 30 euros in credit", acc.Balance, acc.Allocated.Unused)
	}
	if acc.Invoices[0].Open != 0 {
		t.Errorf("invoice open %d", acc.Invoices[0].Open)
	}
	for _, s := range acc.Allocated.Settled {
		if s.Debt.InvoiceID == inv && s.Payment != second.EntryID {
			t.Errorf("invoice settled by entry %d, want the invoice-reference payment %d (not %d)",
				s.Payment, second.EntryID, first.EntryID)
		}
	}
}

func TestUnmatchedMoneyWaitsInSuspenseUntilMatched(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	q := labdb.New(conn)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	res := pay(t, conn, labdb.Payment{Amount: money.Euros(20), Reference: "nonsense", Counterparty: "T. Jäsen"})
	if res.MemberID != 0 {
		t.Fatalf("matched to %d", res.MemberID)
	}
	waiting, _ := q.SuspenseEntries(ctx)
	if len(waiting) != 1 || waiting[0].Counterparty.String != "T. Jäsen" {
		t.Fatalf("suspense = %+v", waiting)
	}
	if _, err := labdb.ResolveSuspense(ctx, conn, res.EntryID, id, 0, "2026-02-05", "treasurer"); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, conn, id); b != money.Euros(20) {
		t.Errorf("balance = %d", b)
	}
	if waiting, _ := q.SuspenseEntries(ctx); len(waiting) != 0 {
		t.Errorf("still waiting: %+v", waiting)
	}
	if _, err := labdb.ResolveSuspense(ctx, conn, res.EntryID, id, 0, "2026-02-05", "treasurer"); err == nil {
		t.Error("matching the same payment twice should fail")
	}
}

func TestAPaymentIsImportedOncePerSource(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	p := labdb.Payment{Amount: money.Euros(20), MemberID: id, Source: "holvi", SourceID: "123"}
	if !pay(t, conn, p).Posted || pay(t, conn, p).Posted {
		t.Error("the same Holvi payment should be posted once")
	}
	p.Source = "epassi"
	if !pay(t, conn, p).Posted {
		t.Error("an ePassi payment with the same id is a different payment")
	}
	if b := balance(t, conn, id); b != money.Euros(40) {
		t.Errorf("balance = %d", b)
	}
}

func TestAMistakeIsReversedNotEdited(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	res := pay(t, conn, labdb.Payment{Amount: money.Euros(20), MemberID: id})

	for _, stmt := range []string{
		`UPDATE journal_line SET credit_cents = 1`,
		`DELETE FROM journal_line`,
		`UPDATE journal_entry SET description = 'x'`,
		`DELETE FROM journal_entry`,
	} {
		if _, err := conn.ExecContext(ctx, stmt); err == nil {
			t.Errorf("%s was allowed", stmt)
		}
	}

	if _, err := labdb.Reverse(ctx, conn, res.EntryID, "2026-02-04", "Paid by mistake", "treasurer"); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, conn, id); b != 0 {
		t.Errorf("balance after reversal = %d", b)
	}
	if _, err := labdb.Reverse(ctx, conn, res.EntryID, "2026-02-04", "again", "treasurer"); err == nil {
		t.Error("an entry can only be reversed once")
	}
}

func TestPostRefusesAnUnbalancedEntry(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	tx, _ := conn.BeginTx(ctx, nil)
	defer tx.Rollback()
	_, _, err := labdb.Post(ctx, labdb.New(tx), ledger.Entry{
		Date: "2026-01-01", Description: "x",
		Lines: []ledger.Line{ledger.Debit(1, 100), ledger.Credit(2, 99)},
	})
	if err == nil {
		t.Error("an unbalanced entry was posted")
	}
}

// An entry and its reversal are left out together: a payment recorded
// twice and undone is paid once, and an undone fee is neither charged nor
// settled by anything, so the oldest unpaid fee is still the one shown.
func TestUndoneEntriesCountForNothing(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	q := labdb.New(conn)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2025-12-15", 20))
	if _, err := labdb.Accrue(ctx, conn, id, "2026-04-01", "test"); err != nil {
		t.Fatal(err)
	}
	// January to April: 80 charged. One 20 payment, recorded twice.
	pay(t, conn, labdb.Payment{Amount: money.Euros(20), MemberID: id, Date: "2026-01-05"})
	twice := pay(t, conn, labdb.Payment{Amount: money.Euros(20), MemberID: id, Date: "2026-01-05"})
	if _, err := labdb.ReverseMemberEntry(ctx, q, id, twice.EntryID, "2026-01-06", "Recorded twice", "board"); err != nil {
		t.Fatal(err)
	}
	acc, err := labdb.LoadMemberAccount(ctx, q, id)
	if err != nil {
		t.Fatal(err)
	}
	if acc.Balance != money.Euros(-60) || acc.Charged != money.Euros(80) || acc.Paid != money.Euros(20) {
		t.Errorf("balance %d, charged %d, paid %d; want −60, 80, 20", acc.Balance, acc.Charged, acc.Paid)
	}
	if len(acc.Allocated.Open) != 3 || acc.Allocated.Open[0].Date != "2026-02-01" {
		t.Errorf("open = %+v; want February, March and April", acc.Allocated.Open)
	}
	if acc.UndoneBy[twice.EntryID] == 0 {
		t.Errorf("the payment recorded twice is not marked undone: %v", acc.UndoneBy)
	}

	// Waiving February: it is no longer charged, and March is now the
	// oldest unpaid fee, not February settled by the waiver.
	feb := acc.Allocated.Open[0].EntryID
	if _, err := labdb.ReverseMemberEntry(ctx, q, id, feb, "2026-04-02", "Away", "board"); err != nil {
		t.Fatal(err)
	}
	acc, _ = labdb.LoadMemberAccount(ctx, q, id)
	if acc.Balance != money.Euros(-40) || acc.Charged != money.Euros(60) || acc.Paid != money.Euros(20) {
		t.Errorf("after waiving: balance %d, charged %d, paid %d; want −40, 60, 20", acc.Balance, acc.Charged, acc.Paid)
	}
	if len(acc.Allocated.Open) != 2 || acc.Allocated.Open[0].Date != "2026-03-01" {
		t.Errorf("after waiving, open = %+v; want March and April", acc.Allocated.Open)
	}
}
