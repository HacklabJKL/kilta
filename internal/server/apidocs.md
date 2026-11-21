Membership register for hacklabs. Every lab has its own address, and the API
only ever sees the lab it was called on. Money is always integer cents.

The examples use Hacklab Jyväskylä's addresses: use your own lab's.

# Signing in

Kilta keeps no passwords and issues no tokens. Each lab signs people in with
its own OpenID Connect provider (for Hacklab Finland's labs, the lab's realm in
the Keycloak at `sso.hacklab.fi`). A script gets an **access token** from that
provider and sends it with every request:

```http
GET /api/members HTTP/1.1
Host: jyvaskyla.kilta.hacklab.fi
Authorization: Bearer eyJhbGciOiJSUzI1NiIs…
```

Kilta accepts a token when it is

- signed by the lab's provider and not expired,
- an access token: an ID token or a refresh token is refused, and
- issued to one of the lab's **API clients**, the OAuth clients the lab has
  listed. A token another service got for its own use is refused, even though
  the same provider signed it.

A token may do what its holder may do. A person's token sees what they would
see in the browser: the board's sees every member, a member's only themselves.
A door's token may only call `POST /api/access/check`.

A refused token gets `401` with `WWW-Authenticate: Bearer error="invalid_token"`
and nothing more about why. A token that is fine but not allowed to do
something gets `403`, and a new token will not change that.

## 1. Find the provider

