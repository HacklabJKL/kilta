// Package timestamp is for instants: when something happened.
//
// Calendar days, like the day someone joined or the month a fee is for, are
// date.Date and have no time zone. A timestamp is a point in time, always
// stored in UTC as "2026-11-17T13:02:45Z" (RFC 3339, whole seconds), in a
// column whose name ends in _at.
package timestamp

import (
	"database/sql/driver"
	"fmt"
	"time"
)

// Layout is how timestamps are written in the database.
const Layout = "2006-01-02T15:04:05Z"

// Time is an instant, read from and written to the database in UTC.
type Time struct{ time.Time }

// Now is the current instant, to the second.
func Now() Time { return Time{time.Now().UTC().Truncate(time.Second)} }

// Value writes the instant in UTC.
func (t Time) Value() (driver.Value, error) {
	if t.IsZero() {
		return nil, fmt.Errorf("refusing to store a zero timestamp")
	}
	return t.UTC().Format(Layout), nil
}

// Scan reads an instant written by Value or by the schema's defaults.
func (t *Time) Scan(src any) error {
	switch v := src.(type) {
	case string:
		return t.parse(v)
	case []byte:
		return t.parse(string(v))
	case time.Time:
		t.Time = v.UTC()
		return nil
	}
	return fmt.Errorf("cannot read a timestamp from %T", src)
}

func (t *Time) parse(s string) error {
	parsed, err := time.Parse(Layout, s)
	if err != nil {
		return fmt.Errorf("not a timestamp: %q", s)
	}
	t.Time = parsed
	return nil
}
