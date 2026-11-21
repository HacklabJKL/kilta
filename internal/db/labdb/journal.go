package labdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/ledger"
)

// Post writes a journal entry, refusing it if it does not balance. posted is
// false when the entry already existed (the same period of a recurring
// charge, or the same imported transaction); that is not an error.
//
// Call it with Queries on a transaction, so an entry is never half written.
func Post(ctx context.Context, q *Queries, e ledger.Entry) (id int64, posted bool, err error) {
	if err := e.Validate(); err != nil {
		return 0, false, err
	}
	id, err = q.CreateEntry(ctx, CreateEntryParams{
		EntryDate:         e.Date,
		Description:       e.Description,
		RecurringChargeID: optionalID(e.RecurringChargeID),
		Period:            e.Period,
		Source:            optional(e.Source),
		SourceID:          optional(e.SourceID),
		Reference:         optional(e.Reference),
		Counterparty:      optional(e.Counterparty),
		Message:           optional(e.Message),
		ReversesID:        optionalID(e.Reverses),
		RelatesToID:       optionalID(e.RelatesTo),
		CreatedBy:         optional(e.CreatedBy),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	for _, l := range e.Lines {
		if err := q.AddLine(ctx, AddLineParams{
			EntryID:     id,
			AccountID:   l.AccountID,
			MemberID:    optionalID(l.MemberID),
			InvoiceID:   optionalID(l.InvoiceID),
			DebitCents:  l.Debit,
			CreditCents: l.Credit,
			Description: optional(l.Description),
		}); err != nil {
			return 0, false, err
		}
	}
	return id, true, nil
}

// Reverse undoes a journal entry with a new one dated on, which swaps every
// debit and credit. The original stays, as journal entries always do.
func Reverse(ctx context.Context, db *sql.DB, entryID int64, on date.Date, why, by string) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := reverse(ctx, New(tx), entryID, on, why, by)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// ErrAlreadyReversed means an entry has a reversing entry already.
var ErrAlreadyReversed = errors.New("the entry is already reversed")

func reverse(ctx context.Context, q *Queries, entryID int64, on date.Date, why, by string) (int64, error) {
	rows, err := q.LinesOfEntry(ctx, entryID)
	if err != nil {
		return 0, err
	}
	original := ledger.Entry{Lines: make([]ledger.Line, len(rows))}
	for i, l := range rows {
		original.Lines[i] = ledger.Line{
			AccountID: l.AccountID, MemberID: l.MemberID.Int64, InvoiceID: l.InvoiceID.Int64,
			Debit: l.DebitCents, Credit: l.CreditCents, Description: l.Description.String,
		}
	}
	id, posted, err := Post(ctx, q, original.Reversal(entryID, on, why, by))
	if err != nil {
		return 0, err
	}
	if !posted {
		return 0, fmt.Errorf("entry %d: %w", entryID, ErrAlreadyReversed)
	}
	return id, nil
}

// Accounts is the lab's accounts by the role Kilta posts to them in.
type Accounts map[string]int64

// LoadAccounts reads the accounts that have a role.
func LoadAccounts(ctx context.Context, q *Queries) (Accounts, error) {
	rows, err := q.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	a := Accounts{}
	for _, r := range rows {
		if r.Role.Valid {
			a[r.Role.String] = r.ID
		}
	}
	for _, role := range ledger.Roles {
		if a[role] == 0 {
			return nil, fmt.Errorf("the chart of accounts has no %s account", role)
		}
	}
	return a, nil
}

// DefaultAccount is one account of the chart a new lab starts with.
type DefaultAccount struct {
	Code, Type, Role string
	Name             map[string]string // by language
}

// DefaultChart is what a new lab starts with: just the accounts Kilta posts
// to, numbered like a Finnish association's chart of accounts. A lab renames,
// renumbers and adds to it as its bookkeeping needs.
var DefaultChart = []DefaultAccount{
	{"1700", "asset", ledger.Receivables, map[string]string{"fi": "Jäsenmaksusaamiset", "en": "Member receivables"}},
	{"1910", "asset", ledger.Bank, map[string]string{"fi": "Pankkitili", "en": "Bank account"}},
	{"2990", "liability", ledger.Suspense, map[string]string{"fi": "Selvittämättömät suoritukset", "en": "Unallocated receipts"}},
	{"3000", "income", ledger.MembershipIncome, map[string]string{"fi": "Jäsenmaksutuotot", "en": "Membership fee income"}},
	{"8500", "expense", ledger.CreditLosses, map[string]string{"fi": "Luottotappiot", "en": "Credit losses"}},
}

// SetUpAccounts gives a new lab the default chart of accounts, named in its
// language. It does nothing if the lab already has accounts.
func SetUpAccounts(ctx context.Context, db *sql.DB, language string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := New(tx)
	n, err := q.CountAccounts(ctx)
	if err != nil || n > 0 {
		return err
	}
	for _, a := range DefaultChart {
		name := a.Name[language]
		if name == "" {
			name = a.Name["en"]
		}
		if _, err := q.CreateAccount(ctx, CreateAccountParams{
			Code: a.Code, Name: name, Type: a.Type, Role: optional(a.Role),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func optionalID(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id != 0} }
