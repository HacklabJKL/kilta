package server_test

import (
	"bytes"
	"encoding/json"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
	"github.com/HacklabJKL/kilta/internal/reference"
)

// sendMultipart posts a multipart form from the page's own origin, the way a
// browser does: fields, then files.
func sendMultipart(h http.Handler, path string, fields map[string]string, files map[string][]byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	for name, data := range files {
		fw, _ := mw.CreateFormFile("files", name)
		fw.Write(data)
	}
	mw.Close()
	return send(h, "POST", jkl, path, body.String(), "Content-Type", mw.FormDataContentType(), "Sec-Fetch-Site", "same-origin")
}

var hiddenRE = regexp.MustCompile(`<input type="(?:hidden|checkbox)" name="([^"]+)" value="([^"]*)"( checked)?`)

// formFields is what the browser would send back from a page: its hidden
// fields and its ticked checkboxes.
func formFields(page string) map[string]string {
	out := map[string]string{}
	for _, m := range hiddenRE.FindAllStringSubmatch(page, -1) {
		if strings.Contains(m[0], `type="checkbox"`) && m[3] == "" {
			continue
		}
		out[m[1]] = html.UnescapeString(m[2])
	}
	return out
}

func bankJournal(extra ...holvitest.Row) []byte {
	rows := append([]holvitest.Row{
		{Booked: "05/02/2026", Type: "income", Category: "Jäsenmaksutulot", Payee: "Testi Jyväskyläläinen", Description: reference.ForMember(1), Total: "20"},
		{Booked: "06/02/2026", Type: "income", Payee: "Tuntematon", Description: "RF18 5390 0754 7034", Total: "15"},
		{Booked: "07/02/2026", Type: "income", Payee: "ELSE SOMEONE", Description: "jäsenmaksu", Total: "20"},
		{Booked: "10/02/2026", Type: "expense", Category: "Vuokrakulut", Payee: "Vuokranantaja Oy", Description: "helmikuu", Total: "-300"},
	}, extra...)
	return holvitest.Journal(rows, holvitest.Options{Period: "01/01/2026 - 31/03/2026"})
}

func TestTheBoardImportsABankStatementOnTheImportPage(t *testing.T) {
	h := setup(t, true)
	if page := get(h, jkl, "/import"); page.Code != 200 || !strings.Contains(page.Body.String(), `name="credit_from"`) {
		t.Fatalf("import page: %d", page.Code)
	}

	rec := sendMultipart(h, "/import/review", map[string]string{"credit_from": "2026-01-01"},
		map[string][]byte{"journal.xlsx": bankJournal(), "notes.txt": []byte("hello")})
	expect(t, rec, 200)
	page := rec.Body.String()
	for _, want := range []string{`name="pick_0" value="1" checked`, `name="credit_from" value="2026-01-01"`,
		"Y-tunnus " + holvitest.BusinessID, "jäsenille viitteellä", "notes.txt"} {
		if !strings.Contains(page, want) {
			t.Errorf("the review does not say %q", want)
		}
	}

	rec = sendMultipart(h, "/import/apply", formFields(page), nil)
	expect(t, rec, 200)
	if !strings.Contains(rec.Body.String(), "4 uutta tapahtumaa, 0 uudelleen luokiteltu, 3 maksua kirjattu, joista 2 kohdistamatta") {
		t.Errorf("result:\n%s", rec.Body)
	}
	// Member 1 was charged 20 for February and March at setup and paid 20.
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != -2000 {
		t.Errorf("member 1 balance %d", m.BalanceCents)
	}

	// The day is set now: the page says so instead of asking.
	if page := get(h, jkl, "/import").Body.String(); strings.Contains(page, `type="date" name="credit_from"`) || !strings.Contains(page, "alkaen") {
		t.Error("the import page still asks for the day")
	}
}

type statementJSON struct {
	Statement struct {
		Format       string `json:"format"`
		Transactions int    `json:"transactions"`
	} `json:"statement"`
	Importable bool `json:"importable"`
	Plan       struct {
		Fresh    int `json:"fresh"`
		Known    int `json:"known"`
		Blockers []struct {
			Code string `json:"code"`
		} `json:"blockers"`
		Payments map[string]struct {
			N int `json:"n"`
		} `json:"payments"`
	} `json:"plan"`
	Outcome *struct {
		Added    int `json:"added"`
		Payments map[string]struct {
			N int `json:"n"`
		} `json:"payments"`
	} `json:"outcome"`
}

