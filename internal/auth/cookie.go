package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"time"
)

// Signed cookies. There is no session table: a cookie carries its payload and
// an expiry, with an HMAC over both. That keeps the moving parts down, at the
// cost of not being able to end one session early, which is why sessions are
// short. Signing out clears the cookie and ends the provider's session too.

// SessionTTL is how long a sign-in lasts. Removing someone from the board at
// the provider takes effect at their next sign-in, at most this much later.
const SessionTTL = 12 * time.Hour

const flowTTL = 30 * time.Minute

// Session is what the session cookie carries.
type Session struct {
	// The lab it was made for. A cookie copied to another lab's address is
	// refused, even though the same server signed it.
	Lab     string   `json:"lab"`
	Issuer  string   `json:"iss"`
	Subject string   `json:"sub"`
	Name    string   `json:"name,omitempty"`
	Roles   []string `json:"roles,omitempty"`
}

// flow is what is carried across the redirect to the provider and back.
type flow struct {
	Lab      string `json:"lab"`
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Return   string `json:"return"` // the page to go back to
}

type envelope struct {
	Expires int64           `json:"exp"`
	Payload json.RawMessage `json:"p"`
}

func sign(secret []byte, payload any, ttl time.Duration) (string, error) {
	p, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(envelope{Expires: time.Now().Add(ttl).Unix(), Payload: p})
	if err != nil {
		return "", err
	}
	b := base64.RawURLEncoding.EncodeToString(body)
	return b + "." + mac(secret, b), nil
}

// verify decodes a signed value into `into`. It reports false for a bad
// signature, a malformed value or an expired one, without saying which.
func verify(secret []byte, value string, into any) bool {
	b, given, ok := strings.Cut(value, ".")
	if !ok || !hmac.Equal([]byte(given), []byte(mac(secret, b))) {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(b)
	if err != nil {
		return false
	}
	var e envelope
	if json.Unmarshal(raw, &e) != nil || e.Expires < time.Now().Unix() {
		return false
	}
	return json.Unmarshal(e.Payload, into) == nil
}

func mac(secret []byte, s string) string {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(s))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// Cookies are __Host- prefixed, which the browser locks to this exact host,
// HTTPS and path /. A local address (localhost, *.localhost) is served over
// plain HTTP in development, where a Secure cookie would be dropped, so there
// the prefix and Secure flag are left off.
const (
	sessionCookie = "kilta-session"
	flowCookie    = "kilta-flow"
	// The provider's ID token, read only when signing out, as a hint that
	// lets the provider end its session and come straight back.
	idTokenCookie = "kilta-id-token"
)

// Local reports whether a request is to a local development address over
// plain HTTP. Everything else is HTTPS, directly or behind a proxy.
func Local(r *http.Request) bool {
	if r.TLS != nil {
		return false
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "127.0.0.1" || host == "::1"
}

// Origin is the address the browser sees, for redirects to come back to.
func Origin(r *http.Request) string {
	if Local(r) {
		return "http://" + r.Host
	}
	return "https://" + r.Host
}

func cookieName(r *http.Request, name string) string {
	if Local(r) {
		return name
	}
	return "__Host-" + name
}

func setCookie(w http.ResponseWriter, r *http.Request, name, value string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName(r, name), Value: value, Path: "/",
		MaxAge: int(ttl.Seconds()), HttpOnly: true, Secure: !Local(r),
		// Lax, not Strict: the provider's callback arrives as a cross-site
		// redirect, and Strict would leave the flow cookie behind.
		SameSite: http.SameSiteLaxMode,
	})
}

func clearCookie(w http.ResponseWriter, r *http.Request, name string) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName(r, name), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: !Local(r), SameSite: http.SameSiteLaxMode,
	})
}

func readCookie(r *http.Request, name string) string {
	c, err := r.Cookie(cookieName(r, name))
	if err != nil {
		return ""
	}
	return c.Value
}
