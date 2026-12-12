package labdb_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
)

// member with January to April charged at 20 a month, nothing paid.
func owing(t *testing.T, conn *sql.DB) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2025-12-15", 20))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := labdb.Accrue(ctx, conn, id, "2026-04-01", "test"); err != nil {
		t.Fatal(err)
	}
	return id
}

func account(t *testing.T, conn *sql.DB, member int64) labdb.MemberAccount {
	t.Helper()
	acc, err := labdb.LoadMemberAccount(context.Background(), labdb.New(conn), member)
	if err != nil {
		t.Fatal(err)
	}
	return acc
}

// fees are the member's charges, oldest first.
func fees(t *testing.T, conn *sql.DB, member int64) []int64 {
	t.Helper()
	var out []int64
	for _, l := range account(t, conn, member).Lines {
		if l.Period != nil {
			out = append(out, l.EntryID)
		}
	}
	return out
}

// posting is how an entry touched the member's receivable (+ in their
// favour) and the role of the account on the other side.
func posting(t *testing.T, conn *sql.DB, entry int64) (money.Cents, string) {
	t.Helper()
	ctx := context.Background()
	q := labdb.New(conn)
	accounts, _ := labdb.LoadAccounts(ctx, q)
	role := map[int64]string{}
	for r, id := range accounts {
		role[id] = r
	}
	lines, err := q.LinesOfEntry(ctx, entry)
	if err != nil || len(lines) != 2 {
		t.Fatalf("entry %d: %v %+v", entry, err, lines)
	}
	var member money.Cents
	other := ""
	for _, l := range lines {
		if l.MemberID.Valid {
			member += l.CreditCents - l.DebitCents
		} else {
			other = role[l.AccountID]
		}
	}
	return member, other
}

