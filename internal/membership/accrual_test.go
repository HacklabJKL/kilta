package membership

import (
	"slices"
	"testing"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/money"
)

func open(started date.Date) []Interval { return []Interval{{StartedOn: started}} }

func ended(d date.Date) *date.Date { return &d }

// monthly is a monthly charge from a day; Jyväskylä's membership is ten euros
// from the 1st of the month after joining.
func monthly(id int64, euros int64, from date.Date) Recurring {
	return Recurring{ID: id, Amount: money.Euros(euros), EveryMonths: 1, StartsOn: from}
}

func periods(charges []Charge) []date.Date {
	out := make([]date.Date, len(charges))
	for i, c := range charges {
		out[i] = c.Period
	}
	return out
}

func charged(id int64, ps ...date.Date) map[Key]bool {
	m := map[Key]bool{}
	for _, p := range ps {
		m[Key{RecurringID: id, Period: p}] = true
	}
	return m
}

func assertPeriods(t *testing.T, got []Charge, want ...date.Date) {
	t.Helper()
	if !slices.Equal(periods(got), want) {
		t.Errorf("periods = %v, want %v", periods(got), want)
	}
}

func TestAMonthlyChargeFallsOnItsDay(t *testing.T) {
	got := PlanCharges(open("2026-01-15"), []Recurring{monthly(1, 10, "2026-02-01")}, "2026-04-01", nil)
	assertPeriods(t, got, "2026-02-01", "2026-03-01", "2026-04-01")
	if got[0].Amount != -1000 {
		t.Errorf("a charge should be negative, got %d", got[0].Amount)
	}
}

// REGRESSION: the old script accrued forward from the last ledger entry, so a
// payment made during a gap in running it lost the months in between for good.
func TestAGapInRunningAccrualRecoversEveryMissedMonth(t *testing.T) {
	got := PlanCharges(open("2025-11-20"), []Recurring{monthly(1, 10, "2025-12-01")}, "2026-08-01",
		charged(1, "2025-12-01", "2026-01-01", "2026-02-01", "2026-03-01", "2026-04-01", "2026-05-01", "2026-06-01"))
	assertPeriods(t, got, "2026-07-01", "2026-08-01")
}

func TestAccrualIsIdempotent(t *testing.T) {
	r := []Recurring{monthly(1, 10, "2026-02-01")}
	first := PlanCharges(open("2026-01-15"), r, "2026-04-01", nil)
	done := map[Key]bool{}
	for _, c := range first {
		done[c.Key] = true
	}
	if second := PlanCharges(open("2026-01-15"), r, "2026-04-01", done); len(second) != 0 {
		t.Errorf("second run planned %v", second)
	}
}

