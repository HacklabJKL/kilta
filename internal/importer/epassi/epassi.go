// Package epassi reads Epassi's export for service providers (statistics,
// .xlsx): the payments members made with their employer's sports and
// culture benefit.
//
//	row 1   Aika | Bruttotilitys | Palvelumaksu … | Tilitetään | Palvelu |
//	        Vahvistuskoodi | Veloituksen id | OCR
//	row 2   a group label (the association's name), no figures
//	row 3…  one payment each
//	last    a totals row: a figure in every money column, and no timestamp
//
// Epassi has a Finnish and a Swedish portal and the export follows the
// portal, so the same columns come with Swedish titles (Datum, Brutto,
// Serviceavgift, Utbetalas, Tjänst, Verifieringskod, Transaktions-ID) and
// comma decimals as text. Rows are skipped on a missing timestamp, never on
// a missing amount: that is what keeps the totals row out.
package epassi

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/importer/xlsx"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Kind is this kind of file's name on the Import page.
const Kind = "epassi"

// MaxBytes is far more than an export needs: a year is a few kilobytes.
const MaxBytes = 4 << 20

// Source marks the payments posted from Epassi; the source id is Epassi's
// own id for the payment (Veloituksen id).
const Source = "epassi"

// Payment is one payment a member made through Epassi.
type Payment struct {
	Row  int    // in the spreadsheet, from 1
	ID   string // Veloituksen id / Transaktions-ID
	Date date.Date
	// What the member paid, what Epassi pays the lab, and Epassi's
	// commission: Gross = Net + Fee, in whole cents.
	Gross, Net, Fee money.Cents
	// The OCR column normalised, when the payer gave a reference.
	Reference string
	// Vahvistuskoodi and Palvelu, kept so a person can match the payment.
	Code, Service string
}

// Export is a whole file.
type Export struct {
	Payments []Payment
	// Label and totals rows left out.
	Skipped int
	// Problems with the file. Any one stops it being imported.
	Problems []Problem
}

// ProblemCode says what is wrong; the words are in internal/i18n.
type ProblemCode string

const (
	NoID        ProblemCode = "no-id"        // Row
	BadAmount   ProblemCode = "bad-amount"   // Row; Text: the cell
	NotPositive ProblemCode = "not-positive" // Row; Text: the cell
	SameIDTwice ProblemCode = "same-id"      // Row; Text: the id
)

// Problem is one thing wrong with an export.
type Problem struct {
	Code ProblemCode
	Row  int
	Text string
}

// Column titles in both languages. A title matches when it is one of these
// or starts with one and a space: the commission's title goes on to say
// the VAT rate.
var titles = map[string][]string{
	"date":    {"aika", "datum"},
	"gross":   {"bruttotilitys", "brutto"},
	"fee":     {"palvelumaksu", "serviceavgift"},
	"net":     {"tilitetään", "utbetalas"},
	"id":      {"veloituksen id", "transaktions-id", "transaktions id"},
	"code":    {"vahvistuskoodi", "verifieringskod"},
	"ocr":     {"ocr"},
	"service": {"palvelu", "tjänst"},
}

func matches(title string, names []string) bool {
	t := strings.ToLower(strings.TrimSpace(title))
	for _, n := range names {
		if t == n || strings.HasPrefix(t, n+" ") {
			return true
		}
	}
	return false
}

// columns finds the header row and where each column is.
func columns(rows []xlsx.Row) (int, map[string]int) {
	for i, r := range rows {
		col := map[string]int{}
		for j, c := range r {
			for key, names := range titles {
				if _, ok := col[key]; !ok && matches(c, names) {
					col[key] = j
				}
			}
		}
		_, d := col["date"]
		_, g := col["gross"]
		_, id := col["id"]
		if d && g && id {
			return i, col
		}
	}
	return -1, nil
}

// Detect reports whether data is an Epassi export.
func Detect(data []byte) bool {
	if !xlsx.IsZip(data) {
		return false
	}
	rows, err := xlsx.Read(data)
	if err != nil {
		return false
	}
	h, _ := columns(rows)
	return h >= 0
}

// Parse reads an export. It fails only when data is not one; what is wrong
// inside is in Problems.
func Parse(data []byte) (Export, error) {
	rows, err := xlsx.Read(data)
	if err != nil {
		return Export{}, err
	}
	h, col := columns(rows)
	if h < 0 {
		return Export{}, fmt.Errorf("not an Epassi export")
	}
	get := func(r xlsx.Row, key string) string {
		i, ok := col[key]
		if !ok {
			return ""
		}
		return r.Cell(i)
	}
	var e Export
	problem := func(p Problem) { e.Problems = append(e.Problems, p) }
	ids := map[string]bool{}
	for i := h + 1; i < len(rows); i++ {
		r, line := rows[i], i+1
		if r.Empty() {
			continue
		}
		d, ok := parseTimestamp(get(r, "date"))
		if !ok {
			e.Skipped++ // a group label or the totals row
			continue
		}
		id := get(r, "id")
		if id == "" {
			problem(Problem{Code: NoID, Row: line})
			continue
		}
		if ids[id] {
			problem(Problem{Code: SameIDTwice, Row: line, Text: id})
			continue
		}
		ids[id] = true
		gross, err := xlsx.Money(get(r, "gross"), false)
		if err != nil {
			problem(Problem{Code: BadAmount, Row: line, Text: get(r, "gross")})
			continue
		}
		if gross <= 0 {
			problem(Problem{Code: NotPositive, Row: line, Text: get(r, "gross")})
			continue
		}
		// The commission and what is paid out are a percentage of the gross,
		// so finer than a cent. What is paid out is what reaches the bank;
		// the commission is the rest, so the three always add up.
		p := Payment{Row: line, ID: id, Date: d, Gross: gross, Net: gross,
			Reference: holvi.AsReference(get(r, "ocr")), Code: get(r, "code"), Service: get(r, "service")}
		if raw := get(r, "net"); raw != "" {
			if p.Net, err = xlsx.Money(raw, true); err != nil {
				problem(Problem{Code: BadAmount, Row: line, Text: raw})
				continue
			}
		} else if raw := get(r, "fee"); raw != "" {
			fee, err := xlsx.Money(raw, true)
			if err != nil {
				problem(Problem{Code: BadAmount, Row: line, Text: raw})
				continue
			}
			p.Net = gross - fee
		}
		if p.Net < 0 || p.Net > gross {
			problem(Problem{Code: BadAmount, Row: line, Text: get(r, "net")})
			continue
		}
		p.Fee = gross - p.Net
		e.Payments = append(e.Payments, p)
	}
	return e, nil
}

var timestampRE = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{4})(?:\s+\d{1,2}:\d{2}(?::\d{2})?)?$`)

// parseTimestamp reads "13.02.2026 08:30" as the day.
func parseTimestamp(s string) (date.Date, bool) {
	m := timestampRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", false
	}
	day, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(m[2])
	d, err := date.Parse(fmt.Sprintf("%s-%02d-%02d", m[3], month, day))
	return d, err == nil
}
