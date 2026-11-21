package i18n

import (
	"reflect"
	"testing"
)

func TestEveryLanguageHasEveryBankMessage(t *testing.T) {
	for _, l := range Languages {
		m, ok := bankCatalog[l]
		if !ok {
			t.Errorf("%s: no bank messages", l)
			continue
		}
		v := reflect.ValueOf(*m)
		for i := range v.NumField() {
			if v.Field(i).IsZero() {
				t.Errorf("%s: %s is missing", l, v.Type().Field(i).Name)
			}
		}
	}
}

func TestDaysInRunningText(t *testing.T) {
	if got := dmy("2025-01-03"); got != "3.1.2025" {
		t.Errorf("dmy = %q", got)
	}
}
