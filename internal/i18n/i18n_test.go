package i18n

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Go lets a struct literal leave fields out, so the compiler alone would let
// a forgotten translation through as an empty string. This catches it.
func TestEveryLanguageHasEveryMessage(t *testing.T) {
	for lang, m := range catalog {
		v := reflect.ValueOf(*m)
		for i := range v.NumField() {
			f, name := v.Field(i), v.Type().Field(i).Name
			if f.IsZero() {
				t.Errorf("%s: %s is missing", lang, name)
			}
			if f.Kind() == reflect.Array {
				for j := range f.Len() {
					if f.Index(j).IsZero() {
						t.Errorf("%s: %s[%d] is missing", lang, name, j)
					}
				}
			}
		}
	}
}

func TestEveryStatusHasALabel(t *testing.T) {
	all := []membership.Status{membership.Active, membership.Paused, membership.Unpaid, membership.Former, membership.Applicant}
	for lang, m := range catalog {
		for _, s := range all {
			if m.Status(s) == string(s) {
				t.Errorf("%s: no label for status %s", lang, s)
			}
		}
	}
}

func TestMoneyIsWrittenTheLocalWay(t *testing.T) {
	fi := WithLang(context.Background(), Finnish)
	en := WithLang(context.Background(), English)
	cases := []struct {
		c      money.Cents
		fi, en string
	}{
		{-123456, "−1 234,56", "−1,234.56"},
		{2000, "20,00", "20.00"},
		{-5, "−0,05", "−0.05"},
		{123456789, "1 234 567,89", "1,234,567.89"},
	}
	for _, c := range cases {
		if got := Money(fi, c.c); got != c.fi {
			t.Errorf("fi %d = %q, want %q", c.c, got, c.fi)
		}
		if got := Money(en, c.c); got != c.en {
			t.Errorf("en %d = %q, want %q", c.c, got, c.en)
		}
	}
}

func TestDatesAndPeriods(t *testing.T) {
	fi := WithLang(context.Background(), Finnish)
	en := WithLang(context.Background(), English)
	if got := Date(fi, "2026-01-05"); got != "5.1.2026" {
		t.Errorf("fi date = %q", got)
	}
	if got := Date(en, "2026-01-05"); got != "5 Jan 2026" {
		t.Errorf("en date = %q", got)
	}
	if got := Period(fi, "2026-03-01"); got != "maaliskuu 2026" {
		t.Errorf("fi period = %q", got)
	}
}

func TestChooseLanguage(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	if got := Choose(r, English); got != English {
		t.Errorf("no preference should use the lab default, got %s", got)
	}
	r.Header.Set("Accept-Language", "fi-FI,fi;q=0.9,en;q=0.8")
	if got := Choose(r, English); got != Finnish {
		t.Errorf("browser asks for Finnish, got %s", got)
	}
	r.Header.Set("Accept-Language", "de-DE")
	if got := Choose(r, English); got != English {
		t.Errorf("German falls back to the lab default, got %s", got)
	}
	r.Header.Set("Cookie", CookieName+"=en")
	r.Header.Set("Accept-Language", "fi")
	if got := Choose(r, Finnish); got != English {
		t.Errorf("the switch beats the browser, got %s", got)
	}
}
