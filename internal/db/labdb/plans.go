package labdb

// Plans, subscriptions and reduced rates.
//
// A plan is what a lab charges for again and again, defined once: its name,
// how often it is charged, its price from a day on (and a reduced price for
// members on a reduced rate), and the capabilities it grants. A member's
// subscription to a plan says only who, from when and until when, so a price
// rise is one change and door access follows what a member pays for.
//
// Many rules are the schema's own (see the migration): every_months and a
// subscription's plan are fixed, prices are never edited, and a member holds
// at most one plan of an exclusive group at a time. The functions here check
// what a person would get wrong first and explain it; the triggers are there
// for what gets past them.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/HacklabJKL/kilta/internal/access"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
)

// ------------------------------------------------------------------- plans

// NewPlan is a plan to create.
type NewPlan struct {
	Name        string
	EveryMonths int // 1 if zero
	// The first price, which applies from PriceFrom and, for anything dated
	// earlier, from the start.
	Price        money.Cents
	ReducedPrice *money.Cents
	PriceFrom    date.Date
	// The income account its charges are credited to; membership income if
	// zero.
	IncomeAccountID int64
	Invoiced        bool
	// Empty for a plan a member can hold alongside anything.
	ExclusiveGroup string
	Capabilities   []string
}

// PlanPatch changes a plan. A nil field is left as it is. How often a plan
// is charged never changes, and prices change with AddPlanPrice.
type PlanPatch struct {
	Name            *string
	IncomeAccountID *int64
	Invoiced        *bool
	// A pointer to "" takes the plan out of its group.
	ExclusiveGroup *string
	Archived       *bool
	// The whole set: capabilities left out are taken away.
	Capabilities *[]string
}

// NewPrice is a plan's price from a day on.
type NewPrice struct {
	From    date.Date
	Amount  money.Cents
	Reduced *money.Cents
}

// PlanView is a plan with its prices, capabilities and how many members hold
// it today.
type PlanView struct {
	Plan
	Prices       []PlanPrice
	Capabilities []string
	Subscribers  int64
}

// PriceOn is the plan's price on day d (see membership.PriceOn).
func (p PlanView) PriceOn(d date.Date) membership.Price {
	return membership.PriceOn(domainPrices(p.Prices), d)
}

// CreatePlan adds a plan with its first price and records who did.
func CreatePlan(ctx context.Context, db *sql.DB, p NewPlan, actor string) (int64, error) {
	p.Name, p.ExclusiveGroup = strings.TrimSpace(p.Name), strings.TrimSpace(p.ExclusiveGroup)
	if p.Name == "" {
		return 0, invalid("a plan needs a name")
	}
	if p.EveryMonths == 0 {
		p.EveryMonths = 1
	}
	if p.EveryMonths < 1 || p.EveryMonths > 120 {
		return 0, invalid("a plan is charged every 1 to 120 months")
	}
	if err := checkPrice(p.Price, p.ReducedPrice); err != nil {
		return 0, err
	}
	caps, err := capabilities(p.Capabilities)
	if err != nil {
		return 0, err
	}
	var id int64
	err = planWrite(ctx, db, func(q *Queries) (int64, string, any, error) {
		if _, err := q.PlanByName(ctx, p.Name); err == nil {
			return 0, "", nil, fmt.Errorf("%w: there is already a plan called %s", ErrConflict, p.Name)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, "", nil, err
		}
		income, err := incomeAccount(ctx, q, p.IncomeAccountID)
		if err != nil {
			return 0, "", nil, err
		}
		id, err = q.CreatePlan(ctx, CreatePlanParams{
			Name: p.Name, EveryMonths: int64(p.EveryMonths), IncomeAccountID: income,
			Invoiced: flag(p.Invoiced), ExclusiveGroup: optional(p.ExclusiveGroup),
		})
		if err != nil {
			return 0, "", nil, err
		}
		if _, err := q.AddPlanPrice(ctx, AddPlanPriceParams{
			PlanID: id, EffectiveFrom: p.PriceFrom, AmountCents: p.Price, ReducedAmountCents: p.ReducedPrice,
		}); err != nil {
			return 0, "", nil, err
		}
		for _, c := range caps {
			if err := q.AddPlanCapability(ctx, AddPlanCapabilityParams{PlanID: id, Capability: c}); err != nil {
				return 0, "", nil, err
			}
		}
		p.Capabilities = caps
		return id, "create", p, nil
	}, actor)
	return id, err
}

