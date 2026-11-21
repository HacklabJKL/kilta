package web

// The Import page: the board chooses files and imports them in one step.
// Nothing is asked first: importing the same file again stores and posts
// nothing twice, and the day members are credited from is worked out
// (finance.AutoCreditFrom). The page then says what was done, and first
// what needs someone's attention. Scripts do the same through the API
// (internal/api/bank.go).

import (
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

// maxImportFiles is how many files one upload takes.
const maxImportFiles = 12

// maxImportBody bounds an upload: the files and the rest of the form.
func maxImportBody() int64 { return int64(maxImportFiles)*int64(importer.MaxBytes()) + 1<<20 }

func registerImport(mux *http.ServeMux) {
	mux.HandleFunc("GET /import", board(importPage))
	mux.HandleFunc("POST /import", board(importFiles))
}

func importPage(w http.ResponseWriter, r *http.Request) {
	render(w, r, views.ImportView(newImportPage()))
}

func newImportPage() views.ImportPage {
	var p views.ImportPage
	for _, format := range importer.Formats {
		p.Formats = append(p.Formats, format.ID)
	}
	return p
}

// importFiles imports every file it can, each in a transaction of its own,
// in the order they came.
func importFiles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	b := i18n.B(ctx)
	page := newImportPage()
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBody())
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		page.Problem = b.TooMuch(maxImportFiles)
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		render(w, r, views.ImportView(page))
		return
	}
	headers := r.MultipartForm.File["files"]
	if len(headers) == 0 || len(headers) > maxImportFiles {
		page.Problem = b.TooMuch(maxImportFiles)
		w.WriteHeader(http.StatusUnprocessableEntity)
		render(w, r, views.ImportView(page))
		return
	}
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
		res, err := importFile(r, baseName(h.Filename), data)
		if err != nil {
			serverError(w, r, err)
			return
		}
		page.Files = append(page.Files, res)
	}
	render(w, r, views.ImportView(page))
}

// importFile reads a file, plans it to say what stops it, if anything, and
// imports it if nothing does. The error is for the database failing; a file
// that cannot be imported says why in the result.
func importFile(r *http.Request, name string, data []byte) (views.ImportedFile, error) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	res := views.ImportedFile{Name: name}
	file, reason, err := importer.Read(data)
	if reason != "" || err != nil {
		if err != nil {
			reason = importer.NotRecognised
		}
		res.Unknown = reason
		return res, nil
	}
	if file.Statement != nil {
		res.Plan, err = finance.PlanStatement(ctx, l.Q, name, file.Format, *file.Statement, nil)
	} else {
		res.Plan, err = finance.PlanProvider(ctx, l.Q, name, file.Format, *file.Provider, nil)
	}
	if err != nil || !res.Plan.Importable() {
		return res, err
	}
	by := auth.FromContext(ctx).Actor()
	words := i18n.BankWords(l.DefaultLanguage)
	if file.Statement != nil {
		res.Outcome, err = finance.ImportStatement(ctx, l.DB, name, file.Format, *file.Statement, nil, by, words)
	} else {
		res.Outcome, err = finance.ImportProvider(ctx, l.DB, name, file.Format, *file.Provider, nil, by, words)
	}
	if err != nil {
		// Planned importable a moment ago: something changed in between, or
		// the database failed. Either way the file is not imported.
		slog.ErrorContext(ctx, "importing a file failed", "format", file.Format, "err", err)
		res.Failed = err.Error()
		return res, nil
	}
	slog.InfoContext(ctx, "imported a file", "format", file.Format, "added", res.Outcome.Added, "posted", res.Outcome.Payments.Posted())
	res.Imported = true
	return res, nil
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
