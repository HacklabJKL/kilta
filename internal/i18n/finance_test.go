package i18n

import (
	"reflect"
	"testing"
)

func TestEveryLanguageHasEveryFinanceMessage(t *testing.T) {
	for _, l := range Languages {
		m, ok := financeCatalog[l]
		if !ok {
			t.Errorf("%s: no finance messages", l)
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
