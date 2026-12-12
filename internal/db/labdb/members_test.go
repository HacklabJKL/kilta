package labdb_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
)

func open(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "lab.db"), labdb.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := labdb.SetUpAccounts(context.Background(), conn, "fi"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { assertBalanced(t, conn) })
	return conn
}

// assertBalanced runs after every test: whatever the test did, every journal
// entry must balance.
func assertBalanced(t *testing.T, conn *sql.DB) {
	t.Helper()
	bad, err := labdb.New(conn).UnbalancedEntries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) > 0 {
		t.Errorf("unbalanced journal entries: %v", bad)
	}
}

func day(s string) *date.Date { d := date.Must(s); return &d }

// jyvaskyla is Jyväskylä's way: a monthly fee from the 1st after joining,
// on a plan at that price ("Jäsenmaksu" for the first price a test uses).
func jyvaskyla(t *testing.T, conn *sql.DB, joined string, euros int64) labdb.NewMember {
	t.Helper()
	return labdb.NewMember{
		FirstNames: "Testi", LastName: "Jäsen", JoinedOn: day(joined),
		Subscriptions: []labdb.NewSubscription{{
			PlanID: monthlyPlan(t, conn, euros), StartsOn: date.NextPeriod(date.Must(joined)),
		}},
	}
}

