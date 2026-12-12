package labdb_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/access"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/money"
)

// subscriptionsOf is a member's subscriptions, oldest first.
func subscriptionsOf(t *testing.T, conn *sql.DB, id int64) []labdb.SubscriptionDetail {
	t.Helper()
	subs, err := labdb.New(conn).SubscriptionsOfMember(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return subs
}

func refused(t *testing.T, what, want string, err error) {
	t.Helper()
	var invalid *labdb.Invalid
	if !errors.As(err, &invalid) && !errors.Is(err, labdb.ErrConflict) {
		t.Errorf("%s: got %v, want it refused", what, err)
		return
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("%s: got %q, want it to say %q", what, err, want)
	}
}

// A price rise is one change to the plan, and every subscriber pays it from
// its day; what was charged before stays.
func TestAPriceRiseReachesEverySubscriberFromItsDay(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	a, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	b, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	planID := subscriptionsOf(t, conn, a)[0].PlanID
	labdb.AccrueAll(ctx, conn, "2026-03-01", "test", false) // February and March at 20

	refused(t, "a price from a day already charged", "2026-03-02 at the earliest",
		labdb.AddPlanPrice(ctx, conn, planID, labdb.NewPrice{From: "2026-03-01", Amount: money.Euros(25)}, "board"))
	if err := labdb.AddPlanPrice(ctx, conn, planID, labdb.NewPrice{From: "2026-04-01", Amount: money.Euros(25)}, "board"); err != nil {
		t.Fatal(err)
	}
	labdb.AccrueAll(ctx, conn, "2026-05-01", "test", false)
	for _, id := range []int64{a, b} {
		if got := balance(t, conn, id); got != money.Euros(-20-20-25-25) {
			t.Errorf("member %d: balance %d", id, got)
		}
	}
	history, _ := labdb.New(conn).PlanHistory(ctx, planID)
	if len(history) != 2 || history[1].Action != "price" || history[1].Actor != "board" {
		t.Errorf("plan history = %+v", history)
	}
	// A price someone was charged at stays; the plan's only price stays.
	prices, _ := labdb.New(conn).PricesOfPlan(ctx, planID)
	refused(t, "removing a price charged at", "posted at this price",
		labdb.RemovePlanPrice(ctx, conn, planID, prices[1].ID, "board"))
}

// Switching from the membership to the supporter membership keeps what was
// charged, ends the old plan the day before the first period not charged,
// and starts the new one that day, so nothing is charged twice.
func TestSwitchingPlansChargesOncePerPeriod(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	basic := plan(t, conn, labdb.NewPlan{Name: "Jäsen", Price: money.Euros(10), ExclusiveGroup: "Jäsenyys", Capabilities: []string{"door.unlock"}})
	supporter := plan(t, conn, labdb.NewPlan{Name: "Kannattaja", Price: money.Euros(30), ExclusiveGroup: "Jäsenyys", Capabilities: []string{"door.unlock"}})
	id, _ := labdb.AddMember(ctx, conn, labdb.NewMember{
		FirstNames: "Vaihtaja", JoinedOn: day("2026-01-15"),
		Subscriptions: []labdb.NewSubscription{{PlanID: basic, StartsOn: "2026-02-01"}},
	})
	labdb.Accrue(ctx, conn, id, "2026-04-01", "test") // February to April

	q := labdb.New(conn)
	if _, err := labdb.Subscribe(ctx, q, id, labdb.NewSubscription{PlanID: supporter, StartsOn: "2026-05-01"}); err == nil ||
		!strings.Contains(err.Error(), "from that group") {
		t.Errorf("both plans of a group: %v", err)
	}
	sub := subscriptionsOf(t, conn, id)[0].ID
	var res labdb.SwitchResult
	change(t, conn, id, "switch_plan", func(q *labdb.Queries) (bool, error) {
		var err error
		res, err = labdb.SwitchPlan(ctx, q, id, sub, supporter, "2026-03-15", "")
		return res.Changed, err
	})
	if res.StartsOn != "2026-05-01" || res.Removed {
		t.Fatalf("switch = %+v", res)
	}
	subs := subscriptionsOf(t, conn, id)
	if len(subs) != 2 || *subs[0].EndsOn != "2026-04-30" || subs[1].StartsOn != "2026-05-01" || subs[1].PlanID != supporter {
		t.Fatalf("subscriptions = %+v", subs)
	}
	labdb.Accrue(ctx, conn, id, "2026-06-01", "test")
	if got := balance(t, conn, id); got != money.Euros(-3*10-2*30) {
		t.Errorf("balance = %d", got)
	}
}

// A subscription ends on its last day by default the last one already paid
// for; it cannot end before a period already charged; one never charged is
// removed outright.
func TestEndingASubscription(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	id, _ := labdb.AddMember(ctx, conn, jyvaskyla(t, conn, "2026-01-15", 20))
	labdb.Accrue(ctx, conn, id, "2026-03-01", "test")
	sub := subscriptionsOf(t, conn, id)[0].ID
	q := labdb.New(conn)

	if _, err := labdb.EndSubscription(ctx, q, id, sub, ref(date.Date("2026-02-15")), "2026-03-10"); err == nil {
		t.Error("ended before a period already charged")
	}
	res, err := labdb.EndSubscription(ctx, q, id, sub, nil, "2026-03-10")
	if err != nil || res.EndsOn != "2026-03-31" {
		t.Fatalf("end by default = %+v, %v", res, err)
	}
	labdb.Accrue(ctx, conn, id, "2026-06-01", "test")
	if got := balance(t, conn, id); got != money.Euros(-40) {
		t.Errorf("charged after the end: balance %d", got)
	}

	later, err := labdb.Subscribe(ctx, q, id, labdb.NewSubscription{PlanID: monthlyPlan(t, conn, 20), StartsOn: "2026-09-01"})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := labdb.EndSubscription(ctx, q, id, later, nil, "2026-06-10"); err != nil || !res.Removed {
		t.Errorf("a subscription never charged: %+v, %v", res, err)
	}
}

// A student pays the reduced price while on the reduced rate, and the full
// price comes back by itself when it ends.
func TestAReducedRateEndsOnItsOwn(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	half := money.Euros(5)
	p := plan(t, conn, labdb.NewPlan{Name: "Jäsenmaksu", Price: money.Euros(10), ReducedPrice: &half})
	id, _ := labdb.AddMember(ctx, conn, labdb.NewMember{
		FirstNames: "Opiskelija", JoinedOn: day("2026-01-15"),
		Subscriptions: []labdb.NewSubscription{{PlanID: p, StartsOn: "2026-02-01"}},
	})
	q := labdb.New(conn)
	if _, err := labdb.SetReducedRate(ctx, q, id, "2026-01-15", ref(date.Date("2026-03-31")), "opiskelija"); err != nil {
		t.Fatal(err)
	}
	if _, err := labdb.SetReducedRate(ctx, q, id, "2026-03-01", nil, ""); err == nil {
		t.Error("two reduced rates at once")
	}
	labdb.Accrue(ctx, conn, id, "2026-05-01", "test")
	if got := balance(t, conn, id); got != money.Euros(-5-5-10-10) {
		t.Errorf("balance = %d", got)
	}
	fees, _ := labdb.MonthlyFeeByMember(ctx, q, "2026-02-10")
	if fees[id] != half {
		t.Errorf("monthly fee on the reduced rate = %d", fees[id])
	}
}

// Door access follows the plan: it starts with the subscription and ends
// with it, without anyone granting or revoking it by hand.
func TestAPlanOpensTheDoorWhileItRuns(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	door := plan(t, conn, labdb.NewPlan{Name: "Kulkuoikeus", Price: money.Euros(25), Capabilities: []string{access.DoorUnlock}})
	id, _ := labdb.AddMember(ctx, conn, labdb.NewMember{
		FirstNames: "Ovi", JoinedOn: day("2026-01-15"),
		Subscriptions: []labdb.NewSubscription{{PlanID: door, StartsOn: "2026-02-01", EndsOn: ref(date.Date("2026-06-30"))}},
	})
	if err := labdb.AddCredential(ctx, conn, id, labdb.NewCredential{Kind: "ssh", Value: sshKey, Taken: access.Kinds}, labdb.Change{Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	value, _, _ := access.Credential("ssh", sshKey)
	for day, want := range map[date.Date]access.Reason{
		"2026-01-20": access.CapabilityNotGranted, // a member, but the plan has not started
		"2026-02-01": access.OK,
		"2026-06-30": access.OK,
		"2026-07-01": access.CapabilityNotGranted,
	} {
		d, err := labdb.CheckAccess(ctx, labdb.New(conn), "ssh", value, access.DoorUnlock, day)
		if err != nil {
			t.Fatal(err)
		}
		if d.Reason != want {
			t.Errorf("%s: %s, want %s", day, d.Reason, want)
		}
	}
	grants, _ := labdb.MemberGrants(ctx, labdb.New(conn), id)
	if len(grants) != 1 || grants[0].Plan != "Kulkuoikeus" || grants[0].ID != 0 || *grants[0].RevokedOn != "2026-07-01" {
		t.Errorf("grants = %+v", grants)
	}
}

// What the plans refuse, so a page cannot get it wrong.
func TestPlansRefuseWhatWouldGoUnnoticed(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	locker := plan(t, conn, labdb.NewPlan{Name: "Kaappi", Price: money.Euros(5)})
	basic := plan(t, conn, labdb.NewPlan{Name: "Jäsen", Price: money.Euros(10), ExclusiveGroup: "Jäsenyys"})
	id, _ := labdb.AddMember(ctx, conn, labdb.NewMember{FirstNames: "Kokeilija", JoinedOn: day("2026-01-15")})
	q := labdb.New(conn)

	_, err := labdb.CreatePlan(ctx, conn, labdb.NewPlan{Name: "Kaappi", Price: 1}, "board")
	refused(t, "two plans of one name", "already a plan called Kaappi", err)
	over := money.Euros(20)
	_, err = labdb.CreatePlan(ctx, conn, labdb.NewPlan{Name: "Kallis", Price: money.Euros(10), ReducedPrice: &over}, "board")
	refused(t, "a reduced price above the full one", "between zero and the full price", err)
	_, err = labdb.CreatePlan(ctx, conn, labdb.NewPlan{Name: "Outo", Capabilities: []string{"Door Unlock"}}, "board")
	refused(t, "a capability that is not one", "lower-case words", err)

	// Two lockers are two subscriptions to a plan without a group.
	for range 2 {
		if _, err := labdb.Subscribe(ctx, q, id, labdb.NewSubscription{PlanID: locker, StartsOn: "2026-02-01"}); err != nil {
			t.Fatal(err)
		}
	}
	group := "Kaapit"
	_, err = labdb.UpdatePlan(ctx, conn, locker, labdb.PlanPatch{ExclusiveGroup: &group}, "board")
	refused(t, "a group someone holds two of", "overlapping plans", err)

	archived := true
	if _, err := labdb.UpdatePlan(ctx, conn, basic, labdb.PlanPatch{Archived: &archived}, "board"); err != nil {
		t.Fatal(err)
	}
	_, err = labdb.Subscribe(ctx, q, id, labdb.NewSubscription{PlanID: basic, StartsOn: "2026-02-01"})
	refused(t, "an archived plan", "archived", err)

	if _, err := conn.ExecContext(ctx, `UPDATE plan SET every_months = 12 WHERE id = ?`, basic); err == nil {
		t.Error("changed how often a plan charges")
	}
	if _, err := conn.ExecContext(ctx, `UPDATE plan_price SET amount_cents = 1 WHERE plan_id = ?`, basic); err == nil {
		t.Error("edited a price")
	}
	if _, err := conn.ExecContext(ctx, `UPDATE subscription SET plan_id = ? WHERE plan_id = ?`, basic, locker); err == nil {
		t.Error("moved a subscription to another plan")
	}
}
