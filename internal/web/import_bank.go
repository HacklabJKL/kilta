package web

import (
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/importer/epassi"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

// bankForm is the bank part of the review form as it was sent back.
type bankForm struct {
	files []submitted
	// The day typed in the field, for reviewing again; and the day the
	// review shown was made with, the only one an import uses.
	creditFrom, reviewed *date.Date
}

// readBankForm reads the bank files back from a parsed review form. Nothing
// in it is trusted: every file is read and planned again.
func readBankForm(r *http.Request) (bankForm, error) {
	var b bankForm
	count := 0
	if v := r.PostFormValue("bank_count"); v != "" {
		var err error
		if count, err = strconv.Atoi(v); err != nil || count < 0 || count > maxImportFiles {
			return b, errors.New("malformed import form")
		}
	}
	day := func(name string) (*date.Date, error) {
		v := strings.TrimSpace(r.PostFormValue(name))
		if v == "" {
			return nil, nil
		}
		d, err := date.Parse(v)
		if err != nil {
			return nil, errors.New("malformed import form: not a day")
		}
		return &d, nil
	}
	var err error
	if b.creditFrom, err = day("credit_from"); err != nil {
		return b, err
	}
	if b.reviewed, err = day("credit_from_reviewed"); err != nil {
		return b, err
	}
	for i := range count {
		f := func(name string) string { return r.PostFormValue(name + "_" + strconv.Itoa(i)) }
		data, err := base64.StdEncoding.DecodeString(f("bank_data"))
		if err != nil {
			return b, errors.New("malformed import form")
		}
		b.files = append(b.files, submitted{
			File:   importer.File{Name: baseName(f("bank_name")), Data: data},
			picked: f("bank_pick") == "1", shown: f("bank_shown") == "1",
		})
	}
	return b, nil
}

// bankReview is the bank part of the review page.
func bankReview(r *http.Request, rev importer.Review, ticked map[string]bool, creditFrom *date.Date) (views.ImportBank, error) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	s, err := finance.LoadSetting(ctx, l.Q)
	if err != nil {
		return views.ImportBank{}, err
	}
	b := views.ImportBank{Set: s.CreditFrom}
	if b.Suggested, err = finance.SuggestCreditFrom(ctx, l.Q, l.Today()); err != nil {
		return b, err
	}
	switch {
	case s.CreditFrom != nil:
		b.Reviewed = string(*s.CreditFrom)
	case creditFrom != nil:
		b.Value, b.Reviewed = string(*creditFrom), string(*creditFrom)
	default:
		b.Value = string(b.Suggested) // shown, never used until reviewed
	}
	tick := func(name string, ok bool) bool {
		if t, seen := ticked[name]; seen {
			return ok && t
		}
		return ok
	}
	for _, j := range rev.Journals {
		b.Files = append(b.Files, views.ImportBankFile{Index: len(b.Files), Journal: j, Ticked: tick(j.FileName, j.Importable())})
	}
	for _, e := range rev.Epassi {
		b.Files = append(b.Files, views.ImportBankFile{Index: len(b.Files), Epassi: e, Ticked: tick(e.FileName, e.Importable())})
	}
	return b, nil
}

// applyBank imports the ticked bank and Epassi files, each in a transaction
// of its own, with the day the review was made with.
func applyBank(r *http.Request) []views.ImportResult {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	m, fm := i18n.T(ctx), i18n.F(ctx)
	form, err := readBankForm(r)
	if err != nil {
		return []views.ImportResult{{FileName: "—", Message: err.Error()}}
	}
	lf := i18n.FinanceFor(i18n.Lang(l.DefaultLanguage))
	words := finance.Words{
		BankPayment: lf.BankPaymentWord, EpassiPayment: lf.EpassiPaymentWord, EpassiPayout: lf.EpassiPayoutWord,
		Language: l.DefaultLanguage,
	}
	by := actor(r)
	var results []views.ImportResult
	for _, s := range form.files {
		if !s.picked {
			continue
		}
		res := views.ImportResult{FileName: s.Name}
		k, reason, ok := importer.Detect(s.Data)
		switch {
		case !ok:
			res.Message = m.ImportReason(reason)
		case k.ID == holvi.Kind:
			out, err := finance.ImportJournal(ctx, l.DB, s.Name, s.Data, form.reviewed, by, words)
			if err != nil {
				slog.ErrorContext(ctx, "importing a Holvi journal failed", "err", err)
				res.Message = err.Error()
				break
			}
			slog.InfoContext(ctx, "imported a Holvi journal", "added", out.Added, "posted", out.Payments.Posted())
			res.OK = true
			res.Message = fm.JournalDone(out.Added, out.Recategorised, out.Payments.Posted(), out.Payments.N[finance.ToSuspense])
		case k.ID == epassi.Kind:
			out, err := finance.ImportEpassi(ctx, l.DB, s.Name, s.Data, form.reviewed, by, words)
			if err != nil {
				slog.ErrorContext(ctx, "importing an Epassi export failed", "err", err)
				res.Message = err.Error()
				break
			}
			slog.InfoContext(ctx, "imported an Epassi export", "posted", out.Posted())
			res.OK = true
			res.Message = fm.EpassiDone(out.Posted(), out.N[finance.ToSuspense], out.N[finance.AlreadyPosted])
		default:
			res.Message = m.ImportReason(importer.NotRecognised)
		}
		results = append(results, res)
	}
	return results
}
