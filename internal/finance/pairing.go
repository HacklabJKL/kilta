package finance

// One bank can describe the same transactions in more than one file: Holvi's
// accounting journal has the bookkeeping categories but no ids, its account
// statement the ids but no categories. A stored transaction keeps both kinds
// of id (bank_id, computed_id), so a file that lists it again is recognised
// by its own kind of id. The first time a file of the other kind lists it,
// there is no id to go by, so the two are paired by what both files say.
//
// Both files give the booking day, the value day and the amount exactly; a
// transaction is only ever paired with one on the same booking day for the
// same amount that no file of the other kind has listed yet. The
// counterparty and the reference usually agree too, but not always (Holvi
// names an expense claim's payee differently in the two), so pairing goes in
// stages, each on what is left: value day, counterparty and reference; value
// day and counterparty; and last the value day alone, only where that leaves
// exactly one on each side. Within a stage, rows that agree on everything
// compared are interchangeable, so they pair in order. Whatever is left is a
// new transaction.

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/money"
)

// match is what one of a statement's transactions is among those stored.
type match struct {
	row    *labdb.BankTransaction // nil when it is new
	paired bool                   // first listed by a file of the other kind, recognised now
}

// matchAll finds, for each of a statement's transactions, the stored one it
// is, if any.
func matchAll(ctx context.Context, q *labdb.Queries, st bank.Statement) ([]match, error) {
	out := make([]match, len(st.Transactions))
	type key struct {
		on        date.Date
		amount    money.Cents
		hasBankID bool
	}
	var keys []key
	unknown := map[key][]int{}
	for i, t := range st.Transactions {
		row, err := storedByID(ctx, q, st.Source, t)
		if err != nil {
			return nil, err
		}
		if row != nil {
			out[i].row = row
			continue
		}
		k := key{t.BookedOn, t.Amount, t.BankID != ""}
		if _, ok := unknown[k]; !ok {
			keys = append(keys, k)
		}
		unknown[k] = append(unknown[k], i)
	}
	for _, k := range keys {
		hasBankID := int64(0)
		if k.hasBankID {
			hasBankID = 1
		}
		candidates, err := q.BankUnpaired(ctx, labdb.BankUnpairedParams{Source: st.Source, BookedOn: k.on, AmountCents: k.amount, HasBankID: hasBankID})
		if err != nil {
			return nil, err
		}
		for i, c := range pair(st.Transactions, unknown[k], candidates) {
			out[i] = match{row: &candidates[c], paired: true}
		}
	}
	return out, nil
}

// storedByID is the stored transaction with t's id, or nil.
func storedByID(ctx context.Context, q *labdb.Queries, source string, t bank.Transaction) (*labdb.BankTransaction, error) {
	var row labdb.BankTransaction
	var err error
	switch {
	case t.BankID != "":
		row, err = q.BankTransactionByBankID(ctx, labdb.BankTransactionByBankIDParams{Source: source, BankID: optional(t.BankID)})
	case t.ComputedID != "":
		row, err = q.BankTransactionByComputedID(ctx, labdb.BankTransactionByComputedIDParams{Source: source, ComputedID: optional(t.ComputedID)})
	default:
		return nil, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// pair pairs the transactions at idx (one booking day and amount) with the
// candidates, in stages. It returns, for each transaction paired, the index
// of its candidate.
func pair(txs []bank.Transaction, idx []int, candidates []labdb.BankTransaction) map[int]int {
	out := map[int]int{}
	if len(candidates) == 0 {
		return out
	}
	stages := []struct {
		key      func(valueDate *date.Date, counterparty, reference string) string
		oneToOne bool
	}{
		{key: func(v *date.Date, cp, ref string) string { return day(v) + "\x01" + normal(cp) + "\x01" + ref }},
		{key: func(v *date.Date, cp, _ string) string { return day(v) + "\x01" + normal(cp) }},
		{key: func(v *date.Date, _, _ string) string { return day(v) }, oneToOne: true},
	}
	left := append([]int(nil), idx...)
	free := make([]bool, len(candidates))
	for i := range free {
		free[i] = true
	}
	for _, s := range stages {
		var order []string
		mine := map[string][]int{}
		for _, i := range left {
			t := txs[i]
			k := s.key(t.ValueDate, t.Counterparty, t.Reference)
			if _, ok := mine[k]; !ok {
				order = append(order, k)
			}
			mine[k] = append(mine[k], i)
		}
		theirs := map[string][]int{}
		for c, row := range candidates {
			if free[c] {
				k := s.key(row.ValueDate, row.Counterparty.String, row.Reference.String)
				theirs[k] = append(theirs[k], c)
			}
		}
		var next []int
		for _, k := range order {
			a, b := mine[k], theirs[k]
			if s.oneToOne && (len(a) != 1 || len(b) != 1) {
				next = append(next, a...)
				continue
			}
			n := min(len(a), len(b))
			for j := range n {
				out[a[j]] = b[j]
				free[b[j]] = false
			}
			next = append(next, a[n:]...)
		}
		left = next
	}
	return out
}

func day(d *date.Date) string {
	if d == nil {
		return ""
	}
	return string(*d)
}

func normal(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), " ")) }

// merged is a stored transaction as it is once a file of the other kind has
// listed it too: each id kept, and the texts of the file with the bank's
// categories (the journal, which names an expense claim's purpose where the
// statement only says "Payment sent") wherever it has them; the other's fill
// in what is missing.
func merged(row labdb.BankTransaction, t bank.Transaction, categories bool) labdb.BankUpdateTransactionParams {
	pick := func(stored sql.NullString, given string) sql.NullString {
		if given != "" && (categories || !stored.Valid || stored.String == "") {
			return optional(given)
		}
		return stored
	}
	m := labdb.BankUpdateTransactionParams{
		ID: row.ID, BankID: row.BankID, ComputedID: row.ComputedID, ValueDate: row.ValueDate,
		Kind: pick(row.Kind, t.Kind), Counterparty: pick(row.Counterparty, t.Counterparty),
		Description: pick(row.Description, t.Description), Message: pick(row.Message, t.Message),
		Reference: pick(row.Reference, t.Reference),
	}
	if !m.BankID.Valid {
		m.BankID = optional(t.BankID)
	}
	if !m.ComputedID.Valid {
		m.ComputedID = optional(t.ComputedID)
	}
	if m.ValueDate == nil {
		m.ValueDate = t.ValueDate
	}
	return m
}
