package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/access"
	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
)

const doorKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBi5ZHnJ1MXb6xBjJsYSu5CsIK9hW/uIo3Wz0Yb2cRfV"

func doorRequest(h http.Handler, host, method, path, body string, headers ...string) *httptest.ResponseRecorder {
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

type checkResult struct {
	Allowed  bool   `json:"allowed"`
	MemberID int64  `json:"memberId"`
	Reason   string `json:"reason"`
}

func checkDoor(t *testing.T, h http.Handler, host, body string, headers ...string) (int, checkResult) {
	t.Helper()
	rec := doorRequest(h, host, "POST", "/api/access/check", body, headers...)
	var r checkResult
	json.Unmarshal(rec.Body.Bytes(), &r)
	return rec.Code, r
}

func TestDoorAccessThroughTheAPI(t *testing.T) {
	h := setup(t, true)
	check := `{"kind":"ssh","value":"` + doorKey + ` someone@laptop"}`

	if code, r := checkDoor(t, h, jkl, check); code != 403 || r.Allowed || r.Reason != "unknown_token" {
		t.Errorf("before the key is added: %d %+v", code, r)
	}

	rec := doorRequest(h, jkl, "POST", "/api/members/1/credentials", `{"kind":"ssh","value":"`+doorKey+` testi@laptop"}`)
	if rec.Code != 200 || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("adding a key: %d %s", rec.Code, rec.Body)
	}
	var m struct {
		Credentials []struct {
			ID     int64  `json:"id"`
			Value  string `json:"value"`
			Label  string `json:"label"`
			Active bool   `json:"active"`
		} `json:"credentials"`
		Capabilities []struct {
			Capability string  `json:"capability"`
			RevokedOn  *string `json:"revokedOn"`
		} `json:"capabilities"`
	}
	json.Unmarshal(rec.Body.Bytes(), &m)
	if len(m.Credentials) != 1 || m.Credentials[0].Value != doorKey || m.Credentials[0].Label != "testi@laptop" || !m.Credentials[0].Active {
		t.Errorf("credentials = %+v", m.Credentials)
	}
	if len(m.Capabilities) != 0 {
		t.Errorf("adding a key must not grant anything: %+v", m.Capabilities)
	}
	// A key alone does not open the door: door.unlock is granted on its own.
	if code, r := checkDoor(t, h, jkl, check); code != 403 || r.Allowed || r.MemberID != 1 || r.Reason != "capability_not_granted" {
		t.Errorf("a key without door.unlock: %d %+v", code, r)
	}
	rec = doorRequest(h, jkl, "POST", "/api/members/1/capabilities", `{"capability":"door.unlock"}`)
	if rec.Code != 200 || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("granting door.unlock: %d %s", rec.Code, rec.Body)
	}
	json.Unmarshal(rec.Body.Bytes(), &m)
	if len(m.Capabilities) != 1 || m.Capabilities[0].Capability != "door.unlock" || m.Capabilities[0].RevokedOn != nil {
		t.Errorf("capabilities = %+v", m.Capabilities)
	}

	if code, r := checkDoor(t, h, jkl, check); code != 200 || !r.Allowed || r.MemberID != 1 || r.Reason != "ok" {
		t.Errorf("a member with a key and door.unlock: %d %+v", code, r)
	}
	// The other lab knows nothing of it.
	if code, r := checkDoor(t, h, hki, check); code != 403 || r.Reason != "unknown_token" {
		t.Errorf("Helsinki's door opens with Jyväskylä's key: %d %+v", code, r)
	}

	for _, c := range []struct {
		body string
		want int
	}{
		{`{"kind":"ssh","value":"` + doorKey + ` again"}`, 409},
		{`{"kind":"pin","value":"1234"}`, 400},
		{`{"kind":"ssh","value":"ssh-ed25519 nope"}`, 400},
	} {
		if rec := doorRequest(h, jkl, "POST", "/api/members/1/credentials", c.body); rec.Code != c.want {
			t.Errorf("%s: %d, want %d: %s", c.body, rec.Code, c.want, rec.Body)
		}
	}
	if rec := doorRequest(h, jkl, "POST", "/api/members/99/credentials", `{"kind":"nfc","value":"04A2"}`); rec.Code != 404 {
		t.Errorf("no such member: %d", rec.Code)
	}

	// A stale If-Match changes nothing and says the current version.
	rec = doorRequest(h, jkl, "DELETE", "/api/members/1/capabilities/door.unlock", "", "If-Match", `"2"`)
	if rec.Code != 412 || rec.Header().Get("ETag") != `"3"` {
		t.Errorf("stale If-Match: %d %q %s", rec.Code, rec.Header().Get("ETag"), rec.Body)
	}

	rec = doorRequest(h, jkl, "DELETE", "/api/members/1/capabilities/door.unlock", "", "If-Match", `"3"`)
	if rec.Code != 200 || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("revoking: %d %s", rec.Code, rec.Body)
	}
	json.Unmarshal(rec.Body.Bytes(), &m)
	if len(m.Capabilities) != 1 || m.Capabilities[0].RevokedOn == nil {
		t.Errorf("a revoked capability is kept with its date: %+v", m.Capabilities)
	}
	if code, r := checkDoor(t, h, jkl, check); code != 403 || r.Reason != "capability_not_granted" || r.MemberID != 1 {
		t.Errorf("after revoking: %d %+v", code, r)
	}
	if rec := doorRequest(h, jkl, "DELETE", "/api/members/1/capabilities/door.unlock", ""); rec.Code != 404 {
		t.Errorf("revoking what is not held: %d", rec.Code)
	}

	if rec := doorRequest(h, jkl, "POST", "/api/members/1/capabilities", `{"capability":"door.unlock"}`); rec.Code != 200 {
		t.Fatalf("granting: %d %s", rec.Code, rec.Body)
	}
	if rec := doorRequest(h, jkl, "POST", "/api/members/1/capabilities", `{"capability":"door.unlock"}`); rec.Code != 409 {
		t.Errorf("granting twice: %d", rec.Code)
	}
	if rec := doorRequest(h, jkl, "POST", "/api/members/1/capabilities", `{"capability":"Door Unlock"}`); rec.Code != 400 {
		t.Errorf("a bad capability name: %d", rec.Code)
	}
	if code, r := checkDoor(t, h, jkl, check); code != 200 || !r.Allowed {
		t.Errorf("granted again: %d %+v", code, r)
	}
	if code, r := checkDoor(t, h, jkl, `{"kind":"ssh","value":"`+doorKey+`","capability":"workshop.laser"}`); code != 403 || r.Reason != "capability_not_granted" {
		t.Errorf("another capability: %d %+v", code, r)
	}

	path := "/api/members/1/credentials/" + itoa(m.Credentials[0].ID)
	if rec := doorRequest(h, jkl, "DELETE", path, ""); rec.Code != 200 {
		t.Fatalf("deactivating: %d %s", rec.Code, rec.Body)
	}
	if code, r := checkDoor(t, h, jkl, check); code != 403 || r.Reason != "unknown_token" {
		t.Errorf("a deactivated key: %d %+v", code, r)
	}
	if rec := doorRequest(h, jkl, "DELETE", "/api/members/2/credentials/1", ""); rec.Code != 404 {
		t.Errorf("deactivating another member's credential: %d", rec.Code)
	}

	for _, body := range []string{`{"kind":"pin","value":"1"}`, `{"kind":"ssh","value":"nope"}`, `{}`} {
		if code, r := checkDoor(t, h, jkl, body); code != 400 || r.Allowed || r.Reason != "invalid_credential" {
			t.Errorf("check %s: %d %+v", body, code, r)
		}
	}
}

