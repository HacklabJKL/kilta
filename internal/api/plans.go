package api

// Plans, and members' subscriptions to them. A plan is what the lab charges
// for again and again: a price (and a reduced price) from a day on, and the
// capabilities it grants. A member's fee is the plans they subscribe to, so
// there is no fee to set by hand: subscribe them, switch their plan, end it,
// or put them on a reduced rate.

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
)

// LabPlan is something the lab charges for again and again.
type LabPlan struct {
	ID                int64       `json:"id"`
	Name              string      `json:"name" example:"Membership" doc:"As members see it on their statement."`
	EveryMonths       int64       `json:"everyMonths" doc:"1 for monthly, 12 for yearly. Fixed: a plan charged differently is another plan."`
	PriceCents        int64       `json:"priceCents" doc:"Today's price per period."`
	ReducedPriceCents *int64      `json:"reducedPriceCents,omitempty" doc:"Today's price for members on a reduced rate; absent when they pay the full price."`
	Prices            []PlanPrice `json:"prices" doc:"Every price, oldest first. A period costs the one in force on its day, or the first if it falls before all of them."`
	Capabilities      []string    `json:"capabilities" doc:"What subscribers may do while the subscription runs, such as door.unlock."`
	ExclusiveGroup    string      `json:"exclusiveGroup,omitempty" doc:"A member holds at most one plan of a group at a time."`
	IncomeAccountCode string      `json:"incomeAccountCode" doc:"The income account its charges are credited to."`
	Invoiced          bool        `json:"invoiced" doc:"Each period is sent on an invoice of its own, with its own reference."`
	Archived          bool        `json:"archived" doc:"Takes no new subscribers."`
	Subscribers       int64       `json:"subscribers" doc:"Members subscribed today."`
}

// PlanPrice is a plan's price from a day on.
type PlanPrice struct {
	ID                 int64     `json:"id"`
	From               date.Date `json:"from" format:"date"`
	AmountCents        int64     `json:"amountCents"`
	ReducedAmountCents *int64    `json:"reducedAmountCents,omitempty"`
}

// PlanRef names a plan by id or by name.
type PlanRef struct {
	PlanID int64  `json:"planId,omitempty" doc:"The plan, by id. Give this or plan."`
	Plan   string `json:"plan,omitempty" example:"Membership" doc:"The plan, by name."`
}

func (r PlanRef) resolve(ctx context.Context, l *lab.Lab) (int64, error) {
	switch {
	case r.PlanID != 0:
		return r.PlanID, nil
	case strings.TrimSpace(r.Plan) != "":
		p, err := l.Q.PlanByName(ctx, strings.TrimSpace(r.Plan))
		if errors.Is(err, sql.ErrNoRows) {
			return 0, huma.Error422UnprocessableEntity("the lab has no plan called " + r.Plan)
		}
		return p.ID, err
	}
	return 0, huma.Error422UnprocessableEntity("say which plan, with planId or plan")
}

