Membership register for hacklabs. Every lab has its own address, and the API
only ever sees the lab it was called on. Money is always integer cents.

# Signing in

Kilta issues no tokens. Get an access token from the lab's own sign-in
provider and send it as `Authorization: Bearer <token>`. The token must come
from one of the lab's API clients; ask the board which client ID to use. It
may do what its holder may do: a board member's token sees every member, a
door's may only check access.

The lab's address names its provider:

```sh
curl https://jyvaskyla.kilta.hacklab.fi/.well-known/oauth-protected-resource
# {"authorization_servers": ["https://sso.hacklab.fi/realms/jyvaskyla"], …}
```

The examples below use that issuer's Keycloak endpoints:

```sh
TOKEN=https://sso.hacklab.fi/realms/jyvaskyla/protocol/openid-connect/token
```

**A person** uses the device grant with the public client: the script shows a
link, the person approves it in a browser, and the script polls `$TOKEN` with
the `device_code` until the tokens arrive.

```sh
curl -s https://sso.hacklab.fi/realms/jyvaskyla/protocol/openid-connect/auth/device \
  -d client_id=kilta-cli -d 'scope=openid offline_access'
curl -s "$TOKEN" -d grant_type=urn:ietf:params:oauth:grant-type:device_code \
  -d client_id=kilta-cli -d device_code="$device_code"
```

**A machine**, such as a door controller, gets a client of its own from the
lab's administrator, with a secret and only the roles it needs:

```sh
curl -s "$TOKEN" -d grant_type=client_credentials \
  -d client_id=jkl-door -d client_secret="$CLIENT_SECRET"
```

# Staying signed in

Access tokens last a few minutes (`expires_in`). Reuse one until it is about
to expire, then get a new one. A refused token gets `401`; get a new one and
retry once.

A machine gets a new token with its secret again. A person's script uses the
refresh token instead:

```sh
curl -s "$TOKEN" -d grant_type=refresh_token \
  -d client_id=kilta-cli -d refresh_token="$refresh_token"
```

Each refresh returns a new refresh token: keep the newest. With
`offline_access`, it survives the person signing out and lasts as long as it
is used at least every 30 days, so a long-running consumer can stay signed in
without anyone present. When a refresh fails with `invalid_grant`, a person
has to sign it in again. Keep refresh tokens as secret as passwords, and never
send them to Kilta.
