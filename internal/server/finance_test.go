package server_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
	"github.com/HacklabJKL/kilta/internal/reference"
)

func TestTheBoardReadsTheFinancesAndMatchesWhatIsLeft(t *testing.T) {
	h := setup(t, true)
	// Fake data only: member 1's reference, a payment from member 1's name
	// with no reference, and a gift.
	journal := holvitest.Journal([]holvitest.Row{
		{Booked: "05/02/2026", Type: "income", Category: "Jäsenmaksutulot", Payee: "Testi Jyväskyläläinen", Description: reference.ForMember(1), Total: "20"},
		{Booked: "06/02/2026", Type: "income", Payee: "JYVÄSKYLÄLÄINEN TESTI", Description: "jäsenmaksu", Total: "20"},
		{Booked: "07/02/2026", Type: "income", Payee: "Lahjoittaja", Description: "lahja", Total: "50"},
		{Booked: "10/02/2026", Type: "expense", Category: "Vuokrakulut", Payee: "Vuokranantaja Oy", Description: "helmikuu", Total: "-300"},
	}, holvitest.Options{Period: "01/01/2026 - 28/02/2026"})
	expect(t, send(h, "POST", jkl, "/api/bank/statements?apply=true&creditFrom=2026-01-01", string(journal), "Content-Type", "application/octet-stream"), 200)

	page := get(h, jkl, "/finance?year=2026").Body.String()
	for _, want := range []string{"Vuokrakulut", "Jäsenmaksutulot", "Y-tunnus " + holvitest.BusinessID, "1.1.2026"} {
		if !strings.Contains(page, want) {
			t.Errorf("the report does not say %q", want)
		}
	}
	if rec := postForm(h, jkl, "/finance/balances", url.Values{"as_of": {"2025-12-31"}, "amount": {"1000,00"}}); rec.Code != http.StatusSeeOther {
		t.Errorf("recording a balance: %d %s", rec.Code, rec.Body)
	}
	if page := get(h, jkl, "/finance?year=2026").Body.String(); !regexp.MustCompile(`1\D{0,3}000,00`).MatchString(page) {
		t.Error("the recorded balance is not shown")
	}
	if page := get(h, jkl, "/finance/transactions?year=2026").Body.String(); strings.Count(page, "<tr") < 5 {
		t.Error("the transactions are not listed")
	}

	page = get(h, jkl, "/finance/suspense").Body.String()
	if !strings.Contains(page, "Ehdotus nimen perusteella: Jyväskyläläinen Testi") {
		t.Errorf("no suggestion by name:\n%s", page)
	}
	entries := regexp.MustCompile(`name="entry" value="(\d+)"`).FindAllStringSubmatch(page, -1)
	if len(entries) != 4 { // two payments, two forms each
		t.Fatalf("%d entry fields", len(entries))
	}
	if rec := postForm(h, jkl, "/finance/suspense/resolve", url.Values{"entry": {entries[0][1]}, "member": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Errorf("resolve: %d %s", rec.Code, rec.Body)
	}
	if rec := postForm(h, jkl, "/finance/suspense/resolve", url.Values{"entry": {entries[0][1]}, "member": {"1"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("resolved twice: %d", rec.Code)
	}
	if rec := postForm(h, jkl, "/finance/suspense/dismiss", url.Values{"entry": {entries[2][1]}}); rec.Code != http.StatusSeeOther {
		t.Errorf("dismiss: %d %s", rec.Code, rec.Body)
	}
	if page := get(h, jkl, "/finance/suspense").Body.String(); !strings.Contains(page, "Kaikki maksut on kohdistettu") {
		t.Error("still unmatched")
	}
	// Member 1 was charged 20 for February and March, and paid 20 twice.
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != 0 {
		t.Errorf("member 1 balance %d", m.BalanceCents)
	}
}

func TestOnlyTheBoardReadsTheFinances(t *testing.T) {
	h := setup(t, false)
	for _, path := range []string{"/finance", "/finance/transactions", "/finance/suspense"} {
		if rec := get(h, jkl, path); rec.Code != http.StatusSeeOther {
			t.Errorf("%s without signing in: %d", path, rec.Code)
		}
	}
}
