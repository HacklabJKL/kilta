package server_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/lab"
)

func TestWhoChangesWhichSettings(t *testing.T) {
	w := newRealm(t, true)
	reload := func() *lab.Lab {
		t.Helper()
		l, err := w.labs.BySlug(context.Background(), "jyvaskyla")
		if err != nil {
			t.Fatal(err)
		}
		return l
	}

	// A member sees nothing of the settings.
	w.linkIdentity(t, 1, testiSubject)
	member := w.signIn(t, testiSubject)
	if res, _ := fetch(t, member, w.url+"/settings"); res.StatusCode != http.StatusNotFound {
		t.Errorf("a member opened the settings: %d", res.StatusCode)
	}
	if res, _ := post(t, member, w.url+"/settings/door", url.Values{"kind": {"nfc"}}); res.StatusCode != http.StatusNotFound {
		t.Errorf("a member changed a setting: %d", res.StatusCode)
	}

	// The board changes the lab's own settings, and sees but cannot change
	// who is who at the provider.
	board := w.board(t)
	res, page := fetch(t, board, w.url+"/settings")
	if res.StatusCode != 200 || !strings.Contains(page, `action="/settings/lab"`) || !strings.Contains(page, `action="/settings/door"`) {
		t.Fatalf("the board's settings page: %d", res.StatusCode)
	}
	if strings.Contains(page, `action="/settings/roles"`) || !strings.Contains(page, "Account administrators change these") {
		t.Error("the board is offered to change provider roles")
	}
	if strings.Contains(page, "admin-secret") || strings.Contains(page, w.idp.ClientSecret) {
		t.Error("the settings page shows a secret")
	}
	if res, _ := post(t, board, w.url+"/settings/roles", url.Values{"board": {"everyone"}}); res.StatusCode != http.StatusNotFound || reload().BoardRoles != "board" {
		t.Errorf("the board changed the board roles: %d", res.StatusCode)
	}
	if _, page := post(t, board, w.url+"/settings/door", url.Values{"kind": {"nfc", "phone"}}); !strings.Contains(page, "Saved.") {
		t.Error("saving the credential kinds says nothing")
	}
	if got := reload().Lab.CredentialKinds; got != "nfc phone" {
		t.Errorf("credential kinds = %q", got)
	}

	// Now neither a member nor the board can add an SSH key.
	if _, page := fetch(t, member, w.url+"/members/1"); strings.Contains(page, `value="ssh"`) || !strings.Contains(page, `value="nfc"`) {
		t.Error("the member's form offers a kind the lab does not take")
	}
	if _, page := post(t, member, w.url+"/members/1/credentials", url.Values{"kind": {"ssh"}, "value": {doorKey}}); !strings.Contains(page, "does not take this kind") {
		t.Error("a member sent in a kind the lab does not take, or was not told why not")
	}
	post(t, board, w.url+"/members/1/credentials", url.Values{"kind": {"ssh"}, "value": {doorKey}})
	if creds, _ := reload().Q.CredentialsOfMember(context.Background(), 1); len(creds) != 0 {
		t.Errorf("a kind the lab does not take was added: %+v", creds)
	}

	// An account administrator changes the roles, but cannot stop being one.
	admin := w.admin(t)
	if _, page := fetch(t, admin, w.url+"/settings"); strings.Contains(page, `action="/settings/lab"`) || !strings.Contains(page, `action="/settings/roles"`) {
		t.Error("an administrator who is not the board gets the wrong forms")
	}
	if _, page := post(t, admin, w.url+"/settings/roles", url.Values{"board": {"board hallitus"}, "api": {"kilta-cli"}, "door": {"door"}}); !strings.Contains(page, "Saved.") {
		t.Error("an administrator could not change the roles")
	}
	if l := reload(); l.BoardRoles != "board hallitus" || l.ApiClients != "kilta-cli" {
		t.Errorf("roles = %q, clients = %q", l.BoardRoles, l.ApiClients)
	}
	form := url.Values{"member-groups": {"/members"}, "board-groups": {"/board"}, "admin-roles": {"someone-else"}, "invite-hours": {"48"}}
	if _, page := post(t, admin, w.url+"/settings/directory", form); !strings.Contains(page, "no longer be an administrator") {
		t.Error("an administrator was not stopped from removing themselves")
	}
	form.Set("admin-roles", "realm-management:realm-admin")
	post(t, admin, w.url+"/settings/directory", form)
	if l := reload(); l.DirectoryInviteSeconds != 48*3600 || l.DirectoryAdminRoles != "realm-management:realm-admin" {
		t.Errorf("invitation lifespan = %d, admin roles = %q", l.DirectoryInviteSeconds, l.DirectoryAdminRoles)
	}

	// Someone who is both cannot take the board away from themselves.
	both := w.signIn(t, boardSubject, "board", "realm-management:realm-admin")
	if _, page := post(t, both, w.url+"/settings/roles", url.Values{"board": {"hallitus"}}); !strings.Contains(page, "no longer be on the board") {
		t.Error("a board member removed their own board role")
	}

	// Every change is on the page, with who made it.
	_, page = fetch(t, both, w.url+"/settings")
	for _, want := range []string{"credential_kinds", "board_roles", "directory_invite_seconds", "Person b0"} {
		if !strings.Contains(page, want) {
			t.Errorf("the recent changes lack %q", want)
		}
	}
}

func TestTheAPIRefusesKindsTheLabDoesNotTake(t *testing.T) {
	h, labs := setupLabs(t, true)
	l, err := labs.BySlug(context.Background(), "jyvaskyla")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.SetCredentialKinds(context.Background(), "test", []string{"nfc"}); err != nil {
		t.Fatal(err)
	}
	if rec := doorRequest(h, jkl, "POST", "/api/members/1/credentials", `{"kind":"ssh","value":"`+doorKey+`"}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "does not take ssh") {
		t.Errorf("an SSH key where the lab takes only NFC tags: %d %s", rec.Code, rec.Body)
	}
	if rec := doorRequest(h, jkl, "POST", "/api/members/1/credentials", `{"kind":"nfc","value":"04A2"}`); rec.Code != 200 {
		t.Errorf("an NFC tag: %d %s", rec.Code, rec.Body)
	}
}
