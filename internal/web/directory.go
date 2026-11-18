package web

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/directory"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/keycloak"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

// The Access page and the single sign-on section of a member's page: inviting
// people to the lab's provider, changing which of the lab's groups they are
// in, and linking accounts to members. Who may do what is decided by package
// directory, and checked here before anything is sent to the provider.

type directoryPages struct {
	auth   *auth.Auth
	admins *keycloak.Admins
}

func registerDirectory(mux *http.ServeMux, a *auth.Auth) *directoryPages {
	d := &directoryPages{auth: a, admins: keycloak.NewAdmins(nil)}
	mux.HandleFunc("GET /access", d.accessPage)
	mux.HandleFunc("POST /access/group", d.changeGroup)
	mux.HandleFunc("POST /access/invite", d.invite)
	mux.HandleFunc("POST /access/resend", d.resend)
	mux.HandleFunc("POST /members/{id}/sso/link", d.link)
	mux.HandleFunc("POST /members/{id}/sso/unlink", d.unlink)
	return d
}

type directoryKey struct{}

// around gives a page the directory, so it can show the single sign-on
// section.
func (d *directoryPages) around(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h(w, r.WithContext(context.WithValue(r.Context(), directoryKey{}, d)))
	}
}

var (
	// A Keycloak user id is a UUID. A little more is allowed in case a realm
	// uses another format, but nothing that could leave a URL path segment.
	userIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	emailPattern  = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	returnPattern = regexp.MustCompile(`^/(access(\?q=[^#\s]*)?|members/\d+)$`)
)

// safeBack is where a form sends the browser back to: one of the directory
// pages, never anywhere else.
func safeBack(p string) string {
	if returnPattern.MatchString(p) {
		return p
	}
	return "/access"
}

// actorOf names the person behind a change, for the change log.
func actorOf(v *auth.Viewer) string {
	if v.Name != "" {
		return v.Name
	}
	return v.Subject
}

// setup is the lab's directory settings, and a client when it has one.
func (d *directoryPages) setup(r *http.Request) (*lab.Lab, directory.Settings, *keycloak.Admin) {
	l := lab.FromContext(r.Context())
	s, ok := directory.SettingsOf(l.Lab)
	if !ok {
		return l, s, nil
	}
	return l, s, d.admins.For(s.Keycloak)
}

func (d *directoryPages) flash(w http.ResponseWriter, r *http.Request) *views.Flash {
	if f, ok := d.auth.TakeFlash(w, r); ok {
		return &views.Flash{OK: f.OK, Text: f.Text}
	}
	return nil
}

