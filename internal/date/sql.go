package date

import (
	"database/sql/driver"
	"fmt"
	"time"
)

// Value writes a date to the database, refusing anything that is not a real
// "YYYY-MM-DD", so a malformed date is an error here rather than a row that
// quietly sorts wrong.
func (d Date) Value() (driver.Value, error) {
	if _, err := Parse(string(d)); err != nil {
		return nil, err
	}
	return string(d), nil
}

// Scan reads a date from the database.
func (d *Date) Scan(src any) error {
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	case time.Time: // a driver that parsed it already
		s = v.Format(layout)
	default:
		return fmt.Errorf("cannot read a date from %T", src)
	}
	parsed, err := Parse(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}
