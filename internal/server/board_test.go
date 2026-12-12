package server_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// post sends a form the way a browser does from one of the lab's own pages.
func postForm(h http.Handler, host, path string, form url.Values, headers ...string) *httptest.ResponseRecorder {
	h2 := append([]string{"Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "same-origin"}, headers...)
	return send(h, "POST", host, path, form.Encode(), h2...)
}

func TestTheBoardManagesAMemberWithForms(t *testing.T) {
	h := setup(t, true)

	// The page lists the board's actions; each opens its form with ?do=.
	page := get(h, jkl, "/members/1").Body.String()
	for _, want := range []string{`href="/members/1?do=payment"`, `href="/members/1?do=status"`, `href="/members/1/history"`, "Muutoshistoria"} {
		if !strings.Contains(page, want) {
			t.Errorf("the board's member page lacks %s", want)
		}
	}
	if strings.Contains(page, `action="/members/1/payment"`) {
		t.Error("the overview should not show a form until one is picked")
	}
	// Forms on the overview itself: buttons in the door access and single
	// sign-on sections.
	forms := strings.Count(page, `method="post" action="/members/1/`)
	for do, want := range map[string]string{
		"payment": `action="/members/1/payment"`, "charge": `action="/members/1/charge"`,
		"other": `action="/members/1/adjustment"`, "status": `action="/members/1/status"`,
		"subscribe": `action="/members/1/subscribe"`, "reduced": `action="/members/1/reduced"`,
		"switch&subscription=1": `action="/members/1/switch"`, "endplan&subscription=1": `action="/members/1/endplan"`, "details": `action="/members/1/details"`,
		"cancel&entry=1": `action="/members/1/charges"`, "undo&entry=1": "",
	} {
		if want == "" {
			continue
		}
		page := get(h, jkl, "/members/1?do="+do).Body.String()
		if !strings.Contains(page, want) || strings.Count(page, `method="post" action="/members/1/`) != forms+1 {
			t.Errorf("?do=%s should show its form and no other", do)
		}
	}
	if page := get(h, jkl, "/members/1?do=status").Body.String(); !strings.Contains(page, `name="version" value="1"`) {
		t.Error("the status form does not send the version back")
	}
	if page := get(h, jkl, "/members/1?do=nonsense").Body.String(); strings.Count(page, `method="post" action="/members/1/`) != forms {
		t.Error("an unknown ?do= opened a form")
	}
	if rec := get(h, jkl, "/members/new"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `action="/members"`) {
		t.Errorf("new member page: %d", rec.Code)
	}

	rec := postForm(h, jkl, "/members", url.Values{"lastName": {"Lomake"}, "firstNames": {"Uusi"}, "joinedOn": {"2026-03-10"}, "plan": {"2"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/members/2" {
		t.Fatalf("create: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/2")); m.Subscriptions[0].AmountCents != 3000 || m.Subscriptions[0].StartsOn != "2026-04-01" {
		t.Errorf("created %+v", m)
	}

	rec = postForm(h, jkl, "/members/1/payment", url.Values{"amount": {"40"}, "date": {"2026-03-05"}, "description": {"Käteinen"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/members/1" {
		t.Fatalf("payment: %d %s", rec.Code, rec.Body)
	}
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != 0 {
		t.Errorf("balance after the payment: %d", m.BalanceCents)
	}

	postForm(h, jkl, "/members/1/details", url.Values{"version": {"1"}, "firstNames": {"Testi"}, "lastName": {"Jyväskyläläinen"}, "nick": {"testi"}})
	// The same form sent again, still saying version 1: someone else's change is not overwritten.
	rec = postForm(h, jkl, "/members/1/details", url.Values{"version": {"1"}, "firstNames": {"Testi"}, "lastName": {"Jyväskyläläinen"}, "nick": {"vanha"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Joku muu muutti") || !strings.Contains(rec.Body.String(), `action="/members/1/details"`) {
		t.Errorf("stale form: %d", rec.Code)
	}
	// A refused form is shown again, open, saying why; links on it still
	// lead to the member's page, not to where the form was posted.
	rec = postForm(h, jkl, "/members/1/charge", url.Values{"amount": {"abc"}, "description": {"x"}})
	if body := rec.Body.String(); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, `role="alert"`) ||
		!strings.Contains(body, `action="/members/1/charge"`) || !strings.Contains(body, `href="/members/1?do=subscribe"`) {
		t.Errorf("a bad amount: %d", rec.Code)
	}

	rec = postForm(h, jkl, "/members/1/status", url.Values{"version": {"2"}, "status": {"paused"}, "on": {"2026-03-31"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	rec = postForm(h, jkl, "/members/1/switch", url.Values{"version": {"3"}, "subscription": {"1"}, "plan": {"2"}, "from": {"2026-03-01"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("switch: %d %s", rec.Code, rec.Body)
	}
	rec = postForm(h, jkl, "/members/1/reverse", url.Values{"entry": {"3"}, "description": {"Väärä jäsen"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("reverse: %d %s", rec.Code, rec.Body)
	}
	m := decode[memberJSON](t, get(h, jkl, "/api/members/1"))
	if m.Status != "paused" || m.BalanceCents != -4000 || len(m.Subscriptions) != 2 {
		t.Errorf("after the forms: %+v", m)
	}
	page = get(h, jkl, "/members/1/history").Body.String()
	if !strings.Contains(page, "Developer") || !strings.Contains(page, "Kumoaminen") {
		t.Error("the history should show who reversed what")
	}
	page = get(h, jkl, "/members/1/ledger").Body.String()
	for _, want := range []string{"Liittymisestä asti", "Käteinen", "Väärä jäsen", "Kumottu: Maksu saapunut"} {
		if !strings.Contains(page, want) {
			t.Errorf("the ledger page lacks %s", want)
		}
	}
	for _, path := range []string{"/members/99/ledger", "/members/99/history", "/members/x/ledger"} {
		if rec := get(h, jkl, path); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}

	// Another site's form is refused before it gets anywhere.
	rec = postForm(h, jkl, "/members/1/payment", url.Values{"amount": {"40"}}, "Sec-Fetch-Site", "cross-site")
	if rec.Code != http.StatusForbidden {
		t.Errorf("a cross-site form: %d", rec.Code)
	}
}

func TestOnlyTheBoardSeesOrPostsTheForms(t *testing.T) {
	w := newWorld(t)
	w.idp.Subject = "member-1"
	w.link(t, 1, "member-1")
	c := browser(t)
	res, page := fetch(t, c, w.jklURL+"/members/1")
	if res.StatusCode != 200 || strings.Contains(page, `action="/members/1/payment"`) || strings.Contains(page, "?do=") || strings.Contains(page, "History") {
		t.Errorf("a member sees the board's forms on their own page: %d", res.StatusCode)
	}
	if _, page := fetch(t, c, w.jklURL+"/members/1?do=payment"); strings.Contains(page, `action="/members/1/payment"`) {
		t.Error("?do= opened one of the board's forms for a member")
	}
	if res, page := fetch(t, c, w.jklURL+"/members/1/ledger"); res.StatusCode != 200 || !strings.Contains(page, "Transactions") ||
		strings.Contains(page, `name="entry"`) || strings.Contains(page, "do=refund") {
		t.Errorf("a member's own ledger page: %d", res.StatusCode)
	}
	for _, path := range []string{"/members/1/history", "/members/2/ledger"} {
		if res, _ := fetch(t, c, w.jklURL+path); res.StatusCode != http.StatusNotFound {
			t.Errorf("a member opened %s: %d", path, res.StatusCode)
		}
	}
	if res, _ := fetch(t, c, w.jklURL+"/members/new"); res.StatusCode != http.StatusNotFound {
		t.Errorf("a member opened the new member form: %d", res.StatusCode)
	}
	for _, path := range []string{"/members", "/members/1/payment", "/members/1/details", "/members/1/status", "/members/1/fee",
		"/members/1/adjustment", "/members/1/reverse", "/members/1/charge", "/members/1/charges", "/members/1/refund",
		"/members/1/move", "/members/1/invoice", "/members/1/match"} {
		req, _ := http.NewRequest("POST", w.jklURL+path, strings.NewReader("amount=100&lastName=X"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("POST %s as a member: %d", path, res.StatusCode)
		}
	}
	history, _ := w.jkl.Q.MemberHistory(t.Context(), 1)
	if len(history) != 0 {
		t.Errorf("a member changed something: %+v", history)
	}
}
