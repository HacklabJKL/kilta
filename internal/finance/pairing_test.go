package finance_test

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
	"github.com/HacklabJKL/kilta/internal/money"
)

// The same January in Holvi's two files, with what tells them apart in real
// exports: one member paying the same twice on one day, a payment whose
// reference is only in the message, an expense claim the statement names by
// its payout instead of its payee, and a payment the journal does not have
// (a journal exported before it came in).
var januaryJournal = []holvitest.Row{
	{Booked: "02/01/2025", Type: "income", Category: "Jäsenmaksutulot", Payee: "Jäsen Testi", Description: member1, Total: "20"},
	{Booked: "02/01/2025", Type: "income", Category: "Jäsenmaksutulot", Payee: "Jäsen Testi", Description: member1, Total: "20"},
	{Booked: "03/01/2025", Type: "income", Category: "Luokittelemattomat", Payee: "Tuntematon", Description: "lahjoitus", Total: "10"},
	{Booked: "04/01/2025", Type: "expense", Category: "Tarvikkeet", Payee: "Matti Meikäläinen", Description: "Kuumavesipullot", Info: "Lämmikkeitä", Total: "-36.95"},
}

var januaryStatement = []holvitest.StatementRow{
	{Booked: "2 Jan 2025", Amount: "20", Counterparty: "JÄSEN TESTI", Description: "Payment received from JÄSEN TESTI", Reference: member1, FilingID: "a1"},
	{Booked: "2 Jan 2025", Amount: "20", Counterparty: "JÄSEN TESTI", Description: "Payment received from JÄSEN TESTI", Reference: member1, FilingID: "a2"},
	{Booked: "3 Jan 2025", Amount: "10", Counterparty: "Tuntematon", Description: "Payment received from Tuntematon", Message: "lahjoitus", FilingID: "a3"},
	{Booked: "4 Jan 2025", Amount: "-36.95", Description: "Payment sent to Matti Meikäläinen <matti@example.org>", Message: "Payment sent to Matti Meikäläinen <matti@example.org>", FilingID: "a4"},
	{Booked: "5 Jan 2025", Amount: "15", Counterparty: "JÄSEN TESTI", Description: "Payment received from JÄSEN TESTI", Reference: member1, FilingID: "a5"},
}

func statement(t *testing.T, rows []holvitest.StatementRow) bank.Statement {
	t.Helper()
	st, err := holvi.ParseStatement(holvitest.Statement(rows, holvitest.StatementOptions{}))
	if err != nil || len(st.Problems) > 0 {
		t.Fatal(err, st.Problems)
	}
	return st
}

