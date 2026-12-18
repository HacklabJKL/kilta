package api

// Bank statements through the API, for scripts that fetch them from the bank
// (holvi-playwright, say) and want them in Kilta without a person uploading
// them. It is the Import page's review and import in one call.

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/lab"
)

func registerBank(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "import-bank-statement",
		Method:      http.MethodPost,
		Path:        "/api/bank/statements",
		Summary:     "Review or import a bank statement or a provider's report",
		Tags:        []string{"Bank"},
		Description: "The body is a file exactly as the bank, or a payment provider such as Epassi, gave it; " +
			"Kilta works out its format " +
			"from its content (GET /api/bank/formats lists them). Without apply, nothing is written: the answer " +
			"says what importing it would do. With apply, it is imported in one transaction: new transactions " +
			"are stored, stored ones take the bank's current category, and money in is posted to members, " +
			"invoices or suspense by its reference, once, unless it comes before the lab's credit-from day " +
			"(see creditFrom), in which case it is only stored, and linked to the member's past payment " +
			"(POST /api/members/{id}/past-entries) of the same amount on the same day if there is one; a provider's " +
			"payout settles what the provider owed. A provider's report credits members the gross of each " +
			"payment, its commission being the lab's cost. Importing the " +
			"same file or an overlapping one again is safe. " +
			"A file that cannot be imported is 422 with apply, and lists its blockers either way. Board only.",
		MaxBodyBytes: int64(importer.MaxBytes()),
	}, importStatement)

	huma.Register(api, huma.Operation{
		OperationID: "list-bank-formats",
		Method:      http.MethodGet,
		Path:        "/api/bank/formats",
		Summary:     "Statement formats Kilta reads",
		Tags:        []string{"Bank"},
	}, listFormats)
}

type importStatementInput struct {
	Name       string `query:"name" doc:"The file's name, for the import's record and messages." example:"Accounting_journal_2026.xlsx"`
	Apply      bool   `query:"apply" doc:"Import it. Without, only say what importing it would do."`
	CreditFrom string `query:"creditFrom" format:"date" doc:"The day from which bank payments credit members, when members' balances already count the payments before it. Set once, by the first import that gives it or that follows an opening balance or past entry (POST /api/members/{id}/opening-balance, POST /api/members/{id}/past-entries), which sets the day after the latest one; ignored once set. Without either, every payment credits."`
	RawBody    []byte `contentType:"application/octet-stream"`
}

type providerSummary struct {
	Format   string         `json:"format"`
	Source   string         `json:"source"`
	Name     string         `json:"name"`
	Payments int            `json:"payments"`
	Skipped  int            `json:"skipped"`
	Problems []bank.Problem `json:"problems"`
}

type statementSummary struct {
	Format       string         `json:"format"`
	Source       string         `json:"source"`
	BusinessID   string         `json:"businessId,omitempty"`
	From         date.Date      `json:"from,omitempty" format:"date"`
	To           date.Date      `json:"to,omitempty" format:"date"`
	Transactions int            `json:"transactions"`
	Problems     []bank.Problem `json:"problems"`
}

type importStatementOutput struct {
	Body struct {
		// One of these two.
		Statement  *statementSummary `json:"statement,omitempty"`
		Provider   *providerSummary  `json:"provider,omitempty"`
		Importable bool              `json:"importable"`
		Plan       finance.Plan      `json:"plan"`
		// Only with apply.
		Outcome *finance.Outcome `json:"outcome,omitempty"`
	}
}

func importStatement(ctx context.Context, in *importStatementInput) (*importStatementOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	var creditFrom *date.Date
	if v := strings.TrimSpace(in.CreditFrom); v != "" {
		d, err := date.Parse(v)
		if err != nil {
			return nil, huma.Error400BadRequest("creditFrom is not a day: " + v)
		}
		creditFrom = &d
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "api"
	}
	file, reason, err := importer.Read(in.RawBody)
	switch {
	case reason != "":
		return nil, huma.Error422UnprocessableEntity("not a file Kilta reads: " + string(reason))
	case err != nil:
		return nil, huma.Error422UnprocessableEntity("cannot read it as " + file.Format + ": " + err.Error())
	}
	l := lab.FromContext(ctx)
	out := &importStatementOutput{}
	var p finance.Plan
	if st := file.Statement; st != nil {
		p, err = finance.PlanStatement(ctx, l.Q, name, file.Format, *st, creditFrom)
		out.Body.Statement = &statementSummary{
			Format: file.Format, Source: st.Source, BusinessID: st.BusinessID, From: st.From, To: st.To,
			Transactions: len(st.Transactions), Problems: nonNil(st.Problems),
		}
	} else {
		ps := file.Provider
		p, err = finance.PlanProvider(ctx, l.Q, name, file.Format, *ps, creditFrom)
		out.Body.Provider = &providerSummary{
			Format: file.Format, Source: ps.Source, Name: ps.Name, Payments: len(ps.Payments),
			Skipped: ps.Skipped, Problems: nonNil(ps.Problems),
		}
	}
	if err != nil {
		return nil, err
	}
	out.Body.Importable, out.Body.Plan = p.Importable(), p
	if !in.Apply {
		return out, nil
	}
	if !p.Importable() {
		codes := make([]string, len(p.Blockers))
		for i, b := range p.Blockers {
			codes[i] = string(b.Code)
		}
		return nil, huma.Error422UnprocessableEntity("cannot be imported: " + strings.Join(codes, ", "))
	}
	words := i18n.BankWords(l.DefaultLanguage)
	by := auth.FromContext(ctx).Actor()
	var o finance.Outcome
	if file.Statement != nil {
		o, err = finance.ImportStatement(ctx, l.DB, name, file.Format, *file.Statement, creditFrom, by, words)
	} else {
		o, err = finance.ImportProvider(ctx, l.DB, name, file.Format, *file.Provider, creditFrom, by, words)
	}
	if err != nil {
		return nil, err
	}
	out.Body.Outcome = &o
	return out, nil
}

type listFormatsOutput struct {
	Body struct {
		Formats []string `json:"formats"`
	}
}

func listFormats(ctx context.Context, _ *struct{}) (*listFormatsOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	out := &listFormatsOutput{}
	for _, f := range importer.Formats {
		out.Body.Formats = append(out.Body.Formats, f.ID)
	}
	return out, nil
}

func nonNil(p []bank.Problem) []bank.Problem {
	if p == nil {
		return []bank.Problem{}
	}
	return p
}
