package web

import (
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/importer/registry"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

// These limits only stop accidents and abuse: a member file is a few
// kilobytes, and the old registry has a few hundred of them.
const (
	maxImportFiles = 500
	maxImportBody  = 32 << 20
)

func registerImport(mux *http.ServeMux) {
	mux.HandleFunc("GET /import", importPage)
	mux.HandleFunc("POST /import/preview", importPreview)
	mux.HandleFunc("POST /import/review", importReviewAgain)
	mux.HandleFunc("POST /import/apply", importApply)
}

// boardOnly lets the board through. Anyone else signed in gets not found:
// the page is not theirs to know about.
func boardOnly(w http.ResponseWriter, r *http.Request) bool {
	v := auth.FromContext(r.Context())
	switch {
	case v == nil:
		http.Redirect(w, r, auth.LoginURL(r), http.StatusSeeOther)
		return false
	case !v.Board:
		http.NotFound(w, r)
		return false
	}
	return true
}

// actor names who did something, for the books and the change log.
func actor(r *http.Request) string {
	v := auth.FromContext(r.Context())
	if v == nil || v.Subject == "" {
		return "dev-open"
	}
	if v.Name != "" {
		return v.Name + " (" + v.Subject + ")"
	}
	return v.Subject
}

func importPage(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	render(w, r, views.ImportUploadPage(""))
}

func uploadProblem(w http.ResponseWriter, r *http.Request, problem string) {
	w.WriteHeader(http.StatusBadRequest)
	render(w, r, views.ImportUploadPage(problem))
}

func statusOf(s string) (membership.Status, bool) {
	st := membership.Status(s)
	return st, slices.Contains(registry.Statuses, st)
}

// importPreview reads the dropped files and shows what each would become.
func importPreview(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	m := i18n.T(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBody)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		uploadProblem(w, r, m.ImportNoFiles)
		return
	}
	defer r.MultipartForm.RemoveAll()
	status, ok := statusOf(r.FormValue("status"))
	if !ok {
		status = membership.Active
	}
	headers := r.MultipartForm.File["files"]
	switch {
	case len(headers) == 0:
		uploadProblem(w, r, m.ImportNoFiles)
		return
	case len(headers) > maxImportFiles:
		uploadProblem(w, r, m.ImportTooMany(maxImportFiles))
		return
	}
	files := make([]importer.File, 0, len(headers))
	for _, h := range headers {
		f, err := h.Open()
		if err != nil {
			serverError(w, r, err)
			return
		}
		// One byte more than any kind takes is enough to say it is too large.
		data, err := io.ReadAll(io.LimitReader(f, int64(importer.MaxBytes())+1))
		f.Close()
		if err != nil {
			serverError(w, r, err)
			return
		}
		files = append(files, importer.File{Name: baseName(h.Filename), Data: data})
	}
	review(w, r, files, status, nil, nil)
}

