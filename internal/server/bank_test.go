package server_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	page := get(h, jkl, "/import")
	if page.Code != 200 || !strings.Contains(page.Body.String(), `name="files"`) || strings.Contains(page.Body.String(), "credit_from") {
		t.Fatalf("import page: %d", page.Code)
	}

	// One step: what Kilta can import is imported, and the page says what
	// needs attention: the unmatched payments and the file it cannot read.
	rec := sendMultipart(h, "/import", nil, map[string][]byte{"journal.xlsx": bankJournal(), "notes.txt": []byte("hello")})
	expect(t, rec, 200)
	body := rec.Body.String()
	for _, want := range []string{"Vaatii huomiota", "2 maksua (35,00 €) ilman tunnettua viitettä", `href="/finance/suspense"`,
		"notes.txt jäi tuomatta", "Tiedosto tuotu", "4 uutta tapahtumaa tallennettu", "1 maksu hyvitetty jäsenille · 20,00 €",
		"journal.xlsx · Holvin kirjanpitopäiväkirja · 1.1.2026–31.3.2026"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	// Member 1 was charged 20 for February and March at setup and paid 20.
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != -2000 {
		t.Errorf("member 1 balance %d", m.BalanceCents)
	}

	// Again: nothing new, and nothing to attend to.
	rec = sendMultipart(h, "/import", nil, map[string][]byte{"journal.xlsx": bankJournal()})
	expect(t, rec, 200)
	if body := rec.Body.String(); !strings.Contains(body, "Ei mitään uutta") || strings.Contains(body, "Vaatii huomiota") {
		t.Errorf("a second import:\n%s", body)
	}
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != -2000 {
		t.Errorf("member 1 balance after a second import %d", m.BalanceCents)
	}

	if rec := sendMultipart(h, "/import", nil, nil); rec.Code != 422 || !strings.Contains(rec.Body.String(), "Valitse 1–12 tiedostoa") {
		t.Errorf("no files: %d", rec.Code)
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

	// A review writes nothing.
	rec := post("?name=j.xlsx", bankJournal())
	expect(t, rec, 200)
	if s := decode[statementJSON](t, rec); !s.Importable || s.Outcome != nil || s.Statement.Format != "holvi-journal" || s.Statement.Transactions != 4 {
		t.Errorf("review %+v", s)
	}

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
	if strings.Join(formats.Formats, ",") != "holvi-journal,holvi-statement,epassi" {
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

// An opening balance counts everything up to its day, so it must come first
// on the member's account, and bank imports credit only what comes after it.
func TestAnOpeningBalanceComesFirstAndBankDataAfterIt(t *testing.T) {
	h := setup(t, true)
	post := func(path, body string) *httptest.ResponseRecorder { return send(h, "POST", jkl, path, body) }

	// Member 1 was charged on 1 February: an opening balance after that
	// would count the fee again.
	expect(t, post("/api/members/1/opening-balance", `{"date":"2026-02-15","balanceCents":-1500}`), 409)
	// Owing nothing, with no past entries, needs no entry.
	if rec := post("/api/members/1/opening-balance", `{"date":"2026-01-31","balanceCents":0}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"explained"`) {
		t.Errorf("a zero opening balance: %d %s", rec.Code, rec.Body)
	}
	expect(t, post("/api/members/1/opening-balance", `{"date":"2026-01-31","balanceCents":-1500}`), 201)
	expect(t, post("/api/members/1/opening-balance", `{"date":"2026-01-31","balanceCents":-1500}`), 409)
	expect(t, post("/api/members/1/entries", `{"kind":"adjustment","amountCents":100,"description":"x","source":"registry","sourceId":"y"}`), 422)
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != -5500 {
		t.Errorf("member 1 balance %d", m.BalanceCents)
	}

	// The January payment is in the opening balance: stored, not credited.
	jan := holvitest.Row{Booked: "20/01/2026", Type: "income", Payee: "Testi Jyväskyläläinen", Description: reference.ForMember(1), Total: "20"}
	rec := sendMultipart(h, "/import", nil, map[string][]byte{"journal.xlsx": bankJournal(jan)})
	expect(t, rec, 200)
	if !strings.Contains(rec.Body.String(), "1 maksu ennen 1.2.2026 tallennettiin") {
		t.Errorf("the page does not say the January payment was not credited:\n%s", rec.Body)
	}
	if m := decode[memberJSON](t, get(h, jkl, "/api/members/1")); m.BalanceCents != -3500 {
		t.Errorf("member 1 balance after the import %d", m.BalanceCents)
	}

	// Bank payments credit members from 1 February now.
	created := decode[memberJSON](t, post("/api/members", `{"lastName":"Myöhäinen"}`))
	expect(t, post("/api/members/"+strconv.FormatInt(created.ID, 10)+"/opening-balance", `{"date":"2026-02-10","balanceCents":-1000}`), 409)
}

// A migration posts a member's history as past entries; whether the bank's
// file came in before or after, a past payment is linked to its row.
func TestPastEntriesAreLinkedToTheBanksRows(t *testing.T) {
	h := setup(t, true)
	post := func(path, body string) *httptest.ResponseRecorder { return send(h, "POST", jkl, path, body) }
	expect(t, send(h, "POST", jkl, "/api/bank/statements?apply=true&creditFrom=2026-03-01&name=journal.xlsx",
		string(bankJournal()), "Content-Type", "application/octet-stream"), 200)

	type result struct {
		Status            string `json:"status"`
		EntryID           int64  `json:"entryId"`
		BankTransactionID int64  `json:"bankTransactionId"`
	}
	paid := `{"date":"2026-02-05","amountCents":2000,"source":"vanha","sourceId":"m1-1"}`
	rec := post("/api/members/1/past-entries", paid)
	expect(t, rec, 201)
	if r := decode[result](t, rec); r.Status != "recorded" || r.EntryID == 0 || r.BankTransactionID == 0 {
		t.Errorf("past payment %+v", r)
	}
	rec = post("/api/members/1/past-entries", paid)
	expect(t, rec, 200)
	if r := decode[result](t, rec); r.Status != "duplicate" {
		t.Errorf("the same past payment again %+v", r)
	}
	rec = post("/api/members/1/past-entries", `{"date":"2026-02-05","amountCents":1000}`)
	expect(t, rec, 201)
	cash := decode[result](t, rec)
	if cash.BankTransactionID != 0 {
		t.Errorf("a payment the bank does not have was linked: %+v", cash)
	}

	type unmatched struct {
		PastPayments []struct {
			EntryID int64 `json:"entryId"`
		} `json:"pastPayments"`
		BankPayments []any `json:"bankPayments"`
	}
	rec = get(h, jkl, "/api/past-payments/unmatched")
	expect(t, rec, 200)
	if u := decode[unmatched](t, rec); len(u.PastPayments) != 1 || u.PastPayments[0].EntryID != cash.EntryID || len(u.BankPayments) != 0 {
		t.Errorf("unmatched %+v", u)
	}

	expect(t, post("/api/members/1/past-entries", `{"date":"2026-03-01","amountCents":-2000}`), 409)
	expect(t, post("/api/members/1/past-entries", `{"date":"2026-02-06","amountCents":0}`), 422)
	// Only past entries and opening balances go against that account.
	rec = post("/api/members/1/entries", `{"kind":"adjustment","amountCents":100,"description":"x","accountCode":"2250"}`)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "past entries") {
		t.Errorf("an adjustment against the opening balances: %d %s", rec.Code, rec.Body)
	}
}
