package web

// The plans page: the board defines what the lab charges for, at what price
// and granting what. Members' subscriptions are changed on their own pages.

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

func registerPlans(mux *http.ServeMux) {
	mux.HandleFunc("GET /plans", board(plansPage))
	mux.HandleFunc("POST /plans", board(planForm(0, createPlan)))
	mux.HandleFunc("POST /plans/{plan}", board(planForm(-1, updatePlan)))
	mux.HandleFunc("POST /plans/{plan}/prices", board(planForm(-1, addPrice)))
	mux.HandleFunc("POST /plans/{plan}/prices/{price}/remove", board(planForm(-1, removePrice)))
}

func plansPage(w http.ResponseWriter, r *http.Request) {
	showPlans(w, r, "", 0)
}

// showPlans renders the page, with a problem shown at the form it is about.
func showPlans(w http.ResponseWriter, r *http.Request, problem string, problemFor int64) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	today := l.Today()
	plans, err := labdb.Plans(ctx, l.Q, today)
	if err != nil {
		serverError(w, r, err)
		return
	}
	accounts, err := l.Q.ListAccounts(ctx)
	if err != nil {
		serverError(w, r, err)
		return
	}
	v := views.PlansView{Today: today, NextMonth: date.NextPeriod(today), Problem: problem, ProblemFor: problemFor}
	names := map[int64]string{}
	for _, a := range accounts {
		names[a.ID] = a.Code + " " + a.Name
		if a.Type == "income" && a.Archived == 0 {
			v.Accounts = append(v.Accounts, views.Option{Value: a.ID, Label: a.Code + " " + a.Name, Selected: a.Role.String == ledger.MembershipIncome})
		}
	}
	for _, p := range plans {
		now := p.PriceOn(today)
		last, err := l.Q.LastChargedPeriodOfPlan(ctx, p.ID)
		if err != nil {
			serverError(w, r, err)
			return
		}
		card := views.PlanCard{
			ID: p.ID, Name: p.Name, EveryMonths: p.EveryMonths, Price: now.Amount, Reduced: now.Reduced,
			Group: p.ExclusiveGroup.String, Capabilities: p.Capabilities, IncomeAccountID: p.IncomeAccountID,
			IncomeAccount: names[p.IncomeAccountID], Invoiced: p.Invoiced == 1, Archived: p.Archived == 1,
			Subscribers: p.Subscribers,
		}
		for i, pr := range p.Prices {
			inForce := pr.EffectiveFrom <= today && (i+1 == len(p.Prices) || p.Prices[i+1].EffectiveFrom > today)
			if i == 0 && pr.EffectiveFrom > today {
				inForce = true // before every price, the first applies
			}
			card.Prices = append(card.Prices, views.PriceLine{
				ID: pr.ID, From: pr.EffectiveFrom, Amount: pr.AmountCents, Reduced: pr.ReducedAmountCents,
				Current:   inForce,
				Removable: len(p.Prices) > 1 && (last == nil || pr.EffectiveFrom > *last),
			})
		}
		v.Plans = append(v.Plans, card)
	}
	if problem != "" {
		w.WriteHeader(http.StatusUnprocessableEntity)
	}
	render(w, r, views.PlansPage(v))
}

// planChange is one of the forms on the plans page.
type planChange func(r *http.Request, f *form, l *lab.Lab, planID int64, actor string) error

// planForm runs a change and sends the browser back to the plans page, or
// shows it again with what went wrong. which is the form a problem is shown
// at: zero for the new plan form, -1 for the plan in the path.
func planForm(which int64, change planChange) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var id int64
		if s := r.PathValue("plan"); s != "" {
			var err error
			if id, err = strconv.ParseInt(s, 10, 64); err != nil {
				http.NotFound(w, r)
				return
			}
		}
		if which < 0 {
			which = id
		}
		f := &form{r: r, ctx: ctx}
		err := change(r, f, lab.FromContext(ctx), id, auth.FromContext(ctx).Actor())
		if err == nil {
			err = f.err
		}
		if err != nil {
			msg, ok := explain(ctx, err)
			if !ok {
				serverError(w, r, err)
				return
			}
			showPlans(w, r, msg, which)
			return
		}
		target := "/plans"
		if id != 0 {
			target += "#plan-" + strconv.FormatInt(id, 10)
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	}
}

// optionalMoney reads an amount that may be left empty.
func (f *form) optionalMoney(name string) *money.Cents {
	if f.text(name) == "" {
		return nil
	}
	c := f.money(name)
	return &c
}

func (f *form) checked(name string) bool { return f.r.PostFormValue(name) != "" }

func capabilityList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' })
}

func createPlan(r *http.Request, f *form, l *lab.Lab, _ int64, actor string) error {
	p := labdb.NewPlan{
		Name: f.text("name"), EveryMonths: int(f.int("every")), Price: f.money("price"), ReducedPrice: f.optionalMoney("reduced"),
		PriceFrom: l.Today(), IncomeAccountID: f.int("account"), Invoiced: f.checked("invoiced"),
		ExclusiveGroup: f.text("group"), Capabilities: capabilityList(f.text("capabilities")),
	}
	if f.err != nil {
		return f.err
	}
	_, err := labdb.CreatePlan(r.Context(), l.DB, p, actor)
	return err
}

func updatePlan(r *http.Request, f *form, l *lab.Lab, id int64, actor string) error {
	name, group, account := f.text("name"), f.text("group"), f.int("account")
	invoiced, archived := f.checked("invoiced"), f.checked("archived")
	caps := capabilityList(f.text("capabilities"))
	if f.err != nil {
		return f.err
	}
	patch := labdb.PlanPatch{
		Name: &name, ExclusiveGroup: &group, Invoiced: &invoiced, Archived: &archived, Capabilities: &caps,
	}
	if account != 0 {
		patch.IncomeAccountID = &account
	}
	_, err := labdb.UpdatePlan(r.Context(), l.DB, id, patch, actor)
	return err
}

func addPrice(r *http.Request, f *form, l *lab.Lab, id int64, actor string) error {
	p := labdb.NewPrice{
		From: f.date("from", date.NextPeriod(l.Today())), Amount: f.money("price"), Reduced: f.optionalMoney("reduced"),
	}
	if f.err != nil {
		return f.err
	}
	return labdb.AddPlanPrice(r.Context(), l.DB, id, p, actor)
}

func removePrice(r *http.Request, f *form, l *lab.Lab, id int64, actor string) error {
	price, err := strconv.ParseInt(r.PathValue("price"), 10, 64)
	if err != nil {
		return problem(i18n.T(r.Context()).NotANumber(r.PathValue("price")))
	}
	return labdb.RemovePlanPrice(r.Context(), l.DB, id, price, actor)
}
