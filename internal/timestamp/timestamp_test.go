package timestamp

import (
	"testing"
	"time"
)

func TestRoundTripIsUTC(t *testing.T) {
	helsinki, err := time.LoadLocation("Europe/Helsinki")
	if err != nil {
		t.Fatal(err)
	}
	in := Time{time.Date(2026, 11, 17, 15, 2, 45, 0, helsinki)}
	v, err := in.Value()
	if err != nil || v != "2026-11-17T13:02:45Z" {
		t.Fatalf("Value = %v, %v", v, err)
	}
	var out Time
	if err := out.Scan(v); err != nil || !out.Equal(in.Time) {
		t.Errorf("Scan = %v, %v", out, err)
	}
}

func TestRejectsWhatIsNotATimestamp(t *testing.T) {
	var out Time
	for _, s := range []string{"2026-11-17 13:02:45", "2026-11-17", "2026-11-17T13:02:45+02:00"} {
		if err := out.Scan(s); err == nil {
			t.Errorf("Scan(%q) should fail", s)
		}
	}
	if _, err := (Time{}).Value(); err == nil {
		t.Error("a zero timestamp should not be stored")
	}
}