func registerPlans(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-plans", Method: http.MethodGet, Path: "/api/plans",
		Summary: "List the lab's plans", Tags: []string{"Plans"},
		Description: "Every plan, the ones taking subscribers first, with its prices and capabilities. Board only.",
	}, listPlans)

	huma.Register(api, huma.Operation{
		OperationID: "create-plan", Method: http.MethodPost, Path: "/api/plans",
		Summary: "Add a plan", Tags: []string{"Plans"}, DefaultStatus: http.StatusCreated,
		Description: "Its first price applies from priceFrom (default today) and to anything dated earlier. " +
			"Board only.",
	}, createPlan)

	huma.Register(api, huma.Operation{
		OperationID: "update-plan", Method: http.MethodPatch, Path: "/api/plans/{id}",
		Summary: "Change a plan", Tags: []string{"Plans"},
		Description: "Fields left out are left alone. capabilities is the whole set. How often a plan is charged " +
			"never changes, and its price changes with add-plan-price. Putting a plan into a group that a member " +
			"already holds two of at once is 422. Board only.",
	}, updatePlan)

	huma.Register(api, huma.Operation{
		OperationID: "add-plan-price", Method: http.MethodPost, Path: "/api/plans/{id}/prices",
		Summary: "Change a plan's price from a day on", Tags: []string{"Plans"}, DefaultStatus: http.StatusCreated,
		Description: "Every subscriber pays it for periods falling on or after `from`. Charges already posted " +
			"stand, so `from` must be after every period already charged for the plan. Board only.",
	}, addPlanPrice)

	huma.Register(api, huma.Operation{
		OperationID: "remove-plan-price", Method: http.MethodDelete, Path: "/api/plans/{id}/prices/{priceId}",
		Summary: "Take back a price", Tags: []string{"Plans"},
		Description: "Only a price nothing has been charged at yet, and not the plan's only one. Board only.",
	}, removePlanPrice)

	huma.Register(api, huma.Operation{
		OperationID: "subscribe", Method: http.MethodPost, Path: "/api/members/{id}/subscriptions",
		Summary: "Subscribe a member to a plan", Tags: []string{"Members"},
		Description: "Charged from startsOn (default the first 1st of a month on or after today), and holding the " +
			"plan's capabilities from then. A member already holding a plan of the same group then is 422: switch " +
			"plans instead.",
	}, subscribe)

	huma.Register(api, huma.Operation{
		OperationID: "end-subscription", Method: http.MethodPost, Path: "/api/members/{id}/subscriptions/{subscriptionId}/end",
		Summary: "End a subscription", Tags: []string{"Members"},
		Description: "`on` is its last day: nothing is charged after it, and the plan's capabilities end with it. " +
			"Default the last day already charged for, the day before it would next be charged. It cannot end " +
			"before a period already charged. One that has not started and was never charged is removed.",
	}, endSubscription)

	huma.Register(api, huma.Operation{
		OperationID: "switch-plan", Method: http.MethodPost, Path: "/api/members/{id}/subscriptions/{subscriptionId}/switch",
		Summary: "Move a member to another plan", Tags: []string{"Members"},
		Description: "Charges already posted stand. The subscription ends on the day before the first day it would be " +
			"charged on, on or after effectiveFrom (default today), that is not charged yet, and one to the new plan " +
			"starts that day. One that has not been charged at all is replaced outright.",
	}, switchPlan)

	huma.Register(api, huma.Operation{
		OperationID: "add-reduced-rate", Method: http.MethodPost, Path: "/api/members/{id}/reduced-rates",
		Summary: "Put a member on a reduced rate", Tags: []string{"Members"},
		Description: "From `from` (default today) until `until` (default for good), periods cost their plans' " +
			"reduced prices; plans without one cost the full price. It may not overlap one the member has.",
	}, addReducedRate)

	huma.Register(api, huma.Operation{
		OperationID: "end-reduced-rate", Method: http.MethodPost, Path: "/api/members/{id}/reduced-rates/{rateId}/end",
		Summary: "End a reduced rate", Tags: []string{"Members"},
		Description: "`on` (default today) is its last day. One that would end before it started is removed.",
	}, endReducedRate)
}

// ------------------------------------------------------------------ plans

type plansOutput struct {
	Body struct {
		Plans []LabPlan `json:"plans"`
	}
}

func listPlans(ctx context.Context, _ *struct{}) (*plansOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	plans, err := plansOf(ctx, l)
	if err != nil {
		return nil, err
	}
	out := &plansOutput{}
	out.Body.Plans = plans
	return out, nil
}

func plansOf(ctx context.Context, l *lab.Lab) ([]LabPlan, error) {
	views, err := labdb.Plans(ctx, l.Q, l.Today())
	if err != nil {
		return nil, err
	}
	accounts, err := l.Q.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LabPlan, len(views))
	for i, v := range views {
		now := v.PriceOn(l.Today())
		p := LabPlan{
			ID: v.ID, Name: v.Name, EveryMonths: v.EveryMonths, PriceCents: int64(now.Amount),
			ReducedPriceCents: centsPtr(now.Reduced), Capabilities: v.Capabilities,
			ExclusiveGroup: v.ExclusiveGroup.String, Invoiced: v.Invoiced == 1, Archived: v.Archived == 1,
			Subscribers: v.Subscribers, Prices: make([]PlanPrice, len(v.Prices)),
		}
		for _, a := range accounts {
			if a.ID == v.IncomeAccountID {
				p.IncomeAccountCode = a.Code
			}
		}
		for j, pr := range v.Prices {
			p.Prices[j] = PlanPrice{ID: pr.ID, From: pr.EffectiveFrom, AmountCents: int64(pr.AmountCents), ReducedAmountCents: centsPtr(pr.ReducedAmountCents)}
		}
		out[i] = p
	}
	return out, nil
}