// UpdatePlan changes a plan's name, account, invoicing, group, whether it
// is archived and what it grants. It reports whether anything changed.
func UpdatePlan(ctx context.Context, db *sql.DB, id int64, patch PlanPatch, actor string) (bool, error) {
	changed := false
	err := planWrite(ctx, db, func(q *Queries) (int64, string, any, error) {
		p, err := loadPlan(ctx, q, id)
		if err != nil {
			return 0, "", nil, err
		}
		next := UpdatePlanParams{
			Name: p.Name, IncomeAccountID: p.IncomeAccountID, Invoiced: p.Invoiced,
			ExclusiveGroup: p.ExclusiveGroup, Archived: p.Archived, ID: id,
		}
		detail := map[string]any{}
		if patch.Name != nil {
			name := strings.TrimSpace(*patch.Name)
			if name == "" {
				return 0, "", nil, invalid("a plan needs a name")
			}
			if name != p.Name {
				if _, err := q.PlanByName(ctx, name); err == nil {
					return 0, "", nil, fmt.Errorf("%w: there is already a plan called %s", ErrConflict, name)
				}
				next.Name, detail["name"] = name, name
			}
		}
		if patch.IncomeAccountID != nil && *patch.IncomeAccountID != p.IncomeAccountID {
			income, err := incomeAccount(ctx, q, *patch.IncomeAccountID)
			if err != nil {
				return 0, "", nil, err
			}
			next.IncomeAccountID, detail["incomeAccountId"] = income, income
		}
		if patch.Invoiced != nil && flag(*patch.Invoiced) != p.Invoiced {
			next.Invoiced, detail["invoiced"] = flag(*patch.Invoiced), *patch.Invoiced
		}
		if patch.ExclusiveGroup != nil {
			if g := optional(strings.TrimSpace(*patch.ExclusiveGroup)); g != p.ExclusiveGroup {
				next.ExclusiveGroup, detail["exclusiveGroup"] = g, g.String
			}
		}
		if patch.Archived != nil && flag(*patch.Archived) != p.Archived {
			next.Archived, detail["archived"] = flag(*patch.Archived), *patch.Archived
		}
		if len(detail) > 0 {
			if err := q.UpdatePlan(ctx, next); err != nil {
				return 0, "", nil, fromTrigger(err)
			}
		}
		if patch.Capabilities != nil {
			want, err := capabilities(*patch.Capabilities)
			if err != nil {
				return 0, "", nil, err
			}
			have, err := q.CapabilitiesOfPlan(ctx, id)
			if err != nil {
				return 0, "", nil, err
			}
			if !slices.Equal(want, have) {
				for _, c := range have {
					if !slices.Contains(want, c) {
						if err := q.RemovePlanCapability(ctx, RemovePlanCapabilityParams{PlanID: id, Capability: c}); err != nil {
							return 0, "", nil, err
						}
					}
				}
				for _, c := range want {
					if err := q.AddPlanCapability(ctx, AddPlanCapabilityParams{PlanID: id, Capability: c}); err != nil {
						return 0, "", nil, err
					}
				}
				detail["capabilities"] = want
			}
		}
		if len(detail) == 0 {
			return 0, "", nil, nil
		}
		changed = true
		return id, "update", detail, nil
	}, actor)
	return changed, err
}

