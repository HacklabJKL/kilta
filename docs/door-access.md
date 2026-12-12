# Door access

Kilta keeps who may open a lab's door, and answers a door controller that
asks. Nothing at the door runs this yet: this page sketches an SSH door for
Hacklab Jyväskylä, using `POST /api/access/check`. The API reference is
generated from the code and served at `/api/docs` on each lab's address.

## What decides it

A member opens the door with a **credential**: an SSH public key, an NFC tag,
a phone number or a Matrix ID, whichever of these the lab takes. The board
picks those on the Settings page; nobody can add a kind the lab does not
take, and credentials of a kind it stops taking are kept. The door asks whether that credential may use a
**capability**, `door.unlock`, today. The answer is yes when:

- the credential is **active**, and
- its holder is a **member today**: one of their membership intervals covers
  the lab's day (an applicant, or someone whose membership has ended, is not),
  and
- they hold the capability **today**: through a plan they are subscribed to
  today that grants it, or granted by hand on or before today and not
  revoked from today or earlier. Having a credential does not.

Balance does not matter: members in debt are let in. That is current policy,
not an oversight. "Today" is always the lab's own day, in its time zone.

Capabilities rather than tiers: a lab that wants another kind of access
(`workshop.laser`, `door.after_hours`) grants another capability; the door
asks for the one it cares about.

Paid access comes with a plan. A plan lists the capabilities it grants (on
the Plans page, or `PATCH /api/plans/{id}` with `capabilities`), and a member
holds them from the day their subscription starts to its last day. Ending or
switching the plan is what takes access away; there is nothing to revoke by
hand, and a plan's capabilities cannot be revoked on their own. Grants by
hand are for access nobody pays for: keyholders, the board, a trained laser
user.

## Managing credentials and capabilities

The board does this on a member's page, under *Door access*, or through the
API. A member sees their own credentials on their own page, and whether they
may open the door as a plain yes or no, never capability names, and never
anyone else's.

A member may **send in a credential of their own**, on their page or through
the API. It is *pending*: it opens nothing until the board approves it. The
board sees it on the member's page, with Approve and Reject, and on the member
list under *Credentials waiting for approval*. Until then the member may
withdraw it. Rejecting or withdrawing deletes it, since it never opened
anything; the member's history keeps both. Only the board deactivates an
approved credential.

| | |
|---|---|
| `POST /api/members/{id}/credentials` | Give a credential: `{"kind":"ssh","value":"ssh-ed25519 AAAA… someone@laptop","label":"laptop"}` |
| `POST /api/members/{id}/credentials/{credentialId}/approve` | Approve one a member sent in (board only) |
| `DELETE /api/members/{id}/credentials/{credentialId}` | Deactivate it; a pending one is removed (the member may remove their own pending ones) |
| `POST /api/members/{id}/capabilities` | Grant: `{"capability":"door.unlock","grantedOn":"2026-12-01"}` (default today) |
| `DELETE /api/members/{id}/capabilities/{capability}?on=2026-12-01` | Revoke from that day (default today) |

- An SSH key is stored as `<type> <base64>`, without its comment, so the same
  key compares equal however it is pasted. The comment becomes the label
  unless one is given.
- A credential another member holds is refused (`409`), even a deactivated
  or pending one; only the board is told whose it is. A member's own
  deactivated or pending credential, added again by the board, is made
  active; sent in again by the member, it waits for approval.
- A credential grants nothing by itself. `door.unlock` comes with a plan
  that grants it, or by hand. A member with an active credential but no
  `door.unlock` today cannot get in, and their page says so. A member's
  capabilities in the API say which plan each comes with (`plan`); those have
  no `id`, since they are not grants to revoke.
- Deactivating a credential keeps it, so the member's history can still name
  it. Their capabilities stay: without an active credential they cannot open
  the door anyway.
- Revoking a capability sets the day it ends; nothing is deleted.
- Every change raises the member's `version` and is recorded in
  `member_change` with who made it. Send `If-Match: "<version>"` to make a
  change conditional; a member changed since gets `412`.

## Signing in as the door

