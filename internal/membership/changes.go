package membership

import (
	"errors"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/date"
)

// Why an interval ended, by the status it leaves the member in. StatusOf
// reads them back.
const (
	ReasonJoined   = "joined"
	ReasonResumed  = "resumed"
	ReasonPaused   = "paused"
	ReasonUnpaid   = "unpaid"
	ReasonResigned = "resigned"
)

var endReason = map[Status]string{Paused: ReasonPaused, Unpaid: ReasonUnpaid, Former: ReasonResigned}

// StatusPlan says how to change a member's intervals to reach a status.
// At most one of Start and UpdateLatest is set; neither means nothing to do.
type StatusPlan struct {
	From, To Status
	// Open a new interval from On, for StartReason.
	Start       bool
	On          date.Date
	StartReason string
	// Change the latest interval: end it on EndOn (nil keeps the end it has)
	// for EndReason.
	UpdateLatest bool
	EndOn        *date.Date
	EndReason    string
}

// Changed reports whether the plan changes anything.
func (p StatusPlan) Changed() bool { return p.Start || p.UpdateLatest }

// PlanStatus works out how to move a member to status to on day on.
//
//   - Active opens an interval from on. An applicant joins, and a paused,
//     unpaid or former member returns, this way.
//   - Paused, Unpaid and Former end the open interval on on. A charge that
//     falls on that day is still charged. If the member is already not
//     active, only the reason changes (paused to former, say), and the end
//     date too if explicitDate.
//   - Applicant is refused: someone who has been a member cannot become an
//     applicant again.
//
// The rules are membership's (POST /api/members/:id/status).
func PlanStatus(intervals []Interval, to Status, on date.Date, explicitDate bool) (StatusPlan, error) {
	from := StatusOf(intervals)
	plan := StatusPlan{From: from, To: to}
	switch to {
	case Applicant:
		return plan, errors.New("a member cannot be made an applicant again")
	case Active, Paused, Unpaid, Former:
	default:
		return plan, fmt.Errorf("unknown status %q", to)
	}
	if from == to {
		return plan, nil
	}
	latest, ok := Latest(intervals)

	if to == Active {
		if ok {
			last := latest.StartedOn
			if latest.EndedOn != nil {
				last = *latest.EndedOn
			}
			if on < last {
				return plan, fmt.Errorf("the membership cannot resume on %s, before the previous one ended (%s)", on, last)
			}
		}
		plan.Start, plan.On, plan.StartReason = true, on, ReasonResumed
		if from == Applicant {
			plan.StartReason = ReasonJoined
		}
		return plan, nil
	}

	if !ok {
		return plan, fmt.Errorf("an applicant cannot be marked %s; make them active first, or leave them an applicant", to)
	}
	plan.UpdateLatest, plan.EndReason = true, endReason[to]
	if latest.EndedOn == nil || explicitDate {
		if on < latest.StartedOn {
			return plan, fmt.Errorf("the membership cannot end on %s, before it started (%s)", on, latest.StartedOn)
		}
		plan.EndOn = &on
	}
	return plan, nil
}

// Latest is the interval that started last.
func Latest(intervals []Interval) (Interval, bool) {
	if len(intervals) == 0 {
		return Interval{}, false
	}
	latest := intervals[0]
	for _, iv := range intervals[1:] {
		if iv.StartedOn >= latest.StartedOn {
			latest = iv
		}
	}
	return latest, true
}

// NextOnOrAfter is the first day the charge falls on that is on or after d,
// and false if it falls on none (it ends before).
func (r Recurring) NextOnOrAfter(d date.Date) (date.Date, bool) {
	every := max(r.EveryMonths, 1)
	for k := 0; k < 10_000; k++ {
		p := date.MonthsAfter(r.StartsOn, k*every)
		if r.EndsOn != nil && p > *r.EndsOn {
			break
		}
		if p >= d {
			return p, true
		}
	}
	return "", false
}

// FirstOfMonthOnOrAfter is d if it is the 1st, else the 1st of the next
// month: where a new monthly fee starts unless told otherwise.
func FirstOfMonthOnOrAfter(d date.Date) date.Date {
	if date.PeriodOf(d) == d {
		return d
	}
	return date.NextPeriod(d)
}
