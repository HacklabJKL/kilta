// Package auth says who is making a request and what they may see.
//
// Sign-in is not built yet. Until it is, the server only serves pages when
// started with -dev-open, which treats everyone as the board. Never run that
// on a public address.
//
// TODO: OIDC sign-in per lab (issuer, client id and secret from the control
// database), sessions in a __Host- cookie, and Keycloak bearer tokens for
// scripts and door controllers.
package auth

import (
	"context"
	"net/http"
)

// Viewer is the person making a request.
type Viewer struct {
	Name string
	// Board members see everyone and may change things.
	Board bool
	// The viewer's own member record, if their sign-in is linked to one.
	MemberID int64
}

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

// DevOpen treats every request as the board. For local development only.
func DevOpen(next http.Handler) http.Handler {
	dev := &Viewer{Name: "Developer", Board: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(WithViewer(r.Context(), dev)))
	})
}
