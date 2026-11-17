package money

import "testing"

func TestParseAcceptsWhatBanksWrite(t *testing.T) {
	cases := map[string]Cents{
		"20":       2000,
		"20.50":    2050,
		"20,50":    2050,
		"20,5":     2050,
		" 20.50 €": 2050,
		"1 234,56": 123456,
		"-1234.56": -123456,
	}
	for in, want := range cases {
		got, err := Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

func TestParseRejectsMorePrecisionThanMoneyHas(t *testing.T) {
	for _, in := range []string{"20.505", "not money", "", "1.2.3"} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) should fail", in)
		}
	}
}

func TestParseAvoidsFloatErrors(t *testing.T) {
	// 8.20 through a float is 819.9999999999999 cents.
	for in, want := range map[string]Cents{"8.20": 820, "1.10": 110, "4.35": 435} {
		if got, _ := Parse(in); got != want {
			t.Errorf("Parse(%q) = %d, want %d", in, got, want)
		}
	}
	var total Cents
	for range 10 {
		c, _ := Parse("0.10")
		total += c
	}
	if total != 100 {
		t.Errorf("ten times 0.10 = %d, want 100", total)
	}
}

func TestStringKeepsTheSign(t *testing.T) {
	cases := map[Cents]string{Euros(-90): "-90.00", -5: "-0.05", 0: "0.00", 1234: "12.34"}
	for in, want := range cases {
		if got := in.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", in, got, want)
		}
	}
}
