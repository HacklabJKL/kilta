package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/lab"
)

// setSignIn configures a lab's OIDC client. The client secret is read from
// KILTA_OIDC_CLIENT_SECRET, or asked for, so it never appears in the shell's
// history or the process list. Scopes, board roles and API clients change
// only when given: they are the lab's settings, which can also be changed in
// Kilta, and running this again (as every deploy does) must not undo that.
func setSignIn(ctx context.Context, labs *lab.Registry, args []string) error {
	fs := flag.NewFlagSet("lab signin", flag.ExitOnError)
	scopes := fs.String("scopes", "openid profile email roles", "scopes to ask for")
	board := fs.String("board-roles", "board", "provider roles, space-separated, that make someone the board; a client role is client:role")
	apiClients := fs.String("api-clients", "", "OAuth clients, space-separated, whose access tokens the API accepts")
	fs.Parse(args)
	if fs.NArg() != 3 {
		return errors.New("usage: kilta lab signin [-scopes ...] [-board-roles board] [-api-clients ...] SLUG ISSUER CLIENT_ID")
	}
	l, err := labs.BySlug(ctx, fs.Arg(0))
	if err != nil {
		return err
	}
	given := givenFlags(fs)
	if !given["scopes"] {
		*scopes = l.OidcScopes
	}
	if !given["board-roles"] {
		*board = l.BoardRoles
	}
	if !given["api-clients"] {
		*apiClients = l.ApiClients
	}
	issuer := strings.TrimSuffix(fs.Arg(1), "/")
	secret, err := clientSecret()
	if err != nil {
		return err
	}

	// Refuse a provider that cannot be reached or names another issuer, now
	// rather than when the first person tries to sign in.
	if err := auth.NewProviders(nil).Check(issuer); err != nil {
		return err
	}
	if err := labs.Control().SetOIDC(ctx, controldb.SetOIDCParams{
		Issuer:       sql.NullString{String: issuer, Valid: true},
		ClientID:     sql.NullString{String: fs.Arg(2), Valid: true},
		ClientSecret: sql.NullString{String: secret, Valid: true},
		Scopes:       strings.Join(strings.Fields(*scopes), " "),
		BoardRoles:   strings.Join(strings.Fields(*board), " "),
		ApiClients:   strings.Join(strings.Fields(*apiClients), " "),
		ID:           l.ID,
	}); err != nil {
		return err
	}

	hosts, err := labs.Control().HostsOfLab(ctx, l.ID)
	if err != nil {
		return err
	}
	fmt.Printf("Sign-in for %s now uses %s.\n\nRegister these with the client %s at the provider:\n", l.Slug, issuer, fs.Arg(2))
	for _, h := range hosts {
		fmt.Printf("  redirect URI:             https://%s/auth/callback\n", h)
		fmt.Printf("  post-logout redirect URI: https://%s/auth/signed-out\n", h)
	}
	return nil
}

// givenFlags are the flags given on the command line, as opposed to left
// at their defaults.
func givenFlags(fs *flag.FlagSet) map[string]bool {
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	return given
}

func clientSecret() (string, error) {
	if s := os.Getenv("KILTA_OIDC_CLIENT_SECRET"); s != "" {
		return s, nil
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, "Client secret: ")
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
		return "", errors.New("no client secret: set KILTA_OIDC_CLIENT_SECRET or give it on standard input")
	}
	return "", errors.New("the client secret is empty")
}

// link attaches a sign-in to a member. The subject is what the person sees
// on the "not linked yet" page after signing in for the first time.
func link(ctx context.Context, labs *lab.Registry, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: kilta link SLUG MEMBER_ID SUBJECT")
	}
	l, err := labs.BySlug(ctx, args[0])
	if err != nil {
		return err
	}
	cfg, ok := auth.ConfigOf(l.Lab)
	if !ok {
		return fmt.Errorf("%s has no sign-in yet; run kilta lab signin first", l.Slug)
	}
	id, err := memberID(ctx, l, args[1])
	if err != nil {
		return err
	}
	if err := l.Q.LinkIdentity(ctx, labdb.LinkIdentityParams{
		MemberID: id, Issuer: cfg.Issuer, Subject: args[2],
		LinkedBy: sql.NullString{String: "kilta link", Valid: true},
	}); err != nil {
		return err
	}
	fmt.Printf("linked %s to member %d in %s\n", args[2], id, l.Slug)
	return nil
}

// LocalRoles are the roles that can be granted here rather than at the
// provider.
var LocalRoles = []string{"board", "treasurer"}

// grant gives a member a role here, without touching the provider: a local
// override, and the way to make the first board member before the provider
// has a board role.
func grant(ctx context.Context, labs *lab.Registry, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: kilta grant SLUG MEMBER_ID ROLE")
	}
	if !slices.Contains(LocalRoles, args[2]) {
		return fmt.Errorf("role %q: one of %s", args[2], strings.Join(LocalRoles, ", "))
	}
	l, err := labs.BySlug(ctx, args[0])
	if err != nil {
		return err
	}
	id, err := memberID(ctx, l, args[1])
	if err != nil {
		return err
	}
	if err := l.Q.GrantRole(ctx, labdb.GrantRoleParams{MemberID: id, Role: args[2]}); err != nil {
		return err
	}
	fmt.Printf("member %d in %s now has the role %s\n", id, l.Slug, args[2])
	return nil
}

func memberID(ctx context.Context, l *lab.Lab, s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("member id %q is not a number", s)
	}
	if _, err := l.Q.GetMember(ctx, id); errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("%s has no member %d", l.Slug, id)
	} else if err != nil {
		return 0, err
	}
	return id, nil
}
