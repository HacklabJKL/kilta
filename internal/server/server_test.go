package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/server"
)

const (
	jkl = "jkl.example.test"
	hki = "hki.example.test"
)

// setup makes two labs with one member each, so every test can check that a
// lab never shows the other's members.
func setup(t *testing.T, devOpen bool) http.Handler {
	t.Helper()
	h, _ := setupLabs(t, devOpen)
	return h
}

// setupLabs is setup, also giving the labs for a test to reach into.
func setupLabs(t *testing.T, devOpen bool) (http.Handler, *lab.Registry) {
	t.Helper()
	ctx := context.Background()
	labs, err := lab.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { labs.Close() })

	for _, l := range []struct{ slug, name, lang, host, member, plan string }{
		{"jyvaskyla", "Hacklab Jyväskylä", "fi", jkl, "Jyväskyläläinen", "Jäsenmaksu"},
		{"helsinki", "Helsinki Hacklab", "en", hki, "Helsinkiläinen", "Membership"},
	} {
		created, err := labs.Create(ctx, lab.New{Slug: l.slug, Name: l.name, Language: l.lang, Hosts: []string{l.host}})
		if err != nil {
			t.Fatal(err)
		}
		plan := setupPlans(t, created.DB, l.plan)
		joined := date.Must("2026-01-15")
		id, err := labdb.AddMember(ctx, created.DB, labdb.NewMember{
			FirstNames: "Testi", LastName: l.member, JoinedOn: &joined,
			Subscriptions: []labdb.NewSubscription{{PlanID: plan, StartsOn: "2026-02-01"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := labdb.Accrue(ctx, created.DB, id, "2026-03-01", "test"); err != nil {
			t.Fatal(err)
		}
	}
	a := &auth.Auth{Secret: []byte("0123456789abcdef0123456789abcdef"), Providers: auth.NewProviders(nil)}
	return server.New(labs, server.Options{Auth: a, DevOpen: devOpen}), labs
}

// setupPlans gives a lab its plans: 1 is the membership, 20 a month (10 on a
// reduced rate), and 2 the supporter membership in the same group, 30. Their
// prices have applied since 2025. It returns the membership's id.
func setupPlans(t *testing.T, conn *sql.DB, name string) int64 {
	t.Helper()
	ctx := context.Background()
	half := money.Euros(10)
	id, err := labdb.CreatePlan(ctx, conn, labdb.NewPlan{
		Name: name, Price: money.Euros(20), ReducedPrice: &half, PriceFrom: "2025-01-01", ExclusiveGroup: "Jäsenyys",
	}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := labdb.CreatePlan(ctx, conn, labdb.NewPlan{
		Name: "Kannatusjäsenyys", Price: money.Euros(30), PriceFrom: "2025-01-01", ExclusiveGroup: "Jäsenyys",
	}, "test"); err != nil {
		t.Fatal(err)
	}
	return id
}

func get(h http.Handler, host, path string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	req.Host = host
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestEachLabSeesOnlyItsOwnMembers(t *testing.T) {
	h := setup(t, true)

	page := get(h, jkl, "/").Body.String()
	if !strings.Contains(page, "Jyväskyläläinen") || strings.Contains(page, "Helsinkiläinen") {
		t.Errorf("Jyväskylä's page shows the wrong members:\n%s", page)
	}

	rec := get(h, hki, "/api/members")
	var body struct {
		Members []struct {
			LastName     string `json:"lastName"`
			BalanceCents int64  `json:"balanceCents"`
		} `json:"members"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(body.Members) != 1 || body.Members[0].LastName != "Helsinkiläinen" {
		t.Errorf("Helsinki's API returned %+v", body.Members)
	}
	if body.Members[0].BalanceCents != -4000 {
		t.Errorf("balance = %d, want -4000 (February and March)", body.Members[0].BalanceCents)
	}
}

func TestPagesSpeakTheLabsLanguageUnlessAskedOtherwise(t *testing.T) {
	h := setup(t, true)
	if page := get(h, jkl, "/").Body.String(); !strings.Contains(page, "Jäsenet") || !strings.Contains(page, `lang="fi"`) {
		t.Error("Jyväskylä should default to Finnish")
	}
	if page := get(h, hki, "/").Body.String(); !strings.Contains(page, "Members") {
		t.Error("Helsinki should default to English")
	}
	if page := get(h, jkl, "/", "Cookie", "lang=en").Body.String(); !strings.Contains(page, "Fees per month") {
		t.Error("the language switch should override the lab default")
	}
}

func TestHeaderMarksTheCurrentPage(t *testing.T) {
	h := setup(t, true)
	list := get(h, jkl, "/").Body.String()
	if !strings.Contains(list, `<a href="/" aria-current="page">Jäsenet</a>`) {
		t.Error("the member list should mark Members as the current page")
	}
	if strings.Contains(list, `<a href="/access" aria-current`) {
		t.Error("only the current page should be marked")
	}
	// A member's page is part of the member list.
	if member := get(h, jkl, "/members/1").Body.String(); !strings.Contains(member, `<a href="/" aria-current="true">Jäsenet</a>`) {
		t.Error("a member's page should mark Members as the section it is in")
	}
	// The pages under Finance are part of it.
	if page := get(h, jkl, "/finance/transactions").Body.String(); !strings.Contains(page, `<a href="/finance" aria-current="true">Talous</a>`) {
		t.Error("the transactions page should mark Finance as the section it is in")
	}
}

func TestMemberPageAndAPIAgree(t *testing.T) {
	h := setup(t, true)
	page := get(h, jkl, "/members/1")
	if page.Code != 200 || !strings.Contains(page.Body.String(), "RF20100010") {
		t.Fatalf("member page: %d", page.Code)
	}
	// What is owed, in words and Finnish formatting, never as a signed
	// balance; since when; and the next fee.
	for _, want := range []string{"Maksamatta", "40,00\u00a0€", "Maksamatta alkaen", "1.2.2026", "Seuraava maksu"} {
		if !strings.Contains(page.Body.String(), want) {
			t.Errorf("the member page lacks %q", want)
		}
	}
	if strings.Contains(page.Body.String(), "−40,00") {
		t.Error("the summary shows a signed balance")
	}

	rec := get(h, jkl, "/api/members/1")
	if rec.Code != 200 || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("api: %d etag %q", rec.Code, rec.Header().Get("ETag"))
	}
	var m struct {
		BalanceCents int64 `json:"balanceCents"`
		Statement    []struct {
			AmountCents int64 `json:"amountCents"`
		} `json:"statement"`
	}
	json.Unmarshal(rec.Body.Bytes(), &m)
	if m.BalanceCents != -4000 || len(m.Statement) != 2 {
		t.Errorf("api member = %+v", m)
	}
	var sum int64
	for _, l := range m.Statement {
		if l.AmountCents >= 0 {
			t.Errorf("the seeded lines are both charges, so negative: %+v", m.Statement)
		}
		sum += l.AmountCents
	}
	if sum != m.BalanceCents {
		t.Errorf("the statement adds up to %d, the balance is %d", sum, m.BalanceCents)
	}

	if rec := get(h, jkl, "/api/members/99"); rec.Code != 404 {
		t.Errorf("missing member: %d", rec.Code)
	}
}

func TestNothingIsShownWithoutSignIn(t *testing.T) {
	h := setup(t, false)
	for _, path := range []string{"/", "/members/1"} {
		rec := get(h, jkl, path)
		if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/auth/login") {
			t.Errorf("%s: %d to %q, want a redirect to sign in", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	for _, path := range []string{"/api/members", "/api/members/1"} {
		if rec := get(h, jkl, path); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", path, rec.Code)
		}
	}
}

func TestHealthAnswersOnAnyAddress(t *testing.T) {
	h := setup(t, false)
	if rec := get(h, "10.0.0.7:8080", "/healthz"); rec.Code != 200 {
		t.Errorf("healthz: %d", rec.Code)
	}
}

func TestOpenAPIIsGenerated(t *testing.T) {
	h := setup(t, false)
	rec := get(h, jkl, "/api/openapi.json")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"list-members"`) {
		t.Errorf("openapi: %d", rec.Code)
	}
	var doc struct {
		Info  struct{ Description string }
		Paths map[string]map[string]struct {
			Security []map[string][]string
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.Info.Description, "# Staying signed in") {
		t.Errorf("the description has no guide to tokens")
	}
	for path, ops := range doc.Paths {
		for method, op := range ops {
			wantToken := strings.HasPrefix(path, "/api/")
			if (len(op.Security) > 0) != wantToken {
				t.Errorf("%s %s: security %v", method, path, op.Security)
			}
		}
	}
	if _, ok := doc.Paths["/.well-known/oauth-protected-resource"]; !ok {
		t.Errorf("no provider metadata in the reference")
	}
}

func TestUnknownHostsGetNothing(t *testing.T) {
	h := setup(t, true)
	if rec := get(h, "evil.example.test", "/api/members"); rec.Code != 404 {
		t.Errorf("unknown host: %d", rec.Code)
	}
}
