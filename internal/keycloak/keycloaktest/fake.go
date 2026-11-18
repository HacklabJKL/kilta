// Package keycloaktest is a fake of the parts of Keycloak's Admin REST API
// that package keycloak uses, and of the client credentials grant it signs
// in with. Users and groups live in memory. It checks what a real Keycloak
// would refuse (a wrong secret, a missing token, a taken username), and
// records every change so tests can say nothing was sent.
package keycloaktest

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Fake is one realm. Serve it with httptest, at the server root: the token
// endpoint is under /realms/<realm>/ and the Admin API under /admin/realms/<realm>/.
type Fake struct {
	Realm        string
	ClientID     string
	ClientSecret string
	// Refuses every admin call with 401, as Keycloak 26.8.2 does when the
	// client lacks the kc-admin-api scope.
	RefuseTokens bool

	mu      sync.Mutex
	users   map[string]*user
	order   []string
	groups  map[string]string // path to id
	tokens  map[string]bool
	invites []Invite
	changes []string
}

type user struct {
	id, username, email, first, last string
	verified                         bool
	actions                          []string
	groups                           []string // paths
}

// Invite is one execute-actions-email.
type Invite struct {
	UserID          string
	LifespanSeconds int
	Actions         []string
}

// New makes an empty realm.
func New(realm, clientID, secret string) *Fake {
	return &Fake{Realm: realm, ClientID: clientID, ClientSecret: secret,
		users: map[string]*user{}, groups: map[string]string{}, tokens: map[string]bool{}}
}

// AddGroup creates a group and returns its id.
func (f *Fake) AddGroup(path string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := "g-" + strings.Trim(strings.ReplaceAll(path, "/", "-"), "-")
	f.groups[path] = id
	return id
}

// AddUser creates a user, with a password and a verified email, in groups.
func (f *Fake) AddUser(id, username, email, first, last string, groups ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users[id] = &user{id: id, username: username, email: email, first: first, last: last, verified: true, groups: groups}
	f.order = append(f.order, id)
}

// InGroup reports whether a user is in a group.
func (f *Fake) InGroup(userID, path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[userID]
	return ok && slices.Contains(u.groups, path)
}

// UserByUsername is a user's id, or empty.
func (f *Fake) UserByUsername(username string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if u.username == username {
			return u.id
		}
	}
	return ""
}

// Invites lists the invitations sent.
func (f *Fake) Invites() []Invite {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.invites)
}

// Changes lists every change made, such as "add u1 /members".
func (f *Fake) Changes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.changes)
}

func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mux().ServeHTTP(w, r)
}

func (f *Fake) mux() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("POST /realms/"+f.Realm+"/protocol/openid-connect/token", f.token)
	a := "/admin/realms/" + f.Realm
	m.HandleFunc("GET "+a+"/users", f.admin(f.listUsers))
	m.HandleFunc("POST "+a+"/users", f.admin(f.createUser))
	m.HandleFunc("GET "+a+"/users/{id}", f.admin(f.getUser))
	m.HandleFunc("PUT "+a+"/users/{id}/execute-actions-email", f.admin(f.executeActions))
	m.HandleFunc("GET "+a+"/users/{id}/groups", f.admin(f.userGroups))
	m.HandleFunc("PUT "+a+"/users/{id}/groups/{group}", f.admin(f.joinGroup))
	m.HandleFunc("DELETE "+a+"/users/{id}/groups/{group}", f.admin(f.leaveGroup))
	m.HandleFunc("GET "+a+"/group-by-path/{path...}", f.admin(f.groupByPath))
	m.HandleFunc("GET "+a+"/groups/{id}/members", f.admin(f.groupMembers))
	return m
}

func (f *Fake) token(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if r.PostForm.Get("grant_type") != "client_credentials" || id != f.ClientID || secret != f.ClientSecret {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]string{"error": "unauthorized_client"})
		return
	}
	t := random()
	f.mu.Lock()
	f.tokens[t] = true
	f.mu.Unlock()
	json.NewEncoder(w).Encode(map[string]any{"access_token": t, "expires_in": 300, "token_type": "Bearer"})
}

func (f *Fake) admin(h func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		ok := f.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] && !f.RefuseTokens
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		h(w, r)
	}
}

func (u *user) json(full bool) map[string]any {
	m := map[string]any{"id": u.id, "username": u.username, "enabled": true, "emailVerified": u.verified}
	if u.email != "" {
		m["email"] = u.email
	}
	if u.first != "" {
		m["firstName"] = u.first
	}
	if u.last != "" {
		m["lastName"] = u.last
	}
	if full {
		m["requiredActions"] = append([]string{}, u.actions...)
	}
	return m
}

