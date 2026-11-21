package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/auth/authtest"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/server"
)

// world is Kilta and a sign-in provider, both really listening, with two
// labs: Jyväskylä at 127.0.0.1 and Helsinki at localhost, both using the
// provider.
type world struct {
	idp   *authtest.IdP
	kilta *httptest.Server
	labs  *lab.Registry
	jkl   *lab.Lab
	// http://127.0.0.1:port and http://localhost:port
	jklURL, hkiURL string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	w := &world{idp: authtest.New(t)}
	var err error
	w.labs, err = lab.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.labs.Close() })

	for _, l := range []struct{ slug, host, member string }{
		{"jyvaskyla", "127.0.0.1", "Jyväskyläläinen"},
		{"helsinki", "localhost", "Helsinkiläinen"},
	} {
		created, err := w.labs.Create(ctx, lab.New{Slug: l.slug, Name: l.slug, Language: "en", Hosts: []string{l.host}})
		if err != nil {
			t.Fatal(err)
		}
		if err := w.labs.Control().SetOIDC(ctx, controldb.SetOIDCParams{
			Issuer:       sql.NullString{String: w.idp.Issuer, Valid: true},
			ClientID:     sql.NullString{String: w.idp.ClientID, Valid: true},
			ClientSecret: sql.NullString{String: w.idp.ClientSecret, Valid: true},
			Scopes:       "openid profile email roles", BoardRoles: "board", ApiClients: "kilta-cli",
			ID: created.ID,
		}); err != nil {
			t.Fatal(err)
		}
		joined := date.Must("2026-01-15")
		if _, err := labdb.AddMember(ctx, created.DB, labdb.NewMember{
			FirstNames: "Testi", LastName: l.member, JoinedOn: &joined,
			Charges: []labdb.NewRecurringCharge{{Name: "Membership", Amount: money.Euros(20), StartsOn: "2026-02-01"}},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := labdb.AddMember(ctx, created.DB, labdb.NewMember{FirstNames: "Someone", LastName: "Else"}); err != nil {
			t.Fatal(err)
		}
	}
	w.jkl, _ = w.labs.BySlug(ctx, "jyvaskyla")

	a := &auth.Auth{Secret: []byte("0123456789abcdef0123456789abcdef"), Providers: auth.NewProviders(nil)}
	w.kilta = httptest.NewServer(server.New(w.labs, server.Options{Auth: a}))
	t.Cleanup(w.kilta.Close)
	port := w.kilta.URL[strings.LastIndex(w.kilta.URL, ":"):]
	w.jklURL, w.hkiURL = "http://127.0.0.1"+port, "http://localhost"+port
	return w
}

// browser is a client with its own cookies that follows redirects.
func browser(t *testing.T) *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func fetch(t *testing.T, c *http.Client, url string) (*http.Response, string) {
	t.Helper()
	res, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func (w *world) link(t *testing.T, member int64, subject string) {
	t.Helper()
	if err := w.jkl.Q.LinkIdentity(context.Background(), labdb.LinkIdentityParams{
		MemberID: member, Issuer: w.idp.Issuer, Subject: subject,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTheBoardSignsInAndSeesEveryone(t *testing.T) {
	w := newWorld(t)
	w.idp.Roles = []string{"board", "offline_access"}
	res, page := fetch(t, browser(t), w.jklURL+"/")
	if res.Request.URL.Path != "/" || !strings.Contains(page, "Jyväskyläläinen") || !strings.Contains(page, "Testi Jäsen") {
		t.Fatalf("ended at %s:\n%s", res.Request.URL, page)
	}
	if strings.Contains(page, "Helsinkiläinen") {
		t.Error("Jyväskylä's board sees Helsinki's members")
	}
}

func TestAFirstSignInLandsOnTheNotLinkedPage(t *testing.T) {
	w := newWorld(t)
	w.idp.Subject = "f81d4fae-7dec"
	c := browser(t)
	res, page := fetch(t, c, w.jklURL+"/")
	if res.Request.URL.Path != "/auth/unlinked" || !strings.Contains(page, "f81d4fae-7dec") {
		t.Fatalf("ended at %s:\n%s", res.Request.URL, page)
	}
	if res, _ := fetch(t, c, w.jklURL+"/members/1"); res.StatusCode != http.StatusNotFound {
		t.Errorf("an unlinked sign-in sees member 1: %d", res.StatusCode)
	}

	// Linked by the board: takes effect at once, without signing in again.
	w.link(t, 1, "f81d4fae-7dec")
	res, page = fetch(t, c, w.jklURL+"/")
	if res.Request.URL.Path != "/members/1" || !strings.Contains(page, "Jyväskyläläinen") {
		t.Fatalf("a linked member ended at %s", res.Request.URL)
	}
	if res, _ := fetch(t, c, w.jklURL+"/members/2"); res.StatusCode != http.StatusNotFound {
		t.Errorf("a member sees someone else's page: %d", res.StatusCode)
	}
	if res, _ := fetch(t, c, w.jklURL+"/api/members"); res.StatusCode != http.StatusForbidden {
		t.Errorf("a member lists all members: %d", res.StatusCode)
	}
}

func TestALocalRoleMakesSomeoneTheBoard(t *testing.T) {
	w := newWorld(t)
	w.link(t, 1, w.idp.Subject)
	if err := w.jkl.Q.GrantRole(context.Background(), labdb.GrantRoleParams{MemberID: 1, Role: "board"}); err != nil {
		t.Fatal(err)
	}
	if res, _ := fetch(t, browser(t), w.jklURL+"/api/members"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("not signed in yet, but got %d", res.StatusCode)
	}
	c := browser(t)
	fetch(t, c, w.jklURL+"/")
	if res, _ := fetch(t, c, w.jklURL+"/api/members"); res.StatusCode != 200 {
		t.Errorf("board by local role: %d", res.StatusCode)
	}
}

func TestASessionOnlyWorksForItsOwnLab(t *testing.T) {
	w := newWorld(t)
	w.idp.Roles = []string{"board"}
	c := browser(t)
	fetch(t, c, w.jklURL+"/")
	u, _ := url.Parse(w.jklURL)
	var session string
	for _, ck := range c.Jar.Cookies(u) {
		if ck.Name == "kilta-session" {
			session = ck.Value
		}
	}
	if session == "" {
		t.Fatal("no session cookie")
	}
	// The same cookie, sent to Helsinki's address.
	req, _ := http.NewRequest("GET", w.hkiURL+"/api/members", nil)
	req.AddCookie(&http.Cookie{Name: "kilta-session", Value: session})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("Jyväskylä's session opened Helsinki's API: %d", res.StatusCode)
	}
}

func TestScriptsUseBearerTokensFromTheirOwnClient(t *testing.T) {
	w := newWorld(t)
	call := func(token string) int {
		req, _ := http.NewRequest("GET", w.jklURL+"/api/members", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if got := call(w.idp.AccessToken("user-1", "kilta-cli", []string{"board"})); got != 200 {
		t.Errorf("a board token from the API client: %d", got)
	}
	if got := call(w.idp.AccessToken("user-1", "kilta-cli", nil)); got != http.StatusForbidden {
		t.Errorf("a token without the board role: %d", got)
	}
	if got := call(w.idp.AccessToken("user-1", "some-other-service", []string{"board"})); got != http.StatusUnauthorized {
		t.Errorf("a token another service got for itself: %d", got)
	}
	if got := call("not.a.token"); got != http.StatusUnauthorized {
		t.Errorf("garbage: %d", got)
	}
	idToken := w.idp.Sign(map[string]any{"iss": w.idp.Issuer, "sub": "user-1", "aud": "kilta-cli", "azp": "kilta-cli", "typ": "ID", "exp": 9999999999})
	if got := call(idToken); got != http.StatusUnauthorized {
		t.Errorf("an ID token instead of an access token: %d", got)
	}
	// Keycloak's refresh tokens are typ Refresh, or Offline with offline_access.
	for _, typ := range []string{"Refresh", "Offline"} {
		refresh := w.idp.Sign(map[string]any{"iss": w.idp.Issuer, "sub": "user-1", "azp": "kilta-cli", "typ": typ, "exp": 9999999999})
		if got := call(refresh); got != http.StatusUnauthorized {
			t.Errorf("a %s token instead of an access token: %d", typ, got)
		}
	}
}

func TestARefusedTokenPointsToTheProvider(t *testing.T) {
	w := newWorld(t)
	req, _ := http.NewRequest("GET", w.jklURL+"/api/members", nil)
	req.Header.Set("Authorization", "Bearer expired.or.garbage")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	want := `Bearer resource_metadata="` + w.jklURL + `/.well-known/oauth-protected-resource", error="invalid_token"`
	if got := res.Header.Get("WWW-Authenticate"); res.StatusCode != 401 || got != want {
		t.Errorf("%d, WWW-Authenticate %q, want %q", res.StatusCode, got, want)
	}

	// The metadata names the lab's provider, without a token.
	res, body := fetch(t, http.DefaultClient, w.jklURL+"/.well-known/oauth-protected-resource")
	var md struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		Docs                 string   `json:"resource_documentation"`
	}
	if err := json.Unmarshal([]byte(body), &md); err != nil || res.StatusCode != 200 {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
	if md.Resource != w.jklURL || len(md.AuthorizationServers) != 1 || md.AuthorizationServers[0] != w.idp.Issuer || md.Docs != w.jklURL+"/api/docs" {
		t.Errorf("metadata: %+v", md)
	}
}

func TestALabWithoutSignInNamesNoProvider(t *testing.T) {
	h := setup(t, false)
	if rec := get(h, jkl, "/.well-known/oauth-protected-resource"); rec.Code != http.StatusNotFound {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestReloadingTheCallbackDoesNotLoop(t *testing.T) {
	w := newWorld(t)
	res, page := fetch(t, browser(t), w.jklURL+"/auth/callback?code=x&state=y")
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(page, "/auth/login") {
		t.Errorf("a spent callback: %d\n%s", res.StatusCode, page)
	}
}

func TestSigningOutEndsBothSessions(t *testing.T) {
	w := newWorld(t)
	w.idp.Roles = []string{"board"}
	c := browser(t)
	fetch(t, c, w.jklURL+"/")
	res, err := c.PostForm(w.jklURL+"/auth/logout", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Request.URL.Path != "/auth/signed-out" || w.idp.SignOuts != 1 {
		t.Errorf("after signing out: at %s, provider sign-outs %d", res.Request.URL, w.idp.SignOuts)
	}
	if res, _ := fetch(t, c, w.jklURL+"/api/members"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("still signed in: %d", res.StatusCode)
	}
}

func TestFormsFromOtherSitesAreRefused(t *testing.T) {
	w := newWorld(t)
	req, _ := http.NewRequest("POST", w.jklURL+"/lang", strings.NewReader("lang=en"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Origin", "https://evil.example")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("a cross-site form post: %d", res.StatusCode)
	}
}

// Browsers apply a page's form-action to where a form's response redirects,
// so the sign-out form must be allowed to end up at the provider.
func TestPagesLetTheSignOutFormReachTheProvider(t *testing.T) {
	w := newWorld(t)
	w.idp.Roles = []string{"board"}
	res, _ := fetch(t, browser(t), w.jklURL+"/")
	csp := res.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "form-action 'self' "+w.idp.Issuer) {
		t.Errorf("CSP does not allow the provider as a form target: %s", csp)
	}
}