func (d *directoryPages) done(w http.ResponseWriter, r *http.Request, back string, ok bool, text string) {
	d.auth.SetFlash(w, r, ok, text)
	if strings.HasPrefix(back, "/members/") {
		back += "#sso" // where the outcome is shown
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func record(r *http.Request, l *lab.Lab, action, user, label, detail string) {
	v := auth.FromContext(r.Context())
	err := l.Q.RecordDirectoryChange(r.Context(), labdb.RecordDirectoryChangeParams{
		Actor: actorOf(v), Action: action,
		TargetUser:  sql.NullString{String: user, Valid: user != ""},
		TargetLabel: sql.NullString{String: label, Valid: label != ""},
		Detail:      sql.NullString{String: detail, Valid: detail != ""},
	})
	if err != nil {
		// The change is made at the provider already; losing the log line is
		// bad but undoing the change would be worse.
		slog.ErrorContext(r.Context(), "directory: recording a change", "action", action, "err", err)
	}
	slog.InfoContext(r.Context(), "directory: "+action, "lab", l.Slug, "user", user, "detail", detail)
}

func choices(paths []string) []views.GroupChoice {
	out := make([]views.GroupChoice, len(paths))
	for i, p := range paths {
		out[i] = views.GroupChoice{Path: p, Label: directory.Label(p)}
	}
	return out
}

func accountOf(u keycloak.User) views.Account {
	return views.Account{ID: u.ID, Username: u.Username, Name: u.Name(), Email: u.Email,
		Unverified: !u.EmailVerified, Disabled: !u.Enabled}
}

// linkedMembers is which member each account is linked to, by subject.
func linkedMembers(ctx context.Context, l *lab.Lab, issuer string) (map[string]labdb.LinkedMembersRow, error) {
	rows, err := l.Q.LinkedMembers(ctx, issuer)
	if err != nil {
		return nil, err
	}
	out := make(map[string]labdb.LinkedMembersRow, len(rows))
	for _, row := range rows {
		out[row.Subject] = row
	}
	return out, nil
}

// ------------------------------------------------------------- Access page

func (d *directoryPages) accessPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := auth.FromContext(ctx)
	if v == nil {
		http.Redirect(w, r, auth.LoginURL(r), http.StatusSeeOther)
		return
	}
	if !directory.MayUse(v) {
		http.NotFound(w, r)
		return
	}
	l, s, admin := d.setup(r)
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > 100 {
		query = query[:100]
	}
	manageable := s.Manageable(v)
	view := views.AccessView{
		Flash: d.flash(w, r), Configured: admin != nil, Admin: v.DirectoryAdmin, ShowMember: v.Board,
		Query: query, Manageable: choices(manageable), Return: "/access",
	}
	if query != "" {
		view.Return = "/access?q=" + url.QueryEscape(query)
	}
	if len(manageable) > 0 {
		view.Invite = &views.InviteForm{Return: view.Return, Groups: view.Manageable}
	}
	changes, err := l.Q.RecentDirectoryChanges(ctx, 30)
	if err != nil {
		serverError(w, r, err)
		return
	}
	for _, c := range changes {
		line := views.ChangeLine{At: c.ChangedAt, Actor: c.Actor, Action: c.Action, Target: c.TargetLabel.String}
		if line.Target == "" {
			line.Target = c.TargetUser.String
		}
		switch c.Action {
		case "add_group", "remove_group":
			line.Group = directory.Label(c.Detail.String)
		case "link", "unlink":
			line.MemberID, _ = strconv.ParseInt(c.Detail.String, 10, 64)
		}
		view.Changes = append(view.Changes, line)
	}
	if admin == nil {
		render(w, r, views.AccessPage(view))
		return
	}

	// Only the board learns which member an account is: linking is theirs.
	var links map[string]labdb.LinkedMembersRow
	if v.Board {
		if links, err = linkedMembers(ctx, l, s.Issuer); err != nil {
			serverError(w, r, err)
			return
		}
	}
	inGroup := map[string][]string{} // user id to managed group paths
	account := func(u keycloak.User) views.Account {
		a := accountOf(u)
		if m, ok := links[u.ID]; ok {
			a.MemberID, a.MemberName = m.MemberID, labdb.DisplayName(m.FirstNames, m.LastName)
		}
		a.Groups = inGroup[u.ID]
		a.MayResend = len(a.Groups) > 0 || a.MemberID != 0
		return a
	}
	if err := func() error {
		var members [][]keycloak.User
		for _, p := range s.Managed() {
			g, found, err := admin.GroupByPath(ctx, p)
			if err != nil {
				return err
			}
			var in []keycloak.User
			if found {
				if in, err = admin.GroupMembers(ctx, g.ID); err != nil {
					return err
				}
				for _, u := range in {
					inGroup[u.ID] = append(inGroup[u.ID], p)
				}
			}
			members = append(members, in)
			view.Groups = append(view.Groups, views.GroupView{
				Path: p, Label: directory.Label(p), Exists: found,
				MayEdit: slices.Contains(manageable, p), BoardTier: s.IsBoardGroup(p),
			})
		}
		for i, in := range members {
			slices.SortFunc(in, func(a, b keycloak.User) int { return strings.Compare(a.Username, b.Username) })
			for _, u := range in {
				view.Groups[i].Members = append(view.Groups[i].Members, account(u))
			}
		}
		if query != "" {
			view.Searched = true
			found, err := admin.SearchUsers(ctx, query, 20)
			if err != nil {
				return err
			}
			for _, u := range found {
				view.Results = append(view.Results, account(u))
			}
		}
		return nil
	}(); err != nil {
		slog.ErrorContext(ctx, "directory: access page", "lab", l.Slug, "err", err)
		view.Error, view.Groups, view.Results = err.Error(), nil, nil
		w.WriteHeader(http.StatusBadGateway)
	}
	render(w, r, views.AccessPage(view))
}

// ----------------------------------------------------------- group changes

func (d *directoryPages) changeGroup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := auth.FromContext(ctx)
	if !directory.MayUse(v) {
		http.NotFound(w, r)
		return
	}
	t := i18n.T(ctx)
	back := safeBack(r.PostFormValue("return"))
	op, userID := r.PostFormValue("op"), r.PostFormValue("user")
	path := directory.NormalisePath(r.PostFormValue("group"))
	if (op != "add" && op != "remove") || !userIDPattern.MatchString(userID) {
		http.Error(w, t.BadRequest, http.StatusBadRequest)
		return
	}
	l, s, admin := d.setup(r)
	// Before anything is sent: a group the lab does not list, or a board group
	// for someone who is not a directory administrator, is refused here.
	if !s.MayManage(v, path) {
		http.Error(w, t.MayNotManage(directory.Label(path)), http.StatusForbidden)
		return
	}
	if admin == nil {
		d.done(w, r, back, false, t.FlashNotSetUp)
		return
	}
	g, found, err := admin.GroupByPath(ctx, path)
	if err == nil && !found {
		d.done(w, r, back, false, t.NoSuchGroup(path))
		return
	}
	var u *keycloak.User
	if err == nil {
		u, err = admin.User(ctx, userID)
	}
	if err == nil && u == nil {
		d.done(w, r, back, false, t.FlashNoAccount)
		return
	}
	if err == nil {
		if op == "add" {
			err = admin.AddToGroup(ctx, u.ID, g.ID)
		} else {
			err = admin.RemoveFromGroup(ctx, u.ID, g.ID)
		}
	}
	if err != nil {
		slog.ErrorContext(ctx, "directory: group change", "lab", l.Slug, "err", err)
		d.done(w, r, back, false, err.Error())
		return
	}
	if op == "add" {
		record(r, l, "add_group", u.ID, u.Label(), path)
		d.done(w, r, back, true, t.FlashAdded(u.Username, directory.Label(path)))
	} else {
		record(r, l, "remove_group", u.ID, u.Label(), path)
		d.done(w, r, back, true, t.FlashRemoved(u.Username, directory.Label(path)))
	}
}