// AddPlanPrice changes a plan's price from a day on. The day must be after
// every period already charged for the plan: a charge posted never changes,
// so a price from before it would apply to some periods and not others.
func AddPlanPrice(ctx context.Context, db *sql.DB, planID int64, p NewPrice, actor string) error {
	if err := checkPrice(p.Amount, p.Reduced); err != nil {
		return err
	}
	return planWrite(ctx, db, func(q *Queries) (int64, string, any, error) {
		if _, err := loadPlan(ctx, q, planID); err != nil {
			return 0, "", nil, err
		}
		last, err := q.LastChargedPeriodOfPlan(ctx, planID)
		if err != nil {
			return 0, "", nil, err
		}
		if last != nil && p.From <= *last {
			return 0, "", nil, invalid("the plan has been charged up to %s, so a new price can start on %s at the earliest", *last, date.DaysAfter(*last, 1))
		}
		prices, err := q.PricesOfPlan(ctx, planID)
		if err != nil {
			return 0, "", nil, err
		}
		for _, old := range prices {
			if old.EffectiveFrom == p.From {
				return 0, "", nil, fmt.Errorf("%w: the plan already has a price from %s; remove it first", ErrConflict, p.From)
			}
		}
		if _, err := q.AddPlanPrice(ctx, AddPlanPriceParams{
			PlanID: planID, EffectiveFrom: p.From, AmountCents: p.Amount, ReducedAmountCents: p.Reduced,
		}); err != nil {
			return 0, "", nil, err
		}
		return planID, "price", p, nil
	}, actor)
}

// RemovePlanPrice takes back a price nothing has been charged at yet: one
// set by mistake, or a planned change called off. A plan keeps one price.
func RemovePlanPrice(ctx context.Context, db *sql.DB, planID, priceID int64, actor string) error {
	return planWrite(ctx, db, func(q *Queries) (int64, string, any, error) {
		prices, err := q.PricesOfPlan(ctx, planID)
		if err != nil {
			return 0, "", nil, err
		}
		i := slices.IndexFunc(prices, func(p PlanPrice) bool { return p.ID == priceID })
		if i < 0 {
			return 0, "", nil, invalid("the plan has no price %d", priceID)
		}
		if len(prices) == 1 {
			return 0, "", nil, invalid("a plan needs a price; add the new one before removing this")
		}
		if err := q.DeletePlanPrice(ctx, DeletePlanPriceParams{ID: priceID, PlanID: planID}); err != nil {
			return 0, "", nil, fromTrigger(err)
		}
		return planID, "remove_price", map[string]any{"from": prices[i].EffectiveFrom, "amountCents": prices[i].AmountCents}, nil
	}, actor)
}

// Plans lists the lab's plans, the ones in use first, with their prices,
// capabilities and how many members hold each on day today.
func Plans(ctx context.Context, q *Queries, today date.Date) ([]PlanView, error) {
	rows, err := q.ListPlans(ctx, today)
	if err != nil {
		return nil, err
	}
	prices, err := q.AllPlanPrices(ctx)
	if err != nil {
		return nil, err
	}
	caps, err := q.AllPlanCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PlanView, len(rows))
	for i, r := range rows {
		out[i] = PlanView{
			Plan: Plan{
				ID: r.ID, Name: r.Name, EveryMonths: r.EveryMonths, IncomeAccountID: r.IncomeAccountID,
				Invoiced: r.Invoiced, ExclusiveGroup: r.ExclusiveGroup, Archived: r.Archived,
			},
			Subscribers:  r.Subscribers,
			Capabilities: []string{},
		}
		for _, p := range prices {
			if p.PlanID == r.ID {
				out[i].Prices = append(out[i].Prices, p)
			}
		}
		for _, c := range caps {
			if c.PlanID == r.ID {
				out[i].Capabilities = append(out[i].Capabilities, c.Capability)
			}
		}
	}
	return out, nil
}

