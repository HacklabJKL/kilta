// Package holvitest writes fake Holvi accounting journals and Epassi
// exports for tests, the way the real ones are written. Never put real
// exports in tests: they are people's names and payments.
package holvitest

import (
	"github.com/HacklabJKL/kilta/internal/importer/xlsx/xlsxtest"
)

// BusinessID is the fake association's Business ID.
const BusinessID = "1234567-8"

// Row is one journal row. Booked is DD/MM/YYYY; Total as Holvi writes it.
type Row struct {
	Booked, Type, Category, Payee, Description, Info, Total string
}

// Options change the journal's header.
type Options struct {
	BusinessID string // BusinessID if empty; "-" to leave it out
	Period     string // "01/12/2024 - 31/12/2025" if empty
}

// Journal is an accounting journal as Holvi writes it: inline strings, no
// shared strings table, amounts as numbers.
func Journal(rows []Row, o Options) []byte {
	id := o.BusinessID
	switch id {
	case "":
		id = BusinessID
	case "-":
		id = ""
	}
	period := o.Period
	if period == "" {
		period = "01/12/2024 - 31/12/2025"
	}
	sheet := [][]any{
		{"JOURNAL"},
		{"Esimerkki ry", "", "", "", "", "", "Date", "", "14/11/2026"},
		{"Business ID", id, "", "", "", "", "Period", "", period},
		{"Value date", "Booking date", "Type", "Subtype", "Category", "Payer / Payee", "Description", "Additional info", "Total"},
	}
	for _, r := range rows {
		sub := "iban_payment"
		if r.Type == "expense" {
			sub = "outboundpayment"
		}
		sheet = append(sheet, []any{r.Booked, r.Booked, r.Type, sub, r.Category, r.Payee, r.Description, r.Info, xlsxtest.Number(r.Total)})
	}
	return xlsxtest.Workbook(xlsxtest.Inline, sheet)
}

// EpassiRow is one payment in an Epassi export. When is "DD.MM.YYYY HH:MM".
type EpassiRow struct {
	When, Gross, Fee, Net, ID, Code, OCR string
}

// Epassi is an export from the Finnish portal (Swedish false: numbers as
// numbers, point decimals) or the Swedish one (text with comma decimals),
// with the group label and the totals row the real ones have.
func Epassi(rows []EpassiRow, swedish bool) []byte {
	head := []any{"Aika", "Bruttotilitys", "Palvelumaksu alv 25.5%", "Tilitetään", "Palvelu", "Vahvistuskoodi", "Veloituksen id", "OCR"}
	d := xlsxtest.Str
	if swedish {
		head = []any{"Datum", "Brutto", "Serviceavgift inkl. moms 25.5%", "Utbetalas", "Tjänst", "Verifieringskod", "Transaktions-ID", "OCR"}
	}
	num := func(s string) any {
		if s == "" || swedish {
			return s
		}
		return xlsxtest.Number(s)
	}
	sheet := [][]any{head, {"Esimerkki ry"}}
	for _, r := range rows {
		sheet = append(sheet, []any{r.When, num(r.Gross), num(r.Fee), num(r.Net), "Liikunta", r.Code, r.ID, r.OCR})
	}
	sheet = append(sheet, []any{"Summa", num("999.99"), num("9.99"), num("990.00")})
	return xlsxtest.Workbook(d, sheet)
}
