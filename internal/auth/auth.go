// Package auth says who is making a request and what they may see.
//
// People sign in with their lab's own OIDC provider (for Hacklab Finland's
// labs, a realm in its Keycloak). Kilta does not keep passwords or accounts.
// Signing in proves who someone is; what they may see depends on two things:
//
//   - Board access comes from roles at the provider (the lab's board_roles,
//     "board" by default), because being on the board matters to a lab's
//     other services too. A member_role row here is a local override.
//   - Which member someone is comes from member_identity, keyed on the
//     provider's subject. Kilta never matches a sign-in to a member by name or
//     email: a wrong match shows one person another's finances. A board member
//     links them.
//
// Browsers carry a short-lived signed cookie. Scripts send an access token
// from the provider as Authorization: Bearer, on /api/ only.
package auth

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/HacklabJKL/kilta/internal/db/controldb"
)

// Viewer is the person making a request.
type Viewer struct {
	Name    string
	Issuer  string
	Subject string
	// Roles at the identity provider, as of sign-in (a browser) or the token
	// (a script). A client role is written client:role.
	Roles []string
	// The member this sign-in is linked to; zero if none yet.
	MemberID int64
	// Sees every member and may change things.
	Board bool
	// Holds one of the lab's directory admin roles: may use the Access page
	// and change board groups there. Sees no members unless also the board.
	DirectoryAdmin bool
	// Has one of the lab's door roles: may ask whether a credential opens
	// the door (POST /api/access/check), and nothing more because of it.
	Door bool
}

// Linked reports whether the sign-in is linked to a member.
func (v *Viewer) Linked() bool { return v != nil && v.MemberID != 0 }

// MaySee reports whether the viewer may see a member: themselves, or anyone
// if on the board.
func (v *Viewer) MaySee(memberID int64) bool {
	return v != nil && (v.Board || (v.MemberID != 0 && v.MemberID == memberID))
}

type ctxKey struct{}

// FromContext is the signed-in viewer, or nil.
func FromContext(ctx context.Context) *Viewer {
	v, _ := ctx.Value(ctxKey{}).(*Viewer)
	return v
}

// WithViewer puts a viewer in a context.
func WithViewer(ctx context.Context, v *Viewer) context.Context {
	return context.WithValue(ctx, ctxKey{}, v)
}

// DevOpen treats every request as the board. For local development only:
// never on a public address.
func DevOpen(next http.Handler) http.Handler {
	dev := &Viewer{Name: "Developer", Board: true, DirectoryAdmin: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(WithViewer(r.Context(), dev)))
	})
}

// Config is a lab's sign-in settings.
type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	Scopes       []string
	BoardRoles   []string
	APIClients   []string
	// Roles that make someone a directory administrator.
	DirectoryAdminRoles []string
	DoorRoles           []string
}

// ConfigOf reads a lab's sign-in settings. ok is false when the lab has none
// yet, and then nobody can sign in to it.
func ConfigOf(l controldb.Lab) (c Config, ok bool) {
	c = Config{
		Issuer:       strings.TrimSuffix(l.OidcIssuer.String, "/"),
		ClientID:     l.OidcClientID.String,
		ClientSecret: l.OidcClientSecret.String,
		Scopes:       strings.Fields(l.OidcScopes),
		BoardRoles:   strings.Fields(l.BoardRoles),
		APIClients:   strings.Fields(l.ApiClients),

		DirectoryAdminRoles: strings.Fields(l.DirectoryAdminRoles),
		DoorRoles:           strings.Fields(l.DoorRoles),
	}
	return c, c.Issuer != "" && c.ClientID != "" && c.ClientSecret != ""
}

// IsBoard reports whether any of roles makes someone the board.
func (c Config) IsBoard(roles []string) bool {
	for _, r := range roles {
		if slices.Contains(c.BoardRoles, r) {
			return true
		}
	}
	return false
}

// IsDirectoryAdmin reports whether any of roles makes someone a directory
// administrator.
func (c Config) IsDirectoryAdmin(roles []string) bool {
	for _, r := range roles {
		if slices.Contains(c.DirectoryAdminRoles, r) {
			return true
		}
	}
	return false
}

// IsDoor reports whether any of roles is one of the lab's door roles.
func (c Config) IsDoor(roles []string) bool {
	for _, r := range roles {
		if slices.Contains(c.DoorRoles, r) {
			return true
		}
	}
	return false
}
