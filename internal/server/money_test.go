package server_test

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/money"
)

func balanceOf(t *testing.T, h http.Handler, id string) int64 {
	t.Helper()
	return decode[memberJSON](t, get(h, jkl, "/api/members/"+id)).BalanceCents
}

// sent posts a form and expects it saved: a redirect back to the member.
func sent(t *testing.T, h http.Handler, path string, form url.Values) {
	t.Helper()
	rec := postForm(h, jkl, path, form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("%s %v: %d %s", path, form, rec.Code, rec.Body)
	}
}

// lastReceipt is the newest payment on the member's page that can be
// refunded.
func lastReceipt(t *testing.T, h http.Handler) string {
	t.Helper()
	m := regexp.MustCompile(`do=refund&amp;entry=(\d+)`).FindStringSubmatch(get(h, jkl, "/members/1").Body.String())
	if m == nil {
		t.Fatal("no payment to refund on the page")
	}
	return m[1]
}

// The board acts on the fees and payments themselves; each task posts the
// right way, and the page says what happened next to the original line.
func TestTheBoardActsOnFeesAndPayments(t *testing.T) {
	h := setup(t, true)
	// Member 1 owes February (entry 1) and March (entry 2).
	page := get(h, jkl, "/members/1").Body.String()
	for _, want := range []string{`name="entry" value="1"`, `name="do" value="writeoff"`, `action="/members/1"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the statement lacks %s", want)
		}
	}
	confirm := get(h, jkl, "/members/1?do=writeoff&entry=1&entry=2").Body.String()
	if !strings.Contains(confirm, `action="/members/1/charges"`) || !strings.Contains(confirm, "40,00") {
		t.Error("the write-off page should name the fees and their total")
	}
	if page := get(h, jkl, "/members/1?do=writeoff").Body.String(); !strings.Contains(page, "Valitse ensin") ||
		strings.Contains(page, `action="/members/1/charges"`) {
		t.Error("a write-off with nothing picked should say to pick fees, with no form")
	}

	sent(t, h, "/members/1/charges", url.Values{"do": {"writeoff"}, "entry": {"2"}, "description": {"Muutti pois"}})
	if b := balanceOf(t, h, "1"); b != -2000 {
		t.Errorf("after writing off March: %d", b)
	}
	sent(t, h, "/members/1/charges", url.Values{"do": {"discount"}, "entry": {"1"}, "amount": {"25"}, "unit": {"percent"}})
	if b := balanceOf(t, h, "1"); b != -1500 {
		t.Errorf("after 25 %% off February: %d", b)
	}
	page = get(h, jkl, "/members/1").Body.String()
	for _, want := range []string{"Jätetty perimättä", "koskee: Jäsenmaksu · maaliskuu 2026", "Alennus", "maksamatta 15,00", "Maksamatta alkaen"} {
		if !strings.Contains(page, want) {
			t.Errorf("after the write-off and discount the page lacks %q", want)
		}
	}
	// Writing off March again: nothing is owed on it.
	rec := postForm(h, jkl, "/members/1/charges", url.Values{"do": {"writeoff"}, "entry": {"2"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Niissä ei ole mitään maksamatta") {
		t.Errorf("a second write-off: %d", rec.Code)
	}

	// 40 paid by hand: 25 ahead.
	sent(t, h, "/members/1/payment", url.Values{"amount": {"40"}, "description": {"Käteinen"}})
	if page := get(h, jkl, "/members/1").Body.String(); !strings.Contains(page, "Ennakkoa") || !strings.Contains(page, "25,00 €") {
		t.Error("a member in credit should read Ennakkoa 25,00 €")
	}
	receipt := lastReceipt(t, h)
	rec = postForm(h, jkl, "/members/1/refund", url.Values{"entry": {receipt}, "amount": {"50"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "enemmän kuin") {
		t.Errorf("refunding more than the payment: %d", rec.Code)
	}
	sent(t, h, "/members/1/refund", url.Values{"entry": {receipt}, "amount": {"25"}})
	if b := balanceOf(t, h, "1"); b != 0 {
		t.Errorf("after refunding 25: %d", b)
	}
	if page := get(h, jkl, "/members/1").Body.String(); !strings.Contains(page, "Palautus") || !strings.Contains(page, "palautettu 25,00") {
		t.Error("the refund should show, and on the payment")
	}

	// An extra charge, then cancelled from its own line.
	sent(t, h, "/members/1/charge", url.Values{"amount": {"12,50"}, "description": {"Kadonnut avain"}})
	if b := balanceOf(t, h, "1"); b != -1250 {
		t.Errorf("after the extra charge: %d", b)
	}
	key := regexp.MustCompile(`name="entry" value="(\d+)" aria-label="Valitse: Kadonnut avain"`).FindStringSubmatch(get(h, jkl, "/members/1").Body.String())
	if key == nil {
		t.Fatal("the extra charge cannot be picked")
	}
	sent(t, h, "/members/1/charges", url.Values{"do": {"cancel"}, "entry": {key[1]}})
	if b := balanceOf(t, h, "1"); b != 0 {
		t.Errorf("after cancelling the charge: %d", b)
	}
	if page := get(h, jkl, "/members/1/ledger").Body.String(); !strings.Contains(page, "Peruttu: Kadonnut avain") {
		t.Error("the cancelled charge should say so")
	}

	// A payment on the wrong member moves to the right one.
	sent(t, h, "/members", url.Values{"lastName": {"Oikea"}, "firstNames": {"Jäsen"}})
	sent(t, h, "/members/1/payment", url.Values{"amount": {"10"}})
	sent(t, h, "/members/1/move", url.Values{"entry": {lastReceipt(t, h)}, "to": {"2"}})
	if a, b := balanceOf(t, h, "1"), balanceOf(t, h, "2"); a != 0 || b != 1000 {
		t.Errorf("after moving 10: %d and %d", a, b)
	}
	if page := get(h, jkl, "/members/2").Body.String(); !strings.Contains(page, "Maksu siirretty jäseneltä Jyväskyläläinen Testi") {
		t.Error("the member it moved to should see where it came from")
	}
}

func TestOpenInvoicesAndUnmatchedPaymentsHaveTheirOwnTasks(t *testing.T) {
	h, labs := setupLabs(t, true)
	ctx := context.Background()
	l, err := labs.BySlug(ctx, "jyvaskyla")
	if err != nil {
		t.Fatal(err)
	}
	inv, err := labdb.CreateInvoice(ctx, l.DB, labdb.NewInvoice{
		MemberID: 1, IssuedOn: "2026-03-02", DueOn: "2026-03-16",
		Items: []labdb.InvoiceItem{{Description: "Arduino-kurssi", Amount: money.Euros(30)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	waiting, err := labdb.RecordPayment(ctx, l.DB, labdb.Payment{Date: "2026-03-03", Amount: money.Euros(20), Reference: "RF000", Counterparty: "T. Jyväskyläläinen"})
	if err != nil || waiting.MemberID != 0 {
		t.Fatalf("an unmatched payment: %+v %v", waiting, err)
	}

	page := get(h, jkl, "/members/1").Body.String()
	if !strings.Contains(page, "do=writeoffinvoice&amp;invoice=1") {
		t.Error("an open invoice should have its own actions")
	}
	if page := get(h, jkl, "/members/1?do=match").Body.String(); !strings.Contains(page, "T. Jyväskyläläinen") || !strings.Contains(page, `action="/members/1/match"`) {
		t.Error("the match page should list the payment waiting")
	}
	sent(t, h, "/members/1/match", url.Values{"entry": {"4"}})
	if b := balanceOf(t, h, "1"); b != -5000 {
		t.Errorf("after matching 20 (owing 40 and 30): %d", b)
	}
	if rec := postForm(h, jkl, "/members/1/match", url.Values{"entry": {"4"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("matching it twice: %d", rec.Code)
	}

	sent(t, h, "/members/1/invoice", url.Values{"do": {"writeoffinvoice"}, "invoice": {"1"}, "description": {"Ei maksa"}})
	acc, _ := labdb.LoadMemberAccount(ctx, l.Q, 1)
	if acc.Invoices[0].ID != inv || acc.Invoices[0].Open != 0 || acc.Balance != money.Euros(-20) {
		t.Errorf("after writing off the invoice: open %d, balance %d", acc.Invoices[0].Open, acc.Balance)
	}
	if page := get(h, jkl, "/members/1/ledger").Body.String(); !strings.Contains(page, "Jätetty perimättä") || !strings.Contains(page, "Ei maksa") {
		t.Error("the write-off of the invoice should show")
	}
}

// The members list says who owes, since when, and how far the fees are paid.
func TestTheMembersListSaysWhoOwesSinceWhen(t *testing.T) {
	h := setup(t, true)
	sent(t, h, "/members", url.Values{"lastName": {"Ennakko"}, "joinedOn": {"2026-01-15"}, "plan": {"1"}, "planStartsOn": {"2026-02-01"}})
	sent(t, h, "/members/2/payment", url.Values{"amount": {"100"}})
	page := get(h, jkl, "/").Body.String()
	for _, want := range []string{"Maksamatta alkaen", "Maksettu asti", "Saatavaa yhteensä", "Ennakkoja yhteensä",
		"1.2.2026", "ennakkoa 100,00", "40,00"} {
		if !strings.Contains(page, want) {
			t.Errorf("the members list lacks %q", want)
		}
	}
	for _, gone := range []string{"Kuukautta rästissä", "Laskutettu asti", "−40,00"} {
		if strings.Contains(page, gone) {
			t.Errorf("the members list still shows %q", gone)
		}
	}
}
