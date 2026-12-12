package web

// The board's forms: adding a member, and changing a member's details,
// status, fee and account. Plain HTML forms that post and redirect back.
//
// Cross-site posts are refused before they get here, by the server's
// cross-origin protection (Sec-Fetch-Site and Origin headers), and the
// session cookie is SameSite=Lax, so no form token is needed. Nobody but the
// board gets these pages or may post to them: anyone else gets a 404, as for
// another member's page.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

func registerBoard(mux *http.ServeMux) {
	mux.HandleFunc("GET /members/new", board(newMemberPage))
	mux.HandleFunc("POST /members", board(createMember))
	mux.HandleFunc("POST /members/{id}/details", board(memberForm(views.DoDetails, updateDetails)))
	mux.HandleFunc("POST /members/{id}/status", board(memberForm(views.DoStatus, changeStatus)))
	mux.HandleFunc("POST /members/{id}/subscribe", board(memberForm(views.DoSubscribe, subscribe)))
	mux.HandleFunc("POST /members/{id}/switch", board(memberForm(views.DoSwitch, switchPlan)))
	mux.HandleFunc("POST /members/{id}/endplan", board(memberForm(views.DoEndPlan, endPlan)))
	mux.HandleFunc("POST /members/{id}/reduced", board(memberForm(views.DoReduced, reducedRate)))
	mux.HandleFunc("POST /members/{id}/endreduced", board(memberForm(views.DoEndReduced, endReducedRate)))
	registerMoney(mux)
	registerPlans(mux)
}

// board lets only the board through. Someone signed out is sent to sign in;
// anyone else gets a 404, as if the page were not there.
func board(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := auth.FromContext(r.Context())
		switch {
		case v == nil:
			http.Redirect(w, r, auth.LoginURL(r), http.StatusSeeOther)
		case !v.Board:
			http.NotFound(w, r)
		default:
			next(w, r)
		}
	}
}

// problem is why a form was not saved, for the person who sent it.
type problem string

func (p problem) Error() string { return string(p) }

// form reads a form's fields, collecting the first thing wrong with them.
type form struct {
	r   *http.Request
	ctx context.Context
	err error
}

func (f *form) text(name string) string { return strings.TrimSpace(f.r.PostFormValue(name)) }

func (f *form) fail(msg string) {
	if f.err == nil {
		f.err = problem(msg)
	}
}

// money reads an amount in euros, "20" or "-12,50". Empty is zero.
func (f *form) money(name string) money.Cents {
	s := f.text(name)
	if s == "" {
		return 0
	}
	c, err := money.Parse(s)
	if err != nil {
		f.fail(i18n.T(f.ctx).BadAmount(s))
	}
	return c
}

// date reads a date; empty gives def.
func (f *form) date(name string, def date.Date) date.Date {
	s := f.text(name)
	if s == "" {
		return def
	}
	d, err := date.Parse(s)
	if err != nil {
		f.fail(i18n.T(f.ctx).BadDate(s))
	}
	return d
}

func (f *form) int(name string) int64 {
	s := f.text(name)
	if s == "" {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		f.fail(i18n.T(f.ctx).NotANumber(s))
	}
	return n
}

// ------------------------------------------------------------ new member

func newMemberPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	plans, err := planOptions(ctx, lab.FromContext(ctx), 0)
	if err != nil {
		serverError(w, r, err)
		return
	}
	// The first plan in a group is the likeliest: the membership.
	for i := range plans {
		if plans[i].Selected {
			break
		}
		if i == len(plans)-1 {
			plans[0].Selected = true
		}
	}
	render(w, r, views.NewMemberPage(views.NewMemberForm{Status: string(membership.Active), Plans: plans}, ""))
}

// planOptions are the plans taking subscribers, as choices; selected is
// marked, or none if zero. Plans in a group come first, so the first is
// usually the membership.
func planOptions(ctx context.Context, l *lab.Lab, selected int64) ([]views.Option, error) {
	plans, err := labdb.Plans(ctx, l.Q, l.Today())
	if err != nil {
		return nil, err
	}
	var out []views.Option
	for _, p := range plans {
		if p.Archived == 1 {
			continue
		}
		now := p.PriceOn(l.Today())
		out = append(out, views.Option{
			Value: p.ID, Selected: p.ID == selected,
			Label: p.Name + " · " + i18n.Money(ctx, now.Amount) + " " + i18n.T(ctx).Every(p.EveryMonths),
		})
	}
	return out, nil
}

