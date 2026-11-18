package server_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
	"github.com/HacklabJKL/kilta/internal/reference"
)

func post(t *testing.T, c *http.Client, u string, form url.Values) (*http.Response, string) {
	t.Helper()
	res, err := c.PostForm(u, form)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestTheBoardImportsBankDataAndMatchesWhatIsLeft(t *testing.T) {
	w := newWorld(t)
	w.idp.Roles = []string{"board"}
	c := browser(t)
	fetch(t, c, w.jklURL+"/import") // signs in

	// Fake data only: member 1's reference, a reference nobody has, and a
	// payment from member 2's name with no reference at all.
	journal := holvitest.Journal([]holvitest.Row{
		{Booked: "05/02/2026", Type: "income", Category: "Jäsenmaksutulot", Payee: "Testi Jyväskyläläinen", Description: reference.ForMember(1), Total: "20"},
		{Booked: "06/02/2026", Type: "income", Payee: "Tuntematon", Description: "RF18 5390 0754 7034", Total: "15"},
		{Booked: "07/02/2026", Type: "income", Payee: "ELSE SOMEONE", Description: "jäsenmaksu", Total: "20"},
		{Booked: "10/02/2026", Type: "expense", Category: "Vuokrakulut", Payee: "Vuokranantaja Oy", Description: "helmikuu", Total: "-300"},
	}, holvitest.Options{Period: "01/01/2026 - 28/02/2026"})
	export := holvitest.Epassi([]holvitest.EpassiRow{
		{When: "12.02.2026 10:00", Gross: "20", Fee: "1.275", Net: "18.725", ID: "900000001", OCR: reference.ForMember(1)},
	}, false)

	res, page := upload(t, c, w.jklURL+"/import/preview", map[string]string{"journal.xlsx": string(journal), "epassi.xlsx": string(export)})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("preview: %d\n%s", res.StatusCode, page)
	}
	for _, want := range []string{"Bank and Epassi", `name="credit_from"`, "First choose the day", "Business ID " + holvitest.BusinessID} {
		if !strings.Contains(page, want) {
			t.Errorf("the review does not say %q", want)
		}
	}
	if strings.Contains(page, `name="bank_pick_`) {
		t.Fatal("a bank file can be ticked before the day is chosen")
	}

	// Choose the day and review again: now the files can be imported.
	form := formOf(page)
	form.Set("credit_from", "2026-01-01")
	_, page = post(t, c, w.jklURL+"/import/review", form)
	if !strings.Contains(page, `name="credit_from_reviewed" value="2026-01-01"`) ||
		!regexp.MustCompile(`name="bank_pick_0" value="1" checked`).MatchString(page) ||
		!strings.Contains(page, "to members by reference") {
		t.Fatalf("second review:\n%s", page)
	}
	_, page = post(t, c, w.jklURL+"/import/apply", formOf(page))
	for _, want := range []string{"4 new transactions, 0 recategorised, 3 payments posted, 2 of them unmatched", "1 payments posted, 0 of them unmatched"} {
		if !strings.Contains(page, want) {
			t.Errorf("the result does not say %q:\n%s", want, page)
		}
	}

	// Member 1 was charged 20 for February at setup and paid 20 by bank and
	// 20 through Epassi, credited gross.
	rows, _ := w.jkl.Q.ListMembers(context.Background())
	for _, r := range rows {
		if r.ID == 1 && r.BalanceCents != 4000 {
			t.Errorf("member 1 balance %s", r.BalanceCents)
		}
	}

	_, page = fetch(t, c, w.jklURL+"/finance")
	for _, want := range []string{"Bank and Epassi payments credit members from 1 Jan 2026", "Vuokrakulut", "55.00", "−300.00"} {
		if !strings.Contains(page, want) {
			t.Errorf("the finance page does not say %q", want)
		}
	}
	_, page = fetch(t, c, w.jklURL+"/finance/transactions?year=2026")
	if !strings.Contains(page, `href="/members/1"`) || !strings.Contains(page, `href="/finance/suspense"`) {
		t.Errorf("transactions do not link to members and suspense:\n%s", page)
	}

	// Balances: one recorded, a second checked against it.
	post(t, c, w.jklURL+"/finance/balances", url.Values{"as_of": {"2025-12-31"}, "amount": {"1000,00"}})
	post(t, c, w.jklURL+"/finance/balances", url.Values{"as_of": {"2026-02-28"}, "amount": {"755,00"}})
	_, page = fetch(t, c, w.jklURL+"/finance?year=2026")
	if !strings.Contains(page, "matches") || !strings.Contains(page, "1,000.00") {
		t.Errorf("balances not checked:\n%s", page)
	}

	// The payment from member 2's name is suggested, never applied.
	_, page = fetch(t, c, w.jklURL+"/finance/suspense")
	if !strings.Contains(page, "Suggested by name: Else Someone") {
		t.Fatalf("no suggestion:\n%s", page)
	}
	entries := regexp.MustCompile(`name="entry" value="(\d+)"`).FindAllStringSubmatch(page, -1)
	if len(entries) != 4 { // two payments, two forms each
		t.Fatalf("%d entry fields", len(entries))
	}
	res, _ = post(t, c, w.jklURL+"/finance/suspense/resolve", url.Values{"entry": {entries[2][1]}, "member": {"2"}})
	if res.StatusCode != http.StatusOK || res.Request.URL.Path != "/finance/suspense" {
		t.Errorf("resolve: %d %s", res.StatusCode, res.Request.URL)
	}
	res, page = post(t, c, w.jklURL+"/finance/suspense/resolve", url.Values{"entry": {entries[2][1]}, "member": {"2"}})
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(page, "not in suspense") {
		t.Errorf("resolved twice: %d", res.StatusCode)
	}
	post(t, c, w.jklURL+"/finance/suspense/dismiss", url.Values{"entry": {entries[0][1]}})
	if _, page = fetch(t, c, w.jklURL+"/finance/suspense"); !strings.Contains(page, "Every payment is matched") {
		t.Errorf("still unmatched:\n%s", page)
	}

	// From now on the registry import refuses payments bank data has.
	late := "fee 10\ndate 2025-11-20\nid 7\nref 2017 04118\n--\n2025-12-01 -10\n2026-02-05 20 TESTI\n"
	_, page = upload(t, c, w.jklURL+"/import/preview", map[string]string{"Testi_Tuotu": late})
	if !strings.Contains(page, "bank data credits those") || strings.Contains(page, `name="pick_0"`) {
		t.Errorf("a registry file paid after the day is not refused:\n%s", page)
	}
}

func TestOnlyTheBoardSeesFinance(t *testing.T) {
	w := newWorld(t)
	w.idp.Subject = "member-1"
	w.link(t, 1, "member-1")
	c := browser(t)
	fetch(t, c, w.jklURL+"/")
	for _, path := range []string{"/finance", "/finance/transactions", "/finance/suspense"} {
		if res, _ := fetch(t, c, w.jklURL+path); res.StatusCode != http.StatusNotFound {
			t.Errorf("a member sees %s: %d", path, res.StatusCode)
		}
	}
	for _, path := range []string{"/finance/balances", "/finance/suspense/resolve", "/finance/suspense/dismiss"} {
		if res, _ := post(t, c, w.jklURL+path, url.Values{"entry": {"1"}, "member": {"1"}}); res.StatusCode != http.StatusNotFound {
			t.Errorf("a member can post to %s: %d", path, res.StatusCode)
		}
	}
}
