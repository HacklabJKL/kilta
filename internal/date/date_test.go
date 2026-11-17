package date

import (
	"slices"
	"testing"
	"time"
)

func TestParseRejectsImpossibleDates(t *testing.T) {
	for _, s := range []string{"2026-02-30", "2026-13-01", "26-01-01", "2026-1-1", ""} {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) should fail", s)
		}
	}
	if _, err := Parse("2024-02-29"); err != nil {
		t.Errorf("leap day: %v", err)
	}
}

func TestMonthsAfterKeepsTheDayWhereItCan(t *testing.T) {
	cases := []struct {
		from Date
		n    int
		want Date
	}{
		{"2026-01-15", 1, "2026-02-15"},
		{"2026-01-31", 1, "2026-02-28"},
		{"2024-01-31", 1, "2024-02-29"},
		{"2026-01-31", 2, "2026-03-31"}, // counted from the 31st, so no drift
		{"2026-03-01", 12, "2027-03-01"},
		{"2026-03-31", -1, "2026-02-28"},
	}
	for _, c := range cases {
		if got := MonthsAfter(c.from, c.n); got != c.want {
			t.Errorf("MonthsAfter(%s, %d) = %s, want %s", c.from, c.n, got, c.want)
		}
	}
}

func TestTheDayDependsOnTheTimeZone(t *testing.T) {
	helsinki, err := time.LoadLocation("Europe/Helsinki")
	if err != nil {
		t.Fatal(err)
	}
	// 22:30 UTC on 31 October is already 1 November in Finland, so a charge
	// run then must charge November.
	instant := time.Date(2026, 10, 31, 22, 30, 0, 0, time.UTC)
	if got := On(instant, time.UTC); got != "2026-10-31" {
		t.Errorf("UTC: %s", got)
	}
	if got := On(instant, helsinki); got != "2026-11-01" {
		t.Errorf("Helsinki: %s", got)
	}
}

func TestDatabaseRoundTripChecksTheDate(t *testing.T) {
	var d Date
	if err := d.Scan("2026-01-15"); err != nil || d != "2026-01-15" {
		t.Errorf("Scan = %q, %v", d, err)
	}
	if err := d.Scan("2026-02-30"); err == nil {
		t.Error("an impossible date should not scan")
	}
	if _, err := Date("15.1.2026").Value(); err == nil {
		t.Error("a malformed date should not be written")
	}
}

func TestPeriods(t *testing.T) {
	if got := PeriodOf("2026-03-31"); got != "2026-03-01" {
		t.Errorf("PeriodOf = %s", got)
	}
	if got := NextPeriod("2025-12-15"); got != "2026-01-01" {
		t.Errorf("NextPeriod across a year = %s", got)
	}
	if got := AddMonths("2026-01-01", -1); got != "2025-12-01" {
		t.Errorf("AddMonths backwards = %s", got)
	}
	got := PeriodsBetween("2025-11-10", "2026-02-01")
	want := []Period{"2025-11-01", "2025-12-01", "2026-01-01", "2026-02-01"}
	if !slices.Equal(got, want) {
		t.Errorf("PeriodsBetween = %v", got)
	}
	if got := PeriodsBetween("2026-03-01", "2026-01-01"); len(got) != 0 {
		t.Errorf("reversed range = %v", got)
	}
}
