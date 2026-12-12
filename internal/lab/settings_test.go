package lab_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/HacklabJKL/kilta/internal/lab"
)

func TestSettingsAreCheckedAndRecorded(t *testing.T) {
	ctx := context.Background()
	reg, err := lab.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	if _, err := reg.Create(ctx, lab.New{Slug: "jyvaskyla", Name: "Hacklab Jyväskylä", Hosts: []string{"jkl.example.test"}}); err != nil {
		t.Fatal(err)
	}
	load := func() *lab.Lab {
		t.Helper()
		l, err := reg.BySlug(ctx, "jyvaskyla")
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	refused := func(err error, code string) {
		t.Helper()
		var se *lab.SettingError
		if !errors.As(err, &se) || se.Code != code || !errors.Is(err, lab.ErrSetting) {
			t.Errorf("want %s refused, got %v", code, err)
		}
	}

	l := load()
	if got := l.CredentialKinds(); len(got) != 4 {
		t.Errorf("a lab takes every kind until told otherwise: %v", got)
	}
	refused(l.SetGeneral(ctx, "a", lab.General{Name: " ", Language: "fi", TimeZone: "Europe/Helsinki"}), "name")
	refused(l.SetGeneral(ctx, "a", lab.General{Name: "X", Language: "sv", TimeZone: "Europe/Helsinki"}), "language")
	refused(l.SetGeneral(ctx, "a", lab.General{Name: "X", Language: "fi", TimeZone: "Mars/Olympus"}), "time_zone")
	refused(l.SetCredentialKinds(ctx, "a", []string{"pin"}), "kind")
	refused(l.SetRoles(ctx, "a", lab.Roles{Board: []string{`"board"`}}), "role")
	refused(l.SetDirectoryPolicy(ctx, "a", lab.DirectoryPolicy{
		MemberGroups: []string{"/members"}, BoardGroups: []string{"/members"}, InviteLifespan: time.Hour,
	}), "groups")
	refused(l.SetDirectoryPolicy(ctx, "a", lab.DirectoryPolicy{InviteLifespan: time.Second}), "lifespan")
	if changes, _ := l.SettingChanges(ctx, 10); len(changes) != 0 {
		t.Fatalf("refused settings were recorded: %+v", changes)
	}

	if err := l.SetGeneral(ctx, "Hilla", lab.General{Name: "Hacklab JKL", Language: "en", TimeZone: "Europe/Helsinki"}); err != nil {
		t.Fatal(err)
	}
	// Kinds are kept in their usual order, once each.
	if err := l.SetCredentialKinds(ctx, "Hilla", []string{"nfc", "ssh", "nfc"}); err != nil {
		t.Fatal(err)
	}
	if err := l.SetRoles(ctx, "Kim", lab.Roles{Board: []string{"board", "hallitus"}, APIClients: []string{"kilta-cli"}, Door: nil}); err != nil {
		t.Fatal(err)
	}
	l = load()
	if l.Name != "Hacklab JKL" || l.DefaultLanguage != "en" || l.Lab.CredentialKinds != "ssh nfc" ||
		l.BoardRoles != "board hallitus" || l.ApiClients != "kilta-cli" || l.DoorRoles != "" {
		t.Errorf("after the changes: %+v", l.Lab)
	}
	// Saving what is already there records nothing.
	if err := l.SetCredentialKinds(ctx, "Hilla", []string{"ssh", "nfc"}); err != nil {
		t.Fatal(err)
	}
	changes, err := l.SettingChanges(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range changes {
		got = append(got, c.Actor+" "+c.Setting+": "+c.OldValue+" → "+c.NewValue)
	}
	want := []string{
		"Kim door_roles: door → ",
		"Kim api_clients:  → kilta-cli",
		"Kim board_roles: board → board hallitus",
		"Hilla credential_kinds: ssh nfc phone mxid → ssh nfc",
		"Hilla default_language: fi → en",
		"Hilla name: Hacklab Jyväskylä → Hacklab JKL",
	}
	if len(got) != len(want) {
		t.Fatalf("changes = %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("change %d = %q, want %q", i, got[i], want[i])
		}
	}
}