// monthlyPlan is a monthly plan at a price, made the first time it is asked
// for. Its price has applied for as long as any test cares.
func monthlyPlan(t *testing.T, conn *sql.DB, euros int64) int64 {
	t.Helper()
	ctx := context.Background()
	plans, err := labdb.Plans(ctx, labdb.New(conn), "2026-01-01")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plans {
		if p.EveryMonths == 1 && p.PriceOn("2026-01-01").Amount == money.Euros(euros) && !p.ExclusiveGroup.Valid {
			return p.ID
		}
	}
	name := "Jäsenmaksu"
	if len(plans) > 0 {
		name = fmt.Sprintf("Jäsenmaksu %d €", euros)
	}
	id, err := labdb.CreatePlan(ctx, conn, labdb.NewPlan{Name: name, Price: money.Euros(euros), PriceFrom: "2020-01-01"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// plan makes a plan, its price in force from long before any test's dates.
func plan(t *testing.T, conn *sql.DB, p labdb.NewPlan) int64 {
	t.Helper()
	if p.PriceFrom == "" {
		p.PriceFrom = "2020-01-01"
	}
	id, err := labdb.CreatePlan(context.Background(), conn, p, "test")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAddMemberAssignsTheReferenceForTheirID(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, err := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	if err != nil {
		t.Fatal(err)
	}
	m, err := labdb.New(conn).GetMember(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if id != 1 || m.Reference.String != "RF20100010" {
		t.Errorf("member %d has reference %q", id, m.Reference.String)
	}
}

func TestAMemberBroughtOverKeepsTheirReference(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	m := jyvaskyla(t, conn, "2026-01-15", 20)
	m.Reference = "RF18 5390 0754 7034"
	id, err := labdb.AddMember(ctx, conn, m)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := labdb.New(conn).GetMember(ctx, id)
	if got.Reference.String != "RF18539007547034" {
		t.Errorf("reference = %q", got.Reference.String)
	}
}

func TestOnlyANameIsRequired(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	// One name, no join date (an applicant), no contact details, no charges.
	id, err := labdb.AddMember(ctx, conn, labdb.NewMember{FirstNames: "Mononym"})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := labdb.New(conn).GetMember(ctx, id)
	if labdb.DisplayName(m.FirstNames, m.LastName) != "Mononym" || m.JoinedOn != nil || m.Language.Valid {
		t.Errorf("member = %+v", m)
	}
	if _, err := labdb.AddMember(ctx, conn, labdb.NewMember{}); !errors.Is(err, labdb.ErrNoName) {
		t.Errorf("a member with no name: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO member (nick) VALUES ('only-a-nick')`); err == nil {
		t.Error("the schema should refuse a member with no name")
	}
}

func TestTheReferenceCannotBeChanged(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-01", 20))
	err := labdb.New(conn).SetMemberReference(ctx, labdb.SetMemberReferenceParams{
		Reference: sql.NullString{String: "RF00", Valid: true}, ID: id,
	})
	if err == nil {
		t.Error("changing a reference should be refused by the database")
	}
}

func TestAccrueIsIdempotentAndFeedsTheBalance(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	n, err := labdb.Accrue(ctx, conn, id, "2026-04-01", "test")
	if err != nil || n != 3 {
		t.Fatalf("first run posted %d, %v; want 3", n, err)
	}
	if n, _ := labdb.Accrue(ctx, conn, id, "2026-04-01", "test"); n != 0 {
		t.Errorf("second run posted %d", n)
	}

	q := labdb.New(conn)
	rows, err := q.ListMembers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r := rows[0]
	if r.BalanceCents != money.Euros(-60) || r.LastChargedPeriod == nil || *r.LastChargedPeriod != "2026-04-01" {
		t.Errorf("row = %+v", r)
	}
	fees, _ := labdb.MonthlyFeeByMember(ctx, q, "2026-04-15")
	if fees[id] != money.Euros(20) {
		t.Errorf("monthly fee = %d", fees[id])
	}
	status, _ := labdb.StatusByMember(ctx, q)
	if status[id] != membership.Active {
		t.Errorf("status = %s", status[id])
	}
}

// The schema must allow what other labs do: two recurring charges in the
// same month, and one-off charges.
func TestRecurringAndOneOffChargesLiveSideBySide(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	q := labdb.New(conn)
	id, err := labdb.AddMember(ctx, conn, labdb.NewMember{
		FirstNames: "Tampere", LastName: "Style", JoinedOn: day("2025-12-15"),
		Subscriptions: []labdb.NewSubscription{
			{PlanID: plan(t, conn, labdb.NewPlan{Name: "Membership", Price: money.Euros(20), EveryMonths: 12}), StartsOn: "2026-01-01"},
			{PlanID: plan(t, conn, labdb.NewPlan{Name: "Access", Price: money.Euros(30)}), StartsOn: "2026-01-01"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := labdb.Accrue(ctx, conn, id, "2026-02-01", "test"); err != nil || n != 3 {
		t.Fatalf("posted %d, %v; want yearly + two months of access", n, err)
	}
	// A course fee: a one-off item on an invoice.
	if _, err := labdb.CreateInvoice(ctx, conn, labdb.NewInvoice{
		MemberID: id, IssuedOn: "2026-01-15", DueOn: "2026-01-29",
		Items: []labdb.InvoiceItem{{Description: "Arduino class", Amount: money.Euros(5)}},
	}); err != nil {
		t.Fatal(err)
	}
	rows, _ := q.ListMembers(ctx)
	if rows[0].BalanceCents != money.Euros(-85) {
		t.Errorf("balance = %d, want -8500", rows[0].BalanceCents)
	}
}

func TestApplicantsAreNeverCharged(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	m := jyvaskyla(t, conn, "2026-01-15", 20)
	m.JoinedOn = nil
	id, _ := labdb.AddMember(ctx, conn, m)
	if n, _ := labdb.Accrue(ctx, conn, id, "2026-04-01", "test"); n != 0 {
		t.Errorf("applicant charged %d times", n)
	}
}

// The schema checks dates and timestamps itself, so a script writing raw SQL
// cannot store one that sorts wrong.
func TestTheSchemaRejectsBadDatesAndTimestamps(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-01", 20))

	rejected := map[string]string{
		"impossible date":       `UPDATE member SET joined_on = '2026-02-30'`,
		"unpadded date":         `UPDATE member SET joined_on = '2026-1-5'`,
		"Finnish date":          `UPDATE member SET joined_on = '15.1.2026'`,
		"period without charge": `INSERT INTO journal_entry (entry_date, description, period) VALUES ('2026-03-01', 'x', '2026-03-01')`,
		"timestamp without Z":   `UPDATE member SET created_at = '2026-11-17 13:02:45'`,
		"timestamp with offset": `UPDATE member SET created_at = '2026-11-17T15:02:45+02:00'`,
	}
	for name, stmt := range rejected {
		if _, err := conn.ExecContext(ctx, stmt); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	accepted := []string{
		`UPDATE member SET joined_on = '2024-02-29'`,
		`UPDATE member SET created_at = '2026-11-17T13:02:45Z'`,
		`INSERT INTO membership_interval (member_id, started_on, ended_on) VALUES (1, '2026-01-01', NULL)`,
	}
	for _, stmt := range accepted {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			t.Errorf("%s: %v", stmt, err)
		}
	}

	m, err := labdb.New(conn).GetMember(ctx, 1)
	if err != nil || m.CreatedAt.Format(time.RFC3339) != "2026-11-17T13:02:45Z" {
		t.Errorf("created_at read back as %v, %v", m.CreatedAt, err)
	}
}