func createMember(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	f := &form{r: r, ctx: ctx}
	in := views.NewMemberForm{
		FirstNames: f.text("firstNames"), LastName: f.text("lastName"), Nick: f.text("nick"),
		Email: f.text("email"), Phone: f.text("phone"), Language: f.text("language"),
		Municipality: f.text("municipality"), BirthYear: f.text("birthYear"), Notes: f.text("notes"),
		Status: f.text("status"), JoinedOn: f.text("joinedOn"), Plan: f.text("plan"), PlanStartsOn: f.text("planStartsOn"),
	}
	m := labdb.NewMember{
		FirstNames: in.FirstNames, LastName: in.LastName, Nick: in.Nick, Email: in.Email, Phone: in.Phone,
		Language: in.Language, Municipality: in.Municipality, BirthYear: f.int("birthYear"), Notes: in.Notes,
	}
	feeFrom := l.Today()
	if in.Status != string(membership.Applicant) {
		joined := f.date("joinedOn", l.Today())
		m.JoinedOn, feeFrom = &joined, joined
	}
	if plan := f.int("plan"); plan != 0 {
		m.Subscriptions = []labdb.NewSubscription{{
			PlanID: plan, StartsOn: f.date("planStartsOn", date.NextPeriod(feeFrom)),
		}}
	}
	plans, err := planOptions(ctx, l, f.int("plan"))
	if err != nil {
		serverError(w, r, err)
		return
	}
	in.Plans = plans
	if m.FirstNames == "" && m.LastName == "" {
		f.fail(i18n.T(ctx).NameRequired)
	}
	if y := m.BirthYear; y != 0 && (y < 1900 || y > 2100) {
		f.fail(i18n.T(ctx).NotANumber(in.BirthYear))
	}
	if f.err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		render(w, r, views.NewMemberPage(in, f.err.Error()))
		return
	}
	id, err := labdb.CreateMember(ctx, l.DB, m, labdb.Change{
		Actor: auth.FromContext(ctx).Actor(), Action: "create", Detail: in,
	})
	if err != nil {
		if msg, ok := explain(ctx, err); ok {
			w.WriteHeader(http.StatusUnprocessableEntity)
			render(w, r, views.NewMemberPage(in, msg))
			return
		}
		serverError(w, r, err)
		return
	}
	http.Redirect(w, r, memberURL(id), http.StatusSeeOther)
}

func memberURL(id int64) string { return "/members/" + strconv.FormatInt(id, 10) }

// --------------------------------------------------------- member changes

// memberChange is one of the forms on a member's page: it reads the form and
// makes the change, returning a problem to show if it could not.
type memberChange func(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error

// memberForm runs a change and sends the browser back to the member's page,
// or shows the page again with the form, do, open and what went wrong. An
// empty do is the one the form names in its own do field.
func memberForm(do string, change memberChange) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		do := do
		if do == "" {
			do = r.PostFormValue("do")
		}
		ctx := r.Context()
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		l := lab.FromContext(ctx)
		f := &form{r: r, ctx: ctx}
		err = change(ctx, f, l, id, auth.FromContext(ctx).Actor())
		if err == nil {
			err = f.err
		}
		if errors.Is(err, labdb.ErrNoMember) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			msg, ok := explain(ctx, err)
			if !ok {
				serverError(w, r, err)
				return
			}
			showMember(&statusWriter{ResponseWriter: w, status: http.StatusUnprocessableEntity}, r, id, views.PageOverview, do, msg)
			return
		}
		http.Redirect(w, r, memberURL(id), http.StatusSeeOther)
	}
}

// explain turns an error a person can fix into words for them.
func explain(ctx context.Context, err error) (string, bool) {
	var p problem
	var invalid *labdb.Invalid
	var conflict *labdb.VersionConflictError
	switch {
	case errors.As(err, &p):
		return string(p), true
	case errors.As(err, &conflict):
		return i18n.T(ctx).ChangedMeanwhile, true
	case errors.As(err, &invalid):
		// labdb explains in English; pages are translated, its reasons not yet.
		return i18n.T(ctx).NotSaved(invalid.Reason), true
	case errors.Is(err, labdb.ErrConflict):
		return i18n.T(ctx).NotSaved(strings.TrimPrefix(err.Error(), labdb.ErrConflict.Error()+": ")), true
	}
	return "", false
}

// change runs fn as a change to the member, unless the form had a problem.
func change(ctx context.Context, f *form, l *lab.Lab, id int64, c labdb.Change, fn func(q *labdb.Queries) (bool, error)) error {
	if f.err != nil {
		return f.err
	}
	_, err := labdb.ChangeMember(ctx, l.DB, id, c, fn)
	return err
}

