package labdb

// Door access: members' credentials and capabilities, and the check a door
// makes. The rules themselves are in package access; this file reads and
// writes the rows.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/access"
	"github.com/HacklabJKL/kilta/internal/date"
)

var (
	// ErrNoMember means the member does not exist.
	ErrNoMember = errors.New("no such member")
	// ErrNotFound means the member has no such credential or capability.
	ErrNotFound = errors.New("not found")
	// ErrConflict means the change clashes with what is there: a credential
	// someone already holds, a capability the member already has.
	ErrConflict = errors.New("conflict")
)

// VersionConflictError means the member changed since the version the
// caller read, so nothing was changed.
type VersionConflictError struct{ Version int64 }

func (e *VersionConflictError) Error() string {
	return fmt.Sprintf("the member has changed since you read it (now version %d)", e.Version)
}

// memberWrite runs one change to one member in a transaction: the version
// check, the change, the version bump and the member_change row. change
// returns the detail to record and whether anything changed; when nothing
// did, the version is left alone and nothing is recorded.
func memberWrite(ctx context.Context, db *sql.DB, memberID int64, ch Change, action string,
	change func(q *Queries) (detail any, changed bool, err error)) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := New(tx)
	version, err := q.MemberVersion(ctx, memberID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoMember
	}
	if err != nil {
		return err
	}
	if ch.IfVersion != 0 && ch.IfVersion != version {
		return &VersionConflictError{Version: version}
	}
	detail, changed, err := change(q)
	if err != nil {
		return err
	}
	if !changed {
		return tx.Commit()
	}
	if _, err := q.BumpMemberVersion(ctx, memberID); err != nil {
		return err
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	if err := q.RecordMemberChange(ctx, RecordMemberChangeParams{
		Actor: ch.Actor, MemberID: memberID, Action: action, Detail: sql.NullString{String: string(b), Valid: true},
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// NewCredential is a credential to give a member, as someone typed or pasted
// it.
type NewCredential struct {
	Kind  string
	Value string
	// Empty for none; for an SSH key, the key's comment then serves.
	Label string
	// The kinds the lab takes (lab.Lab.CredentialKinds); any other is refused.
	Taken []string
}

// AddCredential gives a member a credential, as the board. Only a kind the
// lab takes is accepted (c.Taken). An SSH key is stored without its comment. A credential another member holds is refused,
// active or not; one the member had before and lost, or sent in and is
// waiting for approval, is made active.
//
// A credential grants nothing by itself. door.unlock comes with a plan that
// includes it, or is granted by hand (GrantCapability), so a member with a
// key but neither cannot get in.
func AddCredential(ctx context.Context, db *sql.DB, memberID int64, c NewCredential, ch Change) error {
	return addOrRequestCredential(ctx, db, memberID, c, ch, false)
}

// RequestCredential is a member sending in a credential of their own. It
// waits for the board (ApproveCredential) and opens nothing until then. The
// same rules as AddCredential hold, except that one the member already has
// active or waiting is refused, and one they lost waits for approval again.
func RequestCredential(ctx context.Context, db *sql.DB, memberID int64, c NewCredential, ch Change) error {
	return addOrRequestCredential(ctx, db, memberID, c, ch, true)
}

func addOrRequestCredential(ctx context.Context, db *sql.DB, memberID int64, c NewCredential, ch Change, request bool) error {
	value, comment, err := access.Credential(c.Kind, c.Value)
	if err != nil {
		return err
	}
	if err := access.Taken(c.Kind, c.Taken); err != nil {
		return err
	}
	label := c.Label
	if label == "" {
		label = comment
	}
	active, pending, action := int64(1), int64(0), "add_credential"
	if request {
		active, pending, action = 0, 1, "request_credential"
	}
	return memberWrite(ctx, db, memberID, ch, action, func(q *Queries) (any, bool, error) {
		detail := map[string]any{"kind": c.Kind, "value": value, "label": optional(label)}
		held, err := q.CredentialByValue(ctx, CredentialByValueParams{Kind: c.Kind, Value: value})
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if _, err := q.AddCredential(ctx, AddCredentialParams{
				MemberID: memberID, Kind: c.Kind, Value: value, Label: optional(label), Active: active, Pending: pending,
			}); err != nil {
				return nil, false, err
			}
		case err != nil:
			return nil, false, err
		case held.MemberID != memberID:
			return nil, false, &HeldError{MemberID: held.MemberID, Active: held.Active == 1}
		case held.Active == 1:
			return nil, false, fmt.Errorf("%w: the member already has this credential", ErrConflict)
		case held.Pending == 1 && request:
			return nil, false, fmt.Errorf("%w: this credential is already waiting for approval", ErrConflict)
		default:
			if label == "" {
				label = held.Label.String
			}
			if err := q.SetCredentialState(ctx, SetCredentialStateParams{
				Active: active, Pending: pending, Label: optional(label), ID: held.ID,
			}); err != nil {
				return nil, false, err
			}
			if held.Pending == 1 {
				detail["approved"] = held.ID
			} else {
				detail["reactivated"] = held.ID
			}
		}
		return detail, true, nil
	})
}

// HeldError means another member holds the credential. It is an ErrConflict;
// its message names the member, so only the board should see it.
type HeldError struct {
	MemberID int64
	Active   bool
}

func (e *HeldError) Error() string {
	state := ""
	if !e.Active {
		state = ", not active"
	}
	return fmt.Sprintf("%v: this credential belongs to member %d%s", ErrConflict, e.MemberID, state)
}

func (e *HeldError) Is(target error) bool { return target == ErrConflict }

// ApproveCredential makes a credential the member sent in active. One that
// is already active is left as it is; one that was not sent in is not found.
func ApproveCredential(ctx context.Context, db *sql.DB, memberID, credentialID int64, ch Change) error {
	return memberWrite(ctx, db, memberID, ch, "approve_credential", func(q *Queries) (any, bool, error) {
		c, err := credentialOf(ctx, q, memberID, credentialID)
		if err != nil {
			return nil, false, err
		}
		switch {
		case c.Active == 1:
			return nil, false, nil
		case c.Pending == 0:
			return nil, false, fmt.Errorf("%w: credential %d is not waiting for approval", ErrNotFound, credentialID)
		}
		if err := q.SetCredentialState(ctx, SetCredentialStateParams{Active: 1, Pending: 0, Label: c.Label, ID: c.ID}); err != nil {
			return nil, false, err
		}
		return credentialDetail(c), true, nil
	})
}

// WithdrawCredential removes a credential that is waiting for approval: the
// member takes it back, or the board turns it down. It never opened
// anything, so nothing is kept but the member's change log. One that is not
// waiting is not found.
func WithdrawCredential(ctx context.Context, db *sql.DB, memberID, credentialID int64, ch Change) error {
	return memberWrite(ctx, db, memberID, ch, "withdraw_credential", func(q *Queries) (any, bool, error) {
		c, err := credentialOf(ctx, q, memberID, credentialID)
		if err != nil {
			return nil, false, err
		}
		if c.Pending == 0 {
			return nil, false, fmt.Errorf("%w: credential %d is not waiting for approval", ErrNotFound, credentialID)
		}
		if err := q.DeletePendingCredential(ctx, c.ID); err != nil {
			return nil, false, err
		}
		return credentialDetail(c), true, nil
	})
}

// DeactivateCredential stops a credential working. It is kept, so the member
// change log can still name it and it can be made active again. Their
// capabilities stay: a member with no active credential cannot open the door
// anyway. One waiting for approval is removed, as WithdrawCredential does.
func DeactivateCredential(ctx context.Context, db *sql.DB, memberID, credentialID int64, ch Change) error {
	return memberWrite(ctx, db, memberID, ch, "deactivate_credential", func(q *Queries) (any, bool, error) {
		c, err := credentialOf(ctx, q, memberID, credentialID)
		if err != nil {
			return nil, false, err
		}
		if c.Pending == 1 {
			detail := credentialDetail(c)
			detail["withdrawn"] = true
			return detail, true, q.DeletePendingCredential(ctx, c.ID)
		}
		if c.Active == 0 {
			return nil, false, nil
		}
		if err := q.SetCredentialState(ctx, SetCredentialStateParams{Active: 0, Pending: 0, Label: c.Label, ID: c.ID}); err != nil {
			return nil, false, err
		}
		return credentialDetail(c), true, nil
	})
}

// credentialOf is one of a member's credentials.
func credentialOf(ctx context.Context, q *Queries, memberID, credentialID int64) (AccessToken, error) {
	creds, err := q.CredentialsOfMember(ctx, memberID)
	if err != nil {
		return AccessToken{}, err
	}
	for _, c := range creds {
		if c.ID == credentialID {
			return c, nil
		}
	}
	return AccessToken{}, fmt.Errorf("%w: member %d has no credential %d", ErrNotFound, memberID, credentialID)
}

func credentialDetail(c AccessToken) map[string]any {
	return map[string]any{"id": c.ID, "kind": c.Kind, "value": c.Value, "label": c.Label.String}
}

// GrantCapability gives a member a capability from day on. A member who
// already holds it, or holds it from a later day, is refused: revoke first.
func GrantCapability(ctx context.Context, db *sql.DB, memberID int64, capability string, on date.Date, ch Change) error {
	if err := access.Capability(capability); err != nil {
		return err
	}
	return memberWrite(ctx, db, memberID, ch, "grant_capability", func(q *Queries) (any, bool, error) {
		granted, err := grantIfMissing(ctx, q, memberID, capability, on)
		if err != nil {
			return nil, false, err
		}
		if !granted {
			return nil, false, fmt.Errorf("%w: the member already has %s", ErrConflict, capability)
		}
		return map[string]any{"capability": capability, "grantedOn": on}, true, nil
	})
}

// RevokeCapability ends a member's capability from day on: it is no longer
// in force that day. The grant is kept, with the day it was revoked. A grant
// that would only have started after on is revoked from the day it starts,
// so it is never in force.
func RevokeCapability(ctx context.Context, db *sql.DB, memberID int64, capability string, on date.Date, ch Change) error {
	return memberWrite(ctx, db, memberID, ch, "revoke_capability", func(q *Queries) (any, bool, error) {
		grants, err := q.CapabilitiesOfMember(ctx, memberID)
		if err != nil {
			return nil, false, err
		}
		revoked := false
		for _, g := range grants {
			if g.Capability != capability || !grant(g).Open(on) {
				continue
			}
			from := max(on, g.GrantedOn)
			if err := q.RevokeCapability(ctx, RevokeCapabilityParams{RevokedOn: &from, ID: g.ID}); err != nil {
				return nil, false, err
			}
			revoked = true
		}
		if !revoked {
			return nil, false, fmt.Errorf("%w: the member does not have %s", ErrNotFound, capability)
		}
		return map[string]any{"capability": capability, "revokedOn": on}, true, nil
	})
}

// grantIfMissing grants a capability from day on unless the member already
// holds it on or after that day. It reports whether it granted it.
func grantIfMissing(ctx context.Context, q *Queries, memberID int64, capability string, on date.Date) (bool, error) {
	grants, err := q.CapabilitiesOfMember(ctx, memberID)
	if err != nil {
		return false, err
	}
	for _, g := range grants {
		if g.Capability == capability && grant(g).Open(on) {
			return false, nil
		}
	}
	_, err = q.GrantCapability(ctx, GrantCapabilityParams{MemberID: memberID, Capability: capability, GrantedOn: on})
	return err == nil, err
}

// CheckAccess decides whether a credential may use a capability on day d.
// The value must already be in its stored form (access.Credential).
func CheckAccess(ctx context.Context, q *Queries, kind, value, capability string, d date.Date) (access.Decision, error) {
	held, err := q.CredentialByValue(ctx, CredentialByValueParams{Kind: kind, Value: value})
	if errors.Is(err, sql.ErrNoRows) || (err == nil && held.Active == 0) {
		return access.Check(nil, capability, d), nil
	}
	if err != nil {
		return access.Decision{}, err
	}
	intervals, err := Intervals(ctx, q, held.MemberID)
	if err != nil {
		return access.Decision{}, err
	}
	rows, err := MemberGrants(ctx, q, held.MemberID)
	if err != nil {
		return access.Decision{}, err
	}
	grants := make([]access.Grant, len(rows))
	for i, g := range rows {
		grants[i] = g.Grant
	}
	return access.Check(&access.Holder{MemberID: held.MemberID, Intervals: intervals, Grants: grants}, capability, d), nil
}

// MemberGrant is a capability a member holds: granted by hand (ID is the
// grant's), or with a plan they subscribe to (Plan names it, ID is zero),
// for as long as the subscription runs.
type MemberGrant struct {
	access.Grant
	ID   int64
	Plan string
}

// MemberGrants is every capability a member holds or has held, by hand and
// through their plans: grants by hand first.
func MemberGrants(ctx context.Context, q *Queries, memberID int64) ([]MemberGrant, error) {
	rows, err := q.CapabilitiesOfMember(ctx, memberID)
	if err != nil {
		return nil, err
	}
	plans, err := q.PlanGrantsOfMember(ctx, memberID)
	if err != nil {
		return nil, err
	}
	out := make([]MemberGrant, 0, len(rows)+len(plans))
	for _, g := range rows {
		out = append(out, MemberGrant{Grant: grant(g), ID: g.ID})
	}
	for _, p := range plans {
		var until *date.Date
		if p.EndsOn != nil {
			until = ptr(date.DaysAfter(*p.EndsOn, 1))
		}
		out = append(out, MemberGrant{
			Grant: access.Grant{Capability: p.Capability, GrantedOn: p.StartsOn, RevokedOn: until},
			Plan:  p.PlanName,
		})
	}
	return out, nil
}

func grant(g MemberCapability) access.Grant {
	return access.Grant{Capability: g.Capability, GrantedOn: g.GrantedOn, RevokedOn: g.RevokedOn}
}
