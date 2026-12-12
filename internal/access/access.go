// Package access decides whether a credential may do something: whether a
// key, tag or phone number opens the door today.
//
// The door asks about a capability ("door.unlock"), not a membership tier, so
// a lab that wants a third kind of access adds a capability rather than code.
// A member gets in when the credential is theirs and active, they are a member
// on the day, and the capability is in force that day. Debt does not matter:
// members in debt are let in. That is current policy, not an oversight.
//
// No I/O here: package labdb reads the rows and asks this package.
package access

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/sshkey"
)

// DoorUnlock is the capability a door asks about.
const DoorUnlock = "door.unlock"

// Kinds are the kinds of credential Kilta accepts. The database does not
// check them (a CHECK in SQLite cannot be changed without rebuilding the
// table), so this list is the rule.
var Kinds = []string{"ssh", "nfc", "phone", "mxid"}

// ErrInvalid means a credential or capability was not acceptable as given.
var ErrInvalid = errors.New("invalid")

// ErrKindNotTaken means the lab's door does not take that kind of
// credential. It is also an ErrInvalid.
var ErrKindNotTaken = errors.New("kind not taken")

// Taken checks that kind is one of the kinds a lab takes, as its settings
// list them. Each lab picks its own from Kinds.
func Taken(kind string, taken []string) error {
	if !slices.Contains(taken, kind) {
		return fmt.Errorf("%w: %w: this lab does not take %s credentials", ErrInvalid, ErrKindNotTaken, kind)
	}
	return nil
}

// Credential reads a credential as someone gave it. An SSH key is stored as
// "<type> <base64>", so the same key compares equal however it was pasted;
// its comment (usually user@host) is returned so it can serve as a label.
// Other kinds are stored as given, without surrounding space.
func Credential(kind, raw string) (value, comment string, err error) {
	if !slices.Contains(Kinds, kind) {
		return "", "", fmt.Errorf("%w: kind must be one of %s", ErrInvalid, strings.Join(Kinds, ", "))
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", fmt.Errorf("%w: value is required", ErrInvalid)
	}
	if kind != "ssh" {
		return raw, "", nil
	}
	key, ok := sshkey.Normalise(raw)
	if !ok {
		return "", "", fmt.Errorf("%w: value is not an SSH public key", ErrInvalid)
	}
	return key, strings.Join(strings.Fields(raw)[2:], " "), nil
}

var capabilityRE = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)*$`)

// Capability checks a capability's name: lower-case words joined by dots,
// like "door.unlock" or "workshop.laser".
func Capability(name string) error {
	if len(name) > 64 || !capabilityRE.MatchString(name) {
		return fmt.Errorf("%w: capability %q: use lower-case words joined by dots, like %s", ErrInvalid, name, DoorUnlock)
	}
	return nil
}

// Grant is one grant of a capability. It is in force from GrantedOn up to
// the day before RevokedOn.
type Grant struct {
	Capability string
	GrantedOn  date.Date
	RevokedOn  *date.Date
}

// InForce reports whether the grant is in force on day d.
func (g Grant) InForce(d date.Date) bool {
	return g.GrantedOn <= d && (g.RevokedOn == nil || d < *g.RevokedOn)
}

// Open reports whether the grant has not been revoked, or is revoked only
// from a day after d: revoking it on d would still change something.
func (g Grant) Open(d date.Date) bool {
	return g.RevokedOn == nil || *g.RevokedOn > d
}

// Reason says why a check came out as it did. The door only needs Allowed;
// the reason is for whoever reads its log.
type Reason string

const (
	OK Reason = "ok"
	// No active credential with that kind and value.
	UnknownToken Reason = "unknown_token"
	// The credential's holder is not a member on the day.
	MembershipNotActive Reason = "membership_not_active"
	// The holder is a member but does not have the capability on the day.
	CapabilityNotGranted Reason = "capability_not_granted"
)

// Holder is the member an active credential belongs to.
type Holder struct {
	MemberID  int64
	Intervals []membership.Interval
	Grants    []Grant
}

// Decision is the answer to a check.
type Decision struct {
	Allowed  bool
	MemberID int64 // zero for an unknown credential
	Reason   Reason
}

// Check decides whether the holder of a credential may use capability on day
// d. A nil holder means no active credential matched.
func Check(h *Holder, capability string, d date.Date) Decision {
	if h == nil {
		return Decision{Reason: UnknownToken}
	}
	if !memberOn(h.Intervals, d) {
		return Decision{MemberID: h.MemberID, Reason: MembershipNotActive}
	}
	for _, g := range h.Grants {
		if g.Capability == capability && g.InForce(d) {
			return Decision{Allowed: true, MemberID: h.MemberID, Reason: OK}
		}
	}
	return Decision{MemberID: h.MemberID, Reason: CapabilityNotGranted}
}

func memberOn(intervals []membership.Interval, d date.Date) bool {
	for _, iv := range intervals {
		if iv.Contains(d) {
			return true
		}
	}
	return false
}
