package web

// The Import page: the board uploads bank statements, reviews what they
// would do, and imports the ones it ticks. Scripts do the same through the
// API (internal/api/bank.go).

import (
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

// maxImportFiles is how many files one upload takes.
const maxImportFiles = 12

// maxImportBody bounds an upload or a review form: the files, base64 on the
// way back, and the rest of the form.
func maxImportBody() int64 { return int64(maxImportFiles)*int64(importer.MaxBytes())*4/3 + 1<<20 }

func registerImport(mux *http.ServeMux) {
	mux.HandleFunc("GET /import", board(importPage))
	mux.HandleFunc("POST /import/review", board(importReview))
	mux.HandleFunc("POST /import/apply", board(importApply))
}

func importPage(w http.ResponseWriter, r *http.Request) {
	renderImportPage(w, r, "")
}

func renderImportPage(w http.ResponseWriter, r *http.Request, problem string) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	s, err := finance.LoadSetting(ctx, l.Q)
	if err != nil {
		serverError(w, r, err)
		return
	}
	f := views.ImportForm{Set: s.CreditFrom, Problem: problem}
	if f.Suggested, err = finance.SuggestCreditFrom(ctx, l.Q, l.Today()); err != nil {
		serverError(w, r, err)
		return
	}
	for _, format := range importer.Formats {
		f.Formats = append(f.Formats, format.ID)
	}
	if problem != "" {
		w.WriteHeader(http.StatusUnprocessableEntity)
	}
	render(w, r, views.ImportPage(f))
}

// readCreditFrom is the day in the form's credit_from field, if any.
func readCreditFrom(r *http.Request) (*date.Date, error) {
	v := strings.TrimSpace(r.FormValue("credit_from"))
	if v == "" {
		return nil, nil
	}
	d, err := date.Parse(v)
	if err != nil {
		return nil, errors.New("not a day: " + v)
	}
	return &d, nil
}

func importReview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBody())
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "the upload is too large or malformed", http.StatusRequestEntityTooLarge)
		return
	}
	creditFrom, err := readCreditFrom(r)
	if err != nil {
		renderImportPage(w, r, err.Error())
		return
	}
	headers := r.MultipartForm.File["files"]
	if len(headers) == 0 || len(headers) > maxImportFiles {
		renderImportPage(w, r, "Upload 1 to "+strconv.Itoa(maxImportFiles)+" files.")
		return
	}
	var files []upload
	for _, h := range headers {
		f, err := h.Open()
		if err != nil {
			serverError(w, r, err)
			return
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(importer.MaxBytes())+1))
		f.Close()
		if err != nil {
			serverError(w, r, err)
			return
		}
		files = append(files, upload{name: baseName(h.Filename), data: data})
	}
	review(w, r, files, creditFrom)
}

// upload is one file as sent.
type upload struct {
	name   string
	data   []byte
	picked bool
}

func review(w http.ResponseWriter, r *http.Request, files []upload, creditFrom *date.Date) {
	page := views.ImportReview{}
	for _, u := range files {
		file, reason, err := importer.Read(u.data)
		if reason != "" || err != nil {
			if err != nil {
				reason = importer.NotRecognised
			}
			page.Unknown = append(page.Unknown, views.ImportUnknown{Name: u.name, Reason: reason})
			continue
		}
		p, err := plan(r, u.name, file, creditFrom)
		if err != nil {
			serverError(w, r, err)
			return
		}
		if p.CreditFrom != nil {
			page.CreditFrom = string(*p.CreditFrom)
		}
		page.Files = append(page.Files, views.ImportFile{Index: len(page.Files), Name: u.name, Data: u.data, Plan: p})
	}
	render(w, r, views.ImportReviewPage(page))
}

// plan works out what importing a file would do.
func plan(r *http.Request, name string, file importer.File, creditFrom *date.Date) (finance.Plan, error) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	if file.Statement != nil {
		return finance.PlanStatement(ctx, l.Q, name, file.Format, *file.Statement, creditFrom)
	}
	return finance.PlanProvider(ctx, l.Q, name, file.Format, *file.Provider, creditFrom)
}

// baseName is a file's name without any directory a browser sent with it.
func baseName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	if name == "" {
		return "?"
	}
	return name
}

// readReviewForm reads the files back from the review form, by their place
// in it. Nothing in it is trusted: every file is read and planned again.
func readReviewForm(r *http.Request) ([]upload, error) {
	count, err := strconv.Atoi(r.FormValue("count"))
	if err != nil || count < 0 || count > maxImportFiles {
		return nil, errors.New("malformed import form")
	}
	files := make([]upload, count)
	for i := range count {
		f := func(name string) string { return r.FormValue(name + "_" + strconv.Itoa(i)) }
		data, err := base64.StdEncoding.DecodeString(f("data"))
		if err != nil || len(data) > importer.MaxBytes() {
			return nil, errors.New("malformed import form")
		}
		files[i] = upload{name: baseName(f("name")), data: data, picked: f("pick") == "1"}
	}
	return files, nil
}

// importApply imports the ticked files, each in a transaction of its own,
// with the day the review was made with.
func importApply(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBody())
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "the form is too large or malformed", http.StatusRequestEntityTooLarge)
		return
	}
	files, err := readReviewForm(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	creditFrom, err := readCreditFrom(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	l := lab.FromContext(ctx)
	b := i18n.B(ctx)
	words := i18n.BankWords(l.DefaultLanguage)
	by := auth.FromContext(ctx).Actor()
	var results []views.ImportResult
	for _, u := range files {
		if !u.picked {
			continue
		}
		res := views.ImportResult{Name: u.name}
		file, reason, err := importer.Read(u.data)
		switch {
		case reason != "":
			res.Message = b.Reason(reason)
		case err != nil:
			res.Message = err.Error()
		default:
			var out finance.Outcome
			if file.Statement != nil {
				out, err = finance.ImportStatement(ctx, l.DB, u.name, file.Format, *file.Statement, creditFrom, by, words)
			} else {
				out, err = finance.ImportProvider(ctx, l.DB, u.name, file.Format, *file.Provider, creditFrom, by, words)
			}
			if err != nil {
				slog.ErrorContext(ctx, "importing a file failed", "format", file.Format, "err", err)
				res.Message = err.Error()
				break
			}
			slog.InfoContext(ctx, "imported a file", "format", file.Format, "added", out.Added, "posted", out.Payments.Posted())
			res.OK, res.Message = true, b.Done(out)
		}
		results = append(results, res)
	}
	render(w, r, views.ImportResultsPage(results))
}