// ----------------------------------------------------------------- invites

func (d *directoryPages) invite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := auth.FromContext(ctx)
	if !directory.MayUse(v) {
		http.NotFound(w, r)
		return
	}
	t := i18n.T(ctx)
	if err := r.ParseForm(); err != nil {
		http.Error(w, t.BadRequest, http.StatusBadRequest)
		return
	}
	back := safeBack(r.PostFormValue("return"))
	field := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	email, first, last, username := field("email"), field("first"), field("last"), field("username")
	if username == "" {
		username = email
	}
	var groups []string
	for _, g := range r.PostForm["group"] {
		if p := directory.NormalisePath(g); !slices.Contains(groups, p) {
			groups = append(groups, p)
		}
	}
	l, s, admin := d.setup(r)
	for _, g := range groups {
		if !s.MayManage(v, g) {
			http.Error(w, t.MayNotManage(directory.Label(g)), http.StatusForbidden)
			return
		}
	}
	// Linking to a member is the board's decision: it lets the account see
	// that member's finances.
	var member *labdb.Member
	if m := field("member"); m != "" {
		if !directory.MayLink(v) {
			http.Error(w, t.OnlyBoardLinks, http.StatusForbidden)
			return
		}
		id, _ := strconv.ParseInt(m, 10, 64)
		row, err := l.Q.GetMember(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			d.done(w, r, back, false, t.FlashNoMember)
			return
		} else if err != nil {
			serverError(w, r, err)
			return
		}
		member = &row
	}
	if !emailPattern.MatchString(email) || len(email) > 254 {
		d.done(w, r, back, false, t.FlashBadEmail)
		return
	}
	if first == "" || last == "" || len(first) > 100 || len(last) > 100 || len(username) > 254 {
		d.done(w, r, back, false, t.FlashNamesRequired)
		return
	}
	if admin == nil {
		d.done(w, r, back, false, t.FlashNotSetUp)
		return
	}

	id, err := admin.CreateUser(ctx, keycloak.NewUser{Username: username, Email: email, FirstName: first, LastName: last})
	if err != nil {
		slog.ErrorContext(ctx, "directory: creating a user", "lab", l.Slug, "err", err)
		if keycloak.HasStatus(err, http.StatusConflict) {
			d.done(w, r, back, false, t.FlashAccountExists(member != nil))
		} else {
			d.done(w, r, back, false, err.Error())
		}
		return
	}
	label := username + " (" + email + ")"
	record(r, l, "invite", id, label, "")

	// The account exists from here on. Every later step is tried even if an
	// earlier one failed, and every failure is reported, so nothing is left
	// half done without someone being told.
	var problems []string
	if member != nil {
		err := l.Q.LinkIdentity(ctx, labdb.LinkIdentityParams{
			MemberID: member.ID, Issuer: s.Issuer, Subject: id,
			ClaimName:     sql.NullString{String: first + " " + last, Valid: true},
			ClaimEmail:    sql.NullString{String: email, Valid: true},
			ClaimUsername: sql.NullString{String: strings.ToLower(username), Valid: true},
			LinkedBy:      sql.NullString{String: actorOf(v), Valid: true},
		})
		if err != nil {
			problems = append(problems, t.ProblemLink(err.Error()))
		} else {
			record(r, l, "link", id, label, strconv.FormatInt(member.ID, 10))
		}
	}
	for _, p := range groups {
		g, found, err := admin.GroupByPath(ctx, p)
		if err == nil && !found {
			problems = append(problems, t.NoSuchGroup(p))
			continue
		}
		if err == nil {
			err = admin.AddToGroup(ctx, id, g.ID)
		}
		if err != nil {
			problems = append(problems, t.ProblemGroup(directory.Label(p), err.Error()))
			continue
		}
		record(r, l, "add_group", id, label, p)
	}
	emailed := false
	if err := admin.SendInvite(ctx, id, s.InviteLifespan); err != nil {
		problems = append(problems, t.ProblemEmail(err.Error()))
	} else {
		emailed = true
	}

	text := t.FlashCreated(username)
	if emailed {
		text += t.FlashEmailed(email)
	}
	if len(groups) > 0 {
		labels := make([]string, len(groups))
		for i, g := range groups {
			labels[i] = directory.Label(g)
		}
		text += t.FlashGroups(strings.Join(labels, ", "))
	}
	text += "."
	if len(problems) > 0 {
		text += t.FlashButProblems(strings.Join(problems, "; "))
	}
	d.done(w, r, back, len(problems) == 0, text)
}