type planOutput struct {
	Status int
	Body   LabPlan
}

// planAnswer answers with one plan as it is now.
func planAnswer(ctx context.Context, l *lab.Lab, id int64, status int) (*planOutput, error) {
	plans, err := plansOf(ctx, l)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(plans, func(p LabPlan) bool { return p.ID == id })
	if i < 0 {
		return nil, huma.Error404NotFound("no such plan")
	}
	return &planOutput{Status: status, Body: plans[i]}, nil
}

type createPlanInput struct {
	Body struct {
		Name              string     `json:"name" minLength:"1" example:"Membership"`
		EveryMonths       int        `json:"everyMonths,omitempty" minimum:"1" maximum:"120" doc:"Default 1, monthly."`
		PriceCents        int64      `json:"priceCents" minimum:"0"`
		ReducedPriceCents *int64     `json:"reducedPriceCents,omitempty" minimum:"0" doc:"For members on a reduced rate. Leave out if they pay the full price."`
		PriceFrom         *date.Date `json:"priceFrom,omitempty" format:"date" doc:"Default today."`
		Capabilities      []string   `json:"capabilities,omitempty" example:"[\"door.unlock\"]"`
		ExclusiveGroup    string     `json:"exclusiveGroup,omitempty" example:"Membership" doc:"Plans in the same group replace each other."`
		IncomeAccountCode string     `json:"incomeAccountCode,omitempty" doc:"Default membership income."`
		Invoiced          bool       `json:"invoiced,omitempty"`
	}
}

func createPlan(ctx context.Context, in *createPlanInput) (*planOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	b := in.Body
	p := labdb.NewPlan{
		Name: b.Name, EveryMonths: b.EveryMonths, Price: money.Cents(b.PriceCents), ReducedPrice: moneyPtr(b.ReducedPriceCents),
		PriceFrom: l.Today(), Capabilities: b.Capabilities, ExclusiveGroup: b.ExclusiveGroup, Invoiced: b.Invoiced,
	}
	if b.PriceFrom != nil {
		p.PriceFrom = *b.PriceFrom
	}
	if b.IncomeAccountCode != "" {
		a, err := accountByCode(ctx, l, b.IncomeAccountCode)
		if err != nil {
			return nil, err
		}
		p.IncomeAccountID = a.ID
	}
	id, err := labdb.CreatePlan(ctx, l.DB, p, auth.FromContext(ctx).Actor())
	if err != nil {
		return nil, writeError(err)
	}
	return planAnswer(ctx, l, id, http.StatusCreated)
}

type updatePlanInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Name              *string          `json:"name,omitempty" required:"false"`
		Capabilities      *[]string        `json:"capabilities,omitempty" required:"false" doc:"The whole set."`
		ExclusiveGroup    Nullable[string] `json:"exclusiveGroup,omitempty" required:"false" doc:"null or an empty string takes it out of its group."`
		IncomeAccountCode *string          `json:"incomeAccountCode,omitempty" required:"false"`
		Invoiced          *bool            `json:"invoiced,omitempty" required:"false"`
		Archived          *bool            `json:"archived,omitempty" required:"false"`
	}
}

func updatePlan(ctx context.Context, in *updatePlanInput) (*planOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	b := in.Body
	patch := labdb.PlanPatch{
		Name: b.Name, Capabilities: b.Capabilities, ExclusiveGroup: b.ExclusiveGroup.ptr(),
		Invoiced: b.Invoiced, Archived: b.Archived,
	}
	if b.IncomeAccountCode != nil {
		a, err := accountByCode(ctx, l, *b.IncomeAccountCode)
		if err != nil {
			return nil, err
		}
		if a == nil {
			return nil, huma.Error422UnprocessableEntity("incomeAccountCode cannot be empty")
		}
		patch.IncomeAccountID = &a.ID
	}
	if _, err := labdb.UpdatePlan(ctx, l.DB, in.ID, patch, auth.FromContext(ctx).Actor()); err != nil {
		return nil, writeError(err)
	}
	return planAnswer(ctx, l, in.ID, http.StatusOK)
}

type addPlanPriceInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		From               date.Date `json:"from" format:"date"`
		AmountCents        int64     `json:"amountCents" minimum:"0"`
		ReducedAmountCents *int64    `json:"reducedAmountCents,omitempty" minimum:"0"`
	}
}

func addPlanPrice(ctx context.Context, in *addPlanPriceInput) (*planOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	b := in.Body
	if err := labdb.AddPlanPrice(ctx, l.DB, in.ID, labdb.NewPrice{
		From: b.From, Amount: money.Cents(b.AmountCents), Reduced: moneyPtr(b.ReducedAmountCents),
	}, auth.FromContext(ctx).Actor()); err != nil {
		return nil, writeError(err)
	}
	return planAnswer(ctx, l, in.ID, http.StatusCreated)
}

type removePlanPriceInput struct {
	ID      int64 `path:"id" minimum:"1"`
	PriceID int64 `path:"priceId" minimum:"1"`
}

func removePlanPrice(ctx context.Context, in *removePlanPriceInput) (*planOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	if err := labdb.RemovePlanPrice(ctx, l.DB, in.ID, in.PriceID, auth.FromContext(ctx).Actor()); err != nil {
		return nil, writeError(err)
	}
	return planAnswer(ctx, l, in.ID, http.StatusOK)
}

// ---------------------------------------------------------- subscriptions

type subscribeInput struct {
	ID      int64  `path:"id" minimum:"1"`
	IfMatch string `header:"If-Match"`
	Body    struct {
		PlanRef
		StartsOn *date.Date `json:"startsOn,omitempty" format:"date" doc:"The first day it is charged on, at most the 28th of a month."`
		EndsOn   *date.Date `json:"endsOn,omitempty" format:"date" doc:"Its last day, if known."`
		Note     string     `json:"note,omitempty" example:"locker 12"`
	}
}

func subscribe(ctx context.Context, in *subscribeInput) (*getMemberOutput, error) {
	l := lab.FromContext(ctx)
	b := in.Body
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	planID, err := b.PlanRef.resolve(ctx, l)
	if err != nil {
		return nil, err
	}
	s := labdb.NewSubscription{PlanID: planID, StartsOn: membership.FirstOfMonthOnOrAfter(l.Today()), EndsOn: b.EndsOn, Note: b.Note}
	if b.StartsOn != nil {
		s.StartsOn = *b.StartsOn
	}
	detail := map[string]any{"planId": planID, "startsOn": s.StartsOn}
	if s.EndsOn != nil {
		detail["endsOn"] = *s.EndsOn
	}
	if b.Note != "" {
		detail["note"] = b.Note
	}
	return change(ctx, in.ID, in.IfMatch, "subscribe", detail, func(q *labdb.Queries) (bool, error) {
		id, err := labdb.Subscribe(ctx, q, in.ID, s)
		detail["subscriptionId"] = id
		return err == nil, err
	})
}

type endSubscriptionInput struct {
	ID             int64  `path:"id" minimum:"1"`
	SubscriptionID int64  `path:"subscriptionId" minimum:"1"`
	IfMatch        string `header:"If-Match"`
	Body           *struct {
		On *date.Date `json:"on,omitempty" format:"date" doc:"Its last day. Default the last day already charged for."`
	}
}

func endSubscription(ctx context.Context, in *endSubscriptionInput) (*getMemberOutput, error) {
	l := lab.FromContext(ctx)
	var on *date.Date
	if in.Body != nil {
		on = in.Body.On
	}
	detail := map[string]any{"subscriptionId": in.SubscriptionID}
	return change(ctx, in.ID, in.IfMatch, "end_subscription", detail, func(q *labdb.Queries) (bool, error) {
		res, err := labdb.EndSubscription(ctx, q, in.ID, in.SubscriptionID, on, l.Today())
		if res.Removed {
			detail["removed"] = true
		} else {
			detail["endsOn"] = res.EndsOn
		}
		return res.Changed, err
	})
}

