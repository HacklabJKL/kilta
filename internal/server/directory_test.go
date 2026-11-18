package server_test

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/auth/authtest"
	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/keycloak/keycloaktest"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/server"
)

// realm is Kilta with one lab, Jyväskylä at 127.0.0.1, signing in with a
// fake Keycloak realm whose Admin API is faked too.
type realm struct {
	idp   *authtest.IdP
	kc    *keycloaktest.Fake
	kilta *httptest.Server
	jkl   *lab.Lab
	url   string
}

const (
	boardSubject = "00000000-0000-0000-0000-0000000000b0"
	adminSubject = "00000000-0000-0000-0000-0000000000a0"
	testiSubject = "00000000-0000-0000-0000-000000000001"
	uusiSubject  = "00000000-0000-0000-0000-000000000099"
)

func newRealm(t *testing.T, configured bool) *realm {
	t.Helper()
	ctx := context.Background()
	w := &realm{kc: keycloaktest.New("jyvaskyla", "kilta-admin", "admin-secret")}
	w.idp = authtest.NewRealm(t, "jyvaskyla", w.kc)
	w.kc.AddGroup("/members")
	w.kc.AddGroup("/board")
	w.kc.AddGroup("/other-service")
	w.kc.AddUser(boardSubject, "hallitus", "hallitus@example.test", "Hilla", "Hallitus", "/board")
	w.kc.AddUser(adminSubject, "kcadmin", "kcadmin@example.test", "Kim", "Admin")
	w.kc.AddUser(testiSubject, "testi", "testi@example.test", "Testi", "Testaaja", "/members")
	w.kc.AddUser(uusiSubject, "uusi", "uusi@example.test", "Uusi", "Ihminen", "/other-service")

	labs, err := lab.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { labs.Close() })
	created, err := labs.Create(ctx, lab.New{Slug: "jyvaskyla", Name: "jyvaskyla", Language: "en", Hosts: []string{"127.0.0.1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := labs.Control().SetOIDC(ctx, controldb.SetOIDCParams{
		Issuer:       sql.NullString{String: w.idp.Issuer, Valid: true},
		ClientID:     sql.NullString{String: w.idp.ClientID, Valid: true},
		ClientSecret: sql.NullString{String: w.idp.ClientSecret, Valid: true},
		Scopes:       "openid profile email roles", BoardRoles: "board", ID: created.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if configured {
		if err := labs.Control().SetDirectory(ctx, controldb.SetDirectoryParams{
			ClientID:     sql.NullString{String: "kilta-admin", Valid: true},
			ClientSecret: sql.NullString{String: "admin-secret", Valid: true},
			MemberGroups: "/members", BoardGroups: "/board", AdminRoles: "realm-management:realm-admin",
			InviteSeconds: 3600, ID: created.ID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []labdb.NewMember{
		{FirstNames: "Testi", LastName: "Testaaja", Email: "testi@example.test"},
		{FirstNames: "Uusi", LastName: "Ihminen", Email: "uusi@example.test"},
		{FirstNames: "Hilla", LastName: "Hallitus"},
	} {
		if _, err := labdb.AddMember(ctx, created.DB, m); err != nil {
			t.Fatal(err)
		}
	}
	w.jkl, _ = labs.BySlug(ctx, "jyvaskyla")

	a := &auth.Auth{Secret: []byte("0123456789abcdef0123456789abcdef"), Providers: auth.NewProviders(nil)}
	w.kilta = httptest.NewServer(server.New(labs, server.Options{Auth: a}))
	t.Cleanup(w.kilta.Close)
	w.url = "http://127.0.0.1" + w.kilta.URL[strings.LastIndex(w.kilta.URL, ":"):]
	return w
}

// signIn is a browser signed in as subject with roles.
func (w *realm) signIn(t *testing.T, subject string, roles ...string) *http.Client {
	t.Helper()
	w.idp.Subject, w.idp.Name, w.idp.Roles = subject, "Person "+subject[len(subject)-2:], roles
	c := browser(t)
	fetch(t, c, w.url+"/")
	return c
}

// board is signed in with the board role, and linked to no member.
func (w *realm) board(t *testing.T) *http.Client {
	return w.signIn(t, boardSubject, "board")
}

// admin holds the directory admin role, a client role, and is nobody here.
func (w *realm) admin(t *testing.T) *http.Client {
	return w.signIn(t, adminSubject, "realm-management:realm-admin")
}

func (w *realm) linkIdentity(t *testing.T, member int64, subject string) {
	t.Helper()
	if err := w.jkl.Q.LinkIdentity(context.Background(), labdb.LinkIdentityParams{
		MemberID: member, Issuer: w.idp.Issuer, Subject: subject,
	}); err != nil {
		t.Fatal(err)
	}
}

func post(t *testing.T, c *http.Client, u string, form url.Values) (*http.Response, string) {
	t.Helper()
	res, err := c.PostForm(u, form)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func (w *realm) changes(t *testing.T) []labdb.DirectoryChange {
	t.Helper()
	rows, err := w.jkl.Q.RecentDirectoryChanges(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(rows)
	return rows
}

func (w *realm) memberOf(t *testing.T, subject string) int64 {
	t.Helper()
	id, err := w.jkl.Q.MemberByIdentity(context.Background(), labdb.MemberByIdentityParams{Issuer: w.idp.Issuer, Subject: subject})
	if err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	return id
}

func TestTheBoardManagesMemberGroups(t *testing.T) {
	w := newRealm(t, true)
	c := w.board(t)

	res, page := fetch(t, c, w.url+"/access")
	if res.StatusCode != 200 || !strings.Contains(page, "testi@example.test") || !strings.Contains(page, "hallitus@example.test") {
		t.Fatalf("access page %d:\n%s", res.StatusCode, page)
	}
	if strings.Contains(page, "uusi@example.test") || strings.Contains(page, "other-service") {
		t.Error("the page shows a group the lab does not list")
	}
	if !strings.Contains(page, `href="/access"`) {
		t.Error("no Access link in the header")
	}

	// Found by search, added to the members group.
	_, page = fetch(t, c, w.url+"/access?q=uusi")
	if !strings.Contains(page, "uusi@example.test") || !strings.Contains(page, "Add to members") || strings.Contains(page, "Add to board") {
		t.Fatalf("search:\n%s", page)
	}
	res, page = post(t, c, w.url+"/access/group", url.Values{"op": {"add"}, "user": {uusiSubject}, "group": {"/members"}, "return": {"/access?q=uusi"}})
	if res.StatusCode != 200 || res.Request.URL.RequestURI() != "/access?q=uusi" || !strings.Contains(page, "Added uusi to members.") {
		t.Fatalf("add: %d %s\n%s", res.StatusCode, res.Request.URL, page)
	}
	if !w.kc.InGroup(uusiSubject, "/members") {
		t.Error("not added at the provider")
	}
	// The flash shows once.
	if _, page := fetch(t, c, w.url+"/access"); strings.Contains(page, "Added uusi") {
		t.Error("the flash showed twice")
	}
	got := w.changes(t)
	if len(got) != 1 || got[0].Action != "add_group" || got[0].Actor != "Person b0" || got[0].TargetUser.String != uusiSubject || got[0].Detail.String != "/members" {
		t.Errorf("change log: %+v", got)
	}

	post(t, c, w.url+"/access/group", url.Values{"op": {"remove"}, "user": {uusiSubject}, "group": {"members"}})
	if w.kc.InGroup(uusiSubject, "/members") {
		t.Error("not removed")
	}
}

func TestTheBoardCannotAddAnyoneToTheBoard(t *testing.T) {
	w := newRealm(t, true)
	c := w.board(t)
	for _, who := range []string{testiSubject, boardSubject} {
		for _, op := range []string{"add", "remove"} {
			res, _ := post(t, c, w.url+"/access/group", url.Values{"op": {op}, "user": {who}, "group": {"/board"}})
			if res.StatusCode != http.StatusForbidden {
				t.Errorf("%s %s to the board: %d", op, who, res.StatusCode)
			}
		}
	}
	// Nor by inviting someone straight into it.
	res, _ := post(t, c, w.url+"/access/invite", url.Values{
		"email": {"new@example.test"}, "first": {"New"}, "last": {"Person"}, "group": {"/members", "/board"},
	})
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("invite into the board: %d", res.StatusCode)
	}
	if ch := w.kc.Changes(); len(ch) != 0 || len(w.changes(t)) != 0 {
		t.Errorf("something was sent: %v", ch)
	}
}

func TestOnlyListedGroupsAreEverTouched(t *testing.T) {
	w := newRealm(t, true)
	for name, c := range map[string]*http.Client{"board": w.board(t), "admin": w.admin(t)} {
		for _, g := range []string{"/other-service", "other-service", "/", "", "/members/../other-service", "/members/sub"} {
			res, _ := post(t, c, w.url+"/access/group", url.Values{"op": {"add"}, "user": {testiSubject}, "group": {g}})
			if res.StatusCode != http.StatusForbidden {
				t.Errorf("%s adding to %q: %d", name, g, res.StatusCode)
			}
		}
		res, _ := post(t, c, w.url+"/access/invite", url.Values{
			"email": {"new@example.test"}, "first": {"New"}, "last": {"Person"}, "group": {"/other-service"},
		})
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s inviting into another group: %d", name, res.StatusCode)
		}
	}
	if ch := w.kc.Changes(); len(ch) != 0 {
		t.Errorf("sent to the provider: %v", ch)
	}
}

func TestADirectoryAdminSeesTheAccessPageAndNothingElse(t *testing.T) {
	w := newRealm(t, true)
	c := w.admin(t)

	res, page := fetch(t, c, w.url+"/")
	if res.Request.URL.Path != "/access" || !strings.Contains(page, "directory administrator") {
		t.Fatalf("ended at %s:\n%s", res.Request.URL, page)
	}
	// No member column: which member an account is, is the board's business.
	if strings.Contains(page, "not linked") {
		t.Error("a directory administrator sees member links")
	}
	for _, p := range []string{"/members/1", "/members/3"} {
		if res, _ := fetch(t, c, w.url+p); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
	if res, _ := fetch(t, c, w.url+"/api/members"); res.StatusCode != http.StatusForbidden {
		t.Errorf("the API: %d", res.StatusCode)
	}

	// May change board groups.
	res, _ = post(t, c, w.url+"/access/group", url.Values{"op": {"add"}, "user": {testiSubject}, "group": {"/board"}})
	if res.StatusCode != 200 || !w.kc.InGroup(testiSubject, "/board") {
		t.Errorf("add to the board: %d", res.StatusCode)
	}
	// But not link, not even by inviting for a member.
	for _, p := range []string{"/members/1/sso/link", "/members/1/sso/unlink"} {
		if res, _ := post(t, c, w.url+p, url.Values{"user": {uusiSubject}}); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
	res, _ = post(t, c, w.url+"/access/invite", url.Values{
		"email": {"new@example.test"}, "first": {"New"}, "last": {"Person"}, "member": {"1"},
	})
	if res.StatusCode != http.StatusForbidden || w.kc.UserByUsername("new@example.test") != "" {
		t.Errorf("invite for a member: %d", res.StatusCode)
	}
	if w.memberOf(t, uusiSubject) != 0 {
		t.Error("linked")
	}
}

func TestADirectoryAdminOnTheBoardMayDoBoth(t *testing.T) {
	w := newRealm(t, true)
	w.linkIdentity(t, 3, adminSubject)
	c := w.signIn(t, adminSubject, "board", "realm-management:realm-admin")
	if res, _ := post(t, c, w.url+"/access/group", url.Values{"op": {"add"}, "user": {adminSubject}, "group": {"/board"}}); res.StatusCode != 200 {
		t.Errorf("board group: %d", res.StatusCode)
	}
	if res, _ := post(t, c, w.url+"/members/2/sso/link", url.Values{"user": {uusiSubject}}); res.StatusCode != 200 || w.memberOf(t, uusiSubject) != 2 {
		t.Errorf("link: %d", res.StatusCode)
	}
}

func TestOthersCannotUseTheAccessPage(t *testing.T) {
	w := newRealm(t, true)
	w.linkIdentity(t, 1, testiSubject)
	member := w.signIn(t, testiSubject)
	unlinked := w.signIn(t, uusiSubject)
	for name, c := range map[string]*http.Client{"member": member, "unlinked": unlinked} {
		if res, _ := fetch(t, c, w.url+"/access"); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: GET /access %d", name, res.StatusCode)
		}
		for _, p := range []string{"/access/group", "/access/invite", "/access/resend", "/members/1/sso/link", "/members/1/sso/unlink"} {
			res, _ := post(t, c, w.url+p, url.Values{"op": {"add"}, "user": {testiSubject}, "group": {"/members"}, "email": {"a@b.cd"}, "first": {"A"}, "last": {"B"}})
			if res.StatusCode != http.StatusNotFound {
				t.Errorf("%s: POST %s %d", name, p, res.StatusCode)
			}
		}
	}
	// A member's own page has no single sign-on section.
	if _, page := fetch(t, member, w.url+"/members/1"); strings.Contains(page, "Single sign-on") {
		t.Error("a member sees the single sign-on section")
	}
	// Signed out: sent to sign in.
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(w.url + "/access")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || !strings.HasPrefix(res.Header.Get("Location"), "/auth/login") {
		t.Errorf("signed out: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if ch := w.kc.Changes(); len(ch) != 0 {
		t.Errorf("sent to the provider: %v", ch)
	}
}

func TestInvitingFromAMemberPageLinksTheNewAccount(t *testing.T) {
	w := newRealm(t, true)
	c := w.board(t)
	// Member 3 has no email, so nothing is offered and the invite form shows.
	_, page := fetch(t, c, w.url+"/members/3")
	if !strings.Contains(page, "Single sign-on") || !strings.Contains(page, "Create account and send invitation") {
		t.Fatalf("member page:\n%s", page)
	}
	if !strings.Contains(page, `value="/members" checked`) || strings.Contains(page, `value="/board"`) {
		t.Error("the invite form should tick the member groups and not offer board groups")
	}

	res, page := post(t, c, w.url+"/access/invite", url.Values{
		"email": {"hilla@example.test"}, "first": {"Hilla"}, "last": {"Hallitus"}, "username": {"hilla"},
		"group": {"/members"}, "member": {"3"}, "return": {"/members/3"},
	})
	if res.StatusCode != 200 || res.Request.URL.Path != "/members/3" || !strings.Contains(page, "Created hilla and emailed an invitation to hilla@example.test, groups: members.") {
		t.Fatalf("invite: %d %s\n%s", res.StatusCode, res.Request.URL, page)
	}
	id := w.kc.UserByUsername("hilla")
	if id == "" || !w.kc.InGroup(id, "/members") {
		t.Fatal("not created in the group")
	}
	if inv := w.kc.Invites(); len(inv) != 1 || inv[0].UserID != id || inv[0].LifespanSeconds != 3600 {
		t.Errorf("invites: %+v", inv)
	}
	if w.memberOf(t, id) != 3 {
		t.Error("the new account is not linked to member 3")
	}
	var actions []string
	for _, c := range w.changes(t) {
		actions = append(actions, c.Action)
	}
	if !slices.Equal(actions, []string{"invite", "link", "add_group"}) {
		t.Errorf("change log: %v", actions)
	}
	// The page now shows the account, its groups, and that the invitation
	// is not accepted yet.
	_, page = fetch(t, c, w.url+"/members/3")
	if !strings.Contains(page, "invitation not accepted") || !strings.Contains(page, "Remove from members") {
		t.Errorf("member page after inviting:\n%s", page)
	}

	// The same email again is refused by the provider, and said so.
	_, page = post(t, c, w.url+"/access/invite", url.Values{
		"email": {"hilla@example.test"}, "first": {"Hilla"}, "last": {"Hallitus"}, "member": {"2"}, "return": {"/members/2"},
	})
	if !strings.Contains(page, "already an account") || w.memberOf(t, id) != 3 {
		t.Errorf("a second invite:\n%s", page)
	}
}

func TestAnAccountWithTheMembersEmailIsOfferedNotLinked(t *testing.T) {
	w := newRealm(t, true)
	c := w.board(t)
	_, page := fetch(t, c, w.url+"/members/1")
	if !strings.Contains(page, "already exists") || !strings.Contains(page, "testi@example.test") || !strings.Contains(page, "Link to this member") {
		t.Fatalf("not offered:\n%s", page)
	}
	if w.memberOf(t, testiSubject) != 0 {
		t.Fatal("linked on email alone")
	}

	// A person chooses it.
	res, page := post(t, c, w.url+"/members/1/sso/link", url.Values{"user": {testiSubject}})
	if res.StatusCode != 200 || !strings.Contains(page, "Linked testi to this member.") || w.memberOf(t, testiSubject) != 1 {
		t.Fatalf("link: %d\n%s", res.StatusCode, page)
	}
	// It cannot be linked to a second member.
	_, page = post(t, c, w.url+"/members/2/sso/link", url.Values{"user": {testiSubject}})
	if !strings.Contains(page, "already linked") {
		t.Errorf("linked twice:\n%s", page)
	}
	// An ID the provider does not have is not linked.
	_, page = post(t, c, w.url+"/members/2/sso/link", url.Values{"user": {"00000000-dead"}})
	if !strings.Contains(page, "no longer exists") || w.memberOf(t, "00000000-dead") != 0 {
		t.Errorf("linked a missing account:\n%s", page)
	}

	ids, _ := w.jkl.Q.IdentitiesOfMember(context.Background(), 1)
	res, page = post(t, c, w.url+"/members/1/sso/unlink", url.Values{"identity": {itoa(ids[0].ID)}})
	if res.StatusCode != 200 || !strings.Contains(page, "Unlinked") || w.memberOf(t, testiSubject) != 0 {
		t.Fatalf("unlink: %d\n%s", res.StatusCode, page)
	}
	// Unlinking leaves the account at the provider alone.
	if !w.kc.InGroup(testiSubject, "/members") {
		t.Error("unlinking changed the account's groups")
	}
	// An identity of another member cannot be unlinked through this one.
	w.linkIdentity(t, 2, uusiSubject)
	ids, _ = w.jkl.Q.IdentitiesOfMember(context.Background(), 2)
	post(t, c, w.url+"/members/1/sso/unlink", url.Values{"identity": {itoa(ids[0].ID)}})
	if w.memberOf(t, uusiSubject) != 2 {
		t.Error("unlinked another member's account")
	}
	var actions []string
	for _, c := range w.changes(t) {
		actions = append(actions, c.Action)
	}
	if !slices.Equal(actions, []string{"link", "unlink"}) {
		t.Errorf("change log: %v", actions)
	}
}

func TestResendingOnlyToTheLabsOwnAccounts(t *testing.T) {
	w := newRealm(t, true)
	c := w.board(t)
	// uusi is only in another service's group and linked to nobody here.
	_, page := post(t, c, w.url+"/access/resend", url.Values{"user": {uusiSubject}})
	if !strings.Contains(page, "none of the groups managed here") || len(w.kc.Invites()) != 0 {
		t.Errorf("resent to someone else's account:\n%s", page)
	}
	// testi is in /members.
	_, page = post(t, c, w.url+"/access/resend", url.Values{"user": {testiSubject}})
	if !strings.Contains(page, "Emailed testi@example.test") || len(w.kc.Invites()) != 1 {
		t.Errorf("resend:\n%s", page)
	}
	// Linked to a member is enough too.
	w.linkIdentity(t, 2, uusiSubject)
	post(t, c, w.url+"/access/resend", url.Values{"user": {uusiSubject}})
	if len(w.kc.Invites()) != 2 {
		t.Error("not resent to a linked account")
	}
}

func TestWithoutAdministrationEverythingElseWorks(t *testing.T) {
	w := newRealm(t, false)
	c := w.board(t)
	res, page := fetch(t, c, w.url+"/access")
	if res.StatusCode != 200 || !strings.Contains(page, "not set up") {
		t.Fatalf("access page %d:\n%s", res.StatusCode, page)
	}
	res, page = fetch(t, c, w.url+"/members/1")
	if res.StatusCode != 200 || !strings.Contains(page, "Testaaja") || !strings.Contains(page, "can only be linked by its ID") {
		t.Fatalf("member page %d:\n%s", res.StatusCode, page)
	}
	// Linking by ID still works, as kilta link does.
	if res, _ := post(t, c, w.url+"/members/1/sso/link", url.Values{"user": {testiSubject}}); res.StatusCode != 200 || w.memberOf(t, testiSubject) != 1 {
		t.Errorf("link by ID: %d", res.StatusCode)
	}
	_, page = post(t, c, w.url+"/access/group", url.Values{"op": {"add"}, "user": {testiSubject}, "group": {"/members"}})
	if !strings.Contains(page, "not set up") {
		t.Errorf("group change without administration:\n%s", page)
	}
	if ch := w.kc.Changes(); len(ch) != 0 {
		t.Errorf("sent to the provider: %v", ch)
	}
}

func TestTheProviderBeingDownDoesNotBreakTheMemberPage(t *testing.T) {
	w := newRealm(t, true)
	c := w.board(t)
	w.kc.RefuseTokens = true
	res, page := fetch(t, c, w.url+"/members/1")
	if res.StatusCode != 200 || !strings.Contains(page, "Testaaja") || !strings.Contains(page, "kc-admin-api") {
		t.Errorf("member page %d:\n%s", res.StatusCode, page)
	}
	res, page = fetch(t, c, w.url+"/access")
	if res.StatusCode != http.StatusBadGateway || !strings.Contains(page, "kc-admin-api") {
		t.Errorf("access page %d:\n%s", res.StatusCode, page)
	}
}

func itoa(i int64) string { return strconv.FormatInt(i, 10) }
