// Package server puts the pages, the API and the middleware together.
package server

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/HacklabJKL/kilta/internal/api"
	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/web"
)

// Version is set at build time.
var Version = "dev"

// Options change how the server behaves.
type Options struct {
	// DevOpen treats every request as the board. Local development only.
	DevOpen bool
}

// New is the whole app as one handler. Every request first has its lab found
// from the Host header, then its viewer and language.
func New(labs *lab.Registry, opts Options) http.Handler {
	mux := http.NewServeMux()

	config := huma.DefaultConfig("Kilta", Version)
	config.Info.Description = "Membership register for hacklabs. Every lab has its own address, and the API only ever sees the lab it was called on."
	config.OpenAPIPath = "/api/openapi"
	config.DocsPath = "/api/docs"
	config.SchemasPath = "/api/schemas"
	api.Register(humago.New(mux, config))

	web.Register(mux)

	var h http.Handler = mux
	h = withLanguage(h)
	if opts.DevOpen {
		h = auth.DevOpen(h)
	}
	h = labs.Middleware(h)
	return securityHeaders(h)
}

func withLanguage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l := i18n.Choose(r, i18n.Lang(lab.FromContext(r.Context()).DefaultLanguage))
		next.ServeHTTP(w, r.WithContext(i18n.WithLang(r.Context(), l)))
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}