type switchPlanInput struct {
	ID             int64  `path:"id" minimum:"1"`
	SubscriptionID int64  `path:"subscriptionId" minimum:"1"`
	IfMatch        string `header:"If-Match"`
	Body           struct {
		PlanRef
		EffectiveFrom *date.Date `json:"effectiveFrom,omitempty" format:"date" doc:"Default today."`
		Note          string     `json:"note,omitempty" doc:"For the new subscription; default the old one's."`
	}
}

func switchPlan(ctx context.Context, in *switchPlanInput) (*getMemberOutput, error) {
	l := lab.FromContext(ctx)
	b := in.Body
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	planID, err := b.PlanRef.resolve(ctx, l)
	if err != nil {
		return nil, err
	}
	from := l.Today()
	if b.EffectiveFrom != nil {
		from = *b.EffectiveFrom
	}
	detail := map[string]any{"subscriptionId": in.SubscriptionID, "planId": planID, "effectiveFrom": from}
	return change(ctx, in.ID, in.IfMatch, "switch_plan", detail, func(q *labdb.Queries) (bool, error) {
		res, err := labdb.SwitchPlan(ctx, q, in.ID, in.SubscriptionID, planID, from, strings.TrimSpace(b.Note))
		detail["newSubscriptionId"], detail["startsOn"] = res.SubscriptionID, res.StartsOn
		return res.Changed, err
	})
}

// ----------------------------------------------------------- reduced rate

type addReducedRateInput struct {
	ID      int64  `path:"id" minimum:"1"`
	IfMatch string `header:"If-Match"`
	Body    struct {
		From   *date.Date `json:"from,omitempty" format:"date" doc:"Default today."`
		Until  *date.Date `json:"until,omitempty" format:"date" doc:"Its last day. Leave out for one that runs until ended."`
		Reason string     `json:"reason,omitempty" example:"student"`
	}
}

func addReducedRate(ctx context.Context, in *addReducedRateInput) (*getMemberOutput, error) {
	l := lab.FromContext(ctx)
	b := in.Body
	from := l.Today()
	if b.From != nil {
		from = *b.From
	}
	detail := map[string]any{"from": from}
	if b.Until != nil {
		detail["until"] = *b.Until
	}
	if b.Reason != "" {
		detail["reason"] = b.Reason
	}
	return change(ctx, in.ID, in.IfMatch, "reduced_rate", detail, func(q *labdb.Queries) (bool, error) {
		id, err := labdb.SetReducedRate(ctx, q, in.ID, from, b.Until, b.Reason)
		detail["reducedRateId"] = id
		return err == nil, err
	})
}

type endReducedRateInput struct {
	ID      int64  `path:"id" minimum:"1"`
	RateID  int64  `path:"rateId" minimum:"1"`
	IfMatch string `header:"If-Match"`
	Body    *struct {
		On *date.Date `json:"on,omitempty" format:"date" doc:"Its last day. Default today."`
	}
}

func endReducedRate(ctx context.Context, in *endReducedRateInput) (*getMemberOutput, error) {
	on := lab.FromContext(ctx).Today()
	if in.Body != nil && in.Body.On != nil {
		on = *in.Body.On
	}
	detail := map[string]any{"reducedRateId": in.RateID, "on": on}
	return change(ctx, in.ID, in.IfMatch, "end_reduced_rate", detail, func(q *labdb.Queries) (bool, error) {
		removed, err := labdb.EndReducedRate(ctx, q, in.ID, in.RateID, on)
		if removed {
			detail["removed"] = true
		}
		return err == nil, err
	})
}

func centsPtr(c *money.Cents) *int64 {
	if c == nil {
		return nil
	}
	v := int64(*c)
	return &v
}

func moneyPtr(v *int64) *money.Cents {
	if v == nil {
		return nil
	}
	c := money.Cents(*v)
	return &c
}
