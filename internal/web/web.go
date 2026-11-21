// Package web serves the HTML pages.
package web

//go:generate go tool templ generate

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

//go:embed static
var static embed.FS

// Register adds the pages, and the sign-in routes of a, to mux.
func Register(mux *http.ServeMux, a *auth.Auth) {
	mux.Handle("GET /static/", http.FileServerFS(static))
	mux.HandleFunc("GET /{$}", home)
	dir := registerDirectory(mux, a)
	mux.HandleFunc("GET /members/{id}", dir.around(memberPage(views.PageOverview)))
	mux.HandleFunc("GET /members/{id}/ledger", memberPage(views.PageLedger))
	mux.HandleFunc("GET /members/{id}/history", memberPage(views.PageHistory))
	mux.HandleFunc("POST /lang", setLanguage)
	registerBoard(mux)
	registerAccess(mux)
	registerImport(mux)
	registerFinance(mux)

	a.Pages = auth.Pages{
		Expired: func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			render(w, r, views.ExpiredPage())
		},
		Failed: func(w http.ResponseWriter, r *http.Request, status int) {
			w.WriteHeader(status)
			render(w, r, views.FailedPage(status == http.StatusServiceUnavailable && !hasSignIn(r)))
		},
	}
	mux.HandleFunc("GET /auth/login", a.Login)
	mux.HandleFunc("GET /auth/callback", a.Callback)
	mux.HandleFunc("POST /auth/logout", a.Logout)
	mux.HandleFunc("GET /auth/unlinked", unlinked)
	mux.HandleFunc("GET /auth/signed-out", func(w http.ResponseWriter, r *http.Request) {
		render(w, r, views.SignedOutPage())
	})
}

func hasSignIn(r *http.Request) bool {
	_, ok := auth.ConfigOf(lab.FromContext(r.Context()).Lab)
	return ok
}

// home sends everyone to where they belong: the board to the member list, a
// member to their own page, and someone not linked yet to the page saying so.
func home(w http.ResponseWriter, r *http.Request) {
	v := auth.FromContext(r.Context())
	switch {
	case v == nil:
		http.Redirect(w, r, auth.LoginURL(r), http.StatusSeeOther)
	case v.Board:
		membersPage(w, r)
	case v.Linked():
		http.Redirect(w, r, "/members/"+strconv.FormatInt(v.MemberID, 10), http.StatusSeeOther)
	case v.DirectoryAdmin:
		// A directory administrator who is not on the board has the Access
		// page and nothing else here.
		http.Redirect(w, r, "/access", http.StatusSeeOther)
	default:
		http.Redirect(w, r, "/auth/unlinked", http.StatusSeeOther)
	}
}

func unlinked(w http.ResponseWriter, r *http.Request) {
	v := auth.FromContext(r.Context())
	if v == nil {
		http.Redirect(w, r, auth.LoginURL(r), http.StatusSeeOther)
		return
	}
	if v.Linked() || v.Board {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	render(w, r, views.UnlinkedPage(v.Subject, v.Roles))
}

func membersPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	rows, err := l.Q.ListMembers(ctx)
	if err != nil {
		serverError(w, r, err)
		return
	}
	fees, err := labdb.MonthlyFeeByMember(ctx, l.Q, l.Today())
	if err != nil {
		serverError(w, r, err)
		return
	}
	status, err := labdb.StatusByMember(ctx, l.Q)
	if err != nil {
		serverError(w, r, err)
		return
	}

	out := make([]views.MemberRow, len(rows))
	sum := views.MemberSummary{Count: len(rows)}
	for i, row := range rows {
		s, ok := status[row.ID]
		if !ok {
			s = membership.Applicant
		}
		balance, fee := row.BalanceCents, fees[row.ID]
		out[i] = views.MemberRow{
			ID:         row.ID,
			Name:       labdb.DisplayName(row.FirstNames, row.LastName),
			Nick:       row.Nick.String,
			Reference:  row.Reference.String,
			Status:     s,
			Fee:        fee,
			Balance:    balance,
			MonthsOwed: membership.MonthsOwed(balance, fee),
			ChargedTo:  row.LastChargedPeriod,
		}
		if s == membership.Active {
			sum.Monthly += fee
		}
		if balance < 0 {
			sum.InDebt++
			sum.Outstanding += balance
		}
	}
	render(w, r, views.MembersPage(out, sum))
}

// memberPage serves one part of a member's page. The board may open one of
// its forms on the overview with ?do=.
func memberPage(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		v := auth.FromContext(ctx)
		switch {
		case v == nil:
			http.Redirect(w, r, auth.LoginURL(r), http.StatusSeeOther)
			return
		case !v.MaySee(id), page == views.PageHistory && !v.Board:
			// Not found rather than forbidden: whether a member exists is not
			// someone else's business.
			http.NotFound(w, r)
			return
		}
		do := ""
		if page == views.PageOverview {
			do = r.URL.Query().Get("do")
		}
		showMember(w, r, id, page, do, "")
	}
}