func TestAScriptImportsAStatementThroughTheAPI(t *testing.T) {
	h := setup(t, true)
	post := func(query string, body []byte) *httptest.ResponseRecorder {
		return send(h, "POST", jkl, "/api/bank/statements"+query, string(body), "Content-Type", "application/octet-stream")
	}

	// Without the day, a review says why it cannot be imported, and an
	// import is refused.
	rec := post("?name=j.xlsx", bankJournal())
	expect(t, rec, 200)
	if s := decode[statementJSON](t, rec); s.Importable || len(s.Plan.Blockers) != 1 || s.Plan.Blockers[0].Code != "no-credit-from" ||
		s.Statement.Format != "holvi-journal" || s.Statement.Transactions != 4 {
		t.Errorf("review %+v", s)
	}
	expect(t, post("?apply=true", bankJournal()), 422)

	rec = post("?apply=true&creditFrom=2026-01-01", bankJournal())
	expect(t, rec, 200)
	if s := decode[statementJSON](t, rec); s.Outcome == nil || s.Outcome.Added != 4 || s.Outcome.Payments["member"].N != 1 {
		t.Errorf("import %+v", s)
	}

	// A later statement overlapping the first adds only what is new.
	later := bankJournal(holvitest.Row{Booked: "02/03/2026", Type: "income", Payee: "Testi Jyväskyläläinen", Description: reference.ForMember(1), Total: "20"})
	rec = post("?apply=true", later)
	expect(t, rec, 200)
	if s := decode[statementJSON](t, rec); s.Plan.Fresh != 1 || s.Plan.Known != 4 || s.Outcome.Added != 1 ||
		s.Outcome.Payments["member"].N != 1 || s.Outcome.Payments["already-posted"].N != 3 {
		t.Errorf("second import %+v", s)
	}
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != 0 {
		t.Errorf("member 1 balance %d", m.BalanceCents)
	}

	expect(t, post("", []byte("not a statement")), 422)
	var formats struct{ Formats []string }
	_ = json.Unmarshal(get(h, jkl, "/api/bank/formats").Body.Bytes(), &formats)
	if strings.Join(formats.Formats, ",") != "holvi-journal,epassi" {
		t.Errorf("formats %v", formats.Formats)
	}
}

func TestOnlyTheBoardImports(t *testing.T) {
	h := setup(t, false)
	if rec := send(h, "POST", jkl, "/api/bank/statements", "x", "Content-Type", "application/octet-stream"); rec.Code != 401 {
		t.Errorf("API without signing in: %d", rec.Code)
	}
	if rec := get(h, jkl, "/import"); rec.Code != http.StatusSeeOther {
		t.Errorf("page without signing in: %d", rec.Code)
	}
}

func TestAnEpassiExportGoesThroughTheSameEndpoint(t *testing.T) {
	h := setup(t, true)
	export := holvitest.Epassi([]holvitest.EpassiRow{
		{When: "12.02.2026 10:00", Gross: "20", Fee: "1.275", Net: "18.725", ID: "900000001", OCR: reference.ForMember(1)},
	}, false)
	rec := send(h, "POST", jkl, "/api/bank/statements?apply=true&creditFrom=2026-01-01", string(export), "Content-Type", "application/octet-stream")
	expect(t, rec, 200)
	var out struct {
		Statement *struct{} `json:"statement"`
		Provider  *struct {
			Name     string `json:"name"`
			Payments int    `json:"payments"`
		} `json:"provider"`
		Plan struct {
			InCents  int64 `json:"inCents"`
			FeeCents int64 `json:"feeCents"`
		} `json:"plan"`
		Outcome *struct {
			Payments map[string]struct{ N int } `json:"payments"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Statement != nil || out.Provider == nil || out.Provider.Name != "ePassi" || out.Provider.Payments != 1 ||
		out.Plan.InCents != 2000 || out.Plan.FeeCents != 127 || out.Outcome.Payments["member"].N != 1 {
		t.Errorf("%s", rec.Body)
	}
	// Credited the gross: 20 against February's and March's 20 each.
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != -2000 {
		t.Errorf("member 1 balance %d", m.BalanceCents)
	}
}
