package membership

import (
	"testing"

	"github.com/HacklabJKL/kilta/internal/date"
)

// apply carries out a plan the way labdb does, so a test can chain changes.
func apply(intervals []Interval, p StatusPlan) []Interval {
	out := append([]Interval(nil), intervals...)
	if p.Start {
		out = append(out, Interval{StartedOn: p.On, Reason: p.StartReason})
	}
	if p.UpdateLatest {
		i := len(out) - 1
		if p.EndOn != nil {
			out[i].EndedOn = p.EndOn
		}
		out[i].Reason = p.EndReason
	}
	return out
}

func mustPlan(t *testing.T, ivs []Interval, to Status, on date.Date, explicit bool) StatusPlan {
	t.Helper()
	p, err := PlanStatus(ivs, to, on, explicit)
	if err != nil {
		t.Fatalf("%s on %s: %v", to, on, err)
	}
	return p
}

func TestAnApplicantJoinsPausesResumesAndResigns(t *testing.T) {
	var ivs []Interval
	p := mustPlan(t, ivs, Active, "2026-01-15", true)
	if !p.Start || p.StartReason != ReasonJoined || p.From != Applicant {
		t.Fatalf("join: %+v", p)
	}
	ivs = apply(ivs, p)

	p = mustPlan(t, ivs, Paused, "2026-03-31", true)
	if !p.UpdateLatest || p.EndOn == nil || *p.EndOn != "2026-03-31" || p.EndReason != ReasonPaused {
		t.Fatalf("pause: %+v", p)
	}
	ivs = apply(ivs, p)
	if StatusOf(ivs) != Paused {
		t.Fatalf("after pausing: %s", StatusOf(ivs))
	}

	p = mustPlan(t, ivs, Active, "2026-06-01", true)
	if !p.Start || p.StartReason != ReasonResumed {
		t.Fatalf("resume: %+v", p)
	}
	ivs = apply(ivs, p)

	ivs = apply(ivs, mustPlan(t, ivs, Former, "2026-09-30", true))
	if StatusOf(ivs) != Former || *ivs[1].EndedOn != "2026-09-30" {
		t.Fatalf("after resigning: %+v", ivs)
	}
}

func TestChangingWhyAMembershipEndedKeepsItsEndDateUnlessGiven(t *testing.T) {
	ivs := []Interval{{StartedOn: "2026-01-01", EndedOn: ended("2026-03-31"), Reason: ReasonPaused}}
	p := mustPlan(t, ivs, Former, "2026-11-18", false)
	if !p.UpdateLatest || p.EndOn != nil || p.EndReason != ReasonResigned {
		t.Errorf("without a date: %+v", p)
	}
	p = mustPlan(t, ivs, Unpaid, "2026-02-28", true)
	if p.EndOn == nil || *p.EndOn != "2026-02-28" || p.EndReason != ReasonUnpaid {
		t.Errorf("with a date: %+v", p)
	}
}

func TestTheSameStatusIsNoChange(t *testing.T) {
	if p := mustPlan(t, open("2026-01-01"), Active, "2026-05-01", true); p.Changed() {
		t.Errorf("active to active: %+v", p)
	}
}

func TestStatusChangesThatMakeNoSenseAreRefused(t *testing.T) {
	cases := []struct {
		name string
		ivs  []Interval
		to   Status
		on   date.Date
	}{
		{"back to applicant", open("2026-01-01"), Applicant, "2026-05-01"},
		{"pausing an applicant", nil, Paused, "2026-05-01"},
		{"ending before the start", open("2026-01-01"), Former, "2025-12-31"},
		{"resuming before the end", []Interval{{StartedOn: "2026-01-01", EndedOn: ended("2026-03-31")}}, Active, "2026-03-01"},
		{"an unknown status", nil, Status("honorary"), "2026-05-01"},
	}
	for _, c := range cases {
		if _, err := PlanStatus(c.ivs, c.to, c.on, true); err == nil {
			t.Errorf("%s: allowed", c.name)
		}
	}
}

func TestNextOnOrAfterFollowsTheSchedule(t *testing.T) {
	r := monthly(1, 10, "2026-01-31")
	cases := map[date.Date]date.Date{
		"2026-01-01": "2026-01-31",
		"2026-01-31": "2026-01-31",
		"2026-02-01": "2026-02-28",
		"2026-03-15": "2026-03-31",
	}
	for d, want := range cases {
		if got, ok := r.NextOnOrAfter(d); !ok || got != want {
			t.Errorf("NextOnOrAfter(%s) = %s %v, want %s", d, got, ok, want)
		}
	}
	yearly := Recurring{EveryMonths: 12, StartsOn: "2026-01-01", EndsOn: ended("2027-06-30")}
	if got, ok := yearly.NextOnOrAfter("2026-02-01"); !ok || got != "2027-01-01" {
		t.Errorf("yearly: %s %v", got, ok)
	}
	if _, ok := yearly.NextOnOrAfter("2027-02-01"); ok {
		t.Error("a charge that has ended falls on no later day")
	}
}

func TestFirstOfMonthOnOrAfter(t *testing.T) {
	if got := FirstOfMonthOnOrAfter("2026-11-01"); got != "2026-11-01" {
		t.Error(got)
	}
	if got := FirstOfMonthOnOrAfter("2026-11-18"); got != "2026-12-01" {
		t.Error(got)
	}
}