// resend sends an invitation again: a link to set a password and verify the
// address. Only to accounts this lab has something to do with, in one of its
// groups or linked to one of its members, so the page cannot be used to mail
// anyone else in a shared realm.
func (d *directoryPages) resend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := auth.FromContext(ctx)
	if !directory.MayUse(v) {
		http.NotFound(w, r)
		return
	}
	t := i18n.T(ctx)
	back := safeBack(r.PostFormValue("return"))
	userID := r.PostFormValue("user")
	if !userIDPattern.MatchString(userID) {
		http.Error(w, t.BadRequest, http.StatusBadRequest)
		return
	}
	l, s, admin := d.setup(r)
	if admin == nil {
		d.done(w, r, back, false, t.FlashNotSetUp)
		return
	}
	u, err := admin.User(ctx, userID)
	if err == nil && u == nil {
		d.done(w, r, back, false, t.FlashNoAccount)
		return
	}
	ours := false
	if err == nil {
		var paths []string
		if paths, err = admin.UserGroupPaths(ctx, u.ID); err == nil {
			for _, p := range paths {
				ours = ours || slices.Contains(s.Managed(), p)
			}
		}
	}
	if err == nil && !ours {
		_, lerr := l.Q.MemberByIdentity(ctx, labdb.MemberByIdentityParams{Issuer: s.Issuer, Subject: u.ID})
		if lerr != nil && !errors.Is(lerr, sql.ErrNoRows) {
			serverError(w, r, lerr)
			return
		}
		ours = lerr == nil
	}
	if err == nil && !ours {
		d.done(w, r, back, false, t.FlashNotOurs)
		return
	}
	if err == nil && u.Email == "" {
		d.done(w, r, back, false, t.FlashNoEmail(u.Username))
		return
	}
	if err == nil {
		err = admin.SendInvite(ctx, u.ID, s.InviteLifespan)
	}
	if err != nil {
		slog.ErrorContext(ctx, "directory: resending", "lab", l.Slug, "err", err)
		d.done(w, r, back, false, err.Error())
		return
	}
	record(r, l, "resend_invite", u.ID, u.Label(), "")
	d.done(w, r, back, true, t.FlashResent(u.Email))
}

