package auth

import (
	"net/http"
	"time"

	"github.com/HacklabJKL/kilta/internal/lab"
)

// Flash is a short message carried from a form's handler to the page it
// redirects to: what happened, or why it did not. It travels in a signed
// cookie, so neither a crafted link nor another site can put words on a page.
type Flash struct {
	Lab  string `json:"lab"`
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

const (
	flashCookie = "kilta-flash"
	flashTTL    = 2 * time.Minute
)

// SetFlash leaves a message for the next page.
func (a *Auth) SetFlash(w http.ResponseWriter, r *http.Request, ok bool, text string) {
	value, err := sign(a.Secret, Flash{Lab: lab.FromContext(r.Context()).Slug, OK: ok, Text: text}, flashTTL)
	if err == nil {
		setCookie(w, r, flashCookie, value, flashTTL)
	}
}

// TakeFlash reads the message left for this page, if any, and clears it so
// a reload does not show it again.
func (a *Auth) TakeFlash(w http.ResponseWriter, r *http.Request) (Flash, bool) {
	raw := readCookie(r, flashCookie)
	if raw == "" {
		return Flash{}, false
	}
	clearCookie(w, r, flashCookie)
	var f Flash
	if !verify(a.Secret, raw, &f) || f.Lab != lab.FromContext(r.Context()).Slug {
		return Flash{}, false
	}
	return f, true
}
