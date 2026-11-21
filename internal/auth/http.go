package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/lab"
)

// Auth signs people in and works out who each request is from.
type Auth struct {
	// Signs session cookies. At least 32 random bytes, the same for every
	// lab; each cookie also names its lab, so it only works there.
	Secret    []byte
	Providers *Providers
	Pages     Pages
}

// Pages are the few pages sign-in shows itself. Package web renders them.
type Pages struct {
	// The way back from the provider came without a valid flow cookie: the
	// link was used already, or is too old. Reloading would not help.
	Expired func(w http.ResponseWriter, r *http.Request)
	// Sign-in did not work, for a reason the person cannot fix by retrying
	// at once.
	Failed func(w http.ResponseWriter, r *http.Request, status int)
}

// Middleware puts the viewer in the request's context: from a bearer token
// on /api/, otherwise from the session cookie. It never refuses a request
// that has neither; the handlers decide what someone who is not signed in
// gets. A bad bearer token is refused rather than falling back to a cookie.
func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		l := lab.FromContext(ctx)
		cfg, ok := ConfigOf(l.Lab)

		if strings.HasPrefix(r.URL.Path, "/api/") {
			if token := BearerToken(r.Header.Get("Authorization")); token != "" {
				if !ok {
					apiError(w, http.StatusUnauthorized, "sign-in is not set up for this lab")
					return
				}
				id, err := a.Providers.verifyAccessToken(ctx, cfg, token)
				if errors.Is(err, ErrBadToken) {
					slog.WarnContext(ctx, "api: bearer token refused", "lab", l.Slug, "reason", err)
					w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s%s", error="invalid_token"`, Origin(r), ProtectedResourcePath))
					apiError(w, http.StatusUnauthorized, "invalid token")
					return
				}
				if err != nil {
					slog.ErrorContext(ctx, "api: cannot verify bearer tokens", "lab", l.Slug, "err", err)
					apiError(w, http.StatusServiceUnavailable, "sign-in provider unavailable")
					return
				}
				v, err := viewer(ctx, l, cfg, id.Issuer, id.Subject, displayName(id), id.Roles)
				if err != nil {
					slog.ErrorContext(ctx, "api: looking up the viewer", "err", err)
					apiError(w, http.StatusInternalServerError, "internal error")
					return
				}
				next.ServeHTTP(w, r.WithContext(WithViewer(ctx, v)))
				return
			}
		}

		var s Session
		if ok && verify(a.Secret, readCookie(r, sessionCookie), &s) && s.Lab == l.Slug && s.Issuer == cfg.Issuer {
			v, err := viewer(ctx, l, cfg, s.Issuer, s.Subject, s.Name, s.Roles)
			if err != nil {
				slog.ErrorContext(ctx, "looking up the viewer", "err", err)
				http.Error(w, "Internal error", http.StatusInternalServerError)
				return
			}
			ctx = WithViewer(ctx, v)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// viewer works out which member someone is and whether they are the board.
// It reads the database on every request, so linking someone or granting a
// local role takes effect at once.
func viewer(ctx context.Context, l *lab.Lab, cfg Config, issuer, subject, name string, roles []string) (*Viewer, error) {
	v := &Viewer{Name: name, Issuer: issuer, Subject: subject, Roles: roles, Board: cfg.IsBoard(roles),
		DirectoryAdmin: cfg.IsDirectoryAdmin(roles), Door: cfg.IsDoor(roles)}
	id, err := l.Q.MemberByIdentity(ctx, labdb.MemberByIdentityParams{Issuer: issuer, Subject: subject})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	v.MemberID = id
	if id != 0 && !v.Board {
		has, err := l.Q.HasRole(ctx, labdb.HasRoleParams{MemberID: id, Role: "board"})
		if err != nil {
			return nil, err
		}
		v.Board = has == 1
	}
	return v, nil
}

// LoginURL is where to send someone who must sign in, coming back to r's page.
func LoginURL(r *http.Request) string {
	return "/auth/login?return=" + url.QueryEscape(r.URL.RequestURI())
}

// Login sends the browser to the lab's provider.
func (a *Auth) Login(w http.ResponseWriter, r *http.Request) {
	l := lab.FromContext(r.Context())
	cfg, ok := ConfigOf(l.Lab)
	if !ok {
		a.Pages.Failed(w, r, http.StatusServiceUnavailable)
		return
	}
	target, f, err := a.Providers.begin(cfg, Origin(r)+"/auth/callback")
	if err != nil {
		slog.ErrorContext(r.Context(), "auth: cannot start sign-in", "lab", l.Slug, "err", err)
		a.Pages.Failed(w, r, http.StatusServiceUnavailable)
		return
	}
	f.Lab, f.Return = l.Slug, safeReturn(r.URL.Query().Get("return"))
	value, err := sign(a.Secret, f, flowTTL)
	if err != nil {
		a.Pages.Failed(w, r, http.StatusInternalServerError)
		return
	}
	setCookie(w, r, flowCookie, value, flowTTL)
	http.Redirect(w, r, target, http.StatusFound)
}

// Callback is where the provider sends the browser back.
func (a *Auth) Callback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	cfg, ok := ConfigOf(l.Lab)
	q := r.URL.Query()
	if e := q.Get("error"); e != "" || !ok {
		slog.WarnContext(ctx, "auth: callback with an error", "lab", l.Slug, "error", truncate(e, 64))
		a.Pages.Failed(w, r, http.StatusBadRequest)
		return
	}

	var f flow
	if !verify(a.Secret, readCookie(r, flowCookie), &f) || f.Lab != l.Slug {
		// A reload or the back button replays a callback whose flow cookie
		// is spent. Someone signed in already just goes on.
		if FromContext(ctx) != nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		a.Pages.Expired(w, r)
		return
	}
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(f.State)) != 1 || q.Get("code") == "" {
		slog.WarnContext(ctx, "auth: callback state mismatch", "lab", l.Slug)
		a.Pages.Failed(w, r, http.StatusBadRequest)
		return
	}

	id, err := a.Providers.complete(ctx, cfg, Origin(r)+"/auth/callback", q.Get("code"), f)
	if err != nil {
		slog.ErrorContext(ctx, "auth: sign-in failed", "lab", l.Slug, "err", err)
		a.Pages.Failed(w, r, http.StatusBadGateway)
		return
	}
	value, err := sign(a.Secret, Session{
		Lab: l.Slug, Issuer: id.Issuer, Subject: id.Subject, Name: displayName(id), Roles: id.Roles,
	}, SessionTTL)
	if err != nil {
		a.Pages.Failed(w, r, http.StatusInternalServerError)
		return
	}
	clearCookie(w, r, flowCookie)
	setCookie(w, r, sessionCookie, value, SessionTTL)
	setCookie(w, r, idTokenCookie, id.idToken, SessionTTL)
	// Role names, never tokens: enough to see why someone does or does not
	// get access, without logging anything that grants it.
	slog.InfoContext(ctx, "auth: signed in", "lab", l.Slug, "roles", strings.Join(id.Roles, ","))
	http.Redirect(w, r, f.Return, http.StatusSeeOther)
}

// Logout clears the session and ends the provider's session too.
func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	l := lab.FromContext(r.Context())
	hint := readCookie(r, idTokenCookie)
	clearCookie(w, r, sessionCookie)
	clearCookie(w, r, idTokenCookie)
	back := Origin(r) + "/auth/signed-out"
	target := "/auth/signed-out"
	if cfg, ok := ConfigOf(l.Lab); ok {
		if u := a.Providers.logoutURL(cfg, back, hint); u != "" {
			target = u
		}
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func displayName(id identity) string {
	switch {
	case id.Name != "":
		return id.Name
	case id.Username != "":
		return id.Username
	}
	return id.Email
}

// safeReturn keeps a return address on this site.
func safeReturn(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, `/\`) {
		return "/"
	}
	return p
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// apiError answers in the same problem+json shape as the API's own errors.
func apiError(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"status": status, "title": http.StatusText(status), "detail": detail})
}
