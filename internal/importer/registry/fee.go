package registry

import (
	"slices"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/money"
)

// FeeClass is what a member's current fee pays for. Hacklab Jyväskylä's fees
// are a basic membership, 5 € discounted or 10 € regular, plus 10 € a month
// for those with door access. So 15 and 20 € include the door, and any other
// fee is one the board has to look at.
type FeeClass string

const (
	BasicDiscounted FeeClass = "basic-discounted" // 5 €
	BasicRegular    FeeClass = "basic-regular"    // 10 €
	DoorDiscounted  FeeClass = "door-discounted"  // 15 €: 5 € basic + door
	DoorRegular     FeeClass = "door-regular"     // 20 €: 10 € basic + door
	// Any other fee, or one the file says will change: no door access is
	// granted, and the board decides.
	Unclassified FeeClass = "unclassified"
)

// DoorFee is what door access costs a month, on top of the basic membership.
const DoorFee = money.Cents(1000)

// ClassOf classifies a monthly fee.
func ClassOf(fee money.Cents) FeeClass {
	switch fee {
	case 500:
		return BasicDiscounted
	case 1000:
		return BasicRegular
	case 1500:
		return DoorDiscounted
	case 2000:
		return DoorRegular
	}
	return Unclassified
}

// Door reports whether the class includes door access.
func (c FeeClass) Door() bool { return c == DoorDiscounted || c == DoorRegular }

// FeePart is what a recurring charge from the fee is for.
type FeePart string

const (
	Basic      FeePart = "basic" // the membership itself, or a fee not split
	DoorAccess FeePart = "door"
)

// FeeCharge is one recurring charge the current fee becomes.
type FeeCharge struct {
	Part   FeePart
	Amount money.Cents
}

// split is the recurring charges a fee becomes: a fee with door access is
// the basic membership and the door as two charges, so the board can end
// the door on its own; any other fee stays one charge.
func split(fee money.Cents, class FeeClass) []FeeCharge {
	if class.Door() {
		return []FeeCharge{{Part: Basic, Amount: fee - DoorFee}, {Part: DoorAccess, Amount: DoorFee}}
	}
	return []FeeCharge{{Part: Basic, Amount: fee}}
}

// feeAt is the fee on day d as the registry would read it that day, when a
// fee without a date is dated d.
func feeAt(fees []Fee, d date.Date) money.Cents {
	then := slices.Clone(fees)
	for i := range then {
		if !then[i].Dated {
			then[i].Until = d
		}
	}
	slices.SortStableFunc(then, func(a, b Fee) int { return strings.Compare(string(a.Until), string(b.Until)) })
	fee, _ := FeeOn(then, d)
	return fee
}

// laterChange is the first day after today on which the file's fee line
// makes the fee something else, and what it becomes; zero if it never does.
// In "20,15 2027-01-01" the 15 is a discount until the new year, and the
// 20 comes back after it.
func laterChange(fees []Fee, today date.Date) (date.Date, money.Cents) {
	now := feeAt(fees, today)
	for _, f := range fees {
		// A dated fee still applies on its own date, as the registry reads
		// it; what follows takes over the day after.
		if after := date.DaysAfter(f.Until, 1); f.Dated && after > today {
			if then := feeAt(fees, after); then != now {
				return after, then
			}
		}
	}
	return "", 0
}

// doorSince is when the member started paying for the door, as far as the
// file shows: the first of the charges at the current fee that run back
// from the last one. With no such charge, from when the fee applies.
func doorSince(entries []Entry, fee money.Cents, feeFrom date.Period) date.Date {
	since := feeFrom
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Kind != Charge {
			continue
		}
		if -e.Amount != fee {
			break
		}
		since = e.Date
	}
	return since
}