// showMember renders a part of a member's page; for the board, with its
// actions and the form do names open at the top, saying why it was not
// saved if problem is set.
func showMember(w http.ResponseWriter, r *http.Request, id int64, page, do, problem string) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	m, err := l.Q.GetMember(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	intervals, err := labdb.Intervals(ctx, l.Q, id)
	if err != nil {
		serverError(w, r, err)
		return
	}
	account, err := labdb.LoadMemberAccount(ctx, l.Q, id)
	if err != nil {
		serverError(w, r, err)
		return
	}
	oldRefs, err := l.Q.ReferenceAliases(ctx, id)
	if err != nil {
		serverError(w, r, err)
		return
	}
	charges, err := l.Q.RecurringChargesOfMember(ctx, id)
	if err != nil {
		serverError(w, r, err)
		return
	}

	view := views.MemberView{
		ID:            id,
		Page:          page,
		Name:          labdb.DisplayName(m.FirstNames, m.LastName),
		Nick:          m.Nick.String,
		Reference:     m.Reference.String,
		OldReferences: oldRefs,
		Status:        membership.StatusOf(intervals),
		JoinedOn:      m.JoinedOn,
		Fee:           membership.MonthlyFee(labdb.Recurring(charges), l.Today()),
	}
	// The member's lines on the receivables account. Shown from the member's
	// side, like a bank account: a credit adds to their balance, a debit
	// takes from it. The running balance adds up oldest first; the page
	// shows newest first.
	for _, e := range account.Lines {
		amount := e.CreditCents - e.DebitCents
		view.Balance += amount
		view.Charged += e.DebitCents
		view.Paid += e.CreditCents
		description := e.LineDescription.String
		if description == "" {
			description = e.Description
		}
		if e.Period != nil {
			description = e.ChargeName.String + " · " + periodLabel(ctx, *e.Period, e.EveryMonths.Int64)
		}
		kind := "credit"
		if e.DebitCents > 0 {
			kind = "debit"
		}
		view.Ledger = append(view.Ledger, views.LedgerLine{
			Entry: e.EntryID, Date: e.EntryDate, Kind: kind, Description: description,
			Invoice: e.InvoiceID.Int64, Amount: amount, After: view.Balance,
		})
	}
	slices.Reverse(view.Ledger)
	for _, inv := range account.Invoices {
		view.Invoices = append(view.Invoices, views.InvoiceLine{
			ID: inv.ID, IssuedOn: inv.IssuedOn, DueOn: inv.DueOn, Reference: inv.Reference.String,
			Total: inv.TotalCents, Open: inv.Open,
		})
	}
	if view.Door, err = doorAccess(r, id); err != nil {
		serverError(w, r, err)
		return
	}
	if v := auth.FromContext(ctx); v != nil && v.Board {
		if view.Board, err = boardView(ctx, l, m, view.Status, account, problem); err != nil {
			serverError(w, r, err)
			return
		}
		view.Email, view.Phone = m.Email.String, m.Phone.String
		if slices.Contains(views.Doable, do) && (do != views.DoReverse || len(view.Board.Entries) > 0) {
			view.Do = do
		}
		// A door access form that was refused says why above the form.
		if (view.Do == views.DoCredential || view.Do == views.DoCapability) && view.Door.Error != "" {
			view.Board.Problem = i18n.T(ctx).DoorError(view.Door.Error)
			view.Door.Error = ""
		}
	}
	if page == views.PageOverview {
		view.SSO = ssoSection(w, r, m)
	}
	render(w, r, views.MemberPage(view))
}

// periodLabel names a period of a recurring charge: the month for a monthly
// charge on the 1st ("marraskuu 2026"), otherwise the day it fell on.
func periodLabel(ctx context.Context, p date.Date, everyMonths int64) string {
	if everyMonths == 1 && p == date.PeriodOf(p) {
		return i18n.Period(ctx, p)
	}
	return i18n.Date(ctx, p)
}

// setLanguage remembers the language someone picked and sends them back to
// the page they were on.
func setLanguage(w http.ResponseWriter, r *http.Request) {
	l := i18n.Lang(r.FormValue("lang"))
	if !slices.Contains(i18n.Languages, l) {
		http.Error(w, "Unknown language", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: i18n.CookieName, Value: string(l), Path: "/",
		MaxAge: int((365 * 24 * time.Hour).Seconds()), HttpOnly: true, Secure: r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, backTo(r), http.StatusSeeOther)
}

// backTo is the path of the page a form was posted from, if it was on this
// site, so the redirect can never send someone elsewhere.
func backTo(r *http.Request) string {
	ref := r.Header.Get("Referer")
	if i := strings.Index(ref, "://"); i >= 0 {
		rest := ref[i+3:]
		host, path, _ := strings.Cut(rest, "/")
		if host == r.Host && !strings.HasPrefix(path, "/") {
			return "/" + path
		}
	}
	return "/"
}

func render(w http.ResponseWriter, r *http.Request, c templ.Component) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	// Component styles are inline <style> blocks, so styles allow inline;
	// scripts do not. Forms post to this site only, plus the lab's sign-in
	// provider: signing out posts here and is redirected there to end its
	// session too, and browsers apply form-action to that redirect.
	formAction := "'self'"
	if cfg, ok := auth.ConfigOf(lab.FromContext(r.Context()).Lab); ok {
		if u, err := url.Parse(cfg.Issuer); err == nil && u.Host != "" {
			formAction += " " + u.Scheme + "://" + u.Host
		}
	}
	h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; form-action "+formAction)
	if err := c.Render(views.WithPath(r.Context(), r.URL.Path), w); err != nil {
		slog.ErrorContext(r.Context(), "rendering a page", "path", r.URL.Path, "err", err)
	}
}

func serverError(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "err", err)
	http.Error(w, "Internal error", http.StatusInternalServerError)
}