// planWrite runs a change to a plan in a transaction and records it with who
// made it. fn returns the plan it changed (zero when nothing did), the
// action and what was asked for.
func planWrite(ctx context.Context, db *sql.DB, fn func(q *Queries) (planID int64, action string, detail any, err error), actor string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := New(tx)
	id, action, detail, err := fn(q)
	if err != nil {
		return err
	}
	if id == 0 {
		return nil
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	if err := q.RecordPlanChange(ctx, RecordPlanChangeParams{
		Actor: actor, PlanID: id, Action: action, Detail: sql.NullString{String: string(b), Valid: true},
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func loadPlan(ctx context.Context, q *Queries, id int64) (Plan, error) {
	p, err := q.GetPlan(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return p, invalid("there is no plan %d", id)
	}
	return p, err
}

func checkPrice(amount money.Cents, reduced *money.Cents) error {
	if amount < 0 {
		return invalid("a price cannot be negative")
	}
	if reduced != nil && (*reduced < 0 || *reduced > amount) {
		return invalid("a reduced price is between zero and the full price")
	}
	return nil
}

// capabilities checks capability names and returns them sorted, once each.
func capabilities(names []string) ([]string, error) {
	out := []string{}
	for _, c := range names {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if err := access.Capability(c); err != nil {
			return nil, invalid("%s", strings.TrimPrefix(err.Error(), access.ErrInvalid.Error()+": "))
		}
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out, nil
}

// incomeAccount is the account a plan's charges go to: id if it is an
// income account, membership income if id is zero.
func incomeAccount(ctx context.Context, q *Queries, id int64) (int64, error) {
	if id == 0 {
		accounts, err := LoadAccounts(ctx, q)
		if err != nil {
			return 0, err
		}
		return accounts[ledger.MembershipIncome], nil
	}
	a, err := q.GetAccount(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && a.Type != "income") {
		return 0, invalid("account %d is not an income account", id)
	}
	return id, err
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// The schema's own refusals, which a person can act on. Anything else from
// a trigger is a bug, and stays an error.
var triggerReasons = []string{
	"the member already has a plan from that group then; end it first",
	"some member holds overlapping plans of that group",
	"charges have been posted at this price; add a new one instead",
}

func fromTrigger(err error) error {
	if err == nil {
		return nil
	}
	for _, r := range triggerReasons {
		if strings.Contains(err.Error(), r) {
			return invalid("%s", r)
		}
	}
	return err
}

// ----------------------------------------------------------- subscriptions

// NewSubscription is a subscription to start.
type NewSubscription struct {
	PlanID   int64
	StartsOn date.Date
	EndsOn   *date.Date
	Note     string
}

// Subscribe starts charging a member for a plan from StartsOn.
//
// Its charges fall on the day of the month StartsOn does, so that day is at
// most the 28th: a later one would fall short in some months.
func Subscribe(ctx context.Context, q *Queries, memberID int64, s NewSubscription) (int64, error) {
	if day := s.StartsOn.Time().Day(); day > MaxChargeDay {
		return 0, invalid("a subscription is charged on day 1 to %d of the month, not the %dth", MaxChargeDay, day)
	}
	if s.EndsOn != nil && *s.EndsOn < s.StartsOn {
		return 0, invalid("a subscription cannot end on %s, before it starts (%s)", *s.EndsOn, s.StartsOn)
	}
	p, err := loadPlan(ctx, q, s.PlanID)
	if err != nil {
		return 0, err
	}
	if p.Archived == 1 {
		return 0, invalid("%s is archived and takes no new subscribers", p.Name)
	}
	id, err := q.AddSubscription(ctx, AddSubscriptionParams{
		MemberID: memberID, PlanID: s.PlanID, StartsOn: s.StartsOn, EndsOn: s.EndsOn, Note: optional(strings.TrimSpace(s.Note)),
	})
	return id, fromTrigger(err)
}

// EndResult says what EndSubscription did.
type EndResult struct {
	Changed bool
	// The subscription had not started and nothing was charged for it, so
	// it was removed rather than ended.
	Removed bool
	EndsOn  date.Date
}

// EndSubscription ends a member's subscription: on is the last day it runs
// and its capabilities are held. Nil on ends it on the last day already
// charged for: the day before it would next be charged. A subscription that
// had not started and was never charged is removed.
func EndSubscription(ctx context.Context, q *Queries, memberID, subscriptionID int64, on *date.Date, today date.Date) (EndResult, error) {
	s, err := memberSubscription(ctx, q, memberID, subscriptionID)
	if err != nil {
		return EndResult{}, err
	}
	last, err := q.LastChargedPeriod(ctx, s.ID)
	if err != nil {
		return EndResult{}, err
	}
	end := today
	if on != nil {
		end = *on
	} else if next, ok := recurringOf(s).NextOnOrAfter(date.DaysAfter(today, 1)); ok {
		end = date.DaysAfter(next, -1)
	}
	if last != nil && end < *last {
		return EndResult{}, invalid("%s is already charged for %s; end it on that day or later, and reverse the charge if it should not stand", s.Name, *last)
	}
	if end < s.StartsOn {
		if last != nil {
			return EndResult{}, invalid("%s cannot end before it started (%s)", s.Name, s.StartsOn)
		}
		return EndResult{Changed: true, Removed: true}, q.DeleteSubscription(ctx, s.ID)
	}
	if s.EndsOn != nil && *s.EndsOn == end {
		return EndResult{EndsOn: end}, nil
	}
	if err := q.EndSubscription(ctx, EndSubscriptionParams{EndsOn: &end, ID: s.ID}); err != nil {
		return EndResult{}, fromTrigger(err)
	}
	return EndResult{Changed: true, EndsOn: end}, nil
}

// SwitchResult says what SwitchPlan did.
type SwitchResult struct {
	Changed bool
	// The new subscription and the day it starts on.
	SubscriptionID int64
	StartsOn       date.Date
	// The subscription that was ended (on the day before StartsOn) or, if
	// it had not been charged yet, removed.
	EndedID int64
	Removed bool
}

// SwitchPlan moves a member from one subscription to another plan from a day
// on: a membership to the supporter membership, say. Charges already posted
// stand. The old subscription ends on the day before the first day it would
// fall on, on or after from, that is not charged yet; the new one starts
// that day, so the member is charged once per period and their access does
// not lapse. One that has not been charged at all is replaced outright.
func SwitchPlan(ctx context.Context, q *Queries, memberID, subscriptionID, toPlan int64, from date.Date, note string) (SwitchResult, error) {
	s, err := memberSubscription(ctx, q, memberID, subscriptionID)
	if err != nil {
		return SwitchResult{}, err
	}
	if s.PlanID == toPlan {
		return SwitchResult{SubscriptionID: s.ID, StartsOn: s.StartsOn}, nil
	}
	last, err := q.LastChargedPeriod(ctx, s.ID)
	if err != nil {
		return SwitchResult{}, err
	}
	if last != nil && *last >= from {
		from = date.DaysAfter(*last, 1)
	}
	next, ok := recurringOf(s).NextOnOrAfter(from)
	if !ok {
		return SwitchResult{}, invalid("%s ends on %s, before %s", s.Name, *s.EndsOn, from)
	}
	res := SwitchResult{Changed: true, EndedID: s.ID, StartsOn: next}
	if next == s.StartsOn {
		res.Removed = true
		if err := q.DeleteSubscription(ctx, s.ID); err != nil {
			return SwitchResult{}, err
		}
	} else if err := q.EndSubscription(ctx, EndSubscriptionParams{EndsOn: ptr(date.DaysAfter(next, -1)), ID: s.ID}); err != nil {
		return SwitchResult{}, fromTrigger(err)
	}
	if note == "" {
		note = s.Note.String
	}
	res.SubscriptionID, err = Subscribe(ctx, q, memberID, NewSubscription{PlanID: toPlan, StartsOn: next, EndsOn: s.EndsOn, Note: note})
	return res, err
}

func memberSubscription(ctx context.Context, q *Queries, memberID, id int64) (SubscriptionDetail, error) {
	subs, err := q.SubscriptionsOfMember(ctx, memberID)
	if err != nil {
		return SubscriptionDetail{}, err
	}
	for _, s := range subs {
		if s.ID == id {
			return s, nil
		}
	}
	return SubscriptionDetail{}, invalid("the member has no subscription %d", id)
}

// recurringOf is a subscription's schedule, without prices.
func recurringOf(s SubscriptionDetail) membership.Recurring {
	return membership.Recurring{ID: s.ID, EveryMonths: int(s.EveryMonths), StartsOn: s.StartsOn, EndsOn: s.EndsOn}
}

// ------------------------------------------------------------ reduced rate

// SetReducedRate puts a member on a reduced rate from a day on, until a day
// (nil while it runs): they pay plans' reduced prices for periods falling
// in it. It may not overlap one they have.
func SetReducedRate(ctx context.Context, q *Queries, memberID int64, from date.Date, until *date.Date, reason string) (int64, error) {
	if until != nil && *until < from {
		return 0, invalid("a reduced rate cannot end on %s, before it starts (%s)", *until, from)
	}
	rates, err := q.ReducedRatesOfMember(ctx, memberID)
	if err != nil {
		return 0, err
	}
	for _, r := range rates {
		if r.StartedOn <= endOr(until) && from <= endOr(r.EndedOn) {
			return 0, invalid("the member is already on a reduced rate from %s; end that one first", r.StartedOn)
		}
	}
	return q.AddReducedRate(ctx, AddReducedRateParams{
		MemberID: memberID, StartedOn: from, EndedOn: until, Reason: optional(strings.TrimSpace(reason)),
	})
}

// EndReducedRate ends a member's reduced rate: on is its last day. One that
// would end before it started is removed.
func EndReducedRate(ctx context.Context, q *Queries, memberID, rateID int64, on date.Date) (removed bool, err error) {
	rates, err := q.ReducedRatesOfMember(ctx, memberID)
	if err != nil {
		return false, err
	}
	for _, r := range rates {
		if r.ID != rateID {
			continue
		}
		if on < r.StartedOn {
			return true, q.DeleteReducedRate(ctx, r.ID)
		}
		return false, q.EndReducedRate(ctx, EndReducedRateParams{EndedOn: &on, ID: r.ID})
	}
	return false, invalid("the member has no reduced rate %d", rateID)
}

// OnReducedRate reports whether a member pays reduced prices on day d.
func OnReducedRate(rates []ReducedRate, d date.Date) bool {
	for _, r := range rates {
		if r.StartedOn <= d && (r.EndedOn == nil || d <= *r.EndedOn) {
			return true
		}
	}
	return false
}

func endOr(d *date.Date) date.Date {
	if d == nil {
		return "9999-12-31"
	}
	return *d
}

// --------------------------------------------------------------- domain form

// RecurringOfMember reads a member's subscriptions, priced, in domain form.
func RecurringOfMember(ctx context.Context, q *Queries, memberID int64) ([]SubscriptionDetail, []membership.Recurring, error) {
	subs, err := q.SubscriptionsOfMember(ctx, memberID)
	if err != nil {
		return nil, nil, err
	}
	rates, err := q.ReducedRatesOfMember(ctx, memberID)
	if err != nil {
		return nil, nil, err
	}
	prices, err := pricesByPlan(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	return subs, priced(subs, prices, rates), nil
}

// RecurringByMember is every member's subscriptions, priced, in domain form.
func RecurringByMember(ctx context.Context, q *Queries) (map[int64][]membership.Recurring, error) {
	subs, err := q.AllSubscriptions(ctx)
	if err != nil {
		return nil, err
	}
	rates, err := q.AllReducedRates(ctx)
	if err != nil {
		return nil, err
	}
	prices, err := pricesByPlan(ctx, q)
	if err != nil {
		return nil, err
	}
	subsOf, ratesOf := map[int64][]SubscriptionDetail{}, map[int64][]ReducedRate{}
	for _, s := range subs {
		subsOf[s.MemberID] = append(subsOf[s.MemberID], s)
	}
	for _, r := range rates {
		ratesOf[r.MemberID] = append(ratesOf[r.MemberID], r)
	}
	out := make(map[int64][]membership.Recurring, len(subsOf))
	for id, ss := range subsOf {
		out[id] = priced(ss, prices, ratesOf[id])
	}
	return out, nil
}

func pricesByPlan(ctx context.Context, q *Queries) (map[int64][]membership.Price, error) {
	rows, err := q.AllPlanPrices(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64][]membership.Price{}
	for _, p := range rows {
		out[p.PlanID] = append(out[p.PlanID], domainPrice(p))
	}
	return out, nil
}

func priced(subs []SubscriptionDetail, prices map[int64][]membership.Price, rates []ReducedRate) []membership.Recurring {
	reduced := make([]membership.Interval, len(rates))
	for i, r := range rates {
		reduced[i] = membership.Interval{StartedOn: r.StartedOn, EndedOn: r.EndedOn}
	}
	out := make([]membership.Recurring, len(subs))
	for i, s := range subs {
		out[i] = recurringOf(s)
		out[i].Prices, out[i].Reduced = prices[s.PlanID], reduced
	}
	return out
}

func domainPrice(p PlanPrice) membership.Price {
	return membership.Price{From: p.EffectiveFrom, Amount: p.AmountCents, Reduced: p.ReducedAmountCents}
}

func domainPrices(rows []PlanPrice) []membership.Price {
	out := make([]membership.Price, len(rows))
	for i, p := range rows {
		out[i] = domainPrice(p)
	}
	return out
}
