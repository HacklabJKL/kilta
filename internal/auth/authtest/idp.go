// Package authtest is a small OIDC provider for tests. It behaves like the
// parts of Keycloak Kilta uses: discovery, signing keys, the authorization
// code flow with PKCE and a client secret, realm roles in the access token,
// and ending a session. Whoever is "signing in" next is set on the struct;
// there is no login form.
package authtest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// IdP is a running test provider.
type IdP struct {
	Server       *httptest.Server
	Issuer       string
	ClientID     string
	ClientSecret string

	// Who signs in next.
	Subject string
	Name    string
	// Roles, carried in the access token as Keycloak does: realm roles as
	// they are, a client role written client:role.
	Roles []string

	key    *rsa.PrivateKey
	mu     sync.Mutex
	grants map[string]grant
	// How many times a session was ended.
	SignOuts int
}

type grant struct {
	nonce, challenge, redirect string
}

// New starts a provider; it stops when the test ends.
func New(t *testing.T) *IdP { return start(t, "", nil) }

// NewRealm starts a provider laid out as Keycloak lays out a realm, with the
// issuer at <server>/realms/<realm>, and serves other on the same server for
// every other path: a fake of Keycloak's Admin API, for example.
func NewRealm(t *testing.T, realm string, other http.Handler) *IdP {
	return start(t, "/realms/"+realm, other)
}

func start(t *testing.T, prefix string, other http.Handler) *IdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &IdP{ClientID: "kilta", ClientSecret: "s3cret", Subject: "user-1", Name: "Testi Jäsen",
		key: key, grants: map[string]grant{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+prefix+"/.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET "+prefix+"/keys", p.keys)
	mux.HandleFunc("GET "+prefix+"/auth", p.authorize)
	mux.HandleFunc("POST "+prefix+"/token", p.token)
	mux.HandleFunc("GET "+prefix+"/logout", p.logout)
	if other != nil {
		mux.Handle("/", other)
	}
	p.Server = httptest.NewServer(mux)
	p.Issuer = p.Server.URL + prefix
	t.Cleanup(p.Server.Close)
	return p
}

func (p *IdP) discovery(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]any{
		"issuer":                                p.Issuer,
		"authorization_endpoint":                p.Issuer + "/auth",
		"token_endpoint":                        p.Issuer + "/token",
		"jwks_uri":                              p.Issuer + "/keys",
		"end_session_endpoint":                  p.Issuer + "/logout",
		"id_token_signing_alg_values_supported": []string{"RS256"},
	})
}

func (p *IdP) keys(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{
		Key: &p.key.PublicKey, KeyID: "test", Algorithm: "RS256", Use: "sig",
	}}})
}

// authorize approves at once and sends the browser back with a code.
func (p *IdP) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("client_id") != p.ClientID || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" {
		http.Error(w, "bad authorization request", http.StatusBadRequest)
		return
	}
	code := random()
	p.mu.Lock()
	p.grants[code] = grant{nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri")}
	p.mu.Unlock()
	back, _ := url.Parse(q.Get("redirect_uri"))
	bq := back.Query()
	bq.Set("code", code)
	bq.Set("state", q.Get("state"))
	back.RawQuery = bq.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (p *IdP) token(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != p.ClientID || secret != p.ClientSecret {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	p.mu.Lock()
	g, ok := p.grants[r.PostForm.Get("code")]
	delete(p.grants, r.PostForm.Get("code"))
	p.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge || r.PostForm.Get("redirect_uri") != g.redirect {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"access_token": p.AccessToken(p.Subject, p.ClientID, p.Roles),
		"id_token": p.Sign(map[string]any{
			"iss": p.Issuer, "sub": p.Subject, "aud": p.ClientID, "nonce": g.nonce,
			"exp": time.Now().Add(5 * time.Minute).Unix(), "iat": time.Now().Unix(),
			"name": p.Name, "preferred_username": "testi",
		}),
		"token_type": "Bearer",
		"expires_in": 300,
	})
}

func (p *IdP) logout(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.SignOuts++
	p.mu.Unlock()
	http.Redirect(w, r, r.URL.Query().Get("post_logout_redirect_uri"), http.StatusFound)
}

// AccessToken is an access token as Keycloak issues one: typ Bearer, issued
// to client azp, with realm roles in realm_access and client roles
// (client:role) in resource_access.
func (p *IdP) AccessToken(subject, azp string, roles []string) string {
	realm, clients := []string{}, map[string]any{}
	for _, r := range roles {
		if client, role, ok := strings.Cut(r, ":"); ok {
			held, _ := clients[client].(map[string]any)
			if held == nil {
				held = map[string]any{"roles": []string{}}
				clients[client] = held
			}
			held["roles"] = append(held["roles"].([]string), role)
			continue
		}
		realm = append(realm, r)
	}
	claims := map[string]any{
		"iss": p.Issuer, "sub": subject, "azp": azp, "typ": "Bearer", "aud": "account",
		"exp": time.Now().Add(5 * time.Minute).Unix(), "iat": time.Now().Unix(),
		"name": p.Name, "realm_access": map[string]any{"roles": realm},
	}
	if len(clients) > 0 {
		claims["resource_access"] = clients
	}
	return p.Sign(claims)
}

// Sign makes a token signed with the provider's key.
func (p *IdP) Sign(claims map[string]any) string {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: p.key, KeyID: "test"}},
		(&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		panic(err)
	}
	raw, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		panic(err)
	}
	return raw
}

func random() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
