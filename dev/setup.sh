#!/bin/sh
# Sets up local labs that sign in against the local Keycloak in compose.yaml:
#
#   jyvaskyla  http://jyvaskyla.localhost:8080  (Finnish, with demo members)
#   demo       http://demo.localhost:8080       (English, empty)
#
# Test users (username / password), all in Keycloak's jyvaskyla realm:
#
#   hallitus / hallitus   the board role: sees every member
#   testi / testi         linked to member 1, Testaaja Testi: sees their own page
#   uusi / uusi           not linked to anyone: sees the page with their ID
#   kcadmin / kcadmin     a realm administrator: sees the Access page only
#
# Invitations sent from the Access page land in Mailpit, http://localhost:8025.
#
# Run it from anywhere. It refuses to touch existing local data unless given
# --reset, which deletes it first.
set -eu
cd "$(dirname "$0")/.."

data="${KILTA_DATA:-data}"
if [ -e "$data" ]; then
	if [ "${1:-}" != "--reset" ]; then
		echo "$data/ already exists. Run with --reset to delete it and start over." >&2
		exit 1
	fi
	rm -rf "$data"
fi

issuer=http://localhost:8180/realms/jyvaskyla
printf "Waiting for Keycloak at %s " "$issuer"
i=0
until curl -fsS "$issuer/.well-known/openid-configuration" >/dev/null 2>&1; do
	i=$((i + 1))
	if [ "$i" -gt 90 ]; then
		echo
		echo "Keycloak did not answer. Start it with: docker compose -f dev/compose.yaml up -d" >&2
		exit 1
	fi
	printf .
	sleep 2
done
echo " up."

go build -o kilta ./cmd/kilta
./kilta lab add jyvaskyla "Hacklab Jyväskylä" jyvaskyla.localhost
./kilta lab add -lang en demo "Demo Hacklab" demo.localhost
./kilta seed jyvaskyla >/dev/null

for lab in jyvaskyla demo; do
	KILTA_OIDC_CLIENT_SECRET=kilta-local-secret ./kilta lab signin -api-clients "kilta-cli kilta-door" "$lab" "$issuer" kilta >/dev/null
	KILTA_DIRECTORY_CLIENT_SECRET=kilta-admin-local-secret ./kilta lab directory "$lab" kilta-admin >/dev/null
done
# testi's Keycloak user id, fixed in dev/keycloak/jyvaskyla-realm.json.
./kilta link jyvaskyla 1 00000000-0000-0000-0000-000000000001

echo
echo "Done. Start the server with dev/serve.sh, then open http://jyvaskyla.localhost:8080"