func TestADoorRoleOpensTheCheckAndNothingElse(t *testing.T) {
	w := newWorld(t)
	door := w.idp.AccessToken("door-machine", "kilta-cli", []string{"door"})
	nobody := w.idp.AccessToken("someone", "kilta-cli", nil)
	board := w.idp.AccessToken("user-1", "kilta-cli", []string{"board"})
	call := func(token, method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, w.jklURL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := res.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		return res.StatusCode, b.String()
	}
	check := `{"kind":"nfc","value":"04A2B3C4"}`

	if code, _ := call(board, "POST", "/api/members/1/credentials", check); code != 200 {
		t.Fatalf("the board adding a tag: %d", code)
	}
	if code, _ := call(board, "POST", "/api/members/1/capabilities", `{"capability":"door.unlock"}`); code != 200 {
		t.Fatalf("the board granting door.unlock: %d", code)
	}
	if code, body := call(door, "POST", "/api/access/check", check); code != 200 || !strings.Contains(body, `"allowed":true`) {
		t.Errorf("the door asking: %d %s", code, body)
	}
	if code, body := call(nobody, "POST", "/api/access/check", check); code != 403 || strings.Contains(body, `"allowed":`) {
		t.Errorf("a token without a door role asking: %d %s", code, body)
	}
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/members", ""},
		{"GET", "/api/members/1", ""},
		{"POST", "/api/members/1/credentials", `{"kind":"nfc","value":"0000"}`},
		{"POST", "/api/members/1/capabilities", `{"capability":"door.unlock"}`},
		{"DELETE", "/api/members/1/capabilities/door.unlock", ""},
	} {
		if code, _ := call(door, c.method, c.path, c.body); code != 403 {
			t.Errorf("the door token on %s %s: %d", c.method, c.path, code)
		}
	}

	// The roles are the lab's setting.
	if err := w.labs.Control().SetDoorRoles(context.Background(), controldb.SetDoorRolesParams{
		DoorRoles: "jkl-door", ID: w.jkl.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if code, _ := call(door, "POST", "/api/access/check", check); code != 403 {
		t.Errorf("a role the lab no longer lists: %d", code)
	}
	jklDoor := w.idp.AccessToken("door-machine", "kilta-cli", []string{"jkl-door"})
	if code, _ := call(jklDoor, "POST", "/api/access/check", check); code != 200 {
		t.Errorf("the lab's own door role: %d", code)
	}
}

func TestMembersSeeTheirOwnCredentialsOnly(t *testing.T) {
	w := newWorld(t)
	board := w.idp.AccessToken("board-member", "kilta-cli", []string{"board"})
	for _, c := range []struct{ member, value string }{{"1", "04-OWN-TAG"}, {"2", "04-OTHER-TAG"}} {
		req, _ := http.NewRequest("POST", w.jklURL+"/api/members/"+c.member+"/credentials",
			strings.NewReader(`{"kind":"nfc","value":"`+c.value+`","label":"tag"}`))
		req.Header.Set("Authorization", "Bearer "+board)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("adding to member %s: %d", c.member, res.StatusCode)
		}
	}

	w.link(t, 1, w.idp.Subject)
	c := browser(t)
	res, page := fetch(t, c, w.jklURL+"/")
	if res.Request.URL.Path != "/members/1" || !strings.Contains(page, "04-OWN-TAG") || strings.Contains(page, "04-OTHER-TAG") {
		t.Errorf("a member's own page at %s should list their own tag only", res.Request.URL)
	}
	if strings.Contains(page, "?do=credential") || strings.Contains(page, "/deactivate") {
		t.Error("a member who is not on the board sees the board's credential forms")
	}
	if !strings.Contains(page, "do not open the door") {
		t.Error("a member with a tag but no door.unlock is not told the door will not open")
	}
	// What a member sees of their door access is in plain words, never the
	// names of capabilities.
	if strings.Contains(page, "door.unlock") || strings.Contains(page, "Capabilities") {
		t.Error("a member's own page names capabilities")
	}
	if _, body := fetch(t, c, w.jklURL+"/api/members/1"); !strings.Contains(body, "04-OWN-TAG") {
		t.Errorf("the API does not show a member their own credentials: %s", body)
	}
	if res, body := fetch(t, c, w.jklURL+"/api/members/2"); res.StatusCode != 403 || strings.Contains(body, "04-OTHER-TAG") {
		t.Errorf("a member reads someone else's credentials: %d", res.StatusCode)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestTheBoardManagesDoorAccessOnTheMemberPage(t *testing.T) {
	h := setup(t, true)
	form := func(path string, values url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(values.Encode()))
		req.Host = jkl
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	page := get(h, jkl, "/members/1").Body.String()
	if !strings.Contains(page, "Kulkuoikeus") || !strings.Contains(page, `href="/members/1?do=credential"`) {
		t.Fatal("the board's member page has no door access section, or no way to add a credential")
	}
	if page := get(h, jkl, "/members/1?do=credential").Body.String(); !strings.Contains(page, `action="/members/1/credentials"`) {
		t.Fatal("?do=credential does not open the form to add one")
	}
	if page := get(h, jkl, "/members/1?do=capability").Body.String(); !strings.Contains(page, `action="/members/1/capabilities"`) {
		t.Fatal("?do=capability does not open the form to grant one")
	}

	rec := form("/members/1/credentials", url.Values{"kind": {"ssh"}, "value": {doorKey + " testi@laptop"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/members/1#door-access" {
		t.Fatalf("adding a key: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	page = get(h, jkl, "/members/1").Body.String()
	for _, want := range []string{"SSH-avain", "testi@laptop", "Ovi ei aukea", `action="/members/1/credentials/1/deactivate"`} {
		if !strings.Contains(page, want) {
			t.Errorf("after adding a key, the page lacks %q", want)
		}
	}
	if strings.Contains(page, `action="/members/1/capabilities/door.unlock/revoke"`) {
		t.Error("adding a key granted door.unlock")
	}

	// door.unlock is the board's separate decision.
	if rec := form("/members/1/capabilities", url.Values{"capability": {"door.unlock"}, "on": {"2026-01-15"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("granting door.unlock: %d", rec.Code)
	}
	page = get(h, jkl, "/members/1").Body.String()
	if !strings.Contains(page, `action="/members/1/capabilities/door.unlock/revoke"`) || strings.Contains(page, "Ovi ei aukea") {
		t.Error("after granting door.unlock, the page should offer to revoke it and no longer warn")
	}

	// The same key again is refused, and the form opens again saying why.
	rec = form("/members/1/credentials", url.Values{"kind": {"ssh"}, "value": {doorKey}})
	if loc := rec.Header().Get("Location"); loc != "/members/1?do=credential&door=credential-held" {
		t.Fatalf("a held key: %d %q", rec.Code, loc)
	}
	if page := get(h, jkl, "/members/1?do=credential&door=credential-held").Body.String(); !strings.Contains(page, "Tunniste on jo") || !strings.Contains(page, `action="/members/1/credentials"`) {
		t.Error("the refusal is not explained above the form")
	}

	if rec := form("/members/1/capabilities/door.unlock/revoke", url.Values{"on": {"2026-11-18"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("revoking: %d", rec.Code)
	}
	if rec := form("/members/1/capabilities", url.Values{"capability": {"door.unlock"}, "on": {"2026-02-30"}}); !strings.Contains(rec.Header().Get("Location"), "capability-invalid") {
		t.Errorf("an impossible day: %q", rec.Header().Get("Location"))
	}
	if rec := form("/members/1/credentials/9/deactivate", nil); rec.Header().Get("Location") != "/members/1?door=not-found#door-access" {
		t.Errorf("deactivating a credential that is not there: %q", rec.Header().Get("Location"))
	}
	if rec := form("/members/1/credentials/1/deactivate", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("deactivating: %d", rec.Code)
	}
	if page := get(h, jkl, "/members/1").Body.String(); !strings.Contains(page, "Poistettu käytöstä") {
		t.Error("a deactivated key should still be listed")
	}
	if rec := form("/members/99/credentials", url.Values{"kind": {"nfc"}, "value": {"x"}}); rec.Code != http.StatusNotFound {
		t.Errorf("no such member: %d", rec.Code)
	}
}

func TestMembersSendInCredentialsTheBoardApproves(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.link(t, 1, w.idp.Subject)
	c := browser(t)
	fetch(t, c, w.jklURL+"/")
	post := func(path string, values url.Values) (*http.Response, string) {
		t.Helper()
		res, err := c.PostForm(w.jklURL+path, values)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	board := w.idp.AccessToken("board-member", "kilta-cli", []string{"board"})
	call := func(token, method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, w.jklURL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	check := func() string {
		t.Helper()
		_, body := call(board, "POST", "/api/access/check", `{"kind":"nfc","value":"04-MINE"}`)
		var r checkResult
		json.Unmarshal([]byte(body), &r)
		return r.Reason
	}
	// The member already has door.unlock, so only approval stands between
	// their tag and the door.
	if code, body := call(board, "POST", "/api/members/1/capabilities", `{"capability":"door.unlock"}`); code != 200 {
		t.Fatalf("granting door.unlock: %d %s", code, body)
	}
	if _, page := fetch(t, c, w.jklURL+"/members/1"); !strings.Contains(page, "<dd>Yes</dd>") || strings.Contains(page, "door.unlock") {
		t.Error("a member with door access is not told so in plain words")
	}

	res, page := post("/members/1/credentials", url.Values{"kind": {"nfc"}, "value": {"04-MINE"}, "label": {"keyring"}})
	if res.StatusCode != 200 || res.Request.URL.Path != "/members/1" {
		t.Fatalf("sending in a tag: %d at %s", res.StatusCode, res.Request.URL)
	}
	if !strings.Contains(page, "Waiting for approval") || !strings.Contains(page, `action="/members/1/credentials/1/withdraw"`) {
		t.Error("the member's page does not show their tag waiting, with a way to take it back")
	}
	creds, _ := w.jkl.Q.CredentialsOfMember(ctx, 1)
	if len(creds) != 1 || creds[0].Active != 0 || creds[0].Pending != 1 {
		t.Fatalf("a member's own credential should wait for the board: %+v", creds)
	}
	if r := check(); r != "unknown_token" {
		t.Errorf("a tag waiting for approval at the door: %s", r)
	}

	// Sending it again, or someone else's, is refused and the form says why.
	if _, page := post("/members/1/credentials", url.Values{"kind": {"nfc"}, "value": {"04-MINE"}}); !strings.Contains(page, "already has that credential") {
		t.Error("sending in the same tag twice is not explained")
	}
	for _, path := range []string{"/members/1/credentials/1/approve", "/members/1/credentials/1/deactivate", "/members/2/credentials", "/members/1/capabilities"} {
		if res, _ := post(path, url.Values{"kind": {"nfc"}, "value": {"04-THEIRS"}, "capability": {"workshop.laser"}, "on": {"2026-11-01"}}); res.StatusCode != http.StatusNotFound {
			t.Errorf("a member posted to %s: %d", path, res.StatusCode)
		}
	}
	if creds, _ := w.jkl.Q.CredentialsOfMember(ctx, 1); len(creds) != 1 || creds[0].Pending != 1 {
		t.Errorf("a member approved their own tag: %+v", creds)
	}
	if creds, _ := w.jkl.Q.CredentialsOfMember(ctx, 2); len(creds) != 0 {
		t.Errorf("a member gave someone else a tag: %+v", creds)
	}

	// The member takes it back, and sends it in again.
	if res, _ := post("/members/1/credentials/1/withdraw", nil); res.StatusCode != 200 {
		t.Fatalf("withdrawing: %d", res.StatusCode)
	}
	if creds, _ := w.jkl.Q.CredentialsOfMember(ctx, 1); len(creds) != 0 {
		t.Errorf("a withdrawn tag is kept: %+v", creds)
	}
	post("/members/1/credentials", url.Values{"kind": {"nfc"}, "value": {"04-MINE"}})
	creds, _ = w.jkl.Q.CredentialsOfMember(ctx, 1)
	if len(creds) != 1 || creds[0].Pending != 1 {
		t.Fatalf("sent in again: %+v", creds)
	}

	// The board approves it, and the door opens.
	if code, body := call(board, "POST", "/api/members/1/credentials/"+itoa(creds[0].ID)+"/approve", ""); code != 200 || !strings.Contains(body, `"active":true`) {
		t.Fatalf("approving: %d %s", code, body)
	}
	if r := check(); r != "ok" {
		t.Errorf("an approved tag at the door: %s", r)
	}
	// Once active, only the board takes it away.
	if res, _ := post("/members/1/credentials/"+itoa(creds[0].ID)+"/withdraw", nil); res.StatusCode != 200 || check() != "ok" {
		t.Errorf("a member withdrew an approved tag: %d %s", res.StatusCode, check())
	}

	// Through the API too: a member's own credential waits, and a clash does
	// not say whose it is.
	member := w.idp.AccessToken(w.idp.Subject, "kilta-cli", nil)
	if code, body := call(member, "POST", "/api/members/1/credentials", `{"kind":"phone","value":"+358401234567"}`); code != 200 ||
		!strings.Contains(body, `"pending":true`) {
		t.Errorf("a member sending in a phone number through the API: %d %s", code, body)
	}
	call(board, "POST", "/api/members/2/credentials", `{"kind":"nfc","value":"04-THEIRS"}`)
	if code, body := call(member, "POST", "/api/members/1/credentials", `{"kind":"nfc","value":"04-THEIRS"}`); code != 409 || strings.Contains(body, "member 2") {
		t.Errorf("a member sending in someone else's tag: %d %s", code, body)
	}
	if code, _ := call(member, "POST", "/api/members/1/credentials/"+itoa(creds[0].ID)+"/approve", ""); code != 403 {
		t.Errorf("a member approving through the API: %d", code)
	}
	if code, _ := call(member, "DELETE", "/api/members/1/credentials/"+itoa(creds[0].ID), ""); code != 404 || check() != "ok" {
		t.Errorf("a member deactivating an approved tag through the API: %d", code)
	}
}

func TestTheBoardSeesCredentialsWaiting(t *testing.T) {
	ctx := context.Background()
	h, labs := setupLabs(t, true)
	l, err := labs.BySlug(ctx, "jyvaskyla")
	if err != nil {
		t.Fatal(err)
	}
	ch := labdb.Change{Actor: "member"}
	for _, v := range []string{"04-ONE", "04-TWO"} {
		if err := labdb.RequestCredential(ctx, l.DB, 1, labdb.NewCredential{Kind: "nfc", Value: v, Taken: access.Kinds}, ch); err != nil {
			t.Fatal(err)
		}
	}
	if page := get(h, jkl, "/").Body.String(); !strings.Contains(page, "Hyväksyntää odottavat tunnisteet") || !strings.Contains(page, `href="/members/1#door-access"`) {
		t.Error("the member list does not say credentials are waiting")
	}
	page := get(h, jkl, "/members/1").Body.String()
	for _, want := range []string{"Odottaa hyväksyntää", `formaction="/members/1/credentials/1/approve"`, `formaction="/members/1/credentials/1/withdraw"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the board's member page lacks %q", want)
		}
	}
	if rec := postForm(h, jkl, "/members/1/credentials/1/approve", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("approving: %d", rec.Code)
	}
	if rec := postForm(h, jkl, "/members/1/credentials/2/withdraw", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("rejecting: %d", rec.Code)
	}
	creds, _ := l.Q.CredentialsOfMember(ctx, 1)
	if len(creds) != 1 || creds[0].Value != "04-ONE" || creds[0].Active != 1 || creds[0].Pending != 0 {
		t.Errorf("after approving one and rejecting the other: %+v", creds)
	}
	if page := get(h, jkl, "/").Body.String(); strings.Contains(page, "Hyväksyntää odottavat") {
		t.Error("the member list still says credentials are waiting")
	}
	history := get(h, jkl, "/members/1/history").Body.String()
	for _, want := range []string{"Tunniste lähetetty hyväksyttäväksi", "Tunniste hyväksytty", "Tunnistepyyntö poistettu"} {
		if !strings.Contains(history, want) {
			t.Errorf("the history lacks %q", want)
		}
	}
}
