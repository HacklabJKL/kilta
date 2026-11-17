package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Providers keeps each lab's OIDC provider: its discovery document and its
// signing keys, which go-oidc caches and refreshes when they rotate. Labs on
// the same provider and realm share one.
type Providers struct {
	client *http.Client

	mu       sync.Mutex
	byIssuer map[string]*oidc.Provider
}

// NewProviders makes an empty cache. client is used for every request to a
// provider; nil means a client with a ten second timeout.
func NewProviders(client *http.Client) *Providers {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &Providers{client: client, byIssuer: map[string]*oidc.Provider{}}
}

// ErrUnavailable means the provider could not be reached or its discovery
// document was wrong. It is the provider's problem, not the person's.
var ErrUnavailable = errors.New("sign-in provider unavailable")

func (p *Providers) get(issuer string) (*oidc.Provider, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if prov, ok := p.byIssuer[issuer]; ok {
		return prov, nil
	}
	// Not a request's context: the provider and its key set outlive it.
	// go-oidc refuses a discovery document that names a different issuer.
	prov, err := oidc.NewProvider(p.ctx(context.Background()), issuer)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	p.byIssuer[issuer] = prov
	return prov, nil
}

func (p *Providers) ctx(ctx context.Context) context.Context {
	return oidc.ClientContext(context.WithValue(ctx, oauth2.HTTPClient, p.client), p.client)
}

func (p *Providers) oauth(c Config, prov *oidc.Provider, redirect string) *oauth2.Config {
	return &oauth2.Config{
		ClientID: c.ClientID, ClientSecret: c.ClientSecret,
		Endpoint: prov.Endpoint(), RedirectURL: redirect, Scopes: c.Scopes,
	}
}

// begin starts a sign-in: where to send the browser, and what to keep for
// the way back.
func (p *Providers) begin(c Config, redirect string) (string, flow, error) {
	prov, err := p.get(c.Issuer)
	if err != nil {
		return "", flow{}, err
	}
	f := flow{State: random(), Nonce: random(), Verifier: oauth2.GenerateVerifier()}
	u := p.oauth(c, prov, redirect).AuthCodeURL(f.State, oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier))
	return u, f, nil
}

// identity is who signed in.
type identity struct {
	Issuer, Subject, Name, Email, Username string
	Roles                                  []string
	idToken                                string
}

// complete exchanges the code and verifies the ID token. The ID token is
// verified against the provider's keys even though it came over TLS from the
// provider itself: it costs nothing and keeps the flow honest if it changes.
func (p *Providers) complete(ctx context.Context, c Config, redirect, code string, f flow) (identity, error) {
	prov, err := p.get(c.Issuer)
	if err != nil {
		return identity{}, err
	}
	token, err := p.oauth(c, prov, redirect).Exchange(p.ctx(ctx), code, oauth2.VerifierOption(f.Verifier))
	if err != nil {
		return identity{}, fmt.Errorf("exchanging the code: %w", err)
	}
	raw, _ := token.Extra("id_token").(string)
	if raw == "" {
		return identity{}, errors.New("no ID token")
	}
	idt, err := prov.Verifier(&oidc.Config{ClientID: c.ClientID}).Verify(p.ctx(ctx), raw)
	if err != nil {
		return identity{}, fmt.Errorf("ID token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(f.Nonce)) != 1 {
		return identity{}, errors.New("ID token nonce mismatch")
	}
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return identity{}, err
	}
	id := identityFrom(prov, idt.Issuer, idt.Subject, claims)
	id.idToken = raw
	// Keycloak's stock roles scope puts realm roles in the access token, not
	// the ID token. The access token is verified the same way and must have
	// been issued to this client. If it is not usable it adds no roles rather
	// than failing the sign-in: roles only widen access.
	if at, err := prov.Verifier(&oidc.Config{SkipClientIDCheck: true}).Verify(p.ctx(ctx), token.AccessToken); err == nil {
		var ac map[string]any
		if at.Claims(&ac) == nil && ac["azp"] == c.ClientID {
			id.Roles = union(id.Roles, Roles(ac))
		}
	}
	if id.Subject == "" {
		return identity{}, errors.New("ID token has no subject")
	}
	return id, nil
}

func identityFrom(_ *oidc.Provider, issuer, subject string, claims map[string]any) identity {
	str := func(k string) string { s, _ := claims[k].(string); return s }
	return identity{
		Issuer: issuer, Subject: subject,
		Name: str("name"), Email: str("email"), Username: str("preferred_username"),
		Roles: Roles(claims),
	}
}

// logoutURL is where to send the browser to end the provider's session too,
// or the next visit would sign straight back in. With the ID token as a hint,
// Keycloak ends it and comes straight back instead of asking first.
func (p *Providers) logoutURL(c Config, back, idTokenHint string) string {
	prov, err := p.get(c.Issuer)
	if err != nil {
		return ""
	}
	var d struct {
		EndSession string `json:"end_session_endpoint"`
	}
	if prov.Claims(&d) != nil || d.EndSession == "" {
		return ""
	}
	u, err := url.Parse(d.EndSession)
	if err != nil {
		return ""
	}
	q := u.Query()
	q.Set("client_id", c.ClientID)
	q.Set("post_logout_redirect_uri", back)
	if idTokenHint != "" {
		q.Set("id_token_hint", idTokenHint)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Roles reads a token's roles. Keycloak puts realm roles under
// realm_access.roles and client roles under resource_access.<client>.roles;
// client roles come back as client:role, so one is never mistaken for a realm
// role of the same name. Whether a role grants anything is decided elsewhere,
// against explicit lists.
func Roles(claims map[string]any) []string {
	var out []string
	rolesOf := func(holder any) []string {
		m, _ := holder.(map[string]any)
		list, _ := m["roles"].([]any)
		var rs []string
		for _, r := range list {
			if s, ok := r.(string); ok {
				rs = append(rs, s)
			}
		}
		return rs
	}
	out = append(out, rolesOf(claims["realm_access"])...)
	if clients, ok := claims["resource_access"].(map[string]any); ok {
		for client, holder := range clients {
			for _, r := range rolesOf(holder) {
				out = append(out, client+":"+r)
			}
		}
	}
	return out
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string{}, a...), b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func random() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Check fetches an issuer's discovery document, so a wrong issuer is found
// when it is configured rather than when someone first signs in.
func (p *Providers) Check(issuer string) error {
	_, err := p.get(issuer)
	return err
}
