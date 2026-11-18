package main

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/keycloak/keycloaktest"
	"github.com/HacklabJKL/kilta/internal/lab"
)

func TestSettingUpADirectoryChecksTheClientFirst(t *testing.T) {
	ctx := context.Background()
	kc := keycloaktest.New("jyvaskyla", "kilta-admin", "admin-secret")
	kc.AddGroup("/members")
	srv := httptest.NewServer(kc)
	t.Cleanup(srv.Close)

	labs, err := lab.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { labs.Close() })
	l, err := labs.Create(ctx, lab.New{Slug: "jyvaskyla", Name: "Jyväskylä"})
	if err != nil {
		t.Fatal(err)
	}
	if err := labs.Control().SetOIDC(ctx, controldb.SetOIDCParams{
		Issuer: sql.NullString{String: srv.URL + "/realms/jyvaskyla", Valid: true}, ID: l.ID,
	}); err != nil {
		t.Fatal(err)
	}
	read := func() controldb.Lab {
		row, err := labs.Control().GetLabBySlug(ctx, "jyvaskyla")
		if err != nil {
			t.Fatal(err)
		}
		return row
	}

	t.Setenv("KILTA_DIRECTORY_CLIENT_SECRET", "wrong")
	if err := setDirectory(ctx, labs, []string{"jyvaskyla", "kilta-admin"}); err == nil || !strings.Contains(err.Error(), "client id and secret") {
		t.Errorf("a wrong secret: %v", err)
	}
	if read().DirectoryClientID.Valid {
		t.Fatal("stored a client that does not work")
	}

	t.Setenv("KILTA_DIRECTORY_CLIENT_SECRET", "admin-secret")
	if err := setDirectory(ctx, labs, []string{"-member-groups", "members, hackers", "-invite-lifespan", "48h", "jyvaskyla", "kilta-admin"}); err != nil {
		t.Fatal(err)
	}
	row := read()
	if row.DirectoryClientID.String != "kilta-admin" || row.DirectoryClientSecret.String != "admin-secret" ||
		row.DirectoryMemberGroups != "/members,/hackers" || row.DirectoryBoardGroups != "/board" || row.DirectoryInviteSeconds != 172800 {
		t.Errorf("stored %+v", row)
	}

	if err := setDirectory(ctx, labs, []string{"-off", "jyvaskyla"}); err != nil {
		t.Fatal(err)
	}
	if row := read(); row.DirectoryClientID.Valid || row.DirectoryClientSecret.Valid {
		t.Errorf("still on: %+v", row)
	}
}
