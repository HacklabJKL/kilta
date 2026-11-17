// Package date works with calendar dates and billing periods.
//
// A date is a plain "YYYY-MM-DD" in civil time, with no time zone. A membership
// month is a calendar fact, not an instant; routing it through UTC is how you
// end up charging someone on the 31st of the previous month.
//
// Dates are strings so they compare, sort and store as they read, which is
// also how SQLite holds them.
package date

import (
	"fmt"
	"time"
)

// Date is "YYYY-MM-DD".
type Date string

// Period is a billing month, written as its first day: "YYYY-MM-01".
type Period = Date

const layout = "2006-01-02"

// Parse checks that s is a real calendar date.
func Parse(s string) (Date, error) {
	t, err := time.Parse(layout, s)
	if err != nil {
		return "", fmt.Errorf("not an ISO date: %q", s)
	}
	return Date(t.Format(layout)), nil
}

// Must is Parse for constants and tests.
func Must(s string) Date {
	d, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return d
}

// Time is the date at midnight UTC, for formatting.
func (d Date) Time() time.Time {
	t, err := time.Parse(layout, string(d))
	if err != nil {
		panic(fmt.Sprintf("invalid date %q", string(d)))
	}
	return t
}

func of(t time.Time) Date { return Date(t.Format(layout)) }

// Today is the current day in a time zone. There is deliberately no version
// without one: the server's own zone is usually UTC, where a Finnish lab's
// first of the month starts two or three hours late. Use lab.Today.
func Today(loc *time.Location) Date { return On(time.Now(), loc) }

// On is the day an instant falls on in a time zone.
func On(t time.Time, loc *time.Location) Date {
	y, m, d := t.In(loc).Date()
	return of(time.Date(y, m, d, 0, 0, 0, 0, time.UTC))
}

// PeriodOf is the billing period the date falls in.
func PeriodOf(d Date) Period {
	t := d.Time()
	return of(time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC))
}

// NextPeriod is the period after the one the date falls in: when charging starts.
func NextPeriod(d Date) Period { return AddMonths(PeriodOf(d), 1) }

// AddMonths moves a period by whole months.
func AddMonths(p Period, n int) Period {
	t := PeriodOf(p).Time()
	return of(t.AddDate(0, n, 0))
}

// DaysAfter is the day n days later.
func DaysAfter(d Date, n int) Date { return of(d.Time().AddDate(0, 0, n)) }

// MonthsAfter is the same day n months later, or that month's last day when
// it is shorter: 31 January plus one month is 28 February. Always count from
// the original date rather than adding to the previous result, or the 31st
// drifts to the 28th for good.
func MonthsAfter(d Date, n int) Date {
	t := d.Time()
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	return of(first.AddDate(0, 0, min(t.Day(), last)-1))
}

// PeriodsBetween lists the periods from `from` to `to`, both included. It is
// empty when `from` is later.
func PeriodsBetween(from, to Date) []Period {
	var out []Period
	last := PeriodOf(to)
	// The bound stops a runaway loop if someone passes the year 3000.
	for p, i := PeriodOf(from), 0; p <= last && i < 10_000; p, i = AddMonths(p, 1), i+1 {
		out = append(out, p)
	}
	return out
}
