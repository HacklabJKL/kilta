package api

// How a script finds where to get a token: OAuth 2.0 Protected Resource
// Metadata (RFC 9728), naming the lab's sign-in provider.

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/lab"
)

// ProtectedResource is RFC 9728's metadata for the lab's API.
type ProtectedResource struct {
	Resource               string   `json:"resource" doc:"The lab's own address, the one this was asked on." example:"https://jyvaskyla.kilta.hacklab.fi"`
	AuthorizationServers   []string `json:"authorization_servers" doc:"The lab's sign-in provider: its OpenID Connect issuer. Its discovery document, at <issuer>/.well-known/openid-configuration, names the token and device authorization endpoints." example:"[\"https://sso.hacklab.fi/realms/jyvaskyla\"]"`
	BearerMethodsSupported []string `json:"bearer_methods_supported" doc:"Only the Authorization header." example:"[\"header\"]"`
	ResourceName           string   `json:"resource_name" example:"Hacklab Jyväskylä"`
	ResourceDocumentation  string   `json:"resource_documentation" example:"https://jyvaskyla.kilta.hacklab.fi/api/docs"`
}

type protectedResourceInput struct {
	origin string
}

// Resolve notes the address the request came to, as auth.Origin sees it.
func (in *protectedResourceInput) Resolve(ctx huma.Context) []error {
	in.origin = auth.Origin(&http.Request{Host: ctx.Host()})
	return nil
}

type protectedResourceOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         ProtectedResource
}

func registerSignIn(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-protected-resource-metadata",
		Method:      http.MethodGet,
		Path:        auth.ProtectedResourcePath,
		Summary:     "Find the lab's sign-in provider",
		Description: "Where to get an access token for this lab, as OAuth 2.0 Protected Resource Metadata (RFC 9728). " +
			"Needs no token. Each lab has its own provider, so ask the lab's own address. " +
			"404 if the lab has no sign-in set up yet.",
		Tags: []string{"Signing in"},
	}, getProtectedResource)
}

func getProtectedResource(ctx context.Context, in *protectedResourceInput) (*protectedResourceOutput, error) {
	l := lab.FromContext(ctx)
	cfg, ok := auth.ConfigOf(l.Lab)
	if !ok {
		return nil, huma.Error404NotFound("sign-in is not set up for this lab")
	}
	return &protectedResourceOutput{
		CacheControl: "public, max-age=3600",
		Body: ProtectedResource{
			Resource:               in.origin,
			AuthorizationServers:   []string{cfg.Issuer},
			BearerMethodsSupported: []string{"header"},
			ResourceName:           l.Name,
			ResourceDocumentation:  in.origin + "/api/docs",
		},
	}, nil
}
