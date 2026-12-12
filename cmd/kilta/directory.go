package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/directory"
	"github.com/HacklabJKL/kilta/internal/keycloak"
	"github.com/HacklabJKL/kilta/internal/lab"
)

// setDirectory configures a lab's account administration: the Keycloak
// client whose service account invites people and changes their groups, and
// which groups it may change. The server and realm come from the lab's
// sign-in issuer. The client secret is read from KILTA_DIRECTORY_CLIENT_SECRET,
// or asked for, so it never appears in the shell's history or the process list.
// The groups, roles and invitation lifespan change only when given, or when
// the lab has no account administration yet: they are the lab's settings,
// which can also be changed in Kilta, and running this again must not undo that.
func setDirectory(ctx context.Context, labs *lab.Registry, args []string) error {
	fs := flag.NewFlagSet("lab directory", flag.ExitOnError)
	memberGroups := fs.String("member-groups", "/members", "group paths, comma-separated, that the board manages")
	boardGroups := fs.String("board-groups", "/board", "group paths, comma-separated, that only directory administrators manage")
	adminRoles := fs.String("admin-roles", "realm-management:realm-admin", "provider roles, space-separated, that make someone a directory administrator; a client role is client:role")
	lifespan := fs.Duration("invite-lifespan", directory.DefaultInviteLifespan, "how long the link in an invitation works")
	off := fs.Bool("off", false, "turn account administration off for the lab")
	fs.Parse(args)
	usage := errors.New("usage: kilta lab directory [-member-groups /members] [-board-groups /board] [-admin-roles ...] [-invite-lifespan 168h] SLUG CLIENT_ID\n       kilta lab directory -off SLUG")
	if (*off && fs.NArg() != 1) || (!*off && fs.NArg() != 2) {
		return usage
	}
	l, err := labs.BySlug(ctx, fs.Arg(0))
	if err != nil {
		return err
	}
	if l.DirectoryClientID.Valid {
		given := givenFlags(fs)
		if !given["member-groups"] {
			*memberGroups = l.DirectoryMemberGroups
		}
		if !given["board-groups"] {
			*boardGroups = l.DirectoryBoardGroups
		}
		if !given["admin-roles"] {
			*adminRoles = l.DirectoryAdminRoles
		}
		if !given["invite-lifespan"] {
			*lifespan = time.Duration(l.DirectoryInviteSeconds) * time.Second
		}
	}
	p := controldb.SetDirectoryParams{
		MemberGroups:  strings.Join(directory.Groups(*memberGroups), ","),
		BoardGroups:   strings.Join(directory.Groups(*boardGroups), ","),
		AdminRoles:    strings.Join(strings.Fields(*adminRoles), " "),
		InviteSeconds: int64(lifespan.Seconds()),
		ID:            l.ID,
	}
	if *off {
		if err := labs.Control().SetDirectory(ctx, p); err != nil {
			return err
		}
		fmt.Printf("Account administration for %s is off.\n", l.Slug)
		return nil
	}
	if *lifespan < time.Minute {
		return errors.New("-invite-lifespan must be at least a minute")
	}
	base, realm, ok := keycloak.RealmOf(l.OidcIssuer.String)
	if !ok {
		return fmt.Errorf("%s signs in with %q, which is not a Keycloak realm; run kilta lab signin with one first", l.Slug, l.OidcIssuer.String)
	}
	secret, err := secretFrom("KILTA_DIRECTORY_CLIENT_SECRET", "Directory client secret: ")
	if err != nil {
		return err
	}

	// Refuse a client that cannot sign in or reach the Admin API now, rather
	// than when the board first opens the Access page.
	admin := keycloak.New(keycloak.Config{BaseURL: base, Realm: realm, ClientID: fs.Arg(1), ClientSecret: secret}, nil)
	var missing []string
	policy := directory.PolicyOf(p.MemberGroups, p.BoardGroups, p.InviteSeconds)
	for _, g := range policy.Managed() {
		_, found, err := admin.GroupByPath(ctx, g)
		if err != nil {
			return err
		}
		if !found {
			missing = append(missing, g)
		}
	}
	p.ClientID = sql.NullString{String: fs.Arg(1), Valid: true}
	p.ClientSecret = sql.NullString{String: secret, Valid: true}
	if err := labs.Control().SetDirectory(ctx, p); err != nil {
		return err
	}
	fmt.Printf("Accounts for %s are now managed in realm %s at %s with the client %s.\n", l.Slug, realm, base, fs.Arg(1))
	fmt.Printf("  member groups:   %s\n  board groups:    %s\n  directory admin: %s\n  invitations last %s\n",
		strings.Join(policy.MemberGroups, ", "), strings.Join(policy.BoardGroups, ", "), p.AdminRoles, policy.InviteLifespan)
	for _, g := range missing {
		fmt.Printf("warning: the realm has no group %s yet; create it there\n", g)
	}
	return nil
}

// secretFrom reads a secret from an environment variable, or from the
// terminal without echoing it, or from standard input.
func secretFrom(env, prompt string) (string, error) {
	if s := os.Getenv(env); s != "" {
		return s, nil
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, prompt)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if s := strings.TrimSpace(line); s != "" {
		return s, nil
	}
	if err != nil {
		return "", fmt.Errorf("no client secret: set %s or give it on standard input", env)
	}
	return "", errors.New("the client secret is empty")
}