The door machine is not a person, so it gets its own confidential client in
the lab's realm, for example `jkl-door`:

- **Client authentication** on, **Service accounts roles** on, every login
  flow off. It gets tokens with the client credentials grant.
- On its **Service account roles** tab, the realm role `door`, or another of
  the lab's door roles.
- Add the client to the lab's API clients, next to the CLI's, on the
  Settings page (an account administrator), or with
  `kilta lab signin -api-clients "kilta-cli jkl-door" …`.

The lab's **door roles** (`door` unless set otherwise) may call
`POST /api/access/check` and nothing else: a door token reads no member's
details and changes nothing. The board may call it too.

```sh
kilta lab door-roles jyvaskyla "door"        # a client role is written client:role
kilta lab door-roles jyvaskyla ""            # only the board may ask
```

An account administrator can also change them on the Settings page.

## The check

```http
POST /api/access/check
Authorization: Bearer <token>
Content-Type: application/json

{"kind": "ssh", "value": "ssh-ed25519 AAAA…", "capability": "door.unlock"}
```

`capability` defaults to `door.unlock`. An SSH key's comment is ignored.

| Status | Body | Means |
|---|---|---|
| `200` | `{"allowed": true, "memberId": 7, "reason": "ok"}` | open |
| `403` | `{"allowed": false, "reason": "unknown_token"}` | no active credential like that |
| `403` | `{"allowed": false, "memberId": 7, "reason": "membership_not_active"}` | not a member today |
| `403` | `{"allowed": false, "memberId": 7, "reason": "capability_not_granted"}` | no capability today |
| `400` | `{"allowed": false, "reason": "invalid_credential"}` | unknown kind, or not an SSH key |
| `401`, `403` | an error, no `allowed` | the caller may not ask |

Open the door on `200` only, and treat anything else, including a timeout, as
no. The reason is for the door's log.

## sshd

Members would open the door by SSHing to the door machine with their key, and
sshd would ask Kilta which keys to accept through `AuthorizedKeysCommand`.

`/etc/ssh/sshd_config` on the door machine:

```
Match User door
    AuthorizedKeysFile none
    AuthorizedKeysCommand /usr/local/bin/door-authorized-keys %t %k
    AuthorizedKeysCommandUser door-auth
    ForceCommand /usr/local/bin/open-door
    PasswordAuthentication no
    KbdInteractiveAuthentication no
    PermitTTY no
    AllowTcpForwarding no
    X11Forwarding no
```

`/usr/local/bin/door-authorized-keys`, owned by root and not writable by
anyone else, as sshd requires:

```sh
#!/bin/sh
# Print the key back if Kilta allows it; print nothing otherwise.
type="$1"; key="$2"
. /etc/door/client.env || exit 0   # CLIENT_ID and CLIENT_SECRET
token=$(curl -s --max-time 5 \
  https://sso.hacklab.fi/realms/jyvaskyla/protocol/openid-connect/token \
  -d grant_type=client_credentials -d client_id="$CLIENT_ID" -d client_secret="$CLIENT_SECRET" \
  | sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p')
[ -n "$token" ] || exit 0
body=$(printf '{"kind":"ssh","value":"%s %s"}' "$type" "$key")
status=$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 \
  -X POST https://jyvaskyla.kilta.hacklab.fi/api/access/check \
  -H "Authorization: Bearer $token" -H 'content-type: application/json' -d "$body")
[ "$status" = 200 ] && printf '%s %s\n' "$type" "$key"
exit 0
```

The address is the lab's own: the `Host` picks the lab, so a key from one lab
never opens another's door. `/etc/door/client.env` holds the client's id and
secret, readable only by `door-auth`. Members connect with
`ssh door@<door machine>`; `open-door` is whatever drives the lock.

sshd calls the command once for each key the client offers. A key that is not
accepted only fails that attempt, so members with several keys still get in
with the right one. Each call fetches a fresh token; at a door's rate of use
that is fine, and it means there is no token file to go stale.

A door that runs as a long-lived program can instead reuse its token until
it is about to expire: see *Staying signed in* at `/api/docs`.
