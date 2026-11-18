package epassi_test

import (
	"testing"

	"github.com/HacklabJKL/kilta/internal/importer/epassi"
	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
)

func TestBothPortalsReadTheSame(t *testing.T) {
	fi := []holvitest.EpassiRow{
		{When: "13.02.2026 08:30", Gross: "30", Fee: "1.912665", Net: "28.087335", ID: "900000001", Code: "ABC123"},
		{When: "1.3.2026", Gross: "20.5", Fee: "", Net: "", ID: "900000002", OCR: "RF27 1000 78"},
	}
	se := []holvitest.EpassiRow{
		{When: "13.02.2026 08:30", Gross: "30,00", Fee: "", Net: "28,09", ID: "900000001", Code: "ABC123"},
		{When: "1.3.2026", Gross: "20,50", Fee: "", Net: "", ID: "900000002", OCR: "RF27 1000 78"},
	}
	for name, data := range map[string][]byte{"fi": holvitest.Epassi(fi, false), "se": holvitest.Epassi(se, true)} {
		if !epassi.Detect(data) {
			t.Fatalf("%s: not detected", name)
		}
		e, err := epassi.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		if len(e.Problems) > 0 || len(e.Payments) != 2 {
			t.Fatalf("%s: %+v", name, e)
		}
		// The group label and the totals row, which has figures but no time.
		if e.Skipped != 2 {
			t.Errorf("%s: skipped %d", name, e.Skipped)
		}
		p := e.Payments[0]
		if p.Date != "2026-02-13" || p.Gross != 3000 || p.Net != 2809 || p.Fee != 191 || p.ID != "900000001" || p.Code != "ABC123" {
			t.Errorf("%s: %+v", name, p)
		}
		if q := e.Payments[1]; q.Gross != 2050 || q.Fee != 0 || q.Net != 2050 || q.Reference != "RF27100078" {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

func TestTheGrossMustBeWholeCents(t *testing.T) {
	e, err := epassi.Parse(holvitest.Epassi([]holvitest.EpassiRow{
		{When: "13.02.2026 08:30", Gross: "30.005", ID: "1"},
		{When: "13.02.2026 08:30", Gross: "30", ID: "2"},
		{When: "13.02.2026 08:30", Gross: "30", ID: "2"},
		{When: "13.02.2026 08:30", Gross: "30"},
	}, false))
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Problems) != 3 || e.Problems[0].Code != epassi.BadAmount || e.Problems[1].Code != epassi.SameIDTwice || e.Problems[2].Code != epassi.NoID {
		t.Errorf("%+v", e.Problems)
	}
}