func (f *Fake) listUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out := []map[string]any{}
	for _, id := range f.order {
		u := f.users[id]
		match := false
		switch {
		case q.Has("email"):
			match = strings.EqualFold(u.email, q.Get("email"))
		case q.Has("search"):
			s := strings.ToLower(q.Get("search"))
			for _, field := range []string{u.username, u.email, u.first, u.last} {
				match = match || (s != "" && strings.Contains(strings.ToLower(field), s))
			}
		}
		if match {
			out = append(out, u.json(false))
		}
	}
	json.NewEncoder(w).Encode(out)
}

func (f *Fake) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username, Email, FirstName, LastName string
		Enabled, EmailVerified               bool
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Username == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, u := range f.users {
		if strings.EqualFold(u.username, in.Username) || (in.Email != "" && strings.EqualFold(u.email, in.Email)) {
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{"errorMessage": "User exists with same username or email"})
			return
		}
	}
	id := fmt.Sprintf("00000000-0000-0000-0000-%012d", len(f.order)+1000)
	f.users[id] = &user{id: id, username: strings.ToLower(in.Username), email: in.Email, first: in.FirstName, last: in.LastName,
		verified: in.EmailVerified}
	f.order = append(f.order, id)
	f.changes = append(f.changes, "create "+id)
	w.Header().Set("Location", "http://"+r.Host+r.URL.Path+"/"+id)
	w.WriteHeader(http.StatusCreated)
}

func (f *Fake) getUser(w http.ResponseWriter, r *http.Request) {
	u, ok := f.users[r.PathValue("id")]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"error": "User not found"})
		return
	}
	json.NewEncoder(w).Encode(u.json(true))
}

func (f *Fake) executeActions(w http.ResponseWriter, r *http.Request) {
	u, ok := f.users[r.PathValue("id")]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	var actions []string
	json.NewDecoder(r.Body).Decode(&actions)
	life, _ := strconv.Atoi(r.URL.Query().Get("lifespan"))
	u.actions = actions
	f.invites = append(f.invites, Invite{UserID: u.id, LifespanSeconds: life, Actions: actions})
	f.changes = append(f.changes, "invite "+u.id)
	w.WriteHeader(http.StatusNoContent)
}

func (f *Fake) userGroups(w http.ResponseWriter, r *http.Request) {
	u, ok := f.users[r.PathValue("id")]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	out := []map[string]string{}
	for _, p := range u.groups {
		out = append(out, map[string]string{"id": f.groups[p], "name": p[strings.LastIndex(p, "/")+1:], "path": p})
	}
	json.NewEncoder(w).Encode(out)
}

func (f *Fake) pathOf(id string) string {
	for p, gid := range f.groups {
		if gid == id {
			return p
		}
	}
	return ""
}

func (f *Fake) joinGroup(w http.ResponseWriter, r *http.Request) {
	u, ok := f.users[r.PathValue("id")]
	p := f.pathOf(r.PathValue("group"))
	if !ok || p == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if !slices.Contains(u.groups, p) {
		u.groups = append(u.groups, p)
	}
	f.changes = append(f.changes, "add "+u.id+" "+p)
	w.WriteHeader(http.StatusNoContent)
}

func (f *Fake) leaveGroup(w http.ResponseWriter, r *http.Request) {
	u, ok := f.users[r.PathValue("id")]
	p := f.pathOf(r.PathValue("group"))
	if !ok || p == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	u.groups = slices.DeleteFunc(u.groups, func(g string) bool { return g == p })
	f.changes = append(f.changes, "remove "+u.id+" "+p)
	w.WriteHeader(http.StatusNoContent)
}

func (f *Fake) groupByPath(w http.ResponseWriter, r *http.Request) {
	p := "/" + r.PathValue("path")
	id, ok := f.groups[p]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"error": "Group path does not exist"})
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"id": id, "name": p[strings.LastIndex(p, "/")+1:], "path": p})
}

func (f *Fake) groupMembers(w http.ResponseWriter, r *http.Request) {
	p := f.pathOf(r.PathValue("id"))
	if p == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	first, _ := strconv.Atoi(r.URL.Query().Get("first"))
	max, _ := strconv.Atoi(r.URL.Query().Get("max"))
	var all []map[string]any
	for _, id := range f.order {
		if slices.Contains(f.users[id].groups, p) {
			all = append(all, f.users[id].json(false))
		}
	}
	out := []map[string]any{}
	for i := first; i < len(all) && (max == 0 || i < first+max); i++ {
		out = append(out, all[i])
	}
	json.NewEncoder(w).Encode(out)
}

func random() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}