// ------------------------------------------------------ linking to members

// boardMember is the member a link or unlink is for, or false after it has
// answered: not found for anyone but the board, like the member page.
func boardMember(w http.ResponseWriter, r *http.Request) (*labdb.Member, bool) {
	if !directory.MayLink(auth.FromContext(r.Context())) {
		http.NotFound(w, r)
		return nil, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return nil, false
	}
	m, err := lab.FromContext(r.Context()).Q.GetMember(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return nil, false
	}
	if err != nil {
		serverError(w, r, err)
		return nil, false
	}
	return &m, true
}

// link attaches an account to a member. A person always chooses it: an
// account with the member's email is offered, never linked on its own.
func (d *directoryPages) link(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	m, ok := boardMember(w, r)
	if !ok {
		return
	}
	t := i18n.T(ctx)
	back := views.MemberPath(m.ID)
	userID := strings.TrimSpace(r.PostFormValue("user"))
	if !userIDPattern.MatchString(userID) {
		d.done(w, r, back, false, t.FlashNotAnID)
		return
	}
	l, s, admin := d.setup(r)
	if s.Issuer == "" {
		d.done(w, r, back, false, t.FlashNoSignIn)
		return
	}
	params := labdb.LinkIdentityParams{
		MemberID: m.ID, Issuer: s.Issuer, Subject: userID,
		LinkedBy: sql.NullString{String: actorOf(auth.FromContext(ctx)), Valid: true},
	}
	label := userID
	// With administration set up, only an account that exists can be
	// linked, so a typo cannot make a dead link. Without it, the ID is taken
	// as given, as kilta link does.
	if admin != nil {
		u, err := admin.User(ctx, userID)
		if err != nil {
			d.done(w, r, back, false, err.Error())
			return
		}
		if u == nil {
			d.done(w, r, back, false, t.FlashNoAccount)
			return
		}
		label = u.Label()
		params.Subject = u.ID
		params.ClaimName = sql.NullString{String: u.Name(), Valid: u.Name() != ""}
		params.ClaimEmail = sql.NullString{String: u.Email, Valid: u.Email != ""}
		params.ClaimUsername = sql.NullString{String: u.Username, Valid: true}
	}
	if err := l.Q.LinkIdentity(ctx, params); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			d.done(w, r, back, false, t.FlashAlreadyLinked)
			return
		}
		serverError(w, r, err)
		return
	}
	record(r, l, "link", params.Subject, label, strconv.FormatInt(m.ID, 10))
	d.done(w, r, back, true, t.FlashLinked(cmpOr(params.ClaimUsername.String, userID)))
}

