package directory

import (
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/db/controldb"
)

// The table in the README, row by row.
func TestWhoMayManageWhichGroups(t *testing.T) {
	p := PolicyOf("members, /hackers/", "board", 0)
	var (
		nobody   *auth.Viewer
		member   = &auth.Viewer{MemberID: 7}
		board    = &auth.Viewer{Board: true}
		admin    = &auth.Viewer{DirectoryAdmin: true}
		both     = &auth.Viewer{Board: true, DirectoryAdmin: true}
		viewers  = map[string]*auth.Viewer{"nobody": nobody, "member": member, "board": board, "admin": admin, "both": both}
		expected = map[string]struct {
			members, board, use, link bool
		}{
			"nobody": {},
			"member": {},
			"board":  {members: true, use: true, link: true},
			"admin":  {members: true, board: true, use: true},
			"both":   {members: true, board: true, use: true, link: true},
		}
	)
	for name, v := range viewers {
		want := expected[name]
		if got := p.MayManage(v, "/members") && p.MayManage(v, "hackers"); got != want.members {
			t.Errorf("%s manages member groups: %v", name, got)
		}
		if got := p.MayManage(v, "/board"); got != want.board {
			t.Errorf("%s manages board groups: %v", name, got)
		}
		if got := MayUse(v); got != want.use {
			t.Errorf("%s uses the Access page: %v", name, got)
		}
		if got := MayLink(v); got != want.link {
			t.Errorf("%s links accounts: %v", name, got)
		}
		// Nobody may touch a group the lab does not list.
		for _, g := range []string{"/other-service", "/", "", "/members/sub", "/admins"} {
			if p.MayManage(v, g) {
				t.Errorf("%s may manage %q, which is not listed", name, g)
			}
		}
	}
}

func TestAGroupInBothTiersIsABoardGroup(t *testing.T) {
	p := PolicyOf("members,board", "/board", 0)
	if !slices.Equal(p.MemberGroups, []string{"/members"}) || !slices.Equal(p.BoardGroups, []string{"/board"}) {
		t.Fatalf("%+v", p)
	}
	if p.MayManage(&auth.Viewer{Board: true}, "/board") {
		t.Error("the board manages a group listed in both tiers")
	}
	if !slices.Equal(p.Managed(), []string{"/board", "/members"}) {
		t.Errorf("managed: %v", p.Managed())
	}
}

func TestGroupPaths(t *testing.T) {
	if got := Groups(" members , /Hacklab members/, ,members/"); !slices.Equal(got, []string{"/members", "/Hacklab members"}) {
		t.Errorf("Groups = %q", got)
	}
	if got := NormalisePath("/a//b/"); got != "/a/b" {
		t.Errorf("NormalisePath = %q", got)
	}
}

func TestSettingsComeFromTheLabAndItsIssuer(t *testing.T) {
	l := controldb.Lab{
		OidcIssuer:            sql.NullString{String: "https://sso.hacklab.fi/realms/jyvaskyla/", Valid: true},
		DirectoryMemberGroups: "/members", DirectoryBoardGroups: "/board", DirectoryInviteSeconds: 3600,
	}
	s, ok := SettingsOf(l)
	if ok {
		t.Error("configured without a client")
	}
	if s.InviteLifespan != time.Hour || s.Issuer != "https://sso.hacklab.fi/realms/jyvaskyla" {
		t.Errorf("%+v", s)
	}
	l.DirectoryClientID = sql.NullString{String: "kilta-admin", Valid: true}
	l.DirectoryClientSecret = sql.NullString{String: "x", Valid: true}
	s, ok = SettingsOf(l)
	if !ok || s.Keycloak.BaseURL != "https://sso.hacklab.fi" || s.Keycloak.Realm != "jyvaskyla" || s.Keycloak.ClientID != "kilta-admin" {
		t.Errorf("%v %+v", ok, s.Keycloak)
	}
	l.OidcIssuer.String = "https://accounts.example.com"
	if _, ok := SettingsOf(l); ok {
		t.Error("configured for an issuer that is not a Keycloak realm")
	}
}
