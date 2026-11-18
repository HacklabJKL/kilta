package server_test

import (
	"bytes"
	"context"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// Obviously fake member files.
const (
	importFile = "email testi@example.invalid\nfee 10\ndate 2025-11-20\nid 7\nref 2017 04118\nlang fi\n--\n" +
		"2025-12-01 -10\n2025-12-05 20 TESTI TUOTU\n2026-01-01 -10\n"
	// Id 1 is a member added in Kilta, not imported: never overwritten.
	takenFile = "fee 10\ndate 2025-11-20\nid 1\n--\n2025-12-01 -10\n"
	// 20 € includes door access.
	doorFile = "fee 20\ndate 2025-11-20\nid 8\n--\n2025-12-01 -20\n2025-12-03 20\n"
)

func upload(t *testing.T, c *http.Client, url string, files map[string]string) (*http.Response, string) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("status", "active")
	for name, content := range files {
		fw, _ := mw.CreateFormFile("files", name)
		io.WriteString(fw, content)
	}
	mw.Close()
	res, err := c.Post(url, mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

var inputRE = regexp.MustCompile(`<input type="(?:hidden|text|month|checkbox)" name="([^"]+)" value="([^"]*)"( checked)?`)
var optionRE = regexp.MustCompile(`<select name="([^"]+)">(?s:.*?)<option value="([^"]+)" selected>`)

// formOf is what a browser would send from the review page as it is shown.
func formOf(page string) url.Values {
	v := url.Values{}
	for _, m := range inputRE.FindAllStringSubmatch(page, -1) {
		if strings.HasPrefix(m[1], "pick_") && m[3] == "" {
			continue
		}
		v.Set(m[1], html.UnescapeString(m[2]))
	}
	for _, m := range optionRE.FindAllStringSubmatch(page, -1) {
		v.Set(m[1], m[2])
	}
	return v
}

func TestTheBoardImportsMemberFiles(t *testing.T) {
	w := newWorld(t)
	w.idp.Roles = []string{"board"}
	c := browser(t)
	if res, page := fetch(t, c, w.jklURL+"/import"); res.StatusCode != http.StatusOK || !strings.Contains(page, `name="files"`) {
		t.Fatalf("import page: %d", res.StatusCode)
	}

	res, page := upload(t, c, w.jklURL+"/import/preview", map[string]string{
		"Testi_Tuotu": importFile, "Varattu_Numero": takenFile, "Ovi_Jasen": doorFile, "notes.txt": "nothing to see here\n",
	})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("preview: %d\n%s", res.StatusCode, page)
	}
	for _, want := range []string{"notes.txt", "RF27100078", "201704118", "belongs to a member who was not imported",
		"1 member gets door access", "membership and door access", "10.00 + 10.00"} {
		if !strings.Contains(page, want) {
			t.Errorf("the review does not say %q", want)
		}
	}
	// What cannot be imported is listed first.
	if strings.Index(page, "Varattu Numero") > strings.Index(page, "Testi Tuotu") {
		t.Error("the blocked file is not listed first")
	}

	form := formOf(page)
	res, err := c.PostForm(w.jklURL+"/import/apply", form)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), "imported as member 7: 3 ledger entries, balance 0.00") ||
		!strings.Contains(string(b), "1 member gets door access") {
		t.Fatalf("result:\n%s", b)
	}
	m, err := w.jkl.Q.GetMember(context.Background(), 7)
	if err != nil || m.LastName.String != "Tuotu" {
		t.Fatalf("member 7: %+v %v", m, err)
	}
	var grants int
	w.jkl.DB.QueryRow("SELECT COUNT(*) FROM member_capability WHERE capability = 'door.unlock'").Scan(&grants)
	if grants != 1 {
		t.Errorf("%d door grants, want 1 (member 8 only)", grants)
	}
	if m1, _ := w.jkl.Q.GetMember(context.Background(), 1); m1.LastName.String != "Jyväskyläläinen" {
		t.Error("member 1 was overwritten")
	}

	// The same files again: already imported, and nothing changes.
	_, page = upload(t, c, w.jklURL+"/import/preview", map[string]string{"Testi_Tuotu": importFile})
	if !strings.Contains(page, "already imported") || strings.Contains(page, `name="pick_0"`) {
		t.Errorf("a second drop is not shown as already imported:\n%s", page)
	}
}

func TestOnlyTheBoardSeesTheImportPage(t *testing.T) {
	w := newWorld(t)
	w.idp.Subject = "member-1"
	w.link(t, 1, "member-1")
	c := browser(t)
	fetch(t, c, w.jklURL+"/")
	if res, _ := fetch(t, c, w.jklURL+"/import"); res.StatusCode != http.StatusNotFound {
		t.Errorf("a member sees the import page: %d", res.StatusCode)
	}
	if res, _ := upload(t, c, w.jklURL+"/import/preview", map[string]string{"x": importFile}); res.StatusCode != http.StatusNotFound {
		t.Errorf("a member can upload: %d", res.StatusCode)
	}
	res, err := c.PostForm(w.jklURL+"/import/apply", url.Values{"count": {"0"}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("a member can apply an import: %d", res.StatusCode)
	}
}

func TestABlockedFileCanBeFixedOnTheReviewPage(t *testing.T) {
	w := newWorld(t)
	w.idp.Roles = []string{"board"}
	c := browser(t)
	fetch(t, c, w.jklURL+"/import") // signs in
	_, page := upload(t, c, w.jklURL+"/import/preview", map[string]string{"Testi_Tuotu": importFile})
	review := func(form url.Values) string {
		t.Helper()
		res, err := c.PostForm(w.jklURL+"/import/review", form)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}

	// A former member said to have left before joining cannot be imported.
	form := formOf(page)
	form.Set("status_0", "former")
	form.Set("end_0", "2020-01")
	page = review(form)
	if !strings.Contains(page, "Membership would end before it started") || strings.Contains(page, `name="pick_0"`) {
		t.Fatalf("not blocked:\n%s", page)
	}
	// Corrected, it can be, and it is ticked.
	form = formOf(page)
	form.Set("end_0", "2026-01")
	page = review(form)
	if !regexp.MustCompile(`name="pick_0" value="1" checked`).MatchString(page) {
		t.Fatalf("not ticked once fixed:\n%s", page)
	}
	res, err := c.PostForm(w.jklURL+"/import/apply", formOf(page))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	ivs, err := w.jkl.Q.IntervalsOfMember(context.Background(), 7)
	if err != nil || len(ivs) != 1 || ivs[0].EndedOn == nil || *ivs[0].EndedOn != "2026-01-31" || ivs[0].Reason.String != "resigned" {
		t.Errorf("intervals %+v %v", ivs, err)
	}
}
