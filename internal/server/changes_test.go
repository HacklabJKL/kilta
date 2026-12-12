package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/reference"
)

func send(h http.Handler, method, host, path, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = host
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type memberJSON struct {
	ID              int64  `json:"id"`
	Reference       string `json:"reference"`
	FirstNames      string `json:"firstNames"`
	Nick            string `json:"nick"`
	Email           string `json:"email"`
	Status          string `json:"status"`
	Version         int64  `json:"version"`
	BalanceCents    int64  `json:"balanceCents"`
	MonthlyFeeCents int64  `json:"monthlyFeeCents"`
	Subscriptions   []struct {
		ID          int64  `json:"id"`
		PlanID      int64  `json:"planId"`
		Plan        string `json:"plan"`
		AmountCents int64  `json:"amountCents"`
		StartsOn    string `json:"startsOn"`
		EndsOn      string `json:"endsOn"`
	} `json:"subscriptions"`
	ReducedRates []struct {
		ID int64 `json:"id"`
	} `json:"reducedRates"`
	Intervals []struct {
		StartedOn string `json:"startedOn"`
		EndedOn   string `json:"endedOn"`
		Reason    string `json:"reason"`
	} `json:"intervals"`
	Statement []struct {
		EntryID int64 `json:"entryId"`
	} `json:"statement"`
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return v
}

func expect(t *testing.T, rec *httptest.ResponseRecorder, code int) {
	t.Helper()
	if rec.Code != code {
		t.Fatalf("status %d, want %d: %s", rec.Code, code, rec.Body)
	}
}

func TestTheBoardAddsAMemberAndChangesTheirDetails(t *testing.T) {
	h := setup(t, true)
	rec := send(h, "POST", jkl, "/api/members",
		`{"firstNames":"Uusi","lastName":"Jäsen","email":"uusi@example.test","joinedOn":"2026-03-10","subscriptions":[{"plan":"Jäsenmaksu"}]}`)
	expect(t, rec, http.StatusCreated)
	m := decode[memberJSON](t, rec)
	if rec.Header().Get("ETag") != `"1"` || m.Status != "active" || m.Reference != "RF57100023" {
		t.Errorf("created %+v, etag %s", m, rec.Header().Get("ETag"))
	}
	// Jyväskylä's way: from the 1st after joining, at the plan's price.
	if len(m.Subscriptions) != 1 || m.Subscriptions[0].StartsOn != "2026-04-01" || m.Subscriptions[0].Plan != "Jäsenmaksu" ||
		m.Subscriptions[0].AmountCents != 2000 || m.MonthlyFeeCents != 2000 {
		t.Errorf("subscriptions = %+v", m.Subscriptions)
	}
	if rec := send(h, "POST", jkl, "/api/members", `{"lastName":"X","subscriptions":[{"plan":"Ei ole"}]}`); rec.Code != 422 {
		t.Errorf("a plan that does not exist: %d %s", rec.Code, rec.Body)
	}

	rec = send(h, "PATCH", "jkl.example.test", "/api/members/2", `{"nick":"uusi","email":null}`, "If-Match", `"1"`)
	expect(t, rec, http.StatusOK)
	m = decode[memberJSON](t, rec)
	if m.Nick != "uusi" || m.Email != "" || m.FirstNames != "Uusi" || rec.Header().Get("ETag") != `"2"` {
		t.Errorf("patched %+v, etag %s", m, rec.Header().Get("ETag"))
	}

	// Someone still holding version 1 is refused and told the current one.
	rec = send(h, "PATCH", jkl, "/api/members/2", `{"nick":"vanha"}`, "If-Match", `"1"`)
	expect(t, rec, http.StatusPreconditionFailed)
	if rec.Header().Get("ETag") != `"2"` {
		t.Errorf("412 etag %q", rec.Header().Get("ETag"))
	}
	if rec := send(h, "PATCH", jkl, "/api/members/2", `{"nick":"x"}`, "If-Match", "nonsense"); rec.Code != 400 {
		t.Errorf("malformed If-Match: %d", rec.Code)
	}
	if rec := send(h, "PATCH", jkl, "/api/members/2", `{"reference":"RF00"}`); rec.Code != 422 {
		t.Errorf("changing the reference: %d %s", rec.Code, rec.Body)
	}
	if rec := send(h, "PATCH", jkl, "/api/members/2", `{"firstNames":null,"lastName":""}`); rec.Code != 422 {
		t.Errorf("clearing both names: %d %s", rec.Code, rec.Body)
	}
	if rec := send(h, "PATCH", jkl, "/api/members/99", `{"nick":"x"}`); rec.Code != 404 {
		t.Errorf("missing member: %d", rec.Code)
	}

	hist := decode[struct {
		Changes []struct {
			Actor  string         `json:"actor"`
			Action string         `json:"action"`
			Detail map[string]any `json:"detail"`
		} `json:"changes"`
	}](t, get(h, jkl, "/api/members/2/history"))
	if len(hist.Changes) != 2 || hist.Changes[0].Action != "create" || hist.Changes[1].Action != "update" ||
		hist.Changes[1].Actor != "Developer" || hist.Changes[1].Detail["nick"] != "uusi" {
		t.Errorf("history = %+v", hist.Changes)
	}
	if _, ok := hist.Changes[1].Detail["email"]; !ok {
		t.Error("clearing the email should be in the history")
	}
}

func TestAnApplicantIsNotChargedUntilTheyJoin(t *testing.T) {
	h := setup(t, true)
	rec := send(h, "POST", jkl, "/api/members", `{"lastName":"Hakija","status":"applicant","joinedOn":"2026-01-01"}`)
	expect(t, rec, 422)
	rec = send(h, "POST", jkl, "/api/members", `{"lastName":"Hakija","status":"applicant","subscriptions":[{"planId":1,"startsOn":"2026-02-01"}]}`)
	expect(t, rec, http.StatusCreated)
	if m := decode[memberJSON](t, rec); m.Status != "applicant" || len(m.Intervals) != 0 {
		t.Errorf("applicant = %+v", m)
	}
	rec = send(h, "POST", jkl, "/api/accrue", `{"upTo":"2026-04-01"}`)
	expect(t, rec, 200)
	if res := decode[struct{ Posted int }](t, rec); res.Posted != 1 {
		t.Errorf("posted %d, want only member 1's April", res.Posted)
	}

	rec = send(h, "POST", jkl, "/api/members/2/status", `{"status":"active","on":"2026-02-15"}`)
	expect(t, rec, 200)
	m := decode[memberJSON](t, rec)
	if m.Status != "active" || len(m.Intervals) != 1 || m.Intervals[0].Reason != "joined" {
		t.Errorf("joined = %+v", m)
	}
	rec = send(h, "POST", jkl, "/api/accrue", `{"upTo":"2026-04-01"}`)
	if res := decode[struct{ Posted int }](t, rec); res.Posted != 2 {
		t.Errorf("posted %d, want March and April", res.Posted)
	}
}

func TestStatusChangesPauseAndResumeCharging(t *testing.T) {
	h := setup(t, true) // member 1: joined 15 Jan, 20 a month from February, charged to March
	rec := send(h, "POST", jkl, "/api/members/1/status", `{"status":"paused","on":"2026-03-31"}`, "If-Match", `"1"`)
	expect(t, rec, 200)
	if m := decode[memberJSON](t, rec); m.Status != "paused" || m.Intervals[0].EndedOn != "2026-03-31" || m.Version != 2 {
		t.Errorf("paused = %+v", m)
	}
	// Paused to resigned keeps the end date.
	rec = send(h, "POST", jkl, "/api/members/1/status", `{"status":"former"}`)
	if m := decode[memberJSON](t, rec); m.Status != "former" || m.Intervals[0].EndedOn != "2026-03-31" {
		t.Errorf("former = %+v", m)
	}
	if rec := send(h, "POST", jkl, "/api/members/1/status", `{"status":"active","on":"2026-03-01"}`); rec.Code != 422 {
		t.Errorf("resuming before the end: %d %s", rec.Code, rec.Body)
	}
	if rec := send(h, "POST", jkl, "/api/members/1/status", `{"status":"applicant"}`); rec.Code != 422 {
		t.Errorf("back to applicant: %d", rec.Code)
	}
	rec = send(h, "POST", jkl, "/api/members/1/status", `{"status":"active","on":"2026-05-20"}`)
	if m := decode[memberJSON](t, rec); m.Status != "active" || len(m.Intervals) != 2 || m.Intervals[1].Reason != "resumed" {
		t.Errorf("resumed = %+v", m)
	}
	rec = send(h, "POST", jkl, "/api/accrue", `{"upTo":"2026-07-01"}`)
	if res := decode[struct{ Posted int }](t, rec); res.Posted != 2 {
		t.Errorf("posted %d, want June and July only", res.Posted)
	}
}

// Switching plans keeps what was charged already, and a member on a reduced
// rate pays the plan's reduced price.
func TestSwitchingPlansKeepsWhatWasChargedAlready(t *testing.T) {
	h := setup(t, true) // member 1: plan 1 from February, charged through March
	rec := send(h, "POST", jkl, "/api/members/1/subscriptions/1/switch", `{"plan":"Kannatusjäsenyys","effectiveFrom":"2026-03-01"}`)
	expect(t, rec, 200)
	m := decode[memberJSON](t, rec)
	if len(m.Subscriptions) != 2 || m.Subscriptions[0].EndsOn != "2026-03-31" ||
		m.Subscriptions[1].StartsOn != "2026-04-01" || m.Subscriptions[1].AmountCents != 3000 {
		t.Errorf("subscriptions = %+v", m.Subscriptions)
	}
	send(h, "POST", jkl, "/api/accrue", `{"upTo":"2026-04-01"}`)
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != -7000 {
		t.Errorf("balance = %d, want February and March at 20 and April at 30", m.BalanceCents)
	}
	// Switching to the plan it already is changes nothing, so the version stays.
	before := decode[memberJSON](t, get(h, jkl, "/api/members/1")).Version
	rec = send(h, "POST", jkl, "/api/members/1/subscriptions/2/switch", `{"planId":2}`)
	if m := decode[memberJSON](t, rec); m.Version != before {
		t.Errorf("version went from %d to %d on no change", before, m.Version)
	}
	// Both plans of a group at once is refused.
	if rec := send(h, "POST", jkl, "/api/members/1/subscriptions", `{"planId":1,"startsOn":"2026-05-01"}`); rec.Code != 422 {
		t.Errorf("two plans of a group: %d %s", rec.Code, rec.Body)
	}

	rec = send(h, "POST", jkl, "/api/members/1/subscriptions/2/switch", `{"planId":1,"effectiveFrom":"2026-05-01"}`)
	expect(t, rec, 200)
	rec = send(h, "POST", jkl, "/api/members/1/reduced-rates", `{"from":"2026-05-01","reason":"student"}`)
	expect(t, rec, 200)
	if m := decode[memberJSON](t, rec); len(m.ReducedRates) != 1 || m.Subscriptions[2].AmountCents != 1000 {
		t.Errorf("on the reduced rate: %+v", m)
	}
	send(h, "POST", jkl, "/api/accrue", `{"upTo":"2026-05-01"}`)
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != -8000 {
		t.Errorf("balance = %d, want May at the reduced 10", m.BalanceCents)
	}
	rec = send(h, "POST", jkl, "/api/members/1/subscriptions/3/end", `{"on":"2026-05-31"}`)
	if m := decode[memberJSON](t, rec); rec.Code != 200 || m.Subscriptions[2].EndsOn != "2026-05-31" {
		t.Errorf("ended: %d %+v", rec.Code, m.Subscriptions)
	}
}

// A plan's price rise reaches its subscribers from its day.
func TestThePlansAPI(t *testing.T) {
	h := setup(t, true)
	type planJSON struct {
		ID           int64    `json:"id"`
		Name         string   `json:"name"`
		PriceCents   int64    `json:"priceCents"`
		Capabilities []string `json:"capabilities"`
		Subscribers  int64    `json:"subscribers"`
		Prices       []struct {
			ID int64 `json:"id"`
		} `json:"prices"`
	}
	plans := decode[struct{ Plans []planJSON }](t, get(h, jkl, "/api/plans")).Plans
	if len(plans) != 2 || plans[0].Name != "Jäsenmaksu" || plans[0].PriceCents != 2000 {
		t.Fatalf("plans = %+v", plans)
	}
	rec := send(h, "POST", jkl, "/api/plans", `{"name":"Kaappi","priceCents":500,"everyMonths":3,"capabilities":["locker.use"]}`)
	expect(t, rec, http.StatusCreated)
	if p := decode[planJSON](t, rec); p.Name != "Kaappi" || len(p.Capabilities) != 1 {
		t.Errorf("created %+v", p)
	}
	if rec := send(h, "POST", jkl, "/api/plans", `{"name":"Kaappi","priceCents":500}`); rec.Code != 409 {
		t.Errorf("a second plan of one name: %d", rec.Code)
	}
	rec = send(h, "PATCH", jkl, "/api/plans/1", `{"capabilities":["door.unlock"]}`)
	if p := decode[planJSON](t, rec); rec.Code != 200 || len(p.Capabilities) != 1 {
		t.Errorf("patched: %d %s", rec.Code, rec.Body)
	}
	if m := decode[struct {
		Capabilities []struct {
			Capability string `json:"capability"`
			Plan       string `json:"plan"`
		} `json:"capabilities"`
	}](t, get(h, jkl, "/api/members/1")); len(m.Capabilities) != 1 || m.Capabilities[0].Plan != "Jäsenmaksu" {
		t.Errorf("the member's capabilities should come with the plan: %+v", m.Capabilities)
	}

	if rec := send(h, "POST", jkl, "/api/plans/1/prices", `{"from":"2026-03-01","amountCents":2500}`); rec.Code != 422 {
		t.Errorf("a price from a day already charged: %d %s", rec.Code, rec.Body)
	}
	rec = send(h, "POST", jkl, "/api/plans/1/prices", `{"from":"2026-04-01","amountCents":2500}`)
	expect(t, rec, http.StatusCreated)
	send(h, "POST", jkl, "/api/accrue", `{"upTo":"2026-04-01"}`)
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != -6500 {
		t.Errorf("balance = %d, want February and March at 20 and April at 25", m.BalanceCents)
	}
	p := decode[planJSON](t, send(h, "POST", jkl, "/api/plans/1/prices", `{"from":"2027-01-01","amountCents":3000}`))
	rec = send(h, "DELETE", jkl, "/api/plans/1/prices/"+strconv.FormatInt(p.Prices[2].ID, 10), "")
	if p := decode[planJSON](t, rec); rec.Code != 200 || len(p.Prices) != 2 {
		t.Errorf("taking back a price not charged at: %d %s", rec.Code, rec.Body)
	}
}

func TestPaymentsAndAdjustmentsAppendAndReversalsUndo(t *testing.T) {
	h := setup(t, true) // member 1 owes 40
	type result struct {
		Status       string `json:"status"`
		EntryID      int64  `json:"entryId"`
		BalanceCents int64  `json:"balanceCents"`
	}
	payment := `{"kind":"payment","amountCents":4000,"date":"2026-03-05","source":"holvi","sourceId":"tx-1","reference":"RF20100010"}`
	rec := send(h, "POST", jkl, "/api/members/1/entries", payment)
	expect(t, rec, http.StatusCreated)
	paid := decode[result](t, rec)
	if paid.Status != "recorded" || paid.BalanceCents != 0 {
		t.Errorf("payment = %+v", paid)
	}
	rec = send(h, "POST", jkl, "/api/members/1/entries", payment)
	expect(t, rec, http.StatusOK)
	if r := decode[result](t, rec); r.Status != "duplicate" || r.BalanceCents != 0 {
		t.Errorf("duplicate = %+v", r)
	}

	rec = send(h, "POST", jkl, "/api/members/1/entries", `{"kind":"adjustment","amountCents":-500,"description":"Late fee"}`)
	expect(t, rec, http.StatusCreated)
	rec = send(h, "POST", jkl, "/api/members/1/entries", `{"kind":"adjustment","amountCents":500,"description":"Waived","accountCode":"8500"}`)
	if r := decode[result](t, rec); r.BalanceCents != 0 {
		t.Errorf("after the write-off: %+v", r)
	}
	for _, bad := range []string{
		`{"kind":"payment","amountCents":-100}`,
		`{"kind":"adjustment","amountCents":100}`,
		`{"kind":"adjustment","amountCents":100,"description":"x","accountCode":"1700"}`,
		`{"kind":"payment","amountCents":100,"invoiceId":42}`,
		`{"amountCents":100}`,
	} {
		if rec := send(h, "POST", jkl, "/api/members/1/entries", bad); rec.Code != 422 {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body)
		}
	}
	// The older payment-only form.
	rec = send(h, "POST", jkl, "/api/members/1/payments", `{"amountCents":1000,"description":"Cash at the lab"}`)
	expect(t, rec, http.StatusCreated)
	cash := decode[result](t, rec)

	rec = send(h, "POST", jkl, "/api/members/1/entries/"+itoa(cash.EntryID)+"/reverse", `{"description":"Counted twice"}`)
	expect(t, rec, http.StatusCreated)
	if r := decode[struct{ BalanceCents int64 }](t, rec); r.BalanceCents != 0 {
		t.Errorf("after reversing: %+v", r)
	}
	if rec := send(h, "POST", jkl, "/api/members/1/entries/"+itoa(cash.EntryID)+"/reverse", `{}`); rec.Code != 422 {
		t.Errorf("reversing twice: %d", rec.Code)
	}
	// Ledger entries never change the version.
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.Version != 1 {
		t.Errorf("version = %d", m.Version)
	}
	hist := decode[struct{ Changes []struct{ Action string } }](t, get(h, jkl, "/api/members/1/history"))
	if len(hist.Changes) != 5 { // payment, two adjustments, cash, reversal; not the duplicate
		t.Errorf("history = %+v", hist.Changes)
	}
}

