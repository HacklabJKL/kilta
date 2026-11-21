package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Scripts, such as a command-line client or a door controller, cannot sign in
// with a browser. They get an access token from the lab's provider themselves
// (a person with the device grant, a machine with client credentials) and send
// it as Authorization: Bearer. Only paths under /api/ accept one.
//
// A token is accepted when it is signed by the lab's provider, not expired,
// an access token (typ Bearer, not an ID or refresh token), and issued to one
// of the lab's api_clients. A token some other service got for its own use is
// refused, even though the same provider signed it.

// ProtectedResourcePath is where a lab names its provider, as OAuth 2.0
// Protected Resource Metadata (RFC 9728), so a script can find where to get a
// token from the lab's address alone. A refused token's 401 points to it.
const ProtectedResourcePath = "/.well-known/oauth-protected-resource"

// ErrBadToken means a token was refused. The caller is never told more.
var ErrBadToken = errors.New("invalid token")

var bearerRE = regexp.MustCompile(`(?i)^Bearer\s+(\S+)\s*$`)

// BearerToken is the token from an Authorization header, or "".
func BearerToken(header string) string {
	if m := bearerRE.FindStringSubmatch(header); m != nil {
		return m[1]
	}
	return ""
}

func (p *Providers) verifyAccessToken(ctx context.Context, c Config, raw string) (identity, error) {
	prov, err := p.get(c.Issuer)
	if err != nil {
		return identity{}, err
	}
	t, err := prov.Verifier(&oidc.Config{SkipClientIDCheck: true}).Verify(p.ctx(ctx), raw)
	if err != nil {
		return identity{}, fmt.Errorf("%w: %v", ErrBadToken, err)
	}
	var claims map[string]any
	if err := t.Claims(&claims); err != nil {
		return identity{}, fmt.Errorf("%w: %v", ErrBadToken, err)
	}
	if typ, _ := claims["typ"].(string); typ != "Bearer" {
		return identity{}, fmt.Errorf("%w: not an access token (typ %q)", ErrBadToken, typ)
	}
	azp, _ := claims["azp"].(string)
	if !slices.Contains(c.APIClients, azp) {
		return identity{}, fmt.Errorf("%w: issued to %q, not an API client", ErrBadToken, azp)
	}
	if t.Subject == "" {
		return identity{}, fmt.Errorf("%w: no subject", ErrBadToken)
	}
	return identityFrom(prov, t.Issuer, t.Subject, claims), nil
}
