package labdb_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
)

func ref[T any](v T) *T { return &v }

// change runs fn as a board member's change, failing the test on an error.
func change(t *testing.T, conn *sql.DB, id int64, action string, fn func(q *labdb.Queries) (bool, error)) bool {
	t.Helper()
	changed, err := labdb.ChangeMember(context.Background(), conn, id, labdb.Change{Actor: "board", Action: action}, fn)
	if err != nil {
		t.Fatal(err)
	}
	return changed
}

func version(t *testing.T, conn *sql.DB, id int64) int64 {
	t.Helper()
	v, err := labdb.New(conn).MemberVersion(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAChangeRaisesTheVersionAndIsRecordedWithWhoMadeIt(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla("2026-01-15", 20))

	_, err := labdb.ChangeMember(ctx, conn, id, labdb.Change{
		Actor: "Hallitus (abc)", Action: "update", Detail: map[string]string{"nick": "testi"}, IfVersion: 1,
	}, func(q *labdb.Queries) (bool, error) {
		changed, err := labdb.UpdateDetails(ctx, q, id, labdb.DetailsPatch{Nick: ref("testi")})
		return len(changed) > 0, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := version(t, conn, id); v != 2 {
		t.Errorf("version = %d, want 2", v)
	}
	history, _ := labdb.New(conn).MemberHistory(ctx, id)
	if len(history) != 1 || history[0].Actor != "Hallitus (abc)" || history[0].Detail.String != `{"nick":"testi"}` {
		t.Errorf("history = %+v", history)
	}

	// Someone who read version 1 is refused, and nothing changes.
	_, err = labdb.ChangeMember(ctx, conn, id, labdb.Change{Actor: "x", Action: "update", IfVersion: 1},
		func(q *labdb.Queries) (bool, error) {
			_, err := labdb.UpdateDetails(ctx, q, id, labdb.DetailsPatch{Nick: ref("other")})
			return true, err
		})
	var conflict *labdb.VersionConflictError
	if !errors.As(err, &conflict) || conflict.Version != 2 {
		t.Errorf("stale write: %v", err)
	}
	if m, _ := labdb.New(conn).GetMember(ctx, id); m.Nick.String != "testi" {
		t.Errorf("a refused write changed the nick to %q", m.Nick.String)
	}

	// Asking for what is already there changes nothing and records nothing.
	if change(t, conn, id, "update", func(q *labdb.Queries) (bool, error) {
		changed, err := labdb.UpdateDetails(ctx, q, id, labdb.DetailsPatch{Nick: ref("testi")})
		return len(changed) > 0, err
	}) {
		t.Error("a change to the same value was reported")
	}
	if v := version(t, conn, id); v != 2 {
		t.Errorf("version after a no-op = %d", v)
	}

	if _, err := labdb.ChangeMember(ctx, conn, 99, labdb.Change{}, nil); !errors.Is(err, labdb.ErrNoMember) {
		t.Errorf("missing member: %v", err)
	}
}

func TestDetailsCanBeClearedButNotBothNames(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, labdb.NewMember{FirstNames: "Testi", LastName: "Jäsen", Email: "t@example.test", BirthYear: 1990})
	q := labdb.New(conn)
	changed, err := labdb.UpdateDetails(ctx, q, id, labdb.DetailsPatch{
		Email: ref(""), BirthYear: ref[int64](0), FirstNames: ref("  Testi "), Phone: ref("040 123"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 3 {
		t.Errorf("changed = %v, want email, phone and birthYear", changed)
	}
	m, _ := q.GetMember(ctx, id)
	if m.Email.Valid || m.BirthYear.Valid || m.Phone.String != "040 123" {
		t.Errorf("member = %+v", m)
	}
	_, err = labdb.UpdateDetails(ctx, q, id, labdb.DetailsPatch{FirstNames: ref(""), LastName: ref("")})
	var inv *labdb.Invalid
	if !errors.As(err, &inv) {
		t.Errorf("clearing both names: %v", err)
	}
}

func TestAnApplicantJoinsAndAPauseStopsCharges(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	m := jyvaskyla("2026-01-15", 20)
	m.JoinedOn = nil
	id, _ := labdb.AddMember(ctx, conn, m)
	q := labdb.New(conn)

	change(t, conn, id, "status", func(q *labdb.Queries) (bool, error) {
		p, err := labdb.SetStatus(ctx, q, id, membership.Active, "2026-01-20", true)
		return p.Changed(), err
	})
	if got, _ := q.GetMember(ctx, id); got.JoinedOn == nil || *got.JoinedOn != "2026-01-20" {
		t.Errorf("joining should set the join date: %v", got.JoinedOn)
	}
	change(t, conn, id, "status", func(q *labdb.Queries) (bool, error) {
		p, err := labdb.SetStatus(ctx, q, id, membership.Paused, "2026-03-15", true)
		return p.Changed(), err
	})
	// February and March: a member on the 1st of each.
	if n, _ := labdb.Accrue(ctx, conn, id, "2026-06-01", "test"); n != 2 {
		t.Errorf("posted %d charges, want 2", n)
	}
	status, _ := labdb.StatusByMember(ctx, q)
	if status[id] != membership.Paused {
		t.Errorf("status = %s", status[id])
	}
	_, err := labdb.SetStatus(ctx, q, id, membership.Applicant, "2026-06-01", true)
	var inv *labdb.Invalid
	if !errors.As(err, &inv) {
		t.Errorf("back to applicant: %v", err)
	}
}

func setFee(t *testing.T, conn *sql.DB, id int64, f labdb.FeeChange) labdb.FeeResult {
	t.Helper()
	var res labdb.FeeResult
	change(t, conn, id, "fee", func(q *labdb.Queries) (bool, error) {
		var err error
		res, err = labdb.SetFee(context.Background(), q, id, f)
		return res.Changed, err
	})
	return res
}

func TestANewFeeAppliesFromTheFirstPeriodNotYetCharged(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla("2026-01-15", 20))
	labdb.Accrue(ctx, conn, id, "2026-05-01", "test") // February to May at 20

	// From April, but April and May are charged already: they keep their
	// amount, and the new fee starts in June.
	res := setFee(t, conn, id, labdb.FeeChange{Amount: money.Euros(15), From: "2026-04-01", Note: "student"})
	if !res.Changed || res.StartsOn != "2026-06-01" || res.EndedID != 1 {
		t.Fatalf("result = %+v", res)
	}
	charges, _ := labdb.New(conn).RecurringChargesOfMember(ctx, id)
	if len(charges) != 2 || *charges[0].EndsOn != "2026-05-31" || charges[1].AmountCents != money.Euros(15) ||
		charges[1].Name != "Jäsenmaksu" || charges[1].Note.String != "student" {
		t.Fatalf("charges = %+v", charges)
	}
	labdb.Accrue(ctx, conn, id, "2026-07-01", "test")
	if b := balance(t, conn, id); b != money.Euros(-4*20-2*15) {
		t.Errorf("balance = %d", b)
	}

	// The same fee again is no change.
	if res := setFee(t, conn, id, labdb.FeeChange{Amount: money.Euros(15), From: "2026-08-01"}); res.Changed {
		t.Errorf("same fee: %+v", res)
	}
	// A fee that has not started yet is changed where it is.
	res = setFee(t, conn, id, labdb.FeeChange{Amount: money.Euros(25), From: "2026-09-01"})
	if res.StartsOn != "2026-09-01" {
		t.Fatalf("result = %+v", res)
	}
	res = setFee(t, conn, id, labdb.FeeChange{Amount: money.Euros(30), From: "2026-09-01"})
	charges, _ = labdb.New(conn).RecurringChargesOfMember(ctx, id)
	if len(charges) != 3 || res.RecurringChargeID != charges[2].ID || charges[2].AmountCents != money.Euros(30) {
		t.Errorf("charges = %+v", charges)
	}
}

func TestAMemberWithoutAFeeGetsANewRecurringCharge(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, labdb.NewMember{FirstNames: "Ilman", LastName: "Maksua", JoinedOn: day("2026-01-15")})
	if _, err := labdb.SetFee(ctx, labdb.New(conn), id, labdb.FeeChange{Amount: money.Euros(10), From: "2026-01-15"}); err == nil {
		t.Error("a new charge without a name was allowed")
	}
	res := setFee(t, conn, id, labdb.FeeChange{Name: "Jäsenmaksu", Amount: money.Euros(10), From: "2026-01-15"})
	if res.StartsOn != "2026-02-01" {
		t.Errorf("a new fee starts on the next 1st: %+v", res)
	}
	res = setFee(t, conn, id, labdb.FeeChange{Name: "Kaappi", Amount: money.Euros(15), EveryMonths: 3, From: "2026-01-15", StartsOn: "2026-01-15"})
	if res.StartsOn != "2026-01-15" {
		t.Errorf("an explicit start: %+v", res)
	}
	// Two charges run now, so a change must say which.
	if _, err := labdb.SetFee(ctx, labdb.New(conn), id, labdb.FeeChange{Amount: money.Euros(12), From: "2026-03-01"}); err == nil {
		t.Error("an ambiguous fee change was allowed")
	}
	if n, _ := labdb.Accrue(ctx, conn, id, "2026-04-01", "test"); n != 4 {
		t.Errorf("posted %d, want three months of fee and the locker's first quarter", n)
	}
}

func TestAnAdjustmentIsABalancedEntryOnTheMembersAccount(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla("2026-01-15", 20))
	labdb.Accrue(ctx, conn, id, "2026-03-01", "test")
	q := labdb.New(conn)
	accounts, _ := labdb.LoadAccounts(ctx, q)

	if _, posted, err := labdb.PostAdjustment(ctx, q, id, labdb.Adjustment{
		Date: "2026-03-10", Amount: money.Euros(20), AccountID: accounts[ledger.CreditLosses], Description: "Written off",
	}); err != nil || !posted {
		t.Fatal(posted, err)
	}
	if _, _, err := labdb.PostAdjustment(ctx, q, id, labdb.Adjustment{
		Date: "2026-03-10", Amount: money.Euros(-5), Description: "Late fee",
	}); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, conn, id); b != money.Euros(-40+20-5) {
		t.Errorf("balance = %d", b)
	}
	for _, a := range []labdb.Adjustment{
		{Date: "2026-03-10", Amount: 0, Description: "nothing"},
		{Date: "2026-03-10", Amount: 100},
		{Date: "2026-03-10", Amount: 100, Description: "to itself", AccountID: accounts[ledger.Receivables]},
	} {
		var inv *labdb.Invalid
		if _, _, err := labdb.PostAdjustment(ctx, q, id, a); !errors.As(err, &inv) {
			t.Errorf("%+v: %v", a, err)
		}
	}
}

func TestOnlyTheMembersOwnEntriesAreReversedThroughThem(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	a, _ := labdb.AddMember(ctx, conn, jyvaskyla("2026-01-15", 20))
	b, _ := labdb.AddMember(ctx, conn, jyvaskyla("2026-01-15", 20))
	labdb.Accrue(ctx, conn, a, "2026-02-01", "test")
	res := pay(t, conn, labdb.Payment{Amount: money.Euros(20), MemberID: b})
	q := labdb.New(conn)

	var inv *labdb.Invalid
	if _, err := labdb.ReverseMemberEntry(ctx, q, a, res.EntryID, "2026-02-04", "", "board"); !errors.As(err, &inv) {
		t.Errorf("reversing someone else's entry through a: %v", err)
	}
	// The February charge: reversing it waives the month, and accrual does
	// not charge it again.
	if _, err := labdb.ReverseMemberEntry(ctx, q, a, 1, "2026-02-04", "", "board"); err != nil {
		t.Fatal(err)
	}
	if _, err := labdb.ReverseMemberEntry(ctx, q, a, 1, "2026-02-04", "", "board"); !errors.As(err, &inv) {
		t.Errorf("reversing twice: %v", err)
	}
	if n, _ := labdb.Accrue(ctx, conn, a, "2026-02-01", "test"); n != 0 {
		t.Errorf("a reversed charge was posted again")
	}
	if bal := balance(t, conn, a); bal != 0 {
		t.Errorf("balance = %d", bal)
	}
	rev, _ := q.ReversalsOfMember(ctx, a)
	if len(rev) != 1 || rev[0].ReversesID.Int64 != 1 {
		t.Errorf("reversals = %+v", rev)
	}
}

func TestAPaymentNamedForAnInvoiceSettlesIt(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla("2026-01-15", 20))
	other, _ := labdb.AddMember(ctx, conn, jyvaskyla("2026-01-15", 20))
	inv, err := labdb.CreateInvoice(ctx, conn, labdb.NewInvoice{
		MemberID: id, IssuedOn: "2026-01-20", DueOn: "2026-02-03",
		Items: []labdb.InvoiceItem{{Description: "Course", Amount: money.Euros(30)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := labdb.RecordPayment(ctx, conn, labdb.Payment{Date: "2026-01-25", Amount: money.Euros(30), MemberID: other, InvoiceID: inv}); err == nil {
		t.Error("paid another member's invoice")
	}
	res := pay(t, conn, labdb.Payment{Amount: money.Euros(30), MemberID: id, InvoiceID: inv})
	if res.InvoiceID != inv || invoicesOf(t, conn, id)[0].Open != 0 {
		t.Errorf("result = %+v", res)
	}
}

func TestAccrueAllCanBeDryRunAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	labdb.AddMember(ctx, conn, jyvaskyla("2026-01-15", 20))
	labdb.AddMember(ctx, conn, jyvaskyla("2026-02-15", 10))
	labdb.AddMember(ctx, conn, labdb.NewMember{FirstNames: "Hakija"})

	dry, err := labdb.AccrueAll(ctx, conn, date.Must("2026-03-01"), "accrual", true)
	if err != nil || dry.Posted != 3 || len(dry.Members) != 2 || dry.Members[0].Charges[0].Amount != money.Euros(20) {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}
	if b := balance(t, conn, 1); b != 0 {
		t.Errorf("a dry run posted something: balance %d", b)
	}
	real, err := labdb.AccrueAll(ctx, conn, "2026-03-01", "accrual", false)
	if err != nil || real.Posted != 3 {
		t.Fatalf("run = %+v, %v", real, err)
	}
	again, _ := labdb.AccrueAll(ctx, conn, "2026-03-01", "accrual", false)
	if again.Posted != 0 || len(again.Members) != 0 {
		t.Errorf("second run = %+v", again)
	}
}