func TestAReferenceFindsItsMemberInThisLabOnly(t *testing.T) {
	h := setup(t, true)
	rec := get(h, jkl, "/api/references/RF20%201000%2010")
	expect(t, rec, 200)
	r := decode[struct {
		MemberID int64  `json:"memberId"`
		Name     string `json:"name"`
	}](t, rec)
	if r.MemberID != 1 || r.Name != "Jyväskyläläinen Testi" {
		t.Errorf("found %+v", r)
	}
	if rec := get(h, jkl, "/api/references/RF99999"); rec.Code != 404 {
		t.Errorf("unknown reference: %d", rec.Code)
	}
}

func TestAccrualCanBeDryRunAndIsIdempotent(t *testing.T) {
	h := setup(t, true)
	rec := send(h, "POST", jkl, "/api/accrue", `{"upTo":"2026-05-01","dryRun":true}`)
	expect(t, rec, 200)
	type run struct {
		DryRun  bool `json:"dryRun"`
		Posted  int  `json:"posted"`
		Members []struct {
			MemberID int64 `json:"memberId"`
			Charges  []struct {
				Period string `json:"period"`
			} `json:"charges"`
		} `json:"members"`
	}
	dry := decode[run](t, rec)
	if !dry.DryRun || dry.Posted != 2 || len(dry.Members) != 1 || dry.Members[0].Charges[1].Period != "2026-05-01" {
		t.Errorf("dry run = %+v", dry)
	}
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != -4000 {
		t.Errorf("a dry run posted: %d", m.BalanceCents)
	}
	if r := decode[run](t, send(h, "POST", jkl, "/api/accrue", `{"upTo":"2026-05-01"}`)); r.Posted != 2 {
		t.Errorf("run = %+v", r)
	}
	if r := decode[run](t, send(h, "POST", jkl, "/api/accrue", `{"upTo":"2026-05-01"}`)); r.Posted != 0 {
		t.Errorf("second run = %+v", r)
	}
	// Helsinki's member is untouched.
	if m := decode[memberJSON](t, get(h, hki, "/api/members/1")); m.BalanceCents != -4000 {
		t.Errorf("Helsinki was charged: %d", m.BalanceCents)
	}
	if rec := send(h, "POST", jkl, "/api/accrue", `{"upTo":"2999-01-01"}`); rec.Code != 422 {
		t.Errorf("accruing into the future: %d", rec.Code)
	}
	if rec := send(h, "POST", jkl, "/api/accrue", ""); rec.Code != 200 {
		t.Errorf("without a body: %d %s", rec.Code, rec.Body)
	}
}

