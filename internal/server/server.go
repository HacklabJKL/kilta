// Package server puts the pages, the API and the middleware together.
package server

import (
	_ "embed"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/HacklabJKL/kilta/internal/api"
	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/web"
)

// apiDocs opens the API reference at /api/docs: how to get and keep a token.
//
//go:embed apidocs.md
var apiDocs string

// Version is set at build time.
var Version = "dev"

// Options change how the server behaves.
type Options struct {
	// Signs people in. Required.
	Auth *auth.Auth
	// DevOpen treats every request as the board. Local development only.
	DevOpen bool
}

// New is the whole app as one handler.
//
// /healthz answers on any address, for the platform's health checks. Every
// other request first has its lab found from the Host header, then its
// viewer (from a session or a bearer token) and its language.
func New(labs *lab.Registry, opts Options) http.Handler {
	mux := http.NewServeMux()

	config := huma.DefaultConfig("Kilta", Version)
	config.Info.Description = apiDocs
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearer": {
			Type: "http", Scheme: "bearer", BearerFormat: "JWT",
			Description: "An access token from the lab's sign-in provider. See Signing in.",
		},
	}
	// Every operation under /api/ takes a token; the provider metadata does not.
	config.OnAddOperation = append(config.OnAddOperation, func(_ *huma.OpenAPI, op *huma.Operation) {
		if strings.HasPrefix(op.Path, "/api/") && op.Security == nil {
			op.Security = []map[string][]string{{"bearer": {}}}
		}
	})
	config.OpenAPIPath = "/api/openapi"
	config.DocsPath = "/api/docs"
	config.SchemasPath = "/api/schemas"
	api.Register(humago.New(mux, config))

	web.Register(mux, opts.Auth)

	var h http.Handler = mux
	h = withLanguage(h)
	if opts.DevOpen {
		h = auth.DevOpen(h)
	} else {
		h = opts.Auth.Middleware(h)
	}
	// Refuses form posts from other sites (Go's own CSRF protection, from the
	// browser's Sec-Fetch-Site and Origin headers). Scripts calling the API
	// send neither and are not affected.
	h = http.NewCrossOriginProtection().Handler(h)
	h = labs.Middleware(h)

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := labs.Ping(r.Context()); err != nil {
			http.Error(w, "control database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok\n"))
	})
	root.Handle("/", h)
	return securityHeaders(root)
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
		if !auth.Local(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