// unlink removes a link. The account and its groups at the provider stay as
// they are; it just no longer sees this member.
func (d *directoryPages) unlink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	m, ok := boardMember(w, r)
	if !ok {
		return
	}
	t := i18n.T(ctx)
	back := views.MemberPath(m.ID)
	id, _ := strconv.ParseInt(r.PostFormValue("identity"), 10, 64)
	l := lab.FromContext(ctx)
	row, err := l.Q.UnlinkIdentity(ctx, labdb.UnlinkIdentityParams{ID: id, MemberID: m.ID})
	if errors.Is(err, sql.ErrNoRows) {
		d.done(w, r, back, false, t.FlashWasNotLinked)
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	label := row.ClaimUsername.String
	if row.ClaimEmail.String != "" {
		label += " (" + row.ClaimEmail.String + ")"
	}
	record(r, l, "unlink", row.Subject, strings.TrimSpace(label), strconv.FormatInt(m.ID, 10))
	d.done(w, r, back, true, t.FlashUnlinked)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ------------------------------------------------- the member page section

// ssoSection is the member page's single sign-on section, or nil for anyone
// but the board. It never fails the page: if the provider cannot be
// reached, the section says so and the rest of the page works.
func ssoSection(w http.ResponseWriter, r *http.Request, m labdb.Member) templ.Component {
	ctx := r.Context()
	d, _ := ctx.Value(directoryKey{}).(*directoryPages)
	v := auth.FromContext(ctx)
	if d == nil || !directory.MayLink(v) {
		return nil
	}
	l, s, admin := d.setup(r)
	view := views.SSOView{MemberID: m.ID, Flash: d.flash(w, r), Configured: admin != nil}
	identities, err := l.Q.IdentitiesOfMember(ctx, m.ID)
	if err != nil {
		view.Error = err.Error()
		return views.SSOSection(view)
	}
	managed, manageable := s.Managed(), s.Manageable(v)
	for _, id := range identities {
		a := views.LinkedAccount{IdentityID: id.ID, Subject: id.Subject, Account: views.Account{
			ID: id.Subject, Username: id.ClaimUsername.String, Name: id.ClaimName.String, Email: id.ClaimEmail.String,
		}}
		if id.Issuer != s.Issuer {
			a.OtherIssuer = id.Issuer
		}
		if admin != nil && a.OtherIssuer == "" && view.Error == "" {
			if err := func() error {
				u, err := admin.User(ctx, id.Subject)
				if err != nil || u == nil {
					return err
				}
				paths, err := admin.UserGroupPaths(ctx, u.ID)
				if err != nil {
					return err
				}
				a.Found, a.Account = true, accountOf(*u)
				a.Pending = slices.Contains(u.RequiredActions, "UPDATE_PASSWORD") || !u.EmailVerified
				for _, p := range managed {
					a.Groups = append(a.Groups, views.GroupState{
						Path: p, Label: directory.Label(p), In: slices.Contains(paths, p), MayEdit: slices.Contains(manageable, p),
					})
				}
				return nil
			}(); err != nil {
				slog.ErrorContext(ctx, "directory: member page", "lab", l.Slug, "err", err)
				view.Error = err.Error()
			}
		}
		view.Accounts = append(view.Accounts, a)
	}
	if len(view.Accounts) > 0 || admin == nil || view.Error != "" {
		return views.SSOSection(view)
	}

	links, err := linkedMembers(ctx, l, s.Issuer)
	if err != nil {
		view.Error = err.Error()
		return views.SSOSection(view)
	}
	account := func(u keycloak.User) views.Account {
		a := accountOf(u)
		if row, ok := links[u.ID]; ok {
			a.MemberID, a.MemberName = row.MemberID, labdb.DisplayName(row.FirstNames, row.LastName)
		}
		return a
	}
	if err := func() error {
		// Offered to choose from, never linked: a person makes the link.
		if email := strings.TrimSpace(m.Email.String); emailPattern.MatchString(email) {
			found, err := admin.UsersByEmail(ctx, email)
			if err != nil {
				return err
			}
			for _, u := range found {
				view.Candidates = append(view.Candidates, account(u))
			}
		}
		if q := strings.TrimSpace(r.URL.Query().Get("sso_q")); q != "" {
			if len(q) > 100 {
				q = q[:100]
			}
			view.Query, view.Searched = q, true
			found, err := admin.SearchUsers(ctx, q, 20)
			if err != nil {
				return err
			}
			for _, u := range found {
				view.Results = append(view.Results, account(u))
			}
		}
		return nil
	}(); err != nil {
		slog.ErrorContext(ctx, "directory: member page", "lab", l.Slug, "err", err)
		view.Error = err.Error()
	}
	var checked []string
	for _, g := range manageable {
		if !s.IsBoardGroup(g) {
			checked = append(checked, g)
		}
	}
	view.Invite = &views.InviteForm{
		Return: views.MemberPath(m.ID), MemberID: m.ID, Email: m.Email.String,
		FirstName: m.FirstNames.String, LastName: m.LastName.String, Username: m.Nick.String,
		Groups: choices(manageable), Checked: checked,
	}
	return views.SSOSection(view)
}