func TestWritesNeedTheBoard(t *testing.T) {
	writes := []struct{ method, path, body string }{
		{"POST", "/api/members", `{"lastName":"X"}`},
		{"PATCH", "/api/members/1", `{"nick":"x"}`},
		{"POST", "/api/members/1/status", `{"status":"paused"}`},
		{"POST", "/api/members/1/subscriptions", `{"planId":2}`},
		{"POST", "/api/members/1/subscriptions/1/end", `{}`},
		{"POST", "/api/members/1/subscriptions/1/switch", `{"planId":2}`},
		{"POST", "/api/members/1/reduced-rates", `{}`},
		{"GET", "/api/plans", ""},
		{"POST", "/api/plans", `{"name":"X","priceCents":1}`},
		{"PATCH", "/api/plans/1", `{"archived":true}`},
		{"POST", "/api/plans/1/prices", `{"from":"2027-01-01","amountCents":1}`},
		{"POST", "/api/members/1/entries", `{"kind":"payment","amountCents":100}`},
		{"POST", "/api/members/1/payments", `{"amountCents":100}`},
		{"POST", "/api/members/1/entries/1/reverse", `{}`},
		{"POST", "/api/accrue", `{}`},
		{"GET", "/api/members/1/history", ""},
		{"GET", "/api/references/RF20100010", ""},
	}
	h := setup(t, false)
	for _, w := range writes {
		if rec := send(h, w.method, jkl, w.path, w.body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without sign-in: %d", w.method, w.path, rec.Code)
		}
	}

	// A member signed in with a token, even their own record: forbidden.
	world := newWorld(t)
	world.link(t, 1, "member-1")
	member := world.idp.AccessToken("member-1", "kilta-cli", nil)
	for _, w := range writes {
		req, _ := http.NewRequest(w.method, world.jklURL+w.path, strings.NewReader(w.body))
		req.Header.Set("Authorization", "Bearer "+member)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s as a member: %d", w.method, w.path, res.StatusCode)
		}
	}

	// The board's change is signed with who made it.
	board := world.idp.AccessToken("hallitus-1", "kilta-cli", []string{"board"})
	req, _ := http.NewRequest("PATCH", world.jklURL+"/api/members/1", strings.NewReader(`{"nick":"testi"}`))
	req.Header.Set("Authorization", "Bearer "+board)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("board patch: %v %v", res, err)
	}
	res.Body.Close()
	history, _ := world.jkl.Q.MemberHistory(t.Context(), 1)
	if len(history) != 1 || !strings.Contains(history[0].Actor, "hallitus-1") {
		t.Errorf("history = %+v", history)
	}
}

