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

	page := get(h, jkl, "/members/1").Body.String()
	for _, want := range []string{`action="/members/1/payment"`, `action="/members/1/status"`, `name="version" value="1"`, "Muutoshistoria"} {
		if !strings.Contains(page, want) {
			t.Errorf("the board's member page lacks %s", want)
		}
	}
	if rec := get(h, jkl, "/members/new"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `action="/members"`) {
		t.Errorf("new member page: %d", rec.Code)
	}

	rec := postForm(h, jkl, "/members", url.Values{"lastName": {"Lomake"}, "firstNames": {"Uusi"}, "joinedOn": {"2026-03-10"}, "fee": {"15,00"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/members/2" {
		t.Fatalf("create: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/2")); m.RecurringCharges[0].AmountCents != 1500 || m.RecurringCharges[0].StartsOn != "2026-04-01" {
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
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Joku muu muutti") {
		t.Errorf("stale form: %d", rec.Code)
	}
	if rec := postForm(h, jkl, "/members/1/adjustment", url.Values{"amount": {"abc"}, "description": {"x"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a bad amount: %d", rec.Code)
	}

	rec = postForm(h, jkl, "/members/1/status", url.Values{"version": {"2"}, "status": {"paused"}, "on": {"2026-03-31"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	rec = postForm(h, jkl, "/members/1/fee", url.Values{"version": {"3"}, "amount": {"25"}, "from": {"2026-03-01"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("fee: %d %s", rec.Code, rec.Body)
	}
	rec = postForm(h, jkl, "/members/1/reverse", url.Values{"entry": {"3"}, "description": {"Väärä jäsen"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("reverse: %d %s", rec.Code, rec.Body)
	}
	m := decode[memberJSON](t, get(h, jkl, "/api/members/1"))
	if m.Status != "paused" || m.BalanceCents != -4000 || len(m.RecurringCharges) != 2 {
		t.Errorf("after the forms: %+v", m)
	}
	page = get(h, jkl, "/members/1").Body.String()
	if !strings.Contains(page, "Developer") || !strings.Contains(page, "Peruminen") {
		t.Error("the history should show who reversed what")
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
	if res.StatusCode != 200 || strings.Contains(page, `action="/members/1/payment"`) || strings.Contains(page, "History") {
		t.Errorf("a member sees the board's forms on their own page: %d", res.StatusCode)
	}
	if res, _ := fetch(t, c, w.jklURL+"/members/new"); res.StatusCode != http.StatusNotFound {
		t.Errorf("a member opened the new member form: %d", res.StatusCode)
	}
	for _, path := range []string{"/members", "/members/1/payment", "/members/1/details", "/members/1/status", "/members/1/fee", "/members/1/adjustment", "/members/1/reverse"} {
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
