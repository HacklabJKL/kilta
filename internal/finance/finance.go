// Package finance is the lab's bank account as a whole: Holvi's accounting
// journal stored as it is, with Holvi's categories; members credited from
// bank and Epassi payments; known balances and what follows from them.
//
// Unlike the system it replaces, bank data here does credit members: a
// payment carrying a member's reference is that member's payment, through
// labdb.RecordPayment, as one of Kilta's own would be. That makes one rule
// essential. The registry import (internal/importer/registry) already
// credited every payment up to the day its files were last updated, with no
// bank identifier to recognise them by. So each lab has a day from which
// bank and Epassi payments are credited (Setting.CreditFrom): it must come
// after every payment the registry import wrote, no registry payment may be
// imported on or after it, and it is set once and never moved. Rows before
// it are stored for the finance view and never posted.
package finance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/importer/registry"
	"github.com/HacklabJKL/kilta/internal/ledger"
)

// Setting is how the lab's bank data is imported.
type Setting struct {
	// The Business ID whose Holvi journals these are; "" until the first.
	BusinessID string
	// Bank and Epassi payments on or after this day credit members; nil
	// until it is set.
	CreditFrom *date.Date
	SetBy      string
}

// LoadSetting reads the lab's setting.
func LoadSetting(ctx context.Context, q *labdb.Queries) (Setting, error) {
	s, err := q.FinanceSetting(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return Setting{}, nil
	}
	if err != nil {
		return Setting{}, err
	}
	return Setting{BusinessID: s.HolviBusinessID.String, CreditFrom: s.CreditFromDate, SetBy: s.CreditFromSetBy.String}, nil
}

// IssueCode says what stops a file, or is worth a look. The words for each
// are in internal/i18n.
type IssueCode string

// What stops a file.
const (
	// The journal is for another Business ID than the lab's. Text: the lab's.
	OtherBusiness IssueCode = "other-business"
	// No day to credit members from has been set, or given.
	NoCreditFrom IssueCode = "no-credit-from"
	// The day given is not after the registry import's last payment. Date:
	// that payment's day.
	CreditFromTooEarly IssueCode = "credit-from-too-early"
	// The file itself has problems; they are listed with it.
	FileProblems IssueCode = "file-problems"
)

// Worth a look.
const (
	// Rows stored for the journal's period that it no longer lists. N.
	Missing IssueCode = "missing"
	// Money in before the day members are credited from: stored only. N.
	BeforeCreditFrom IssueCode = "before-credit-from"
)

// RegistryPaidOnOrAfterStart blocks a registry member file with a payment
// on or after the day bank data credits members from: bank data has the
// same payment. Date: that day.
const RegistryPaidOnOrAfterStart registry.IssueCode = "paid-on-or-after-bank-start"

// Issue is one thing about a file.
type Issue struct {
	Code IssueCode
	N    int
	Text string
	Date date.Date
}

// CheckCreditFrom refuses a day to credit members from that is not after
// every payment the registry import wrote. It returns the blocking issue, or
// nil.
func CheckCreditFrom(ctx context.Context, q *labdb.Queries, from date.Date) (*Issue, error) {
	last, err := q.FinanceLastRegistryPayment(ctx)
	if err != nil {
		return nil, err
	}
	if last != nil && from <= *last {
		return &Issue{Code: CreditFromTooEarly, Date: *last}, nil
	}
	return nil, nil
}

// SuggestCreditFrom is the day after the registry import's last payment, or
// today if it wrote none.
func SuggestCreditFrom(ctx context.Context, q *labdb.Queries, today date.Date) (date.Date, error) {
	last, err := q.FinanceLastRegistryPayment(ctx)
	if err != nil || last == nil {
		return today, err
	}
	return date.DaysAfter(*last, 1), nil
}

// SetCreditFrom sets the day members are credited from, once. Setting it
// again to the same day is fine; to another day is an error.
func SetCreditFrom(ctx context.Context, q *labdb.Queries, from date.Date, by string) error {
	s, err := LoadSetting(ctx, q)
	if err != nil {
		return err
	}
	if s.CreditFrom != nil {
		if *s.CreditFrom != from {
			return fmt.Errorf("members are already credited from bank data from %s", *s.CreditFrom)
		}
		return nil
	}
	if issue, err := CheckCreditFrom(ctx, q, from); err != nil {
		return err
	} else if issue != nil {
		return fmt.Errorf("bank data cannot credit members from %s: the registry import has a payment on %s", from, issue.Date)
	}
	return q.FinanceSetCreditFrom(ctx, labdb.FinanceSetCreditFromParams{
		CreditFromDate: &from, SetBy: sql.NullString{String: by, Valid: by != ""},
	})
}

// CheckRegistryPlan blocks a registry member file whose payments reach the
// day bank data credits members from: the bank data has those payments too.
func CheckRegistryPlan(ctx context.Context, q *labdb.Queries, p *registry.Plan) error {
	s, err := LoadSetting(ctx, q)
	if err != nil || s.CreditFrom == nil || p.AlreadyImported {
		return err
	}
	for _, e := range p.Entries {
		if e.Kind == registry.Payment && e.Date >= *s.CreditFrom {
			p.Blockers = append(p.Blockers, registry.Issue{Code: RegistryPaidOnOrAfterStart, Date: *s.CreditFrom})
			return nil
		}
	}
	return nil
}

// optionalAccount is an account Kilta creates the first time it needs it.
type optionalAccount struct {
	code, typ string
	name      map[string]string // by language
}

var optionalChart = map[string]optionalAccount{
	ledger.ProviderReceivable: {"1760", "asset", map[string]string{"fi": "ePassi-saamiset", "en": "Receivable from Epassi"}},
	ledger.ProviderFees:       {"7690", "expense", map[string]string{"fi": "Maksunvälityspalkkiot", "en": "Payment provider fees"}},
	ledger.OtherIncome:        {"3900", "income", map[string]string{"fi": "Muut tuotot", "en": "Other income"}},
}

// EnsureAccount is the lab's account with an optional role, created with a
// default code and a name in the lab's language if the lab has none.
func EnsureAccount(ctx context.Context, q *labdb.Queries, role, language string) (int64, error) {
	accounts, err := q.ListAccounts(ctx)
	if err != nil {
		return 0, err
	}
	for _, a := range accounts {
		if a.Role.String == role {
			return a.ID, nil
		}
	}
	def, ok := optionalChart[role]
	if !ok {
		return 0, fmt.Errorf("no default account for role %s", role)
	}
	if _, err := q.FinanceAccountByCode(ctx, def.code); err == nil {
		return 0, fmt.Errorf("account %s exists without the role %s; give an account that role", def.code, role)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	name := def.name[language]
	if name == "" {
		name = def.name["en"]
	}
	return q.CreateAccount(ctx, labdb.CreateAccountParams{
		Code: def.code, Name: name, Type: def.typ, Role: sql.NullString{String: role, Valid: true},
	})
}

// Words are the lab's words for what an import writes into its books.
type Words struct {
	BankPayment   string // a payment from the bank: "Pankkimaksu"
	EpassiPayment string // a payment through Epassi: "ePassi-maksu"
	EpassiPayout  string // Epassi paying the lab what it collected
	Language      string // for the names of accounts an import creates
}

func or(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

func optional(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
