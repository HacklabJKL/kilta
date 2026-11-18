package holvi_test

import (
	"testing"

	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
	"github.com/HacklabJKL/kilta/internal/importer/xlsx/xlsxtest"
	"github.com/HacklabJKL/kilta/internal/money"
)

var rows = []holvitest.Row{
	{Booked: "20/12/2024", Type: "income", Category: "Luokittelemattomat", Payee: "Myöhäinen Maksaja", Description: "lahja", Total: "5"},
	{Booked: "02/01/2025", Type: "income", Category: "Luokittelemattomat", Payee: "Testi Jäsen", Description: "RF27 1000 78", Total: "10"},
	{Booked: "15/01/2025", Type: "expense", Category: "Vuokrakulut &#8211; Rental expenses", Payee: "Vuokranantaja Oy", Description: "tammikuu", Total: "-300"},
	{Booked: "03/02/2025", Type: "income", Category: "Viranomais­maksut", Payee: "Joku", Description: "kiitos", Total: "25.5"},
	{Booked: "15/02/2025", Type: "expense", Category: "Pankkikulut", Payee: "", Description: "", Total: "-601.9299999999999"},
}

func TestAJournalIsReadWithItsBusinessPeriodAndCategories(t *testing.T) {
	data := holvitest.Journal(rows, holvitest.Options{})
	if !holvi.Detect(data) {
		t.Fatal("not detected")
	}
	j, err := holvi.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Problems) > 0 {
		t.Fatalf("problems: %+v", j.Problems)
	}
	if j.BusinessID != holvitest.BusinessID || j.From != "2024-12-01" || j.To != "2025-12-31" {
		t.Errorf("header: %q %s–%s", j.BusinessID, j.From, j.To)
	}
	if len(j.Transactions) != 5 {
		t.Fatalf("%d transactions", len(j.Transactions))
	}
	tx := j.Transactions
	if tx[0].Category != "" || tx[2].Category != "Vuokrakulut – Rental expenses" || tx[3].Category != "Viranomaismaksut" {
		t.Errorf("categories: %q %q %q", tx[0].Category, tx[2].Category, tx[3].Category)
	}
	if tx[1].Reference != "RF27100078" || tx[0].Reference != "" {
		t.Errorf("references: %q %q", tx[1].Reference, tx[0].Reference)
	}
	if tx[2].Amount != -money.Euros(300) || tx[4].Amount != -60193 || tx[3].Amount != 2550 {
		t.Errorf("amounts: %d %d %d", tx[2].Amount, tx[4].Amount, tx[3].Amount)
	}
	if tx[1].BookedOn != "2025-01-02" || tx[1].Counterparty != "Testi Jäsen" {
		t.Errorf("row 2: %+v", tx[1])
	}
}

func TestIdenticalRowsStayTwoAndKeepTheirIDs(t *testing.T) {
	twice := []holvitest.Row{rows[1], rows[1]}
	read := func() []string {
		j, err := holvi.Parse(holvitest.Journal(twice, holvitest.Options{}))
		if err != nil {
			t.Fatal(err)
		}
		return []string{j.Transactions[0].SourceID, j.Transactions[1].SourceID}
	}
	a, b := read(), read()
	if a[0] == a[1] || a != nil && (a[0] != b[0] || a[1] != b[1]) {
		t.Errorf("ids %v then %v", a, b)
	}
	// The category is not part of what a row is: Holvi's categories change.
	other := twice[0]
	other.Category = "Jäsenmaksutulot"
	j, _ := holvi.Parse(holvitest.Journal([]holvitest.Row{other}, holvitest.Options{}))
	if j.Transactions[0].SourceID != a[0] {
		t.Error("recategorising changed the id")
	}
}

func TestWhatIsWrongInsideAJournalIsListed(t *testing.T) {
	bad := []holvitest.Row{
		{Booked: "02/01/2025", Type: "income", Total: "-10"},
		{Booked: "nope", Type: "income", Total: "10"},
		{Booked: "02/01/2025", Type: "income", Total: "10.006"},
		{Booked: "02/01/2027", Type: "income", Total: "10"},
	}
	j, err := holvi.Parse(holvitest.Journal(bad, holvitest.Options{BusinessID: "-", Period: "whenever"}))
	if err != nil {
		t.Fatal(err)
	}
	var codes []holvi.ProblemCode
	for _, p := range j.Problems {
		codes = append(codes, p.Code)
	}
	want := []holvi.ProblemCode{holvi.NoBusinessID, holvi.NoPeriod, holvi.WrongSign, holvi.NoDate, holvi.BadAmount}
	if len(codes) != len(want) {
		t.Fatalf("problems %v, want %v", codes, want)
	}
	for i := range want {
		if codes[i] != want[i] {
			t.Errorf("problem %d: %s, want %s", i, codes[i], want[i])
		}
	}
}

func TestOtherSpreadsheetsAreNotJournals(t *testing.T) {
	if holvi.Detect(xlsxtest.Workbook(xlsxtest.Shared, [][]any{{"Name", "Amount"}, {"x", "1"}})) {
		t.Error("a random sheet is a journal")
	}
	if holvi.Detect([]byte("id 7\n--\n")) {
		t.Error("a member file is a journal")
	}
}
