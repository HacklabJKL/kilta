package finance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/ledger"
)

// optionalAccount is an account Kilta creates the first time it needs it.
type optionalAccount struct {
	code, typ string
	name      map[string]string // by language
}

var optionalChart = map[string]optionalAccount{
	ledger.ProviderReceivable: {"1760", "asset", map[string]string{"fi": "Saamiset maksunvälittäjiltä", "en": "Receivable from payment providers"}},
	ledger.ProviderFees:       {"7690", "expense", map[string]string{"fi": "Maksunvälityspalkkiot", "en": "Payment provider fees"}},
	ledger.OtherIncome:        {"3900", "income", map[string]string{"fi": "Muut tuotot", "en": "Other income"}},
	ledger.OpeningBalances:    {"2250", "equity", map[string]string{"fi": "Jäsenten avaavat saldot", "en": "Members' opening balances"}},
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
	if _, err := q.AccountByCode(ctx, def.code); err == nil {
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
