package web

// The lab's settings page. The board changes the lab's own settings: its
// name, language, time zone and the credentials its door takes. Account
// administrators change who is who at the provider: the roles that make
// someone the board or a door, the API's clients and the account
// administration's groups. The board may not, or it could widen its own
// powers past what the provider gives it. What only whoever deploys Kilta
// sets (addresses, the provider, secrets) is shown and not changed here.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/directory"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

type settingsPages struct{ auth *auth.Auth }

func registerSettings(mux *http.ServeMux, a *auth.Auth) {
	s := settingsPages{auth: a}
	mux.HandleFunc("GET /settings", s.page)
	mux.HandleFunc("POST /settings/lab", s.form(mayEditLab, func(r *http.Request, l *lab.Lab, actor string) error {
		return l.SetGeneral(r.Context(), actor, lab.General{
			Name: r.FormValue("name"), Language: r.FormValue("language"), TimeZone: r.FormValue("tz"),
		})
	}))
	mux.HandleFunc("POST /settings/door", s.form(mayEditLab, func(r *http.Request, l *lab.Lab, actor string) error {
		r.ParseForm()
		return l.SetCredentialKinds(r.Context(), actor, r.Form["kind"])
	}))
	mux.HandleFunc("POST /settings/roles", s.form(mayEditRoles, func(r *http.Request, l *lab.Lab, actor string) error {
		roles := lab.Roles{
			Board:      strings.Fields(r.FormValue("board")),
			APIClients: strings.Fields(r.FormValue("api")),
			Door:       strings.Fields(r.FormValue("door")),
		}
		// Nobody takes the board away from themselves by mistake.
		if cfg, ok := auth.ConfigOf(l.Lab); ok {
			v := auth.FromContext(r.Context())
			after := cfg
			after.BoardRoles = roles.Board
			if cfg.IsBoard(v.Roles) && !after.IsBoard(v.Roles) {
				return errSetting("board_lockout")
			}
		}
		return l.SetRoles(r.Context(), actor, roles)
	}))
	mux.HandleFunc("POST /settings/directory", s.form(mayEditRoles, func(r *http.Request, l *lab.Lab, actor string) error {
		hours, err := strconv.ParseInt(r.FormValue("invite-hours"), 10, 64)
		if err != nil {
			return errSetting("lifespan")
		}
		p := lab.DirectoryPolicy{
			MemberGroups:   directory.Groups(r.FormValue("member-groups")),
			BoardGroups:    directory.Groups(r.FormValue("board-groups")),
			AdminRoles:     strings.Fields(r.FormValue("admin-roles")),
			InviteLifespan: time.Duration(hours) * time.Hour,
		}
		// Nor stops being an administrator, and so able to undo it.
		if cfg, ok := auth.ConfigOf(l.Lab); ok {
			v := auth.FromContext(r.Context())
			after := cfg
			after.DirectoryAdminRoles = p.AdminRoles
			if cfg.IsDirectoryAdmin(v.Roles) && !after.IsDirectoryAdmin(v.Roles) {
				return errSetting("admin_lockout")
			}
		}
		return l.SetDirectoryPolicy(r.Context(), actor, p)
	}))
}

func mayEditLab(v *auth.Viewer) bool   { return v != nil && v.Board }
func mayEditRoles(v *auth.Viewer) bool { return v != nil && v.DirectoryAdmin }

// maySeeSettings: the board, and account administrators.
func maySeeSettings(v *auth.Viewer) bool { return mayEditLab(v) || mayEditRoles(v) }

func errSetting(code string) error { return &lab.SettingError{Code: code} }

func (s settingsPages) page(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := auth.FromContext(ctx)
	if v == nil {
		http.Redirect(w, r, auth.LoginURL(r), http.StatusSeeOther)
		return
	}
	if !maySeeSettings(v) {
		http.NotFound(w, r)
		return
	}
	l := lab.FromContext(ctx)
	view := views.SettingsView{
		EditLab:   mayEditLab(v),
		EditRoles: mayEditRoles(v),
		Name:      l.Name, Language: l.DefaultLanguage, TimeZone: l.TimeZone,
		Kinds:      l.CredentialKinds(),
		BoardRoles: l.BoardRoles, APIClients: l.ApiClients, DoorRoles: l.DoorRoles,
		Directory:    l.DirectoryClientID.Valid,
		MemberGroups: strings.Join(directory.Groups(l.DirectoryMemberGroups), ", "),
		BoardGroups:  strings.Join(directory.Groups(l.DirectoryBoardGroups), ", "),
		AdminRoles:   l.DirectoryAdminRoles,
		InviteHours:  int64((time.Duration(l.DirectoryInviteSeconds) * time.Second).Round(time.Hour) / time.Hour),
		Issuer:       l.OidcIssuer.String, ClientID: l.OidcClientID.String, Scopes: l.OidcScopes,
		DirectoryClient: l.DirectoryClientID.String,
	}
	if f, ok := s.auth.TakeFlash(w, r); ok {
		view.Flash = &views.Flash{OK: f.OK, Text: f.Text}
	}
	var err error
	if view.Hosts, err = l.Hosts(ctx); err != nil {
		serverError(w, r, err)
		return
	}
	changes, err := l.SettingChanges(ctx, 20)
	if err != nil {
		serverError(w, r, err)
		return
	}
	for _, c := range changes {
		view.Changes = append(view.Changes, views.SettingChangeLine{
			At: c.At, Actor: c.Actor, Setting: c.Setting, Old: c.OldValue, New: c.NewValue,
		})
	}
	render(w, r, views.SettingsPage(view))
}

// form handles one of the settings forms: the change, then back to the top
// of the page, where what came of it is shown.
func (s settingsPages) form(may func(*auth.Viewer) bool, change func(r *http.Request, l *lab.Lab, actor string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := auth.FromContext(r.Context())
		if !may(v) {
			http.NotFound(w, r)
			return
		}
		err := change(r, lab.FromContext(r.Context()), actorOf(v))
		var refused *lab.SettingError
		switch {
		case errors.As(err, &refused):
			s.auth.SetFlash(w, r, false, i18n.T(r.Context()).SettingError(refused.Code))
		case err != nil:
			serverError(w, r, err)
			return
		default:
			s.auth.SetFlash(w, r, true, i18n.T(r.Context()).Saved)
		}
		http.Redirect(w, r, "/settings", http.StatusSeeOther)
	}
}
