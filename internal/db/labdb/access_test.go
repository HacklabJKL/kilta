package labdb_test

import (
	"context"
	"errors"
	"testing"

	"github.com/HacklabJKL/kilta/internal/access"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
)

const sshKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBi5ZHnJ1MXb6xBjJsYSu5CsIK9hW/uIo3Wz0Yb2cRfV"

func TestCredentialsAndTheDoor(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	q := labdb.New(conn)
	joined := date.Must("2026-01-15")
	alice, err := labdb.AddMember(ctx, conn, labdb.NewMember{FirstNames: "Alice", JoinedOn: &joined})
	if err != nil {
		t.Fatal(err)
	}
	bob, err := labdb.AddMember(ctx, conn, labdb.NewMember{FirstNames: "Bob", JoinedOn: &joined})
	if err != nil {
		t.Fatal(err)
	}
	today := date.Must("2026-11-18")
	ch := labdb.Change{Actor: "test"}
	check := func(value string) access.Decision {
		t.Helper()
		d, err := labdb.CheckAccess(ctx, q, "ssh", value, access.DoorUnlock, today)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}

	if d := check(sshKey); d.Reason != access.UnknownToken {
		t.Errorf("before adding: %+v", d)
	}

	// Adding a key keeps its comment as the label, and grants nothing: the
	// door stays shut until the board grants door.unlock.
	if err := labdb.AddCredential(ctx, conn, alice, labdb.NewCredential{Kind: "ssh", Value: sshKey + " alice@laptop"}, ch); err != nil {
		t.Fatal(err)
	}
	creds, _ := q.CredentialsOfMember(ctx, alice)
	if len(creds) != 1 || creds[0].Value != sshKey || creds[0].Label.String != "alice@laptop" || creds[0].Active != 1 {
		t.Fatalf("credentials = %+v", creds)
	}
	if caps, _ := q.CapabilitiesOfMember(ctx, alice); len(caps) != 0 {
		t.Fatalf("adding a credential granted %+v", caps)
	}
	if d := check(sshKey); d.Allowed || d.Reason != access.CapabilityNotGranted || d.MemberID != alice {
		t.Errorf("a key without door.unlock: %+v", d)
	}
	if err := labdb.GrantCapability(ctx, conn, alice, access.DoorUnlock, today, ch); err != nil {
		t.Fatal(err)
	}
	caps, _ := q.CapabilitiesOfMember(ctx, alice)
	if len(caps) != 1 || caps[0].Capability != access.DoorUnlock || caps[0].GrantedOn != today {
		t.Fatalf("capabilities = %+v", caps)
	}
	if d := check(sshKey); !d.Allowed || d.MemberID != alice {
		t.Errorf("after granting door.unlock: %+v", d)
	}

	// The same key again, by Alice or by Bob, is refused.
	for _, who := range []int64{alice, bob} {
		err := labdb.AddCredential(ctx, conn, who, labdb.NewCredential{Kind: "ssh", Value: sshKey + " other comment"}, ch)
		if !errors.Is(err, labdb.ErrConflict) {
			t.Errorf("member %d adding a held key: %v", who, err)
		}
	}
	if err := labdb.AddCredential(ctx, conn, alice, labdb.NewCredential{Kind: "pin", Value: "1234"}, ch); !errors.Is(err, access.ErrInvalid) {
		t.Errorf("an unknown kind: %v", err)
	}

	if err := labdb.AddCredential(ctx, conn, alice, labdb.NewCredential{Kind: "nfc", Value: "04A2B3C4", Label: "tag"}, ch); err != nil {
		t.Fatal(err)
	}

	// Deactivating keeps the row and stops the door.
	if err := labdb.DeactivateCredential(ctx, conn, alice, creds[0].ID, ch); err != nil {
		t.Fatal(err)
	}
	if d := check(sshKey); d.Allowed || d.Reason != access.UnknownToken {
		t.Errorf("after deactivating: %+v", d)
	}
	if err := labdb.DeactivateCredential(ctx, conn, bob, creds[0].ID, ch); !errors.Is(err, labdb.ErrNotFound) {
		t.Errorf("deactivating someone else's credential: %v", err)
	}
	err = labdb.AddCredential(ctx, conn, bob, labdb.NewCredential{Kind: "ssh", Value: sshKey}, ch)
	if !errors.Is(err, labdb.ErrConflict) {
		t.Errorf("Bob adding Alice's deactivated key: %v", err)
	}
	// Alice adding it again makes it active again, keeping its label.
	if err := labdb.AddCredential(ctx, conn, alice, labdb.NewCredential{Kind: "ssh", Value: sshKey}, ch); err != nil {
		t.Fatal(err)
	}
	creds, _ = q.CredentialsOfMember(ctx, alice)
	if len(creds) != 2 || creds[0].Active != 1 || creds[0].Label.String != "alice@laptop" {
		t.Errorf("after adding again: %+v", creds)
	}

	// Revoking from tomorrow leaves today alone; from today, stops it.
	tomorrow := date.DaysAfter(today, 1)
	if err := labdb.RevokeCapability(ctx, conn, alice, access.DoorUnlock, tomorrow, ch); err != nil {
		t.Fatal(err)
	}
	if d := check(sshKey); !d.Allowed {
		t.Errorf("revoked from tomorrow: %+v", d)
	}
	if err := labdb.RevokeCapability(ctx, conn, alice, access.DoorUnlock, today, ch); err != nil {
		t.Fatal(err)
	}
	if d := check(sshKey); d.Allowed || d.Reason != access.CapabilityNotGranted {
		t.Errorf("revoked today: %+v", d)
	}
	if err := labdb.RevokeCapability(ctx, conn, alice, access.DoorUnlock, today, ch); !errors.Is(err, labdb.ErrNotFound) {
		t.Errorf("revoking twice: %v", err)
	}
	caps, _ = q.CapabilitiesOfMember(ctx, alice)
	if len(caps) != 1 || caps[0].RevokedOn == nil || *caps[0].RevokedOn != today {
		t.Errorf("revocation is kept as a date, never a deletion: %+v", caps)
	}

	// Granting it again from today.
	if err := labdb.GrantCapability(ctx, conn, alice, access.DoorUnlock, today, ch); err != nil {
		t.Fatal(err)
	}
	if err := labdb.GrantCapability(ctx, conn, alice, access.DoorUnlock, today, ch); !errors.Is(err, labdb.ErrConflict) {
		t.Errorf("granting twice: %v", err)
	}
	if err := labdb.GrantCapability(ctx, conn, alice, "Door Unlock", today, ch); !errors.Is(err, access.ErrInvalid) {
		t.Errorf("a bad capability name: %v", err)
	}
	if d := check(sshKey); !d.Allowed {
		t.Errorf("granted again: %+v", d)
	}

	// Every change raised the version and is in the log.
	var version, changes int64
	conn.QueryRow("SELECT version FROM member WHERE id = ?", alice).Scan(&version)
	conn.QueryRow("SELECT count(*) FROM member_change WHERE member_id = ? AND actor = 'test'", alice).Scan(&changes)
	if version != 1+changes || changes != 8 {
		t.Errorf("version %d, %d changes; want 9 and 8", version, changes)
	}

	// A write on a stale version changes nothing.
	err = labdb.GrantCapability(ctx, conn, alice, "workshop.laser", today, labdb.Change{Actor: "test", IfVersion: 2})
	var stale *labdb.VersionConflictError
	if !errors.As(err, &stale) || stale.Version != version {
		t.Errorf("stale write: %v", err)
	}
	if err := labdb.GrantCapability(ctx, conn, 999, access.DoorUnlock, today, ch); !errors.Is(err, labdb.ErrNoMember) {
		t.Errorf("no such member: %v", err)
	}
}

func TestTheDoorAsksAboutMembershipOnTheDay(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	q := labdb.New(conn)
	applicant, err := labdb.AddMember(ctx, conn, labdb.NewMember{FirstNames: "Hakija"})
	if err != nil {
		t.Fatal(err)
	}
	today := date.Must("2026-11-18")
	if err := labdb.AddCredential(ctx, conn, applicant, labdb.NewCredential{Kind: "phone", Value: "+358401234567"}, labdb.Change{Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	d, err := labdb.CheckAccess(ctx, q, "phone", "+358401234567", access.DoorUnlock, today)
	if err != nil || d.Allowed || d.Reason != access.MembershipNotActive || d.MemberID != applicant {
		t.Errorf("an applicant: %+v %v", d, err)
	}
}