The lab's own address names its provider
([RFC 9728](https://www.rfc-editor.org/rfc/rfc9728)):

```sh
curl https://jyvaskyla.kilta.hacklab.fi/.well-known/oauth-protected-resource
```

```json
{
  "resource": "https://jyvaskyla.kilta.hacklab.fi",
  "authorization_servers": ["https://sso.hacklab.fi/realms/jyvaskyla"],
  "bearer_methods_supported": ["header"],
  "resource_name": "Hacklab Jyväskylä",
  "resource_documentation": "https://jyvaskyla.kilta.hacklab.fi/api/docs"
}
```

The provider's discovery document, at the issuer plus
`/.well-known/openid-configuration`, names its `token_endpoint`,
`device_authorization_endpoint` and `revocation_endpoint`. In Keycloak they
are:

```sh
ISSUER=https://sso.hacklab.fi/realms/jyvaskyla
TOKEN_ENDPOINT=$ISSUER/protocol/openid-connect/token
DEVICE_ENDPOINT=$ISSUER/protocol/openid-connect/auth/device
REVOCATION_ENDPOINT=$ISSUER/protocol/openid-connect/revoke
```

You also need a **client ID**, one of the lab's API clients. Ask the board:
usually `kilta-cli` for a script a person runs, and a client of its own for
each machine.

## 2a. A person: the device grant

A script someone runs as themselves uses the public client, which has no
secret, and the OAuth 2.0 device authorization grant
([RFC 8628](https://www.rfc-editor.org/rfc/rfc8628)). The script shows a link
and a code; the person opens the link in any browser, signs in as they always
do, and approves.

```sh
curl -s "$DEVICE_ENDPOINT" -d client_id=kilta-cli -d 'scope=openid offline_access'
```

```json
{
  "device_code": "Wq3…",
  "user_code": "WDJB-MJHT",
  "verification_uri": "https://sso.hacklab.fi/realms/jyvaskyla/device",
  "verification_uri_complete": "https://sso.hacklab.fi/realms/jyvaskyla/device?user_code=WDJB-MJHT",
  "expires_in": 600,
  "interval": 5
}
```

Show `verification_uri_complete` (or `verification_uri` and `user_code`), then
ask for the token every `interval` seconds:

```sh
curl -s "$TOKEN_ENDPOINT" -d grant_type=urn:ietf:params:oauth:grant-type:device_code \
  -d client_id=kilta-cli -d device_code="$device_code"
```

| `error` | Means |
|---|---|
| `authorization_pending` | not approved yet: ask again after `interval` |
| `slow_down` | add 5 seconds to `interval`, then ask again |
| `access_denied` | the person said no: stop |
| `expired_token` | too late: start over |

Once the person approves, the answer is the tokens:

```json
{
  "access_token": "eyJhbGciOiJSUzI1NiIs…",
  "expires_in": 300,
  "refresh_token": "eyJhbGciOiJIUzUxMiIs…",
  "refresh_expires_in": 0,
  "token_type": "Bearer",
  "scope": "openid offline_access profile email"
}
```

`offline_access` asks for a refresh token that outlives the person's sign-in
at the provider (see *Staying signed in*). Leave it out for a script that only
runs for a moment.

## 2b. A machine: client credentials

A door controller, or anything else that runs unattended, is not a person and
should not use a person's account: a board member's token in a door would let
the door read every member's finances. It gets a confidential client of its
own, with a secret, whose service account holds only the roles it needs; for a
door, the lab's door role. The lab's administrator creates the client at the
provider and adds it to the lab's API clients.

```sh
curl -s "$TOKEN_ENDPOINT" -d grant_type=client_credentials \
  -d client_id=jkl-door -d client_secret="$CLIENT_SECRET"
```

```json
{"access_token": "eyJhbGciOiJSUzI1NiIs…", "expires_in": 300, "token_type": "Bearer"}
```

There is no refresh token, and no need for one: the secret is what keeps the
machine signed in. Keep it in a file only the program can read.

## 3. Call the API

```sh
curl -H "Authorization: Bearer $access_token" \
  https://jyvaskyla.kilta.hacklab.fi/api/members
```

# Staying signed in

Access tokens are short-lived: `expires_in` says how long, five minutes at
Hacklab Finland's provider. A program that runs for longer keeps its token and
gets a new one before it runs out:

- Note when the token runs out (now plus `expires_in`), and get a new one when
  less than 30 seconds are left. Do not get a new token for every request.
- If a call still gets `401` with `error="invalid_token"` (clocks disagree, or
  the provider ended the session), get a new token and try once more. Only
  once: a second `401` means something is wrong that retrying will not fix.
- A machine with client credentials gets a new token the same way it got the
  first. A person's script uses its refresh token.

## Refresh tokens

```sh
curl -s "$TOKEN_ENDPOINT" -d grant_type=refresh_token \
  -d client_id=kilta-cli -d refresh_token="$refresh_token"
```

The answer has the same shape as the first: a new access token and a **new
refresh token**. Always keep the newest refresh token and use that next time.
The provider may make each refresh token single-use, and then using an old
one ends the session.

How long a refresh token lasts depends on how it was asked for:

| Asked with | Lasts | At Hacklab Finland's provider, by default |
|---|---|---|
| no `offline_access` | as long as the person's sign-in session at the provider: it ends when they sign out there | 30 minutes unused, 10 hours at most |
| `offline_access` | until it goes unused for too long, or is revoked; it survives signing out and restarts | 30 days unused, no limit otherwise |

`refresh_expires_in` says how many seconds are left; `0` means no fixed end.
An offline token that is used keeps going, so a program that may sit idle
should refresh at least daily, needed or not.

When a refresh is answered `400` with `invalid_grant`, the session is over:
it was revoked, went unused too long, or the account was disabled. Only a
person can start it again, with the device grant. Do not retry; tell someone.

**Keep a refresh token as you would a password.** An offline token is as good
as the account it belongs to, for as long as it lasts.

- Store it in a file only the program can read (`chmod 600`). Write a new one
  to a temporary file and rename it over the old, so a crash cannot leave
  neither.
- Never log it, and never send it to Kilta: the API takes access tokens only.
- To end it, revoke it: the person can do so in their account at the
  provider (Keycloak's account console, under *Applications*), or the program
  can:

```sh
curl -s "$REVOCATION_ENDPOINT" -d client_id=kilta-cli \
  -d token="$refresh_token" -d token_type_hint=refresh_token
```

## A door controller

A door runs for months and must not wait on a person, so it keeps its own
token fresh. Use client credentials when you can: there is nothing to rotate
or lose, and a new secret is one click away at the provider.

If the door must be signed in by a person instead, give it an account of its
own at the provider (for example `jkl-door`), holding the lab's door role and
nothing else, never a member's account. Sign that account in once on the door
with the device grant and `offline_access`, store the refresh token, and from
then on the door refreshes it itself. If the door is offline for longer than
the offline idle limit, someone signs it in again.

Either way, the door asks `POST /api/access/check`, opens on `200` only, and
treats anything else, including a timeout, as no. A sketch in Python, with the
standard library only:

```python
import json, os, time, urllib.error, urllib.parse, urllib.request

KILTA = "https://jyvaskyla.kilta.hacklab.fi"
TOKEN_ENDPOINT = "https://sso.hacklab.fi/realms/jyvaskyla/protocol/openid-connect/token"


class Tokens:
    """An access token kept fresh with a client secret, or else a refresh token kept in a file."""

    def __init__(self, client_id, client_secret=None, refresh_file=None):
        self.client_id, self.client_secret, self.refresh_file = client_id, client_secret, refresh_file
        self.access, self.expires_at = None, 0.0

    def get(self):
        if self.access is None or time.time() > self.expires_at - 30:
            self.renew()
        return self.access

    def forget(self):
        self.access = None

    def renew(self):
        form = {"client_id": self.client_id}
        if self.client_secret:
            form |= {"grant_type": "client_credentials", "client_secret": self.client_secret}
        else:
            with open(self.refresh_file) as f:
                form |= {"grant_type": "refresh_token", "refresh_token": f.read().strip()}
        req = urllib.request.Request(TOKEN_ENDPOINT, urllib.parse.urlencode(form).encode())
        # A 400 here (invalid_grant) means a person must sign the door in again.
        with urllib.request.urlopen(req, timeout=5) as res:
            t = json.load(res)
        if self.refresh_file and "refresh_token" in t:
            tmp = self.refresh_file + ".new"
            with open(os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as f:
                f.write(t["refresh_token"])
            os.replace(tmp, self.refresh_file)
        self.access, self.expires_at = t["access_token"], time.time() + t["expires_in"]


def may_open(tokens, kind, value):
    body = json.dumps({"kind": kind, "value": value, "capability": "door.unlock"}).encode()
    for attempt in (1, 2):
        try:
            req = urllib.request.Request(f"{KILTA}/api/access/check", body, {
                "Authorization": "Bearer " + tokens.get(), "Content-Type": "application/json"})
            with urllib.request.urlopen(req, timeout=5) as res:
                return res.status == 200
        except urllib.error.HTTPError as e:
            if e.code == 401 and attempt == 1:
                tokens.forget()  # get a new token and try once more
                continue
            return False
        except OSError:  # the provider or Kilta could not be reached
            return False
    return False
```

`Tokens("jkl-door", client_secret=…)` for a door with its own client, or
`Tokens("kilta-cli", refresh_file="/var/lib/door/refresh-token")` for one
signed in with the device grant.

## For the lab's administrator

- **API clients.** Only tokens issued to a client the lab lists are accepted:
  `kilta lab signin -api-clients "kilta-cli jkl-door" …`, or
  `KILTA_OIDC_API_CLIENTS` when deployed.
- **The script client** (`kilta-cli`) is public, with *OAuth 2.0 Device
  Authorization Grant* on and every other flow off.
- **A machine's client** is confidential, with *Client authentication* and
  *Service accounts roles* on and every other flow off. Its service account
  gets the roles it needs and no more.
- **Offline tokens** need `offline_access` among the client's optional
  scopes and the person to hold the `offline_access` role. Keycloak gives
  both by default. The realm's *Sessions* settings set how long they last;
  *Revoke Refresh Token* makes each refresh token single-use.
