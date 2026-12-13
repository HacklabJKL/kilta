package holvi

// Holvi's account statement (Account → Statement, .xlsx): every transaction
// of a period with Holvi's own id for it, the filing ID, and the reference
// and message apart, but no bookkeeping category.
//
//	row 1   IBAN <iban>   Account type <type>
//	row 3   Total credits | Total volume of credits | Total count of credits
//	row 4                 | <sum>                   | <count>
//	row 5   the same for debits, row 6 their values
//	row 8   Value date | Booking date | Amount | Currency | Counterparty |
//	        Description | Reference | Message | Filing ID
//	row 9…  one transaction each, dates like "2 Jan 2025"
//
// The statement does not say its period. It may end partway through its last
// day, so what it leaves out is not pointed out.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/importer/xlsx"
	"github.com/HacklabJKL/kilta/internal/money"
)

// StatementFormat names this kind of file.
const StatementFormat = "holvi-statement"

// What else can be wrong with a statement (bank.Problem codes); NoDate and
// BadAmount are shared with the journal.
const (
	NoIBAN       = "holvi-no-iban"
	NoFilingID   = "holvi-no-filing-id"   // Row
	SameIDTwice  = "holvi-same-id-twice"  // Row; Text: the id
	OtherMoney   = "holvi-other-currency" // Row; Text: the currency
	TotalsDiffer = "holvi-totals-differ"  // Text: what the file says, and what its rows add up to
)

var statementHeader = []string{"booking date", "amount", "filing id"}

// DetectStatement reports whether data is an account statement.
func DetectStatement(data []byte) bool {
	if !xlsx.IsZip(data) {
		return false
	}
	rows, err := xlsx.Read(data)
	return err == nil && headerRowOf(rows, statementHeader) >= 0
}

// ParseStatement reads an account statement. It fails only when data is not
// one; what is wrong inside is in Problems.
func ParseStatement(data []byte) (bank.Statement, error) {
	rows, err := xlsx.Read(data)
	if err != nil {
		return bank.Statement{}, err
	}
	h := headerRowOf(rows, statementHeader)
	if h < 0 {
		return bank.Statement{}, fmt.Errorf("not a Holvi account statement")
	}
	st := bank.Statement{Source: Source}
	problem := func(p bank.Problem) { st.Problems = append(st.Problems, p) }

	st.IBAN = strings.ReplaceAll(strings.ToUpper(labelledAny(rows[:h], "iban")), " ", "")
	if st.IBAN == "" {
		problem(bank.Problem{Code: NoIBAN})
	}

	col := map[string]int{}
	for i, c := range rows[h] {
		if c != "" {
			col[strings.ToLower(c)] = i
		}
	}
	get := func(r xlsx.Row, title string) string {
		i, ok := col[title]
		if !ok {
			return ""
		}
		return strings.TrimSpace(r.Cell(i))
	}

	var in, out money.Cents
	var nIn, nOut int
	seen := map[string]bool{}
	for i := h + 1; i < len(rows); i++ {
		r, line := rows[i], i+1
		if r.Empty() {
			continue
		}
		booked, ok := parseLongDate(get(r, "booking date"))
		if !ok {
			if booked, ok = parseLongDate(get(r, "value date")); !ok {
				problem(bank.Problem{Code: NoDate, Row: line})
				continue
			}
		}
		amount, err := xlsx.Money(get(r, "amount"), false)
		if err != nil {
			problem(bank.Problem{Code: BadAmount, Row: line, Text: get(r, "amount")})
			continue
		}
		if c := get(r, "currency"); c != "" && !strings.EqualFold(c, "EUR") {
			problem(bank.Problem{Code: OtherMoney, Row: line, Text: c})
			continue
		}
		id := strings.ToLower(get(r, "filing id"))
		switch {
		case id == "":
			problem(bank.Problem{Code: NoFilingID, Row: line})
			continue
		case seen[id]:
			problem(bank.Problem{Code: SameIDTwice, Row: line, Text: id})
			continue
		}
		seen[id] = true
		switch {
		case amount > 0:
			in, nIn = in+amount, nIn+1
		case amount < 0:
			out, nOut = out+amount, nOut+1
		default:
			continue
		}
		tx := bank.Transaction{
			Row: line, BankID: id, BookedOn: booked, Amount: amount,
			Counterparty: get(r, "counterparty"), Description: get(r, "description"),
			Message: get(r, "message"),
		}
		if v, ok := parseLongDate(get(r, "value date")); ok {
			tx.ValueDate = &v
		}
		// A reference typed into the message, as some banks' payers do, is
		// still the reference; the journal reads it the same way.
		if tx.Reference = AsReference(get(r, "reference")); tx.Reference == "" {
			tx.Reference = AsReference(tx.Message)
		}
		st.Transactions = append(st.Transactions, tx)
	}

	// The totals at the top are what Holvi counted: a file that does not add
	// up to them is cut short or otherwise not what Holvi wrote.
	for _, t := range []struct {
		volume, count string
		sum           money.Cents
		n             int
	}{
		{"total volume of credits", "total count of credits", in, nIn},
		{"total volume of debits", "total count of debits", out, nOut},
	} {
		volume, okV := underLabel(rows[:h], t.volume)
		count, okC := underLabel(rows[:h], t.count)
		if !okV || !okC {
			continue
		}
		v, errV := xlsx.Money(volume, false)
		n, errN := strconv.Atoi(count)
		if errV != nil || errN != nil || v != t.sum || n != t.n {
			problem(bank.Problem{Code: TotalsDiffer, Text: fmt.Sprintf("%s %s / %s; rows %s / %d", t.volume, volume, count, t.sum, t.n)})
		}
	}
	return st, nil
}

// headerRowOf is the first row with every one of the titles, or -1.
func headerRowOf(rows []xlsx.Row, titles []string) int {
	for i, r := range rows {
		have := map[string]bool{}
		for _, c := range r {
			have[strings.ToLower(strings.TrimSpace(c))] = true
		}
		ok := true
		for _, t := range titles {
			ok = ok && have[t]
		}
		if ok {
			return i
		}
	}
	return -1
}

// labelledAny is the cell right of a label, whatever it is.
func labelledAny(rows []xlsx.Row, label string) string {
	for _, r := range rows {
		for i, c := range r {
			if strings.EqualFold(strings.TrimSpace(c), label) {
				return strings.TrimSpace(r.Cell(i + 1))
			}
		}
	}
	return ""
}

// underLabel is the value under a label: the same column of the next row
// that is not empty.
func underLabel(rows []xlsx.Row, label string) (string, bool) {
	for i, r := range rows {
		for c, v := range r {
			if !strings.EqualFold(strings.TrimSpace(v), label) {
				continue
			}
			for _, next := range rows[i+1:] {
				if next.Empty() {
					continue
				}
				val := strings.TrimSpace(next.Cell(c))
				return val, val != ""
			}
		}
	}
	return "", false
}

// parseLongDate reads "2 Jan 2025". Holvi shortens September to "Sept",
// which Go's month names do not know.
func parseLongDate(s string) (date.Date, bool) {
	t, err := time.Parse("2 Jan 2006", strings.Replace(strings.TrimSpace(s), " Sept ", " Sep ", 1))
	if err != nil {
		return "", false
	}
	return date.Date(t.Format("2006-01-02")), true
}
