package server_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The board defines plans on their own page, and a member's plans and
// reduced rate on the member's page; the member sees what they pay for.
func TestTheBoardManagesPlansWithForms(t *testing.T) {
	h := setup(t, true)

	page := get(h, jkl, "/plans").Body.String()
	for _, want := range []string{"Maksulajit", "Jäsenmaksu", "Kannatusjäsenyys", "20,00", "ryhmä Jäsenyys", "1 jäsen"} {
		if !strings.Contains(page, want) {
			t.Errorf("the plans page lacks %q", want)
		}
	}
	sent(t, h, "/plans", url.Values{"name": {"Kaappi"}, "price": {"5"}, "every": {"3"}, "capabilities": {"locker.use"}})
	rec := postForm(h, jkl, "/plans", url.Values{"name": {"Kaappi"}, "price": {"5"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "already a plan called Kaappi") {
		t.Errorf("a second plan of one name: %d", rec.Code)
	}
	sent(t, h, "/plans/1", url.Values{"name": {"Jäsenmaksu"}, "group": {"Jäsenyys"}, "capabilities": {"door.unlock"}})
	rec = postForm(h, jkl, "/plans/1/prices", url.Values{"price": {"25"}, "from": {"2026-03-01"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "at the earliest") {
		t.Errorf("a price from a day already charged: %d", rec.Code)
	}
	sent(t, h, "/plans/1/prices", url.Values{"price": {"25"}, "reduced": {"12,50"}, "from": {"2026-04-01"}})
	if page := get(h, jkl, "/plans").Body.String(); !strings.Contains(page, "alennettu 12,50") || !strings.Contains(page, "locker.use") {
		t.Error("the plans page should show the new price and the new plan")
	}

	// On the member's page: the plan, and door access that comes with it.
	page = get(h, jkl, "/members/1").Body.String()
	for _, want := range []string{"Jäsenmaksu", "maksulajista Jäsenmaksu", `href="/members/1?do=switch&amp;subscription=1"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the member's page lacks %q", want)
		}
	}
	sent(t, h, "/members/1/reduced", url.Values{"from": {"2026-04-01"}, "reason": {"opiskelija"}})
	sent(t, h, "/members/1/subscribe", url.Values{"plan": {"3"}, "startsOn": {"2026-04-01"}, "note": {"kaappi 7"}})
	page = get(h, jkl, "/members/1").Body.String()
	for _, want := range []string{"Alennettu maksu (opiskelija)", "kaappi 7", "12,50"} {
		if !strings.Contains(page, want) {
			t.Errorf("after the reduced rate and a locker the page lacks %q", want)
		}
	}
	if page := get(h, jkl, "/members/1?do=endplan&subscription=1").Body.String(); !strings.Contains(page, `name="on" value="2026-`) {
		t.Error("the end form should offer a last day")
	}
	sent(t, h, "/members/1/endplan", url.Values{"subscription": {"2"}, "on": {"2026-03-31"}})
	if page := get(h, jkl, "/members/1").Body.String(); strings.Contains(page, "kaappi 7") {
		t.Error("a locker never charged should be removed when ended before it starts")
	}
	if page := get(h, jkl, "/members/new").Body.String(); !strings.Contains(page, `name="plan"`) || !strings.Contains(page, "Kaappi") {
		t.Error("the new member form should offer the plans")
	}
}
