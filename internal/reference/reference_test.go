package reference

import "testing"

// The values hacklab-jasenrekisteri (src/member/member.py) produces. Members'
// standing orders depend on these staying the same, so this is the contract.
var knownGood = map[int64]string{
	1:     "RF20100010",
	2:     "RF57100023",
	7:     "RF27100078",
	42:    "RF78100421",
	99:    "RF46100997",
	100:   "RF94101006",
	123:   "RF11101239",
	250:   "RF11102500",
	999:   "RF04109998",
	1000:  "RF47110000",
	12345: "RF60223450",
}

func TestMatchesTheOldRegistryExactly(t *testing.T) {
	for id, want := range knownGood {
		if got := ForMember(id); got != want {
			t.Errorf("ForMember(%d) = %s, want %s", id, got, want)
		}
	}
}

func TestGeneratedReferencesAreValidAndUnique(t *testing.T) {
	seen := map[string]bool{}
	for id := range int64(5000) {
		ref := ForMember(id)
		if !Valid(ref) {
			t.Fatalf("member %d: %s is not valid", id, ref)
		}
		if seen[ref] {
			t.Fatalf("duplicate reference %s at id %d", ref, id)
		}
		seen[ref] = true
	}
}

func TestInvoiceReferencesNeverCollideWithMemberReferences(t *testing.T) {
	members := map[string]bool{}
	for id := range int64(100_000) {
		members[ForMember(id)] = true
	}
	for _, id := range []int64{1, 2, 42, 99_999, 12_345_678, 99_999_999} {
		ref := ForInvoice(id)
		if !Valid(ref) {
			t.Errorf("invoice %d: %s is not valid", id, ref)
		}
		if members[ref] {
			t.Errorf("invoice %d has a member's reference %s", id, ref)
		}
		if len(ref) != 14 { // RF + 2 check digits + 10 digits
			t.Errorf("invoice %d: %s is not ten digits long", id, ref)
		}
	}
}

func TestNormaliseCopesWithBankFormatting(t *testing.T) {
	want := ForMember(42)
	for _, in := range []string{"RF78 1004 21", "rf78100421", "  RF78100421  "} {
		if got := Normalise(in); got != want {
			t.Errorf("Normalise(%q) = %s", in, got)
		}
	}
	cases := map[string]string{"00000000000000001234": "1234", "1234": "1234", "0": "0", "0000": "0"}
	for in, want := range cases {
		if got := Normalise(in); got != want {
			t.Errorf("Normalise(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestCorruptedCheckDigitsAreRejected(t *testing.T) {
	if !Valid("RF20100010") {
		t.Error("member 1's reference should be valid")
	}
	for _, in := range []string{"RF21100010", "not a reference"} {
		if Valid(in) {
			t.Errorf("Valid(%q) should be false", in)
		}
	}
}

func TestShortReferencesDoNotMatchLongerOnes(t *testing.T) {
	// The old matcher used `member.ref in payment.ref`, so 1234 matched 50012345.
	if Normalise("1234") == Normalise("50012345") {
		t.Error("normalised references collide")
	}
}

func TestValidAnyTakesRFAndDomesticReferences(t *testing.T) {
	for ref, want := range map[string]bool{
		ForMember(42): true,
		"0000 01232":  true, // domestic, as a bank pads it
		"45670":       true,
		"1233":        false, // wrong check digit
		"123":         false, // too short to be a reference
		"RF00123":     false,
		"12a4":        false,
		"":            false,
	} {
		if got := ValidAny(ref); got != want {
			t.Errorf("ValidAny(%q) = %v, want %v", ref, got, want)
		}
	}
}