func TestAPriceChangeIsANewChargeAndOnlyAppliesForward(t *testing.T) {
	old := monthly(1, 10, "2026-01-01")
	old.EndsOn = ended("2026-02-28")
	got := PlanCharges(open("2025-12-10"), []Recurring{old, monthly(2, 20, "2026-03-01")}, "2026-04-01", nil)
	want := []Charge{
		{Key{1, "2026-01-01"}, -1000}, {Key{1, "2026-02-01"}, -1000},
		{Key{2, "2026-03-01"}, -2000}, {Key{2, "2026-04-01"}, -2000},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAPauseStopsChargesAndReturningRestartsThem(t *testing.T) {
	intervals := []Interval{
		{StartedOn: "2025-10-05", EndedOn: ended("2026-02-20")},
		{StartedOn: "2026-06-10"},
	}
	got := PlanCharges(intervals, []Recurring{monthly(1, 10, "2025-11-01")}, "2026-08-01", nil)
	// Charged through February (a member on 1 February), nothing March to
	// June (not a member on 1 June), then from July.
	assertPeriods(t, got, "2025-11-01", "2025-12-01", "2026-01-01", "2026-02-01", "2026-07-01", "2026-08-01")
}

// Tampere-style: a yearly association fee and monthly access, both charged
// in January. One charge per member per month would have refused this.
func TestTwoChargesCanFallInTheSameMonth(t *testing.T) {
	yearly := Recurring{ID: 1, Amount: money.Euros(20), EveryMonths: 12, StartsOn: "2026-01-01"}
	access := monthly(2, 30, "2026-01-01")
	got := PlanCharges(open("2025-12-15"), []Recurring{yearly, access}, "2027-01-01", nil)
	var yearlyCount, accessCount int
	for _, c := range got {
		if c.RecurringID == 1 {
			yearlyCount++
		} else {
			accessCount++
		}
	}
	if yearlyCount != 2 || accessCount != 13 {
		t.Errorf("yearly %d (want 2), access %d (want 13)", yearlyCount, accessCount)
	}
}

// Mulysa-style: charged on the anniversary of joining, not on the 1st.
func TestAnniversaryChargesKeepTheirDay(t *testing.T) {
	got := PlanCharges(open("2026-01-31"), []Recurring{monthly(1, 10, "2026-01-31")}, "2026-04-30", nil)
	assertPeriods(t, got, "2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30")
}

func TestNothingIsChargedAfterTheEndOrForFree(t *testing.T) {
	r := monthly(1, 10, "2026-01-01")
	r.EndsOn = ended("2026-02-15")
	free := monthly(2, 0, "2026-01-01")
	got := PlanCharges(open("2025-12-01"), []Recurring{r, free}, "2026-06-01", nil)
	assertPeriods(t, got, "2026-01-01", "2026-02-01")
}

func TestApplicantsAreNotCharged(t *testing.T) {
	if got := PlanCharges(nil, []Recurring{monthly(1, 10, "2026-01-01")}, "2026-06-01", nil); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestMonthlyFee(t *testing.T) {
	yearly := Recurring{ID: 1, Amount: money.Euros(120), EveryMonths: 12, StartsOn: "2026-01-01"}
	access := monthly(2, 30, "2026-01-01")
	if got := MonthlyFee([]Recurring{yearly, access}, "2026-05-10"); got != money.Euros(40) {
		t.Errorf("yearly 120 + monthly 30 = %d a month, want 4000", got)
	}
	// Someone who joined this month and is first charged next month.
	if got := MonthlyFee([]Recurring{monthly(1, 20, "2026-06-01")}, "2026-05-10"); got != money.Euros(20) {
		t.Errorf("upcoming fee = %d", got)
	}
	// A raise next month does not count twice.
	old := monthly(1, 10, "2026-01-01")
	old.EndsOn = ended("2026-05-31")
	if got := MonthlyFee([]Recurring{old, monthly(2, 20, "2026-06-01")}, "2026-05-10"); got != money.Euros(10) {
		t.Errorf("fee before a raise = %d", got)
	}
}

func TestMonthsOwedRoundsUp(t *testing.T) {
	cases := []struct {
		balance, fee money.Cents
		want         int
	}{
		{money.Euros(-95), money.Euros(10), 10},
		{money.Euros(-90), money.Euros(10), 9},
		{0, money.Euros(10), 0},
		{money.Euros(50), money.Euros(10), 0},
		{money.Euros(-50), 0, 0},
	}
	for _, c := range cases {
		if got := MonthsOwed(c.balance, c.fee); got != c.want {
			t.Errorf("MonthsOwed(%d, %d) = %d, want %d", c.balance, c.fee, got, c.want)
		}
	}
}

func TestStatusOf(t *testing.T) {
	cases := []struct {
		name      string
		intervals []Interval
		want      Status
	}{
		{"no intervals", nil, Applicant},
		{"open interval", open("2026-01-01"), Active},
		{"paused", []Interval{{StartedOn: "2025-01-01", EndedOn: ended("2025-06-01"), Reason: "paused"}}, Paused},
		{"latest decides", []Interval{
			{StartedOn: "2025-07-01", EndedOn: ended("2025-09-01"), Reason: "resigned"},
			{StartedOn: "2025-01-01", EndedOn: ended("2025-06-01"), Reason: "unpaid"},
		}, Former},
	}
	for _, c := range cases {
		if got := StatusOf(c.intervals); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