// tx runs fn in a transaction and commits it.
func tx(t *testing.T, conn *sql.DB, fn func(q *labdb.Queries) error) error {
	t.Helper()
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := fn(labdb.New(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

func TestEachIntentPostsToItsAccountTheRightWay(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id := owing(t, conn)
	cases := []struct {
		intent labdb.Intent
		member money.Cents
		role   string
	}{
		{labdb.IntentDiscount, money.Euros(5), ledger.MembershipIncome},
		{labdb.IntentCancel, money.Euros(5), ledger.MembershipIncome},
		{labdb.IntentCharge, money.Euros(-5), ledger.MembershipIncome},
		{labdb.IntentWriteOff, money.Euros(5), ledger.CreditLosses},
		{labdb.IntentRefund, money.Euros(-5), ledger.Bank},
	}
	for _, c := range cases {
		var entry int64
		err := tx(t, conn, func(q *labdb.Queries) (err error) {
			entry, _, err = labdb.PostAdjustment(ctx, q, id, labdb.Adjustment{
				Date: "2026-04-02", Amount: money.Euros(5), Intent: c.intent, Description: string(c.intent),
			})
			return err
		})
		if err != nil {
			t.Fatalf("%s: %v", c.intent, err)
		}
		if m, role := posting(t, conn, entry); m != c.member || role != c.role {
			t.Errorf("%s: member %d against %s; want %d against %s", c.intent, m, role, c.member, c.role)
		}
	}
	err := tx(t, conn, func(q *labdb.Queries) error {
		_, _, err := labdb.PostAdjustment(ctx, q, id, labdb.Adjustment{Date: "2026-04-02", Amount: -500, Intent: labdb.IntentDiscount, Description: "x"})
		return err
	})
	var inv *labdb.Invalid
	if !errors.As(err, &inv) {
		t.Errorf("a signed amount with an intent: %v", err)
	}
}

// Writing off a fee settles that fee, not the oldest one, and leaves the
// rest open; a discount takes part of one; cancelling reverses it.
func TestTasksOnChargesSettleThoseCharges(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id := owing(t, conn)
	f := fees(t, conn, id) // January, February, March, April
	q := labdb.New(conn)

	var written []int64
	var total money.Cents
	if err := tx(t, conn, func(q *labdb.Queries) (err error) {
		written, total, err = labdb.OnCharges(ctx, q, id, []int64{f[2], f[3]}, labdb.ChargeTask{Intent: labdb.IntentWriteOff, Date: "2026-04-05", By: "board"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(written) != 2 || total != money.Euros(40) {
		t.Errorf("wrote off %v, %d", written, total)
	}
	if m, role := posting(t, conn, written[0]); m != money.Euros(20) || role != ledger.CreditLosses {
		t.Errorf("write-off posted %d against %s", m, role)
	}
	acc := account(t, conn, id)
	if len(acc.Allocated.Open) != 2 || acc.Allocated.Open[0].EntryID != f[0] || acc.Allocated.Open[1].EntryID != f[1] {
		t.Errorf("open after writing off March and April = %+v; want January and February", acc.Allocated.Open)
	}
	if acc.Balance != money.Euros(-40) || acc.Charged != money.Euros(40) || acc.Paid != 0 {
		t.Errorf("balance %d, charged %d, paid %d", acc.Balance, acc.Charged, acc.Paid)
	}
	// Nothing is owed on them any more.
	err := tx(t, conn, func(q *labdb.Queries) error {
		_, _, err := labdb.OnCharges(ctx, q, id, []int64{f[2]}, labdb.ChargeTask{Intent: labdb.IntentWriteOff, Date: "2026-04-05"})
		return err
	})
	if !errors.Is(err, labdb.ErrNothingOwed) {
		t.Errorf("writing off a written-off fee: %v", err)
	}

	// 25 % off January, against the income it was charged to.
	var disc []int64
	if err := tx(t, conn, func(q *labdb.Queries) (err error) {
		disc, total, err = labdb.OnCharges(ctx, q, id, []int64{f[0]}, labdb.ChargeTask{Intent: labdb.IntentDiscount, Percent: 25, Date: "2026-04-05"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if m, role := posting(t, conn, disc[0]); total != money.Euros(5) || m != money.Euros(5) || role != ledger.MembershipIncome {
		t.Errorf("discount %d posted %d against %s", total, m, role)
	}
	if owed := account(t, conn, id).OwedOn(f[0]); owed != money.Euros(15) {
		t.Errorf("January owes %d after 25 %% off", owed)
	}
	// A discount is capped at what is left of the charge.
	if err := tx(t, conn, func(q *labdb.Queries) (err error) {
		_, total, err = labdb.OnCharges(ctx, q, id, []int64{f[0]}, labdb.ChargeTask{Intent: labdb.IntentDiscount, Amount: money.Euros(50), Date: "2026-04-05"})
		return err
	}); err != nil || total != money.Euros(15) {
		t.Errorf("a discount larger than the fee took %d (%v)", total, err)
	}

	// Cancelling February reverses it.
	if err := tx(t, conn, func(q *labdb.Queries) error {
		_, _, err := labdb.OnCharges(ctx, q, id, []int64{f[1]}, labdb.ChargeTask{Intent: labdb.IntentCancel, Date: "2026-04-05"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	acc = account(t, conn, id)
	if acc.UndoneBy[f[1]] == 0 || acc.Balance != 0 || len(acc.Allocated.Open) != 0 {
		t.Errorf("after cancelling February: undone %v, balance %d, open %+v", acc.UndoneBy, acc.Balance, acc.Allocated.Open)
	}
	if rev, _ := q.ReversalsOfMember(ctx, id); len(rev) != 1 {
		t.Errorf("reversals = %+v", rev)
	}
	// An undone fee, or a payment, is not a charge to act on.
	err = tx(t, conn, func(q *labdb.Queries) error {
		_, _, err := labdb.OnCharges(ctx, q, id, []int64{f[1]}, labdb.ChargeTask{Intent: labdb.IntentWriteOff, Date: "2026-04-05"})
		return err
	})
	if !errors.Is(err, labdb.ErrNotACharge) {
		t.Errorf("acting on a cancelled fee: %v", err)
	}
}

func TestARefundTakesFromThePaymentItGivesBack(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id := owing(t, conn)
	p := pay(t, conn, labdb.Payment{Amount: money.Euros(100), MemberID: id, Date: "2026-04-03"})
	if acc := account(t, conn, id); acc.Allocated.Unused != money.Euros(20) {
		t.Fatalf("credit %d", acc.Allocated.Unused)
	}
	var refund int64
	if err := tx(t, conn, func(q *labdb.Queries) (err error) {
		refund, err = labdb.RefundPayment(ctx, q, id, p.EntryID, money.Euros(20), "2026-04-04", "", "board")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if m, role := posting(t, conn, refund); m != money.Euros(-20) || role != ledger.Bank {
		t.Errorf("refund posted %d against %s", m, role)
	}
	acc := account(t, conn, id)
	if acc.Balance != 0 || acc.Paid != money.Euros(80) || acc.Left[p.EntryID] != money.Euros(80) || len(acc.Allocated.Open) != 0 {
		t.Errorf("after the refund: balance %d, paid %d, left %d, open %+v", acc.Balance, acc.Paid, acc.Left[p.EntryID], acc.Allocated.Open)
	}
	err := tx(t, conn, func(q *labdb.Queries) error {
		_, err := labdb.RefundPayment(ctx, q, id, p.EntryID, money.Euros(81), "2026-04-04", "", "board")
		return err
	})
	if !errors.Is(err, labdb.ErrMoreThanLeft) {
		t.Errorf("refunding more than is left: %v", err)
	}
	err = tx(t, conn, func(q *labdb.Queries) error {
		_, err := labdb.RefundPayment(ctx, q, id, fees(t, conn, id)[0], 0, "2026-04-04", "", "board")
		return err
	})
	if !errors.Is(err, labdb.ErrNotAPayment) {
		t.Errorf("refunding a fee: %v", err)
	}
}

func TestAPaymentOnTheWrongMemberMoves(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	a, b := owing(t, conn), owing(t, conn)
	p := pay(t, conn, labdb.Payment{Amount: money.Euros(40), MemberID: a, Date: "2026-04-03"})
	var moved int64
	if err := tx(t, conn, func(q *labdb.Queries) (err error) {
		moved, err = labdb.MovePayment(ctx, q, a, b, p.EntryID, "2026-04-04", "", "board")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	accA, accB := account(t, conn, a), account(t, conn, b)
	if accA.Balance != money.Euros(-80) || accA.Paid != 0 || accA.Allocated.Open[0].Date != "2026-01-01" {
		t.Errorf("a after the move: balance %d, paid %d, open %+v", accA.Balance, accA.Paid, accA.Allocated.Open)
	}
	if accB.Balance != money.Euros(-40) || accB.Paid != money.Euros(40) || !accB.Payment(moved) {
		t.Errorf("b after the move: balance %d, paid %d", accB.Balance, accB.Paid)
	}
	err := tx(t, conn, func(q *labdb.Queries) error {
		_, err := labdb.MovePayment(ctx, q, a, b, p.EntryID, "2026-04-04", "", "board")
		return err
	})
	if !errors.Is(err, labdb.ErrNothingLeft) {
		t.Errorf("moving it twice: %v", err)
	}
}

// A payment that paid an invoice, given back or moved, leaves that invoice
// open again rather than paid while the member owes beside it.
func TestTakingBackAPaymentReopensTheInvoiceItPaid(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	a, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 0))
	b, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 0))
	inv, err := labdb.CreateInvoice(ctx, conn, labdb.NewInvoice{
		MemberID: a, IssuedOn: "2026-02-01", DueOn: "2026-02-15",
		Items: []labdb.InvoiceItem{{Description: "Arduino class", Amount: money.Euros(30)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 40 in: 30 pays the invoice, 10 is credit.
	p := pay(t, conn, labdb.Payment{Amount: money.Euros(40), MemberID: a, InvoiceID: inv, Date: "2026-02-03"})
	if open := invoicesOf(t, conn, a)[0].Open; open != 0 {
		t.Fatalf("open on the invoice once paid: %d", open)
	}
	// Refunding 20 gives back the 10 of credit first, then 10 of the invoice.
	if err := tx(t, conn, func(q *labdb.Queries) error {
		_, err := labdb.RefundPayment(ctx, q, a, p.EntryID, money.Euros(20), "2026-02-04", "", "board")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	acc := account(t, conn, a)
	if open := invoicesOf(t, conn, a)[0].Open; open != money.Euros(10) || acc.Balance != money.Euros(-10) || acc.Allocated.Unused != 0 {
		t.Errorf("after refunding 20: open on the invoice %d, balance %d, unused %d; want 10, -10, 0", open, acc.Balance, acc.Allocated.Unused)
	}
	// Moving the 20 left of it reopens the whole invoice.
	if err := tx(t, conn, func(q *labdb.Queries) error {
		_, err := labdb.MovePayment(ctx, q, a, b, p.EntryID, "2026-02-05", "", "board")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	acc = account(t, conn, a)
	if open := invoicesOf(t, conn, a)[0].Open; open != money.Euros(30) || acc.Balance != money.Euros(-30) || len(acc.Allocated.Open) != 1 {
		t.Errorf("after the move: open on the invoice %d, balance %d, open %+v; want 30, -30 and only the invoice", open, acc.Balance, acc.Allocated.Open)
	}
	if accB := account(t, conn, b); accB.Balance != money.Euros(20) || accB.Paid != money.Euros(20) {
		t.Errorf("b after the move: balance %d, paid %d", accB.Balance, accB.Paid)
	}
}

func TestWhatIsOpenOnAnInvoiceCanBeWrittenOff(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	inv, err := labdb.CreateInvoice(ctx, conn, labdb.NewInvoice{
		MemberID: id, IssuedOn: "2026-02-01", DueOn: "2026-02-15",
		Items: []labdb.InvoiceItem{{Description: "Arduino class", Amount: money.Euros(30)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pay(t, conn, labdb.Payment{Amount: money.Euros(10), MemberID: id, InvoiceID: inv, Date: "2026-02-03"})
	var entry int64
	var amount money.Cents
	if err := tx(t, conn, func(q *labdb.Queries) (err error) {
		entry, amount, err = labdb.OnInvoice(ctx, q, id, inv, labdb.IntentWriteOff, "2026-03-01", "", "board")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if m, role := posting(t, conn, entry); amount != money.Euros(20) || m != money.Euros(20) || role != ledger.CreditLosses {
		t.Errorf("wrote off %d: %d against %s", amount, m, role)
	}
	if open := invoicesOf(t, conn, id)[0].Open; open != 0 {
		t.Errorf("still open on the invoice: %d", open)
	}
	if acc := account(t, conn, id); acc.Charged != money.Euros(10) || acc.Paid != money.Euros(10) {
		t.Errorf("after writing off the rest of the invoice: charged %d, paid %d; want 10 and 10", acc.Charged, acc.Paid)
	}
	err = tx(t, conn, func(q *labdb.Queries) error {
		_, _, err := labdb.OnInvoice(ctx, q, id, inv, labdb.IntentCancel, "2026-03-01", "", "board")
		return err
	})
	if !errors.Is(err, labdb.ErrNothingOwed) {
		t.Errorf("cancelling a settled invoice: %v", err)
	}
}

func TestAMatchRecordsWhichPaymentItTookFromSuspense(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	res := pay(t, conn, labdb.Payment{Amount: money.Euros(20), Reference: "nonsense"})
	var match int64
	if err := tx(t, conn, func(q *labdb.Queries) (err error) {
		match, err = labdb.MatchSuspense(ctx, q, res.EntryID, id, 0, "2026-02-05", "board")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e, _ := labdb.New(conn).GetEntry(ctx, match)
	if e.RelatesToID.Int64 != res.EntryID {
		t.Errorf("the match relates to %d, want %d", e.RelatesToID.Int64, res.EntryID)
	}
	if m, role := posting(t, conn, match); m != money.Euros(20) || role != ledger.Suspense {
		t.Errorf("match posted %d against %s", m, role)
	}
	err := tx(t, conn, func(q *labdb.Queries) error {
		_, err := labdb.MatchSuspense(ctx, q, res.EntryID, id, 0, "2026-02-05", "board")
		return err
	})
	if !errors.Is(err, labdb.ErrAlreadyMatched) {
		t.Errorf("matching twice: %v", err)
	}
}

func TestTheSummarySaysSinceWhenAndWhatIsNext(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id := owing(t, conn)
	_, rec, _ := labdb.RecurringOfMember(ctx, labdb.New(conn), id)

	s := account(t, conn, id).Summarise(rec, "2026-04-10", true)
	if s.Balance != money.Euros(-80) || s.UnpaidSince != "2026-01-01" || s.PaidThrough != "" ||
		s.NextFee != "2026-05-01" || s.NextFeeAmount != money.Euros(20) || s.NextFeeCovered {
		t.Errorf("owing: %+v", s)
	}
	pay(t, conn, labdb.Payment{Amount: money.Euros(40), MemberID: id, Date: "2026-04-03"})
	if s := account(t, conn, id).Summarise(rec, "2026-04-10", true); s.UnpaidSince != "2026-03-01" || s.PaidThrough != "2026-02-01" {
		t.Errorf("half paid: %+v", s)
	}
	// 80 more: April is paid, and 40 of credit pays May and June ahead.
	pay(t, conn, labdb.Payment{Amount: money.Euros(80), MemberID: id, Date: "2026-04-04"})
	s = account(t, conn, id).Summarise(rec, "2026-04-10", true)
	if s.Balance != money.Euros(40) || s.UnpaidSince != "" || s.PaidThrough != "2026-06-01" || !s.NextFeeCovered {
		t.Errorf("paid ahead: %+v", s)
	}
	if s := account(t, conn, id).Summarise(rec, "2026-04-10", false); s.NextFee != "" {
		t.Errorf("a member not being charged has a next fee: %+v", s)
	}
}
