package lab

// A lab's settings that its own people change in Kilta, on the Settings page.
// What only whoever deploys Kilta should change stays with the commands:
// the lab's addresses, its identity provider and client secrets
// (kilta lab add, lab signin, lab directory).
//
// Every change is recorded in lab_setting_change with who made it, and
// takes effect on the next request: a lab's row is read for every request.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HacklabJKL/kilta/internal/access"
	"github.com/HacklabJKL/kilta/internal/db"
	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/i18n"
)

// ErrSetting means a setting's value was refused. The error is a
// *SettingError, which says which and why.
var ErrSetting = errors.New("invalid setting")

// SettingError is a refused setting: Code says what was wrong, for a page to
// explain in its own language, and Value is what was refused.
type SettingError struct {
	Code  string // name, language, time_zone, kind, role, groups, lifespan
	Value string
}

func (e *SettingError) Error() string {
	return fmt.Sprintf("%v: %s %q", ErrSetting, e.Code, e.Value)
}

func (e *SettingError) Is(target error) bool { return target == ErrSetting }

// CredentialKinds are the kinds of credential the lab's door takes, in the
// order of access.Kinds.
func (l *Lab) CredentialKinds() []string { return strings.Fields(l.Lab.CredentialKinds) }

// General is the lab's name, the language its pages speak unless someone
// picks another, and its time zone, which decides what "today" is.
type General struct {
	Name     string
	Language string
	TimeZone string
}

// SetGeneral changes the lab's name, language and time zone.
func (l *Lab) SetGeneral(ctx context.Context, actor string, g General) error {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" || len(g.Name) > 100 {
		return &SettingError{"name", g.Name}
	}
	if !slices.Contains(i18n.Languages, i18n.Lang(g.Language)) {
		return &SettingError{"language", g.Language}
	}
	g.TimeZone = strings.TrimSpace(g.TimeZone)
	if _, err := time.LoadLocation(g.TimeZone); err != nil || g.TimeZone == "" || g.TimeZone == "Local" {
		return &SettingError{"time_zone", g.TimeZone}
	}
	return l.change(ctx, actor, func(q *controldb.Queries) error {
		return q.SetLabGeneral(ctx, controldb.SetLabGeneralParams{
			Name: g.Name, DefaultLanguage: g.Language, TimeZone: g.TimeZone, ID: l.ID,
		})
	}, []setting{
		{"name", l.Name, g.Name},
		{"default_language", l.DefaultLanguage, g.Language},
		{"time_zone", l.TimeZone, g.TimeZone},
	})
}

// SetCredentialKinds sets which kinds of credential the lab's door takes.
// None is allowed: a lab that does not run its door with Kilta. Credentials
// of a kind no longer taken are kept, and nobody can add new ones.
func (l *Lab) SetCredentialKinds(ctx context.Context, actor string, kinds []string) error {
	var keep []string
	for _, k := range access.Kinds {
		if slices.Contains(kinds, k) {
			keep = append(keep, k)
		}
	}
	for _, k := range kinds {
		if !slices.Contains(access.Kinds, k) {
			return &SettingError{"kind", k}
		}
	}
	value := strings.Join(keep, " ")
	return l.change(ctx, actor, func(q *controldb.Queries) error {
		return q.SetCredentialKinds(ctx, controldb.SetCredentialKindsParams{CredentialKinds: value, ID: l.ID})
	}, []setting{{"credential_kinds", l.Lab.CredentialKinds, value}})
}

// Roles are names at the identity provider, and OAuth clients there, that
// decide who is who here. A client role is written client:role.
type Roles struct {
	Board      []string // make someone the board
	APIClients []string // whose access tokens the API takes
	Door       []string // may ask whether a credential opens the door
}

// SetRoles changes which provider roles make someone the board or a door,
// and which clients' tokens the API takes.
func (l *Lab) SetRoles(ctx context.Context, actor string, r Roles) error {
	board, api, door := names(r.Board), names(r.APIClients), names(r.Door)
	for _, n := range [][]string{board, api, door} {
		if err := checkNames(n); err != nil {
			return err
		}
	}
	return l.change(ctx, actor, func(q *controldb.Queries) error {
		return q.SetRoles(ctx, controldb.SetRolesParams{
			BoardRoles: strings.Join(board, " "), ApiClients: strings.Join(api, " "), DoorRoles: strings.Join(door, " "), ID: l.ID,
		})
	}, []setting{
		{"board_roles", l.BoardRoles, strings.Join(board, " ")},
		{"api_clients", l.ApiClients, strings.Join(api, " ")},
		{"door_roles", l.DoorRoles, strings.Join(door, " ")},
	})
}

