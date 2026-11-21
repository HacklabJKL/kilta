package xlsx_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/HacklabJKL/kilta/internal/importer/xlsx"
	"github.com/HacklabJKL/kilta/internal/importer/xlsx/xlsxtest"
	"github.com/HacklabJKL/kilta/internal/money"
)

// A reader that handles one way of storing text returns a blank sheet for
// the others, so every dialect must read the same.
func TestEveryDialectReadsTheSame(t *testing.T) {
	rows := [][]any{
		{"Päivä", "Summa", "", "Viite"},
		{},
		{"1.2.2026", xlsxtest.Number("-601.9299999999999"), "", "RF27 1000 78"},
		{"Vuokrakulut &#8211; Rental expenses", "a < b & c"},
	}
	want := []xlsx.Row{
		{"Päivä", "Summa", "", "Viite"},
		nil,
		{"1.2.2026", "-601.9299999999999", "", "RF27 1000 78"},
		{"Vuokrakulut – Rental expenses", "a < b & c"},
	}
	for name, d := range map[string]xlsxtest.Dialect{"inline": xlsxtest.Inline, "shared": xlsxtest.Shared, "str": xlsxtest.Str} {
		got, err := xlsx.Read(xlsxtest.Workbook(d, rows))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.EqualFunc(got, want, func(a, b xlsx.Row) bool { return slices.Equal(a, b) }) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, want)
		}
	}
}

func TestNotAWorkbook(t *testing.T) {
	for _, data := range [][]byte{[]byte("id 7\n--\n"), []byte("PK\x03\x04garbage")} {
		if _, err := xlsx.Read(data); !errors.Is(err, xlsx.ErrNotXLSX) {
			t.Errorf("%q: %v", data, err)
		}
	}
}

func TestMoney(t *testing.T) {
	for _, c := range []struct {
		raw      string
		fraction bool
		want     money.Cents
		ok       bool
	}{
		{"-601.9299999999999", false, -60193, true}, // float noise
		{"-74.15000000000001", false, -7415, true},
		{"20", false, 2000, true},
		{"120.0", false, 12000, true},
		{"999,99 ", false, 99999, true}, // Epassi's Swedish export
		{"1 234,56 €", false, 123456, true},
		{"5.751665", false, 0, false}, // a real fraction needs asking for
		{"5.751665", true, 575, true},
		{"85.90833500000001", true, 8591, true},
		{"10.006", false, 0, false},
		{"", false, 0, false},
		{"abc", false, 0, false},
		{"NaN", false, 0, false},
	} {
		got, err := xlsx.Money(c.raw, c.fraction)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("Money(%q, %v) = %d, %v; want %d ok=%v", c.raw, c.fraction, got, err, c.want, c.ok)
		}
	}
}