func updateDetails(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	p := labdb.DetailsPatch{}
	detail := map[string]any{}
	for name, field := range map[string]**string{
		"firstNames": &p.FirstNames, "lastName": &p.LastName, "nick": &p.Nick, "email": &p.Email,
		"phone": &p.Phone, "language": &p.Language, "municipality": &p.Municipality, "notes": &p.Notes,
	} {
		v := f.text(name)
		*field = &v
	}
	by := f.int("birthYear")
	if by != 0 && (by < 1900 || by > 2100) {
		f.fail(i18n.T(ctx).NotANumber(f.text("birthYear")))
	}
	p.BirthYear = &by
	joined := f.date("joinedOn", "")
	p.JoinedOn = &joined
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "update", Detail: detail, IfVersion: f.int("version")},
		func(q *labdb.Queries) (bool, error) {
			changed, err := labdb.UpdateDetails(ctx, q, id, p)
			for _, name := range changed {
				detail[name] = f.text(name)
			}
			return len(changed) > 0, err
		})
}

func changeStatus(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	to := membership.Status(f.text("status"))
	on := f.date("on", l.Today())
	detail := map[string]any{"status": to}
	if f.text("on") != "" {
		detail["on"] = on
	}
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "status", Detail: detail, IfVersion: f.int("version")},
		func(q *labdb.Queries) (bool, error) {
			plan, err := labdb.SetStatus(ctx, q, id, to, on, f.text("on") != "")
			return plan.Changed(), err
		})
}

func subscribe(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	s := labdb.NewSubscription{
		PlanID: f.int("plan"), StartsOn: f.date("startsOn", membership.FirstOfMonthOnOrAfter(l.Today())), Note: f.text("note"),
	}
	detail := map[string]any{"planId": s.PlanID, "startsOn": s.StartsOn}
	if s.Note != "" {
		detail["note"] = s.Note
	}
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "subscribe", Detail: detail, IfVersion: f.int("version")},
		func(q *labdb.Queries) (bool, error) {
			sid, err := labdb.Subscribe(ctx, q, id, s)
			detail["subscriptionId"] = sid
			return err == nil, err
		})
}

func switchPlan(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	sub, to, from := f.int("subscription"), f.int("plan"), f.date("from", l.Today())
	detail := map[string]any{"subscriptionId": sub, "planId": to, "effectiveFrom": from}
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "switch_plan", Detail: detail, IfVersion: f.int("version")},
		func(q *labdb.Queries) (bool, error) {
			res, err := labdb.SwitchPlan(ctx, q, id, sub, to, from, "")
			detail["newSubscriptionId"], detail["startsOn"] = res.SubscriptionID, res.StartsOn
			return res.Changed, err
		})
}

func endPlan(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	sub := f.int("subscription")
	var on *date.Date
	if f.text("on") != "" {
		d := f.date("on", l.Today())
		on = &d
	}
	detail := map[string]any{"subscriptionId": sub}
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "end_subscription", Detail: detail, IfVersion: f.int("version")},
		func(q *labdb.Queries) (bool, error) {
			res, err := labdb.EndSubscription(ctx, q, id, sub, on, l.Today())
			if res.Removed {
				detail["removed"] = true
			} else {
				detail["endsOn"] = res.EndsOn
			}
			return res.Changed, err
		})
}

func reducedRate(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	from, reason := f.date("from", l.Today()), f.text("reason")
	var until *date.Date
	if f.text("until") != "" {
		d := f.date("until", l.Today())
		until = &d
	}
	detail := map[string]any{"from": from}
	if until != nil {
		detail["until"] = *until
	}
	if reason != "" {
		detail["reason"] = reason
	}
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "reduced_rate", Detail: detail, IfVersion: f.int("version")},
		func(q *labdb.Queries) (bool, error) {
			rid, err := labdb.SetReducedRate(ctx, q, id, from, until, reason)
			detail["reducedRateId"] = rid
			return err == nil, err
		})
}

func endReducedRate(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	rate, on := f.int("rate"), f.date("on", l.Today())
	detail := map[string]any{"reducedRateId": rate, "on": on}
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "end_reduced_rate", Detail: detail, IfVersion: f.int("version")},
		func(q *labdb.Queries) (bool, error) {
			removed, err := labdb.EndReducedRate(ctx, q, id, rate, on)
			if removed {
				detail["removed"] = true
			}
			return err == nil, err
		})
}

func recordPayment(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	p := labdb.Payment{
		Date: f.date("date", l.Today()), Amount: f.money("amount"), Description: f.text("description"),
		MemberID: id, InvoiceID: f.int("invoice"), CreatedBy: actor,
	}
	if p.Amount <= 0 {
		f.fail(i18n.T(ctx).PaymentPositive)
	}
	detail := map[string]any{"kind": "payment", "amountCents": p.Amount, "date": p.Date}
	if p.Description != "" {
		detail["description"] = p.Description
	}
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "entry", Detail: detail, Append: true},
		func(q *labdb.Queries) (bool, error) {
			if p.InvoiceID != 0 {
				inv, err := q.GetInvoice(ctx, p.InvoiceID)
				if errors.Is(err, sql.ErrNoRows) || (err == nil && inv.MemberID != id) {
					return false, problem(i18n.T(ctx).NotSaved(fmt.Sprintf("no invoice %d", p.InvoiceID)))
				} else if err != nil {
					return false, err
				}
				detail["invoiceId"] = p.InvoiceID
			}
			res, err := labdb.PostPayment(ctx, q, p)
			detail["entryId"] = res.EntryID
			return res.Posted, err
		})
}