// DirectoryPolicy is which of the provider's groups the board manages, which
// only directory administrators do, who those are, and how long an
// invitation's link works. Group paths come normalised (directory.Groups).
type DirectoryPolicy struct {
	MemberGroups   []string
	BoardGroups    []string
	AdminRoles     []string
	InviteLifespan time.Duration
}

// SetDirectoryPolicy changes the account administration's groups, roles and
// invitation lifespan. The client and its secret stay as they are.
func (l *Lab) SetDirectoryPolicy(ctx context.Context, actor string, p DirectoryPolicy) error {
	admins := names(p.AdminRoles)
	if err := checkNames(admins); err != nil {
		return err
	}
	for _, g := range p.MemberGroups {
		if slices.Contains(p.BoardGroups, g) {
			return &SettingError{"groups", g}
		}
	}
	if p.InviteLifespan < time.Minute || p.InviteLifespan > 90*24*time.Hour {
		return &SettingError{"lifespan", p.InviteLifespan.String()}
	}
	member, boardGroups := strings.Join(p.MemberGroups, ","), strings.Join(p.BoardGroups, ",")
	seconds := int64(p.InviteLifespan / time.Second)
	return l.change(ctx, actor, func(q *controldb.Queries) error {
		return q.SetDirectoryPolicy(ctx, controldb.SetDirectoryPolicyParams{
			MemberGroups: member, BoardGroups: boardGroups, AdminRoles: strings.Join(admins, " "),
			InviteSeconds: seconds, ID: l.ID,
		})
	}, []setting{
		{"directory_member_groups", l.DirectoryMemberGroups, member},
		{"directory_board_groups", l.DirectoryBoardGroups, boardGroups},
		{"directory_admin_roles", l.DirectoryAdminRoles, strings.Join(admins, " ")},
		{"directory_invite_seconds", strconv.FormatInt(l.DirectoryInviteSeconds, 10), strconv.FormatInt(seconds, 10)},
	})
}

// Hosts are the addresses the lab answers on.
func (l *Lab) Hosts(ctx context.Context) ([]string, error) {
	if l.registry == nil {
		return nil, nil
	}
	return l.registry.q.HostsOfLab(ctx, l.ID)
}

// SettingChanges are the lab's latest setting changes, newest first.
func (l *Lab) SettingChanges(ctx context.Context, limit int64) ([]controldb.LabSettingChange, error) {
	if l.registry == nil {
		return nil, nil
	}
	return l.registry.q.SettingChanges(ctx, controldb.SettingChangesParams{LabID: l.ID, Limit: limit})
}

type setting struct{ name, old, new string }

// change makes a change to the lab's row and records each setting it
// changed, in one transaction. Nothing changed records nothing.
func (l *Lab) change(ctx context.Context, actor string, update func(*controldb.Queries) error, settings []setting) error {
	if l.registry == nil {
		return errors.New("this lab's settings cannot be changed here")
	}
	return db.Tx(ctx, l.registry.control, func(tx *sql.Tx) error {
		q := l.registry.q.WithTx(tx)
		changed := false
		for _, s := range settings {
			if s.old == s.new {
				continue
			}
			changed = true
			if err := q.RecordSettingChange(ctx, controldb.RecordSettingChangeParams{
				LabID: l.ID, Actor: actor, Setting: s.name, OldValue: s.old, NewValue: s.new,
			}); err != nil {
				return err
			}
		}
		if !changed {
			return nil
		}
		return update(q)
	})
}

// names drops empty entries and repeats, keeping the order given.
func names(in []string) []string {
	var out []string
	for _, s := range in {
		for _, f := range strings.Fields(s) {
			if !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	return out
}

func checkNames(ns []string) error {
	for _, n := range ns {
		if len(n) > 255 || strings.ContainsAny(n, "\"'<>") {
			return &SettingError{"role", n}
		}
	}
	return nil
}
