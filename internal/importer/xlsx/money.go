package xlsx

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/money"
)

// Spreadsheet cells hold binary floating point numbers, and the exports
// leak that in two ways that must not be confused:
//
//   - float noise: Holvi writes -601.9299999999999 for -601.93, a whole
//     number of cents a hair away from where it should be. Rounding it
//     recovers exactly what was meant.
//   - real fractions: Epassi's commission is a percentage, 5.751665, finer
//     than a cent by nature. Rounding it is a decision, so the caller must
//     ask for it.
//
// Anything else that is not a whole number of cents, such as 10.006, is
// refused rather than rounded into looking reasonable.

// noise is how far from a whole cent a value may be and still count as
// floating point noise, in cents. Doubles carry about 15 significant digits,
// so noise on any realistic amount is far below this.
const noise = 1e-6

// ErrFraction means an amount is finer than a cent and not by float noise.
var ErrFraction = errors.New("not a whole number of cents")

// Money reads an amount as a spreadsheet stores it: 20, 20.5, -601.9299999999999,
// "999,99 ", "1 234,56 €". With fraction, an amount finer than a cent is
// rounded to the nearest cent; without, it is an error.
func Money(raw string, fraction bool) (money.Cents, error) {
	s := strings.NewReplacer(" ", "", " ", "", " ", "", "€", "", "−", "-").Replace(strings.TrimSpace(raw))
	if strings.Count(s, ",") == 1 && !strings.Contains(s, ".") {
		s = strings.Replace(s, ",", ".", 1)
	}
	if s == "" {
		return 0, errors.New("no amount")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e12 {
		return 0, fmt.Errorf("not an amount: %q", raw)
	}
	cents := v * 100
	rounded := math.Round(cents)
	if !fraction && math.Abs(cents-rounded) > noise {
		return 0, fmt.Errorf("%w: %q", ErrFraction, raw)
	}
	return money.Cents(rounded), nil
}
