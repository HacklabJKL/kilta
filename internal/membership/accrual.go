// Package membership holds the rules for charges and member status.
//
// Membership is a running balance, not prepaid time: charges are posted as
// they fall due, payments are credited as they arrive, and the balance is the
// sum. Negative means the member owes the lab.
//
// A member can have any number of recurring charges, each on its own schedule:
// a monthly membership, a yearly association fee, a locker every three months.
// Labs that think in prepaid time ("paid until") can still be shown it: it is
// how far the balance covers the charges ahead.
//
// # Why accrual is a pure function of the whole history
//
// The previous registry accrued forward from the date of the last ledger
// entry, which may be a payment rather than a charge. If charges were posted
// through June and the member paid in August, the next charge was September
// and July and August were never charged.
//
// PlanCharges never looks at the last entry. It works out every period that
// should have been charged, subtracts the ones already charged, and returns
// the difference. Running it twice does nothing; running it after six months
// posts the six missing months. The database also allows each period to be
// charged only once, so even two runs at once cannot duplicate.
package membership

import (
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Interval is a span during which someone is a member. EndedOn is nil while
// it is still open.
type Interval struct {
	StartedOn date.Date
	EndedOn   *date.Date
	// Why it ended: "unpaid", "resigned", or anything else for a pause.
	Reason string
}

// Contains reports whether the member was a member on day d.
func (iv Interval) Contains(d date.Date) bool {
	return iv.StartedOn <= d && (iv.EndedOn == nil || d <= *iv.EndedOn)
}

// Recurring is something charged again and again.
type Recurring struct {
	ID          int64
	Amount      money.Cents
	EveryMonths int
	// The first charge falls on StartsOn, the next EveryMonths months after
	// it, and so on, on the same day of the month where there is one.
	StartsOn date.Date
	// No charge falls after EndsOn. Nil while it runs.
	EndsOn *date.Date
}

// Periods lists the days this charge falls on, up to and including upTo.
func (r Recurring) Periods(upTo date.Date) []date.Date {
	var out []date.Date
	every := max(r.EveryMonths, 1)
	// The bound stops a runaway loop if someone passes the year 3000.
	for k := 0; k < 10_000; k++ {
		p := date.MonthsAfter(r.StartsOn, k*every)
		if p > upTo || (r.EndsOn != nil && p > *r.EndsOn) {
			break
		}
		out = append(out, p)
	}
	return out
}

// InForce reports whether the charge applies on day d.
func (r Recurring) InForce(d date.Date) bool {
	return r.StartsOn <= d && (r.EndsOn == nil || d <= *r.EndsOn)
}

// Key names one period of one recurring charge.
type Key struct {
	RecurringID int64
	Period      date.Date
}

// Charge is a charge to post. Amount is negative: it adds to what is owed.
type Charge struct {
	Key
	Amount money.Cents
}

// PlanCharges returns the charges that are due by upTo and not yet posted.
// A period is only charged if the member was a member on its day, so a
// pause stops every recurring charge and a return starts them again.
func PlanCharges(intervals []Interval, recurring []Recurring, upTo date.Date, alreadyCharged map[Key]bool) []Charge {
	var planned []Charge
	for _, r := range recurring {
		if r.Amount == 0 {
			continue
		}
		for _, p := range r.Periods(upTo) {
			key := Key{RecurringID: r.ID, Period: p}
			if alreadyCharged[key] || !memberOn(intervals, p) {
				continue
			}
			planned = append(planned, Charge{Key: key, Amount: -abs(r.Amount)})
		}
	}
	return planned
}

func memberOn(intervals []Interval, d date.Date) bool {
	for _, iv := range intervals {
		if iv.Contains(d) {
			return true
		}
	}
	return false
}

// MonthlyFee is what the member's recurring charges come to per month, for
// summaries: a yearly 120 counts as 10. It uses the charges in force on day d
// or, for someone whose charges have not started yet, the ones that start
// next.
func MonthlyFee(recurring []Recurring, d date.Date) money.Cents {
	var total money.Cents
	var next date.Date
	for _, r := range recurring {
		if r.InForce(d) {
			total += r.Amount / money.Cents(max(r.EveryMonths, 1))
		}
		if r.StartsOn > d && (next == "" || r.StartsOn < next) {
			next = r.StartsOn
		}
	}
	if total == 0 && next != "" {
		return MonthlyFee(recurring, next)
	}
	return total
}

// MonthsOwed is how many months of fees a debt amounts to, rounded up, so a
// debt of 95 at a fee of 10 is 10 months rather than 9. The old summary
// truncated, and understated every part month, including at the reminder
// threshold.
func MonthsOwed(balance, monthlyFee money.Cents) int {
	if monthlyFee == 0 || balance >= 0 {
		return 0
	}
	debt, fee := abs(balance), abs(monthlyFee)
	return int((debt + fee - 1) / fee)
}

func abs(c money.Cents) money.Cents {
	if c < 0 {
		return -c
	}
	return c
}
