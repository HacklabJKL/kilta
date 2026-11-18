// Package keycloak is a small client for the Keycloak Admin REST API.
//
// It covers what the Access pages need and nothing more: find users, create
// a user, email them an invitation, and add or remove them from groups.
// Signing in does not use it: Kilta signs people in with any OIDC provider.
// Managing accounts has no standard, so this part knows it is Keycloak.
//
// It authenticates as a service account (the client credentials grant) on a
// confidential client of its own, separate from the sign-in client. The
// service account needs these client roles of realm-management: view-users,
// query-users, query-groups and manage-users. Since Keycloak 26.8.2 its
// client also needs the built-in kc-admin-api client scope, or the Admin API
// refuses every token with a 401.
//
// manage-users is realm-wide. Which groups Kilta may change is decided by
// package directory before anything is sent here, so a bug here could do more
// than the pages ever offer.
package keycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config is how to reach a realm's Admin API.
type Config struct {
	// The server root, e.g. https://sso.hacklab.fi.
	BaseURL      string
	Realm        string
	ClientID     string
	ClientSecret string
}

// RealmOf splits a Keycloak issuer, https://sso.hacklab.fi/realms/jyvaskyla,
// into the server root and the realm. ok is false for an issuer that is not
// laid out the way Keycloak lays them out.
func RealmOf(issuer string) (base, realm string, ok bool) {
	u, err := url.Parse(strings.TrimSuffix(issuer, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" {
		return "", "", false
	}
	i := strings.LastIndex(u.Path, "/realms/")
	if i < 0 {
		return "", "", false
	}
	realm = u.Path[i+len("/realms/"):]
	if realm == "" || strings.Contains(realm, "/") {
		return "", "", false
	}
	u.Path = u.Path[:i]
	return u.String(), realm, true
}

// User is a user as the Admin API describes them. The brief form, which
// listings return, has no RequiredActions.
type User struct {
	ID              string   `json:"id"`
	Username        string   `json:"username"`
	Email           string   `json:"email,omitempty"`
	FirstName       string   `json:"firstName,omitempty"`
	LastName        string   `json:"lastName,omitempty"`
	Enabled         bool     `json:"enabled"`
	EmailVerified   bool     `json:"emailVerified"`
	RequiredActions []string `json:"requiredActions,omitempty"`
}

// Name is the user's full name, or empty.
func (u User) Name() string {
	return strings.TrimSpace(u.FirstName + " " + u.LastName)
}

// Label names a user in the change log: username, and email if any.
func (u User) Label() string {
	if u.Email != "" {
		return u.Username + " (" + u.Email + ")"
	}
	return u.Username
}

// Group is a group in the realm.
type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// NewUser is a user to create.
type NewUser struct {
	Username  string `json:"username"`
	Email     string `json:"email"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
}

// Error is an answer from Keycloak other than success. Message is meant for
// the person who has to fix it: it says which setting is likely wrong.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// HasStatus reports whether err is an Error with that status.
func HasStatus(err error, status int) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == status
}

// Admins keeps one client per configuration, so access tokens and group
// lookups are reused between requests. Labs on the same realm with the same
// client share one.
type Admins struct {
	client *http.Client

	mu  sync.Mutex
	all map[Config]*Admin
}

// NewAdmins makes an empty set. client is used for every request; nil means
// one with a fifteen second timeout.
func NewAdmins(client *http.Client) *Admins {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &Admins{client: client, all: map[Config]*Admin{}}
}

// For is the client for a configuration.
func (a *Admins) For(c Config) *Admin {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ad, ok := a.all[c]; ok {
		return ad
	}
	ad := New(c, a.client)
	a.all[c] = ad
	return ad
}

// Admin talks to one realm's Admin API.
type Admin struct {
	cfg    Config
	client *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
	groups  map[string]cachedGroup
}

type cachedGroup struct {
	group Group
	at    time.Time
}

// How long a group found by path is remembered. Groups are rarely renamed,
// and every page lists several.
const groupCache = 5 * time.Minute

const page = 100

// New makes a client. client nil means http.DefaultClient.
func New(c Config, client *http.Client) *Admin {
	if client == nil {
		client = http.DefaultClient
	}
	c.BaseURL = strings.TrimSuffix(c.BaseURL, "/")
	return &Admin{cfg: c, client: client, groups: map[string]cachedGroup{}}
}

// ----------------------------------------------------------------- users

// SearchUsers searches usernames, emails, first and last names.
func (a *Admin) SearchUsers(ctx context.Context, query string, max int) ([]User, error) {
	var out []User
	err := a.json(ctx, http.MethodGet, "/users", url.Values{
		"search": {query}, "max": {strconv.Itoa(max)}, "briefRepresentation": {"true"},
	}, nil, &out)
	return out, err
}

// UsersByEmail finds the users with exactly this email.
func (a *Admin) UsersByEmail(ctx context.Context, email string) ([]User, error) {
	var out []User
	err := a.json(ctx, http.MethodGet, "/users", url.Values{
		"email": {email}, "exact": {"true"}, "briefRepresentation": {"true"},
	}, nil, &out)
	return out, err
}

// User is the full user, or nil if there is no such user.
func (a *Admin) User(ctx context.Context, id string) (*User, error) {
	var u User
	err := a.json(ctx, http.MethodGet, "/users/"+url.PathEscape(id), nil, nil, &u)
	if HasStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// CreateUser creates an enabled user with no password and returns their id,
// which is also the subject their tokens will carry. A username or email
// that is taken is an Error with status 409.
func (a *Admin) CreateUser(ctx context.Context, u NewUser) (string, error) {
	body := struct {
		NewUser
		Enabled       bool `json:"enabled"`
		EmailVerified bool `json:"emailVerified"`
	}{NewUser: u, Enabled: true}
	res, err := a.do(ctx, http.MethodPost, "/users", nil, body)
	if err != nil {
		return "", err
	}
	id, _ := url.PathUnescape(path.Base(res.Header.Get("Location")))
	if id == "" || id == "." || id == "/" {
		return "", &Error{Status: res.StatusCode, Message: "Keycloak created the user but did not say its id"}
	}
	return id, nil
}

// SendInvite emails the user a link to set their password and verify their
// address. This is the invitation, and also how to send it again. It needs
// SMTP set up in the realm.
func (a *Admin) SendInvite(ctx context.Context, userID string, lifespan time.Duration) error {
	_, err := a.do(ctx, http.MethodPut, "/users/"+url.PathEscape(userID)+"/execute-actions-email",
		url.Values{"lifespan": {strconv.Itoa(int(lifespan.Seconds()))}},
		[]string{"VERIFY_EMAIL", "UPDATE_PASSWORD"})
	return err
}

// ---------------------------------------------------------------- groups

// GroupByPath looks a group up by its path, such as /members. ok is false if
// it does not exist.
func (a *Admin) GroupByPath(ctx context.Context, p string) (g Group, ok bool, err error) {
	a.mu.Lock()
	c, cached := a.groups[p]
	a.mu.Unlock()
	if cached && time.Since(c.at) < groupCache {
		return c.group, true, nil
	}
	var segs []string
	for _, s := range strings.Split(p, "/") {
		if s != "" {
			segs = append(segs, url.PathEscape(s))
		}
	}
	err = a.json(ctx, http.MethodGet, "/group-by-path/"+strings.Join(segs, "/"), nil, nil, &g)
	if HasStatus(err, http.StatusNotFound) {
		return Group{}, false, nil
	}
	if err != nil {
		return Group{}, false, err
	}
	a.mu.Lock()
	a.groups[p] = cachedGroup{group: g, at: time.Now()}
	a.mu.Unlock()
	return g, true, nil
}

// GroupMembers lists everyone directly in a group.
func (a *Admin) GroupMembers(ctx context.Context, groupID string) ([]User, error) {
	var out []User
	for first := 0; ; first += page {
		var batch []User
		if err := a.json(ctx, http.MethodGet, "/groups/"+url.PathEscape(groupID)+"/members", url.Values{
			"first": {strconv.Itoa(first)}, "max": {strconv.Itoa(page)}, "briefRepresentation": {"true"},
		}, nil, &batch); err != nil {
			return nil, err
		}
		out = append(out, batch...)
		if len(batch) < page {
			return out, nil
		}
	}
}

// UserGroupPaths lists the paths of the groups a user is directly in.
func (a *Admin) UserGroupPaths(ctx context.Context, userID string) ([]string, error) {
	var groups []Group
	if err := a.json(ctx, http.MethodGet, "/users/"+url.PathEscape(userID)+"/groups", url.Values{
		"briefRepresentation": {"true"}, "max": {"500"},
	}, nil, &groups); err != nil {
		return nil, err
	}
	paths := make([]string, len(groups))
	for i, g := range groups {
		paths[i] = g.Path
	}
	return paths, nil
}

// AddToGroup puts a user in a group. Adding someone already in it is fine.
func (a *Admin) AddToGroup(ctx context.Context, userID, groupID string) error {
	_, err := a.do(ctx, http.MethodPut, "/users/"+url.PathEscape(userID)+"/groups/"+url.PathEscape(groupID), nil, nil)
	return err
}

// RemoveFromGroup takes a user out of a group.
func (a *Admin) RemoveFromGroup(ctx context.Context, userID, groupID string) error {
	_, err := a.do(ctx, http.MethodDelete, "/users/"+url.PathEscape(userID)+"/groups/"+url.PathEscape(groupID), nil, nil)
	return err
}

// Check gets a token, so a wrong client id or secret is found when it is
// configured rather than on the first page view.
func (a *Admin) Check(ctx context.Context) error {
	_, err := a.accessToken(ctx, true)
	return err
}

// -------------------------------------------------------------- plumbing

func (a *Admin) tokenURL() string {
	return a.cfg.BaseURL + "/realms/" + url.PathEscape(a.cfg.Realm) + "/protocol/openid-connect/token"
}

func (a *Admin) accessToken(ctx context.Context, fresh bool) (string, error) {
	a.mu.Lock()
	if !fresh && a.token != "" && time.Now().Before(a.expires) {
		t := a.token
		a.mu.Unlock()
		return t, nil
	}
	a.mu.Unlock()

	// The secret in the form rather than Basic: Keycloak accepts both, and
	// the form needs no extra encoding rules.
	form := url.Values{
		"grant_type": {"client_credentials"}, "client_id": {a.cfg.ClientID}, "client_secret": {a.cfg.ClientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.tokenURL(), strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("reaching Keycloak: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", &Error{Status: res.StatusCode, Message: fmt.Sprintf(
			"Keycloak admin sign-in failed (%d). Check the directory client id and secret, and that the client has a service account.", res.StatusCode)}
	}
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil || body.AccessToken == "" {
		return "", &Error{Status: res.StatusCode, Message: "Keycloak gave no admin access token"}
	}
	// Renewed half a minute early, so a token never expires mid-request.
	life := max(time.Duration(body.ExpiresIn)*time.Second-30*time.Second, 5*time.Second)
	a.mu.Lock()
	a.token, a.expires = body.AccessToken, time.Now().Add(life)
	a.mu.Unlock()
	return body.AccessToken, nil
}

func (a *Admin) do(ctx context.Context, method, p string, query url.Values, body any) (*http.Response, error) {
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	u := a.cfg.BaseURL + "/admin/realms/" + url.PathEscape(a.cfg.Realm) + p
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	for attempt := 0; ; attempt++ {
		token, err := a.accessToken(ctx, attempt > 0)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := a.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("reaching Keycloak: %w", err)
		}
		// A token revoked or rotated early: get a new one and try once more.
		if res.StatusCode == http.StatusUnauthorized && attempt == 0 {
			res.Body.Close()
			continue
		}
		if res.StatusCode >= 300 {
			defer res.Body.Close()
			return nil, describe(res, method)
		}
		return res, nil
	}
}

func (a *Admin) json(ctx context.Context, method, p string, query url.Values, body, into any) error {
	res, err := a.do(ctx, method, p, query, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(into); err != nil {
		return fmt.Errorf("reading Keycloak's answer: %w", err)
	}
	return nil
}

// describe turns a failed answer into an Error that says what to fix, with
// Keycloak's own words where it gives some.
func describe(res *http.Response, method string) error {
	var body struct {
		ErrorMessage     string `json:"errorMessage"`
		ErrorDescription string `json:"error_description"`
		Error            string `json:"error"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&body)
	detail := body.ErrorMessage
	if detail == "" {
		detail = body.ErrorDescription
	}
	if detail == "" {
		detail = body.Error
	}
	if len(detail) > 200 {
		detail = detail[:200]
	}
	e := &Error{Status: res.StatusCode}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		// The token was just issued, so this is almost always the Admin API
		// audience check added in Keycloak 26.8.2.
		e.Message = "Keycloak refused the admin token (401). Since Keycloak 26.8.2 the directory client needs the kc-admin-api client scope as a default scope."
	case res.StatusCode == http.StatusForbidden:
		e.Message = fmt.Sprintf("Keycloak refused %s (403). The directory client's service account is missing a realm-management role.", method)
		if detail != "" {
			e.Message += " " + detail
		}
	case detail != "":
		e.Message = "Keycloak: " + detail
	default:
		e.Message = fmt.Sprintf("Keycloak answered %d to %s", res.StatusCode, method)
	}
	return e
}