func TestAMemberBroughtOverKeepsTheirIDAndOldReferences(t *testing.T) {
	h := setup(t, true)
	rec := send(h, "POST", jkl, "/api/members",
		`{"id":42,"lastName":"Vanha","joinedOn":"2019-05-02","referenceAliases":["0000 01232","RF57100023"]}`)
	expect(t, rec, http.StatusCreated)
	m := decode[memberJSON](t, rec)
	if m.ID != 42 || m.Reference != reference.ForMember(42) {
		t.Fatalf("created %+v", m)
	}
	var detail struct {
		ReferenceAliases []string `json:"referenceAliases"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &detail)
	if strings.Join(detail.ReferenceAliases, ",") != "1232,RF57100023" {
		t.Errorf("aliases = %v", detail.ReferenceAliases)
	}
	for _, ref := range []string{"1232", reference.ForMember(42)} {
		rec := get(h, jkl, "/api/references/"+ref)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"memberId":42`) {
			t.Errorf("reference %s: %d %s", ref, rec.Code, rec.Body)
		}
	}
	// The next member without an id gets the next free one.
	if m := decode[memberJSON](t, send(h, "POST", jkl, "/api/members", `{"lastName":"Uusi"}`)); m.ID != 43 {
		t.Errorf("next id %d", m.ID)
	}

	for _, c := range []struct {
		body string
		want int
	}{
		{`{"id":1,"lastName":"Toinen"}`, 409},                                    // member 1 exists
		{`{"id":50,"lastName":"Toinen","referenceAliases":["1232"]}`, 409},       // member 42's alias
		{`{"id":51,"lastName":"Toinen","referenceAliases":["RF57100023"]}`, 409}, // also member 42's
		{`{"id":52,"lastName":"Toinen","referenceAliases":["1233"]}`, 422},       // bad check digit
		{`{"id":53,"lastName":"Toinen","referenceAliases":["RF00123"]}`, 422},    // bad RF checksum
	} {
		if rec := send(h, "POST", jkl, "/api/members", c.body); rec.Code != c.want {
			t.Errorf("%s: %d %s", c.body, rec.Code, rec.Body)
		}
	}
	// A refused create leaves nothing behind.
	if rec := get(h, jkl, "/api/members/50"); rec.Code != 404 {
		t.Errorf("member 50 after a refused create: %d", rec.Code)
	}
}
