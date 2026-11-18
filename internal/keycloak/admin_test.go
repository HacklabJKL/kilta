package keycloak_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HacklabJKL/kilta/internal/keycloak"
	"github.com/HacklabJKL/kilta/internal/keycloak/keycloaktest"
)

func TestRealmOfAnIssuer(t *testing.T) {
	cases := []struct {
		issuer, base, realm string
		ok                  bool
	}{
		{"https://sso.hacklab.fi/realms/jyvaskyla", "https://sso.hacklab.fi", "jyvaskyla", true},
		{"https://sso.hacklab.fi/realms/jyvaskyla/", "https://sso.hacklab.fi", "jyvaskyla", true},
		{"http://localhost:8180/auth/realms/dev", "http://localhost:8180/auth", "dev", true},
		{"https://accounts.google.com", "", "", false},
		{"https://sso.hacklab.fi/realms/", "", "", false},
		{"https://sso.hacklab.fi/realms/a/b", "", "", false},
		{"ftp://sso.hacklab.fi/realms/a", "", "", false},
	}
	for _, c := range cases {
		base, realm, ok := keycloak.RealmOf(c.issuer)
		if base != c.base || realm != c.realm || ok != c.ok {
			t.Errorf("RealmOf(%q) = %q, %q, %v; want %q, %q, %v", c.issuer, base, realm, ok, c.base, c.realm, c.ok)
		}
	}
}

func newAdmin(t *testing.T) (*keycloaktest.Fake, *keycloak.Admin) {
	t.Helper()
	f := keycloaktest.New("jyvaskyla", "kilta-admin", "admin-secret")
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, keycloak.New(keycloak.Config{BaseURL: srv.URL, Realm: "jyvaskyla", ClientID: "kilta-admin", ClientSecret: "admin-secret"}, srv.Client())
}

func TestUsersAndGroups(t *testing.T) {
	ctx := context.Background()
	f, a := newAdmin(t)
	members := f.AddGroup("/members")
	f.AddGroup("/board")
	f.AddUser("u1", "testi", "testi@example.test", "Testi", "Testaaja", "/members")
	f.AddUser("u2", "toinen", "toinen@example.test", "Toinen", "Ihminen")

	g, ok, err := a.GroupByPath(ctx, "/members")
	if err != nil || !ok || g.ID != members {
		t.Fatalf("group: %+v %v %v", g, ok, err)
	}
	if _, ok, err := a.GroupByPath(ctx, "/nobody"); ok || err != nil {
		t.Errorf("a missing group: %v %v", ok, err)
	}
	in, err := a.GroupMembers(ctx, g.ID)
	if err != nil || len(in) != 1 || in[0].Username != "testi" || in[0].Name() != "Testi Testaaja" {
		t.Fatalf("members: %+v %v", in, err)
	}

	if err := a.AddToGroup(ctx, "u2", g.ID); err != nil {
		t.Fatal(err)
	}
	if !f.InGroup("u2", "/members") {
		t.Error("u2 was not added")
	}
	paths, err := a.UserGroupPaths(ctx, "u2")
	if err != nil || !slices.Equal(paths, []string{"/members"}) {
		t.Errorf("u2's groups: %v %v", paths, err)
	}
	if err := a.RemoveFromGroup(ctx, "u2", g.ID); err != nil || f.InGroup("u2", "/members") {
		t.Errorf("u2 was not removed: %v", err)
	}

	found, err := a.SearchUsers(ctx, "toin", 20)
	if err != nil || len(found) != 1 || found[0].ID != "u2" {
		t.Errorf("search: %+v %v", found, err)
	}
	byEmail, err := a.UsersByEmail(ctx, "TESTI@example.test")
	if err != nil || len(byEmail) != 1 || byEmail[0].ID != "u1" {
		t.Errorf("by email: %+v %v", byEmail, err)
	}
	if u, err := a.User(ctx, "nobody"); u != nil || err != nil {
		t.Errorf("a missing user: %v %v", u, err)
	}
}

func TestInvitingSomeone(t *testing.T) {
	ctx := context.Background()
	f, a := newAdmin(t)
	f.AddUser("u1", "testi", "testi@example.test", "Testi", "Testaaja")

	id, err := a.CreateUser(ctx, keycloak.NewUser{Username: "uusi", Email: "uusi@example.test", FirstName: "Uusi", LastName: "Ihminen"})
	if err != nil || id == "" {
		t.Fatalf("create: %q %v", id, err)
	}
	u, err := a.User(ctx, id)
	if err != nil || u == nil || u.Username != "uusi" || u.EmailVerified {
		t.Fatalf("created user: %+v %v", u, err)
	}
	if err := a.SendInvite(ctx, id, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	inv := f.Invites()
	if len(inv) != 1 || inv[0].UserID != id || inv[0].LifespanSeconds != 604800 ||
		!slices.Equal(inv[0].Actions, []string{"VERIFY_EMAIL", "UPDATE_PASSWORD"}) {
		t.Errorf("invites: %+v", inv)
	}

	_, err = a.CreateUser(ctx, keycloak.NewUser{Username: "other", Email: "testi@example.test", FirstName: "A", LastName: "B"})
	if !keycloak.HasStatus(err, http.StatusConflict) {
		t.Errorf("a taken email: %v", err)
	}
}

func TestErrorsSayWhatToFix(t *testing.T) {
	ctx := context.Background()
	f, _ := newAdmin(t)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	wrong := keycloak.New(keycloak.Config{BaseURL: srv.URL, Realm: "jyvaskyla", ClientID: "kilta-admin", ClientSecret: "wrong"}, nil)
	if err := wrong.Check(ctx); err == nil || !strings.Contains(err.Error(), "client id and secret") {
		t.Errorf("a wrong secret: %v", err)
	}

	f.RefuseTokens = true
	a := keycloak.New(keycloak.Config{BaseURL: srv.URL, Realm: "jyvaskyla", ClientID: "kilta-admin", ClientSecret: "admin-secret"}, nil)
	_, _, err := a.GroupByPath(ctx, "/members")
	if !keycloak.HasStatus(err, http.StatusUnauthorized) || !strings.Contains(err.Error(), "kc-admin-api") {
		t.Errorf("the 26.8.2 audience check: %v", err)
	}
}