// stored is every stored transaction, oldest first, as
// "bank id|computed?|category|description|posted?".
func stored(t *testing.T, conn *sql.DB) []string {
	t.Helper()
	rows, err := conn.Query(`SELECT COALESCE(t.bank_id, ''), t.computed_id IS NOT NULL, COALESCE(c.name, ''),
		COALESCE(t.description, ''), t.entry_id IS NOT NULL
		FROM bank_transaction t LEFT JOIN bank_category c ON c.id = t.category_id ORDER BY t.booked_on, t.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id, cat, desc string
		var computed, posted bool
		if err := rows.Scan(&id, &computed, &cat, &desc, &posted); err != nil {
			t.Fatal(err)
		}
		mark := func(b bool, s string) string {
			if b {
				return s
			}
			return "-"
		}
		out = append(out, strings.Join([]string{id, mark(computed, "computed"), cat, desc, mark(posted, "posted")}, "|"))
	}
	return out
}

var januaryCombined = []string{
	"a1|computed|Jäsenmaksutulot|" + member1 + "|posted",
	"a2|computed|Jäsenmaksutulot|" + member1 + "|posted",
	"a3|computed||lahjoitus|posted",
	"a4|computed|Tarvikkeet|Kuumavesipullot|-",
}

func TestAStatementAfterTheJournalAddsOnlyWhatTheJournalLacks(t *testing.T) {
	conn, q := open(t)
	period := holvitest.Options{Period: "01/01/2025 - 31/01/2025"}
	if _, err := importIt(conn, journal(t, januaryJournal, period), nil); err != nil {
		t.Fatal(err)
	}
	if b := balanceOf(t, q, 1); b != money.Euros(40) {
		t.Fatalf("after the journal %s", b)
	}

	st := statement(t, januaryStatement)
	p := plan(t, q, st, nil)
	if p.Paired != 4 || p.Fresh != 1 || p.Known != 0 || p.Payments[finance.AlreadyPosted].N != 3 || p.Payments[finance.ToMember].N != 1 {
		t.Fatalf("plan %+v", p)
	}
	out, err := importIt(conn, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Added != 1 || out.Paired != 4 || out.Payments.Posted() != 1 {
		t.Errorf("outcome %+v", out)
	}
	// Each payment credited once; the journal's categories and texts kept.
	if b := balanceOf(t, q, 1); b != money.Euros(55) {
		t.Errorf("member 1 %s", b)
	}
	want := append(append([]string(nil), januaryCombined...), "a5|-||Payment received from JÄSEN TESTI|posted")
	if got := stored(t, conn); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("stored:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Both again: each recognised by its own kind of id. The journal now
	// lacks the 5th, which the statement shows came in.
	if p := plan(t, q, st, nil); p.Known != 5 || p.Paired != 0 || p.Fresh != 0 {
		t.Errorf("statement again %+v", p)
	}
	if p := plan(t, q, journal(t, januaryJournal, period), nil); p.Known != 4 || p.Fresh != 0 || len(p.Missing) != 1 || p.Missing[0].BookedOn != "2025-01-05" {
		t.Errorf("journal again %+v", p)
	}
}

func TestAJournalAfterTheStatementCategorisesWhatItStored(t *testing.T) {
	conn, q := open(t)
	if _, err := importIt(conn, statement(t, januaryStatement), nil); err != nil {
		t.Fatal(err)
	}
	if b := balanceOf(t, q, 1); b != money.Euros(55) {
		t.Fatalf("after the statement %s", b)
	}
	out, err := importIt(conn, journal(t, januaryJournal, holvitest.Options{Period: "01/01/2025 - 31/01/2025"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Added != 0 || out.Paired != 4 || out.Recategorised != 0 || out.Payments.Posted() != 0 || out.Payments[finance.AlreadyPosted].N != 3 {
		t.Errorf("outcome %+v", out)
	}
	if b := balanceOf(t, q, 1); b != money.Euros(55) {
		t.Errorf("member 1 %s: credited twice?", b)
	}
	want := append(append([]string(nil), januaryCombined...), "a5|-||Payment received from JÄSEN TESTI|posted")
	if got := stored(t, conn); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("stored:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Rows that cannot be told apart are left apart rather than guessed: two
// payments of the same amount on the same day, from different people, with
// nothing else in common, become two transactions, not a wrong pair.
func TestAPairIsNotGuessed(t *testing.T) {
	conn, q := open(t)
	if _, err := importIt(conn, statement(t, []holvitest.StatementRow{
		{Booked: "2 Jan 2025", Amount: "20", Counterparty: "A", FilingID: "x1"},
		{Booked: "2 Jan 2025", Amount: "20", Counterparty: "B", FilingID: "x2"},
	}), nil); err != nil {
		t.Fatal(err)
	}
	p := plan(t, q, journal(t, []holvitest.Row{
		{Booked: "02/01/2025", Type: "income", Payee: "C", Description: "x", Total: "20"},
	}, holvitest.Options{Period: "02/01/2025 - 02/01/2025"}), nil)
	if p.Paired != 0 || p.Fresh != 1 || len(p.Missing) != 2 {
		t.Errorf("plan %+v", p)
	}
}