// baseName is a file's name without any directory a browser sent with it.
func baseName(name string) string {
	return path.Base(strings.ReplaceAll(name, `\`, "/"))
}

// submitted is one member file as the review form sends it back.
type submitted struct {
	importer.File
	picked, shown bool
}

// readReviewForm reads the files and corrections back from the review form.
// Nothing in it is trusted: every file is read and planned again.
func readReviewForm(w http.ResponseWriter, r *http.Request) ([]submitted, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBody)
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	count, err := strconv.Atoi(r.PostFormValue("count"))
	if err != nil || count < 0 || count > maxImportFiles {
		return nil, errors.New("malformed import form")
	}
	var out []submitted
	for i := range count {
		f := func(name string) string { return r.PostFormValue(name + "_" + strconv.Itoa(i)) }
		data, err := base64.StdEncoding.DecodeString(f("data"))
		if err != nil {
			return nil, errors.New("malformed import form")
		}
		status, ok := statusOf(f("status"))
		if !ok {
			return nil, errors.New("malformed import form: no status")
		}
		first, last := f("first"), f("last")
		o := registry.Overrides{FirstNames: &first, LastName: &last, Status: &status, EndMonth: strings.TrimSpace(f("end"))}
		out = append(out, submitted{
			File:   importer.File{Name: baseName(f("name")), Data: data, Overrides: o},
			picked: f("pick") == "1", shown: f("shown") == "1",
		})
	}
	return out, nil
}

// importReviewAgain shows the review again with a person's corrections, so
// a file blocked by a wrong name split or end month can be fixed.
func importReviewAgain(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	subs, err := readReviewForm(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	bank, err := readBankForm(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	files := make([]importer.File, len(subs))
	// A file stays ticked or unticked as the person left it; one that could
	// not be ticked before is ticked once it can be imported.
	ticked := map[string]bool{}
	for i, s := range subs {
		files[i] = s.File
		ticked[s.Name] = s.picked || !s.shown
	}
	for _, b := range bank.files {
		files = append(files, b.File)
		ticked[b.Name] = b.picked || !b.shown
	}
	review(w, r, files, membership.Active, ticked, bank.creditFrom)
}

func review(w http.ResponseWriter, r *http.Request, files []importer.File, status membership.Status, ticked map[string]bool, creditFrom *date.Date) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	rev, err := importer.PlanWith(ctx, l.Q, files, status, l.Today(), creditFrom)
	if err != nil {
		serverError(w, r, err)
		return
	}
	var page views.ImportReview
	for i, p := range rev.Members {
		tick := p.Importable()
		if t, ok := ticked[p.FileName]; ok {
			tick = tick && t
		}
		page.Members = append(page.Members, views.ImportMember{Index: i, Plan: p, Ticked: tick})
	}
	for _, u := range rev.Unknown {
		page.Unknown = append(page.Unknown, views.ImportUnknown{Name: u.Name, Reason: u.Reason})
	}
	if rev.Bank() {
		if page.Bank, err = bankReview(r, rev, ticked, creditFrom); err != nil {
			serverError(w, r, err)
			return
		}
	}
	render(w, r, views.ImportReviewPage(page))
}

// importApply imports the ticked files, each member in a transaction of its
// own. Each file is planned again against the database as it is by then, so
// two files in one batch with the same id or key cannot both get in.
func importApply(w http.ResponseWriter, r *http.Request) {
	if !boardOnly(w, r) {
		return
	}
	ctx := r.Context()
	subs, err := readReviewForm(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	l := lab.FromContext(ctx)
	m := i18n.T(ctx)
	// The books are in the lab's language, whoever is looking.
	lm := i18n.For(i18n.Lang(l.DefaultLanguage))
	words := registry.Words{Fee: lm.ImportFeeName, Door: lm.ImportDoorFeeName, Payment: lm.ImportPaymentWord, Adjustment: lm.ImportAdjustmentWord}
	today, by := l.Today(), actor(r)

	var results []views.ImportResult
	for _, s := range subs {
		if !s.picked {
			continue
		}
		res := views.ImportResult{FileName: s.Name}
		if k, reason, ok := importer.Detect(s.Data); !ok || k.ID != registry.Kind {
			res.Message = m.ImportReason(reason)
			results = append(results, res)
			continue
		}
		p, err := importer.PlanMember(ctx, l.Q, s.Name, s.Data, *s.Overrides.Status, today, s.Overrides)
		if err != nil {
			serverError(w, r, err)
			return
		}
		res.MemberID = p.ID
		switch {
		case len(p.Blockers) > 0:
			res.MemberID, res.Issues = 0, p.Blockers
		case p.AlreadyImported:
			res.OK, res.Message = true, m.ImportAlreadyDone
		default:
			out, err := registry.Apply(ctx, l.DB, p, by, today, words)
			if err != nil {
				slog.ErrorContext(ctx, "importing a member file failed", "member", p.ID, "err", err)
				res.MemberID, res.Message = 0, err.Error()
				break
			}
			slog.InfoContext(ctx, "imported a member from the registry", "member", out.MemberID, "entries", out.Entries)
			res.OK, res.Keys, res.Door = true, out.Keys, out.Door
			res.Message = m.ImportDone(out.MemberID, out.Entries, i18n.Money(ctx, out.Balance))
		}
		results = append(results, res)
	}
	results = append(results, applyBank(r)...)
	render(w, r, views.ImportResultPage(results))
}
