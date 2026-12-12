package labdb_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
)

// A reversal keeps the invoice its lines were on. Reversing a payment
// reopens the invoice without adding to what it was for; reversing the
// charge itself takes it away.
func TestReversingOnAnInvoiceKeepsItsTotal(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	q := labdb.New(conn)
	id, err := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	if err != nil {
		t.Fatal(err)
	}
	inv, err := labdb.CreateInvoice(ctx, conn, labdb.NewInvoice{
		MemberID: id, IssuedOn: "2026-02-01", DueOn: "2026-02-15", OwnReference: true,
		Items: []labdb.InvoiceItem{{Description: "Kurssi", Amount: money.Euros(30)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	paid, err := labdb.RecordPayment(ctx, conn, labdb.Payment{
		Date: "2026-02-03", Amount: money.Euros(30), MemberID: id, InvoiceID: inv,
	})
	if err != nil {
		t.Fatal(err)
	}
	total := func() money.Cents {
		t.Helper()
		rows, err := q.InvoicesOfMember(ctx, id)
		if err != nil || len(rows) != 1 {
			t.Fatalf("invoices %v, %v", rows, err)
		}
		return rows[0].TotalCents
	}
	open := func() money.Cents {
		t.Helper()
		c, err := q.OpenOnInvoice(ctx, sql.NullInt64{Int64: inv, Valid: true})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if total() != money.Euros(30) || open() != 0 {
		t.Fatalf("paid: total %d, open %d", total(), open())
	}

	if _, err := labdb.ReverseMemberEntry(ctx, q, id, paid.EntryID, "2026-02-10", "", "test"); err != nil {
		t.Fatal(err)
	}
	if total() != money.Euros(30) || open() != money.Euros(30) {
		t.Errorf("payment reversed: total %d, open %d; want 3000 and 3000", total(), open())
	}

	var charge int64
	if err := conn.QueryRowContext(ctx, `SELECT entry_id FROM journal_line
		WHERE invoice_id = ? AND debit_cents > 0 ORDER BY id LIMIT 1`, inv).Scan(&charge); err != nil {
		t.Fatal(err)
	}
	if _, err := labdb.ReverseMemberEntry(ctx, q, id, charge, "2026-02-11", "", "test"); err != nil {
		t.Fatal(err)
	}
	if total() != 0 || open() != 0 {
		t.Errorf("charge reversed too: total %d, open %d; want 0 and 0", total(), open())
	}
}

func TestRecurringChargesFallOnTheFirst28Days(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	m := jyvaskyla(t, conn, "2026-01-15", 20)
	m.Subscriptions[0].StartsOn = date.Must("2026-01-31")
	var invalid *labdb.Invalid
	if _, err := labdb.AddMember(ctx, conn, m); !errors.As(err, &invalid) {
		t.Errorf("a charge on the 31st: %v", err)
	}
	m.Subscriptions[0].StartsOn = date.Must("2026-01-28")
	id, err := labdb.AddMember(ctx, conn, m)
	if err != nil {
		t.Fatal(err)
	}
	// A subscription added later is checked too.
	_, err = labdb.Subscribe(ctx, labdb.New(conn), id, labdb.NewSubscription{
		PlanID: plan(t, conn, labdb.NewPlan{Name: "Kulkuoikeus", Price: money.Euros(10)}), StartsOn: "2026-03-29",
	})
	if !errors.As(err, &invalid) {
		t.Errorf("a new subscription on the 29th: %v", err)
	}
}

func TestAnAliasCannotBeAnInvoiceReference(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	m := jyvaskyla(t, conn, "2026-01-15", 20)
	m.ReferenceAliases = []string{reference.ForInvoice(7)} // an invoice that does not exist yet
	var invalid *labdb.Invalid
	if _, err := labdb.CreateMember(ctx, conn, m, labdb.Change{Actor: "test", Action: "create"}); !errors.As(err, &invalid) {
		t.Errorf("alias in the invoice range: %v", err)
	}
	if !reference.IsInvoiceRange(reference.ForInvoice(99_999_999)) || reference.IsInvoiceRange(reference.ForMember(labdb.MaxMemberID)) {
		t.Error("the invoice range and member references overlap")
	}
}
