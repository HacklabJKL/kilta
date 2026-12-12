// Package membership holds the rules for charges and member status.
//
// Membership is a running balance, not prepaid time: charges are posted as
// they fall due, payments are credited as they arrive, and the balance is the
// sum. Negative means the member owes the lab.
//
// A member can have any number of subscriptions to the lab's plans, each on
// its own schedule: a monthly membership, a yearly association fee, a locker
// every three months. A plan's price can change from a day on, and members on
// a reduced rate pay its reduced price, so what a period costs is worked out
// for its own day. Labs that think in prepaid time ("paid until") can still
// be shown it: it is how far the balance covers the charges ahead.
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

// Recurring is something charged again and again: a subscription to a plan.
type Recurring struct {
	ID          int64
	EveryMonths int
	// The first charge falls on StartsOn, the next EveryMonths months after
	// it, and so on, on the same day of the month where there is one.
	StartsOn date.Date
	// No charge falls after EndsOn. Nil while it runs.
	EndsOn *date.Date
	// The plan's prices, oldest first.
	Prices []Price
	// When the member pays reduced prices.
	Reduced []Interval
}

// Price is what a plan costs from a day on. Reduced is nil when the plan has
// no reduced price, and members on a reduced rate pay Amount too.
type Price struct {
	From    date.Date
	Amount  money.Cents
	Reduced *money.Cents
}

// Fixed is a single price that has always applied.
func Fixed(amount money.Cents) []Price { return []Price{{Amount: amount}} }

// PriceOn is the price in force on day d: the latest from d or before, or
// the first one if d is before all of them. Zero if there are none.
func PriceOn(prices []Price, d date.Date) Price {
	if len(prices) == 0 {
		return Price{}
	}
	p := prices[0]
	for _, q := range prices[1:] {
		if q.From <= d {
			p = q
		}
	}
	return p
}

// AmountOn is what one period falling on day d costs.
func (r Recurring) AmountOn(d date.Date) money.Cents {
	p := PriceOn(r.Prices, d)
	if p.Reduced != nil && memberOn(r.Reduced, d) {
		return *p.Reduced
	}
	return p.Amount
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
// pause stops every recurring charge and a return starts them again. Each
// costs what its plan cost on its day; a period that costs nothing is not
// posted.
func PlanCharges(intervals []Interval, recurring []Recurring, upTo date.Date, alreadyCharged map[Key]bool) []Charge {
	var planned []Charge
	for _, r := range recurring {
		for _, p := range r.Periods(upTo) {
			key := Key{RecurringID: r.ID, Period: p}
			amount := r.AmountOn(p)
			if amount == 0 || alreadyCharged[key] || !memberOn(intervals, p) {
				continue
			}
			planned = append(planned, Charge{Key: key, Amount: -abs(amount)})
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
			total += r.AmountOn(d) / money.Cents(max(r.EveryMonths, 1))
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

func abs(c money.Cents) money.Cents {
	if c < 0 {
		return -c
	}
	return c
}
