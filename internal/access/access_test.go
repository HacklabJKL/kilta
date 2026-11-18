package access

import (
	"errors"
	"testing"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/membership"
)

const key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBi5ZHnJ1MXb6xBjJsYSu5CsIK9hW/uIo3Wz0Yb2cRfV"

func TestCredentialNormalisesSSHKeysAndKeepsTheComment(t *testing.T) {
	value, comment, err := Credential("ssh", "  "+key+" someone@laptop  work\n")
	if err != nil || value != key || comment != "someone@laptop work" {
		t.Errorf("Credential = %q, %q, %v", value, comment, err)
	}
	value, comment, err = Credential("nfc", " 04A2B3C4 ")
	if err != nil || value != "04A2B3C4" || comment != "" {
		t.Errorf("nfc: %q, %q, %v", value, comment, err)
	}
}

func TestCredentialRefusesWhatItCannotUse(t *testing.T) {
	for _, c := range []struct{ kind, value string }{
		{"pin", "1234"},
		{"", "x"},
		{"nfc", "   "},
		{"ssh", "ssh-ed25519 not-a-key"},
		{"ssh", "hello"},
	} {
		if _, _, err := Credential(c.kind, c.value); !errors.Is(err, ErrInvalid) {
			t.Errorf("Credential(%q, %q) = %v, want ErrInvalid", c.kind, c.value, err)
		}
	}
}

func TestCapabilityNames(t *testing.T) {
	for _, ok := range []string{"door.unlock", "workshop.laser", "storage", "door.after_hours"} {
		if err := Capability(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Door.Unlock", "door..unlock", ".door", "door.", "door unlock", "1door"} {
		if err := Capability(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestAGrantIsInForceUntilTheDayItIsRevoked(t *testing.T) {
	revoked := date.Must("2026-12-01")
	g := Grant{Capability: DoorUnlock, GrantedOn: "2026-11-01", RevokedOn: &revoked}
	for d, want := range map[date.Date]bool{
		"2026-10-31": false, "2026-11-01": true, "2026-11-30": true, "2026-12-01": false,
	} {
		if got := g.InForce(d); got != want {
			t.Errorf("InForce(%s) = %v, want %v", d, got, want)
		}
	}
	if !g.Open("2026-11-30") || g.Open("2026-12-01") {
		t.Error("a grant revoked from a later day is still open; one revoked already is not")
	}
}

func TestCheck(t *testing.T) {
	today := date.Must("2026-11-18")
	ended := date.Must("2026-11-17")
	endsLater := date.Must("2026-11-30")
	revokedToday := today
	member := []membership.Interval{{StartedOn: "2025-01-01"}}
	door := []Grant{{Capability: DoorUnlock, GrantedOn: "2025-01-01"}}

	cases := []struct {
		name   string
		holder *Holder
		cap    string
		want   Decision
	}{
		{"unknown credential", nil, DoorUnlock, Decision{Reason: UnknownToken}},
		{"a member with the capability", &Holder{MemberID: 7, Intervals: member, Grants: door}, DoorUnlock,
			Decision{Allowed: true, MemberID: 7, Reason: OK}},
		{"another capability", &Holder{MemberID: 7, Intervals: member, Grants: door}, "workshop.laser",
			Decision{MemberID: 7, Reason: CapabilityNotGranted}},
		{"never a member", &Holder{MemberID: 7, Grants: door}, DoorUnlock,
			Decision{MemberID: 7, Reason: MembershipNotActive}},
		{"membership ended yesterday", &Holder{MemberID: 7, Intervals: []membership.Interval{
			{StartedOn: "2025-01-01", EndedOn: &ended, Reason: "resigned"}}, Grants: door}, DoorUnlock,
			Decision{MemberID: 7, Reason: MembershipNotActive}},
		{"membership ends at the end of the month", &Holder{MemberID: 7, Intervals: []membership.Interval{
			{StartedOn: "2025-01-01", EndedOn: &endsLater}}, Grants: door}, DoorUnlock,
			Decision{Allowed: true, MemberID: 7, Reason: OK}},
		{"membership starts next month", &Holder{MemberID: 7, Intervals: []membership.Interval{
			{StartedOn: "2026-12-01"}}, Grants: door}, DoorUnlock,
			Decision{MemberID: 7, Reason: MembershipNotActive}},
		{"revoked today", &Holder{MemberID: 7, Intervals: member, Grants: []Grant{
			{Capability: DoorUnlock, GrantedOn: "2025-01-01", RevokedOn: &revokedToday}}}, DoorUnlock,
			Decision{MemberID: 7, Reason: CapabilityNotGranted}},
		{"granted from tomorrow", &Holder{MemberID: 7, Intervals: member, Grants: []Grant{
			{Capability: DoorUnlock, GrantedOn: "2026-11-19"}}}, DoorUnlock,
			Decision{MemberID: 7, Reason: CapabilityNotGranted}},
		{"revoked once, granted again", &Holder{MemberID: 7, Intervals: member, Grants: []Grant{
			{Capability: DoorUnlock, GrantedOn: "2025-01-01", RevokedOn: &ended},
			{Capability: DoorUnlock, GrantedOn: today}}}, DoorUnlock,
			Decision{Allowed: true, MemberID: 7, Reason: OK}},
	}
	for _, c := range cases {
		if got := Check(c.holder, c.cap, today); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
