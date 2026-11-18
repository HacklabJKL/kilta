// Package directory decides who may change which groups at a lab's identity
// provider, and reads a lab's settings for doing so.
//
// Groups are where a lab's other services look to learn what kind of user
// someone is, so they are the thing worth managing. Kilta only ever touches
// the groups a lab lists, in two tiers:
//
//   - Member groups, such as /members. The board manages these: inviting new
//     members, adding and removing them.
//   - Board groups, such as /board. Only directory administrators manage
//     these, because being in one grants access to everyone's finances here.
//     A board member cannot add anyone to the board, themselves included.
//
// Directory administrators are recognised by the lab's directory admin
// roles, which may name realm roles (sso-admin) or client roles
// (realm-management:realm-admin). They may manage both tiers; they could do so
// at the provider anyway. Linking an account to a member is a board decision,
// because it is what lets the account see that member's finances, so a
// directory administrator may link only if also on the board.
//
// Every other group is shown nowhere and changed by nothing here, so changes
// made at the provider directly are left alone. These rules are checked on
// the server before anything is sent; buttons on the pages are a convenience.
package directory

import (
	"slices"
	"strings"
	"time"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/keycloak"
)

// Policy is which groups a lab manages from here.
type Policy struct {
	MemberGroups []string
	BoardGroups  []string
	// How long the link in an invitation works.
	InviteLifespan time.Duration
}

// DefaultInviteLifespan is a week.
const DefaultInviteLifespan = 7 * 24 * time.Hour

// Settings are a lab's directory settings.
type Settings struct {
	Policy
	// Zero when the lab has not set up a directory client.
	Keycloak keycloak.Config
	// The sign-in issuer, which identities are linked under.
	Issuer string
}

// SettingsOf reads a lab's settings. configured is false when the lab has
// no directory client, or its issuer is not a Keycloak realm; the policy is
// still filled in.
func SettingsOf(l controldb.Lab) (s Settings, configured bool) {
	s.Policy = PolicyOf(l.DirectoryMemberGroups, l.DirectoryBoardGroups, l.DirectoryInviteSeconds)
	s.Issuer = strings.TrimSuffix(l.OidcIssuer.String, "/")
	base, realm, ok := keycloak.RealmOf(s.Issuer)
	if !ok || l.DirectoryClientID.String == "" || l.DirectoryClientSecret.String == "" {
		return s, false
	}
	s.Keycloak = keycloak.Config{
		BaseURL: base, Realm: realm,
		ClientID: l.DirectoryClientID.String, ClientSecret: l.DirectoryClientSecret.String,
	}
	return s, true
}

// PolicyOf reads the lists as they are stored: group paths, comma-separated.
// A group in both lists is a board group: the stricter rule wins.
func PolicyOf(memberGroups, boardGroups string, inviteSeconds int64) Policy {
	p := Policy{BoardGroups: Groups(boardGroups), InviteLifespan: time.Duration(inviteSeconds) * time.Second}
	for _, g := range Groups(memberGroups) {
		if !slices.Contains(p.BoardGroups, g) {
			p.MemberGroups = append(p.MemberGroups, g)
		}
	}
	if p.InviteLifespan <= 0 {
		p.InviteLifespan = DefaultInviteLifespan
	}
	return p
}

// Groups splits a comma-separated list of group paths, normalised and
// without repeats.
func Groups(list string) []string {
	var out []string
	for _, g := range strings.Split(list, ",") {
		if strings.TrimSpace(g) == "" {
			continue
		}
		if p := NormalisePath(g); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// NormalisePath writes a group path the way Keycloak does: "members",
// "/members/" and " members " are all /members.
func NormalisePath(p string) string {
	var segs []string
	for _, s := range strings.Split(p, "/") {
		if s = strings.TrimSpace(s); s != "" {
			segs = append(segs, s)
		}
	}
	return "/" + strings.Join(segs, "/")
}

// Label is a group as people name it: the path without its leading slash.
func Label(path string) string { return strings.TrimPrefix(path, "/") }

// Managed is every group the pages show, board groups first.
func (p Policy) Managed() []string {
	return append(slices.Clone(p.BoardGroups), p.MemberGroups...)
}

// IsBoardGroup reports whether a group is in the board tier.
func (p Policy) IsBoardGroup(path string) bool {
	return slices.Contains(p.BoardGroups, NormalisePath(path))
}

// Manageable is the groups someone may add people to and remove them from.
func (p Policy) Manageable(v *auth.Viewer) []string {
	var out []string
	if v == nil {
		return nil
	}
	if v.DirectoryAdmin {
		out = append(out, p.BoardGroups...)
	}
	if v.Board || v.DirectoryAdmin {
		out = append(out, p.MemberGroups...)
	}
	return out
}

// MayManage reports whether someone may change who is in a group. A group
// the lab does not list is never manageable, whoever asks.
func (p Policy) MayManage(v *auth.Viewer, path string) bool {
	return slices.Contains(p.Manageable(v), NormalisePath(path))
}

// MayUse reports whether someone may open the Access page at all.
func MayUse(v *auth.Viewer) bool { return v != nil && (v.Board || v.DirectoryAdmin) }

// MayLink reports whether someone may link an account to a member, or
// unlink one. Only the board: a link shows the account that member's
// finances.
func MayLink(v *auth.Viewer) bool { return v != nil && v.Board }
