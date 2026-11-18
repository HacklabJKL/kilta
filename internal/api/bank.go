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
		Summary:     "Review or import a bank statement",
		Tags:        []string{"Bank"},
		Description: "The body is a statement file exactly as the bank gave it; Kilta works out its format " +
			"from its content (GET /api/bank/formats lists them). Without apply, nothing is written: the answer " +
			"says what importing it would do. With apply, it is imported in one transaction: new transactions " +
			"are stored, stored ones take the bank's current category, and money in on or after the lab's " +
			"credit-from day is posted to members, invoices or suspense by its reference, once. Importing the " +
			"same file or an overlapping one again is safe. The lab's first import must give creditFrom. " +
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
	CreditFrom string `query:"creditFrom" format:"date" doc:"For the lab's first import: the day from which bank payments credit members. After the balances brought over from the old register, if any. Set once; ignored later."`
	RawBody    []byte `contentType:"application/octet-stream"`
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
		Statement  statementSummary `json:"statement"`
		Importable bool             `json:"importable"`
		Plan       finance.Plan     `json:"plan"`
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
	format, st, reason, err := importer.Read(in.RawBody)
	switch {
	case reason != "":
		return nil, huma.Error422UnprocessableEntity("not a statement Kilta reads: " + string(reason))
	case err != nil:
		return nil, huma.Error422UnprocessableEntity("cannot read it as " + format.ID + ": " + err.Error())
	}
	l := lab.FromContext(ctx)
	p, err := finance.PlanStatement(ctx, l.Q, name, format.ID, st, creditFrom)
	if err != nil {
		return nil, err
	}
	out := &importStatementOutput{}
	out.Body.Statement = statementSummary{
		Format: format.ID, Source: st.Source, BusinessID: st.BusinessID, From: st.From, To: st.To,
		Transactions: len(st.Transactions), Problems: st.Problems,
	}
	if out.Body.Statement.Problems == nil {
		out.Body.Statement.Problems = []bank.Problem{}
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
	words := finance.Words{BankPayment: i18n.BankFor(i18n.Lang(l.DefaultLanguage)).BankPaymentWord, Language: l.DefaultLanguage}
	o, err := finance.ImportStatement(ctx, l.DB, name, format.ID, st, creditFrom, auth.FromContext(ctx).Actor(), words)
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
