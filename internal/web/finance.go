package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/importer/xlsx"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

func registerFinance(mux *http.ServeMux) {
	mux.HandleFunc("GET /finance", financePage)
	mux.HandleFunc("POST /finance/balances", recordBalance)
	mux.HandleFunc("POST /finance/balances/delete", deleteBalance)
	mux.HandleFunc("GET /finance/transactions", transactionsPage)
	mux.HandleFunc("GET /finance/suspense", suspensePage)
	mux.HandleFunc("POST /finance/suspense/resolve", resolveSuspense)
	mux.HandleFunc("POST /finance/suspense/dismiss", dismissSuspense)
}

// pickYear is the year asked for if there are transactions for it, else the
// latest there are.
func pickYear(r *http.Request, years []int) int {
	if y, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil {
		for _, have := range years {
			if have == y {
				return y
			}
		}
	}
	if len(years) > 0 {
		return years[0]
	}
	return 0
}

func financePage(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	showFinance(w, r, "", http.StatusOK)
}

func showFinance(w http.ResponseWriter, r *http.Request, problem string, status int) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	f := views.FinanceReport{Problem: problem}
	var err error
	if f.Years, err = finance.Years(ctx, l.Q); err != nil {
		serverError(w, r, err)
		return
	}
	year := pickYear(r, f.Years)
	if year != 0 {
		if f.Report, err = finance.Report(ctx, l.Q, year); err != nil {
			serverError(w, r, err)
			return
		}
		f.DefaultDay = date.Date(strconv.Itoa(year-1) + "-12-31")
	} else {
		f.DefaultDay = l.Today()
	}
	if f.Recorded, err = finance.RecordedBalances(ctx, l.Q); err != nil {
		serverError(w, r, err)
		return
	}
	if f.Setting, err = finance.LoadSetting(ctx, l.Q); err != nil {
		serverError(w, r, err)
		return
	}
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	render(w, r, views.FinancePage(f))
}

func recordBalance(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	ctx := r.Context()
	l := lab.FromContext(ctx)
	on, err := date.Parse(strings.TrimSpace(r.PostFormValue("as_of")))
	amount, err2 := xlsx.Money(r.PostFormValue("amount"), false)
	if err != nil || err2 != nil {
		showFinance(w, r, i18n.F(ctx).BadBalance, http.StatusBadRequest)
		return
	}
	if err := finance.RecordBalance(ctx, l.Q, on, amount, actor(r)); err != nil {
		serverError(w, r, err)
		return
	}
	// The year the balance opens, for a 31.12. one; else the year it is in.
	year := on.Time().Year()
	if strings.HasSuffix(string(on), "-12-31") {
		year++
	}
	http.Redirect(w, r, "/finance?year="+strconv.Itoa(year), http.StatusSeeOther)
}

func deleteBalance(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	ctx := r.Context()
	if on, err := date.Parse(r.PostFormValue("as_of")); err == nil {
		if err := lab.FromContext(ctx).Q.FinanceDeleteBalance(ctx, on); err != nil {
			serverError(w, r, err)
			return
		}
	}
	http.Redirect(w, r, "/finance", http.StatusSeeOther)
}

func transactionsPage(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	ctx := r.Context()
	l := lab.FromContext(ctx)
	years, err := finance.Years(ctx, l.Q)
	if err != nil {
		serverError(w, r, err)
		return
	}
	f := views.FinanceTransactions{Years: years}
	if r.URL.Query().Get("year") != "0" {
		f.Year = pickYear(r, years)
	}
	f.Category, _ = strconv.ParseInt(r.URL.Query().Get("category"), 10, 64)
	cats, err := l.Q.FinanceCategories(ctx)
	if err != nil {
		serverError(w, r, err)
		return
	}
	for _, c := range cats {
		f.Categories = append(f.Categories, views.FinanceCategory{ID: c.ID, Name: c.Name})
	}
	if f.Rows, err = finance.Transactions(ctx, l.Q, finance.Filter{Year: f.Year, Category: f.Category}); err != nil {
		serverError(w, r, err)
		return
	}
	render(w, r, views.FinanceTransactionsPage(f))
}

func suspensePage(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	showSuspense(w, r, "", http.StatusOK)
}

func showSuspense(w http.ResponseWriter, r *http.Request, problem string, status int) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	items, err := finance.Suspense(ctx, l.Q)
	if err != nil {
		serverError(w, r, err)
		return
	}
	members, err := l.Q.ListMembers(ctx)
	if err != nil {
		serverError(w, r, err)
		return
	}
	f := views.FinanceSuspense{Items: items, Problem: problem}
	for _, m := range members {
		f.Members = append(f.Members, views.SuspenseMember{ID: m.ID, Name: labdb.DisplayName(m.FirstNames, m.LastName)})
	}
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	render(w, r, views.FinanceSuspensePage(f))
}

func resolveSuspense(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	ctx := r.Context()
	l := lab.FromContext(ctx)
	entry, err1 := strconv.ParseInt(r.PostFormValue("entry"), 10, 64)
	member, err2 := strconv.ParseInt(r.PostFormValue("member"), 10, 64)
	var invoice int64
	if v := strings.TrimSpace(r.PostFormValue("invoice")); v != "" {
		var err error
		if invoice, err = strconv.ParseInt(v, 10, 64); err != nil {
			err2 = err
		}
	}
	if err1 != nil || err2 != nil {
		showSuspense(w, r, i18n.F(ctx).SuspenseProblem(i18n.F(ctx).AssignMember), http.StatusBadRequest)
		return
	}
	if _, err := finance.Resolve(ctx, l.DB, entry, member, invoice, l.Today(), actor(r)); err != nil {
		showSuspense(w, r, i18n.F(ctx).SuspenseProblem(err.Error()), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/finance/suspense", http.StatusSeeOther)
}

func dismissSuspense(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	ctx := r.Context()
	l := lab.FromContext(ctx)
	entry, err := strconv.ParseInt(r.PostFormValue("entry"), 10, 64)
	if err == nil {
		_, err = finance.Dismiss(ctx, l.DB, entry, l.Today(), actor(r), l.DefaultLanguage)
	}
	if err != nil {
		showSuspense(w, r, i18n.F(ctx).SuspenseProblem(err.Error()), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/finance/suspense", http.StatusSeeOther)
}