func postAdjustment(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	a := labdb.Adjustment{
		Date: f.date("date", l.Today()), Amount: f.money("amount"), Description: f.text("description"),
		AccountID: f.int("account"), CreatedBy: actor,
	}
	if a.Amount == 0 {
		f.fail(i18n.T(ctx).BadAmount(f.text("amount")))
	}
	detail := map[string]any{"kind": "adjustment", "amountCents": a.Amount, "date": a.Date, "description": a.Description}
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "entry", Detail: detail, Append: true},
		func(q *labdb.Queries) (bool, error) {
			entry, posted, err := labdb.PostAdjustment(ctx, q, id, a)
			detail["entryId"] = entry
			return posted, err
		})
}

func reverseEntry(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	entry := f.int("entry")
	on := f.date("date", l.Today())
	why := f.text("description")
	detail := map[string]any{"entryId": entry, "date": on}
	if why != "" {
		detail["description"] = why
	}
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "reverse", Detail: detail, Append: true},
		func(q *labdb.Queries) (bool, error) {
			rev, err := labdb.ReverseMemberEntry(ctx, q, id, entry, on, why, actor)
			detail["reversalId"] = rev
			return err == nil, err
		})
}

// ------------------------------------------------------- the board's view

// boardView is what the board's forms on a member's page need.
func boardView(ctx context.Context, l *lab.Lab, m labdb.Member, status membership.Status, account labdb.MemberAccount, problem string) (*views.BoardView, error) {
	b := &views.BoardView{
		ID: m.ID, Version: m.Version, Status: status, Problem: problem, Today: l.Today(),
		Details: views.DetailsForm{
			FirstNames: m.FirstNames.String, LastName: m.LastName.String, Nick: m.Nick.String,
			Email: m.Email.String, Phone: m.Phone.String, Language: m.Language.String,
			Municipality: m.Municipality.String, Notes: m.Notes.String,
		},
	}
	if m.BirthYear.Valid {
		b.Details.BirthYear = strconv.FormatInt(m.BirthYear.Int64, 10)
	}
	if m.JoinedOn != nil {
		b.Details.JoinedOn = string(*m.JoinedOn)
	}

	var err error
	if b.Plans, err = planOptions(ctx, l, 0); err != nil {
		return nil, err
	}
	b.StartDefault = membership.FirstOfMonthOnOrAfter(l.Today())
	plans, err := l.Q.ListPlans(ctx, l.Today())
	if err != nil {
		return nil, err
	}
	b.PlanGroups = map[int64]string{}
	for _, p := range plans {
		b.PlanGroups[p.ID] = p.ExclusiveGroup.String
	}

	accounts, err := l.Q.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range accounts {
		if a.Archived == 1 || a.Role.String == ledger.Receivables {
			continue
		}
		o := views.Option{Value: a.ID, Label: a.Code + " " + a.Name}
		if a.Role.String == ledger.MembershipIncome {
			o.Selected = true
		}
		b.Accounts = append(b.Accounts, o)
	}

	for _, inv := range account.Invoices {
		if inv.Open > 0 {
			b.Invoices = append(b.Invoices, views.Option{
				Value: inv.ID, Label: fmt.Sprintf("%d · %s · %s", inv.ID, i18n.Date(ctx, inv.IssuedOn), i18n.Money(ctx, inv.Open)),
			})
		}
	}

	if b.Unmatched, err = unmatched(ctx, l.Q); err != nil {
		return nil, err
	}

	history, err := l.Q.MemberHistory(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	for i := len(history) - 1; i >= 0; i-- {
		h := history[i]
		b.History = append(b.History, views.HistoryLine{
			At: h.ChangedAt.Time, Actor: h.Actor, Action: h.Action, Detail: h.Detail.String,
		})
	}
	return b, nil
}

// statusWriter answers with a status other than 200 for a page rendered by
// code that does not set one.
type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (s *statusWriter) WriteHeader(code int) {
	if !s.wrote {
		s.wrote = true
		s.ResponseWriter.WriteHeader(code)
	}
}

func (s *statusWriter) Write(b []byte) (int, error) {
	s.WriteHeader(s.status)
	return s.ResponseWriter.Write(b)
}
