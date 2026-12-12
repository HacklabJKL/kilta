#!/bin/sh
# Boots Kilta in a container whose filesystem starts empty every time.
#
#   1. Restore kilta.db, the list of labs, from the bucket.
#   2. Restore each lab's database. This has to come before any kilta
#      command: each one opens every lab, which creates a missing database
#      empty, and the restore would then leave the empty one in place.
#   3. Add the lab named in KILTA_LAB_SLUG if it does not exist yet. This is
#      how the first lab is made, since the container has no shell to run
#      `kilta lab add` in.
#   4. If KILTA_OIDC_ISSUER is set, (re)apply that lab's provider and
#      client, and if KILTA_DIRECTORY_CLIENT_ID is set too, its account
#      administration client. The lab's roles, API clients, groups and
#      invitation lifespan are taken from the environment only the first
#      time; after that they are changed on Kilta's Settings page, and a
#      deploy leaves them as they are.
#   5. Run the server under Litestream, which streams every database to the
#      bucket until the server exits.
#
# Environment:
#
#   S3_ENDPOINT, S3_BUCKET, AWS_REGION,
#   AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY   where the databases are kept
#   KILTA_SESSION_SECRET                       at least 32 random characters
#   KILTA_LAB_SLUG, KILTA_LAB_NAME,
#   KILTA_LAB_HOSTS (space-separated),
#   KILTA_LAB_LANG (default fi)                the lab to create on first boot
#   KILTA_OIDC_ISSUER, KILTA_OIDC_CLIENT_ID,
#   KILTA_OIDC_CLIENT_SECRET,
#   KILTA_OIDC_API_CLIENTS (optional)          the lab's sign-in
#   KILTA_DIRECTORY_CLIENT_ID,
#   KILTA_DIRECTORY_CLIENT_SECRET,
#   KILTA_DIRECTORY_MEMBER_GROUPS (/members),
#   KILTA_DIRECTORY_BOARD_GROUPS (/board),
#   KILTA_DIRECTORY_ADMIN_ROLES
#     (realm-management:realm-admin),
#   KILTA_DIRECTORY_INVITE_LIFESPAN (168h)     its account administration
#   KILTA_ACCRUE=1 (optional)                  post recurring charges daily
#   KILTA_DOOR_ROLES (optional)                provider roles, space-separated, that may
#                                              check door access, for a new lab (which
#                                              otherwise starts with `door`)
#
# Settings marked "first time" above are seeds: change them in Kilta later.
#
# Everything in the bucket lives under kilta/, one folder per database file.
set -eu

data="${KILTA_DATA:-/data}"
config=/tmp/litestream.yml
mkdir -p "$data"

: "${S3_ENDPOINT:?}" "${S3_BUCKET:?}" "${AWS_REGION:?}" "${AWS_ACCESS_KEY_ID:?}" "${AWS_SECRET_ACCESS_KEY:?}"

# Writes the Litestream config for kilta.db and every lab kilta.db knows of.
# Litestream expands ${VAR} itself, so no credential is written to disk.
write_config() {
	{
		echo "dbs:"
		for name in "$@"; do
			cat <<EOF
  - path: $data/$name
    replica:
      type: s3
      endpoint: \${S3_ENDPOINT}
      bucket: \${S3_BUCKET}
      path: kilta/$name
      region: \${AWS_REGION}
      access-key-id: \${AWS_ACCESS_KEY_ID}
      secret-access-key: \${AWS_SECRET_ACCESS_KEY}
EOF
		done
	} >"$config"
}

restore() {
	litestream restore -config "$config" -if-db-not-exists -if-replica-exists "$data/$1"
}

# Not `kilta lab list`: every kilta command opens, and so creates, every lab's
# database first. sqlite3 reads kilta.db without touching anything else.
lab_slugs() {
	if [ -e "$data/kilta.db" ]; then
		sqlite3 -readonly "$data/kilta.db" 'SELECT slug FROM lab ORDER BY slug'
	fi
}

# Whether a lab's column is still NULL: a setting not made yet. The slug is
# checked by kilta (lower case letters, digits and dashes), so it is safe here.
unset_in_lab() {
	[ "$(sqlite3 -readonly "$data/kilta.db" "SELECT $2 IS NULL FROM lab WHERE slug = '$1'")" = 1 ]
}
databases() {
	echo kilta.db
	for slug in $(lab_slugs); do
		echo "lab-$slug.db"
	done
}

write_config kilta.db
restore kilta.db

write_config $(databases)
for slug in $(lab_slugs); do
	restore "lab-$slug.db"
done

if [ -n "${KILTA_LAB_SLUG:-}" ] && ! lab_slugs | grep -qx "$KILTA_LAB_SLUG"; then
	: "${KILTA_LAB_NAME:?set KILTA_LAB_NAME to create $KILTA_LAB_SLUG}" "${KILTA_LAB_HOSTS:?set KILTA_LAB_HOSTS to create $KILTA_LAB_SLUG}"
	# shellcheck disable=SC2086 # the hosts are meant to split
	kilta lab add -lang "${KILTA_LAB_LANG:-fi}" "$KILTA_LAB_SLUG" "$KILTA_LAB_NAME" $KILTA_LAB_HOSTS
	write_config $(databases)
	if [ -n "${KILTA_DOOR_ROLES+set}" ]; then
		kilta lab door-roles "$KILTA_LAB_SLUG" "$KILTA_DOOR_ROLES"
	fi
fi

if [ -n "${KILTA_LAB_SLUG:-}" ] && [ -n "${KILTA_OIDC_ISSUER:-}" ]; then
	# A provider that is down should not keep the register down with it: the
	# settings from the last successful boot are still in kilta.db.
	# The API clients only the first time: after that they are a setting.
	set --
	if unset_in_lab "$KILTA_LAB_SLUG" oidc_issuer; then
		set -- -api-clients "${KILTA_OIDC_API_CLIENTS:-}"
	fi
	kilta lab signin "$@" "$KILTA_LAB_SLUG" "$KILTA_OIDC_ISSUER" "${KILTA_OIDC_CLIENT_ID:?}" </dev/null ||
		echo "kilta-start: could not apply the sign-in settings; keeping the previous ones" >&2
fi

if [ -n "${KILTA_LAB_SLUG:-}" ] && [ -n "${KILTA_OIDC_ISSUER:-}" ] && [ -n "${KILTA_DIRECTORY_CLIENT_ID:-}" ]; then
	# The groups, roles and lifespan only the first time, as above.
	set --
	if unset_in_lab "$KILTA_LAB_SLUG" directory_client_id; then
		set -- -member-groups "${KILTA_DIRECTORY_MEMBER_GROUPS:-/members}" \
			-board-groups "${KILTA_DIRECTORY_BOARD_GROUPS:-/board}" \
			-admin-roles "${KILTA_DIRECTORY_ADMIN_ROLES:-realm-management:realm-admin}" \
			-invite-lifespan "${KILTA_DIRECTORY_INVITE_LIFESPAN:-168h}"
	fi
	kilta lab directory "$@" "$KILTA_LAB_SLUG" "$KILTA_DIRECTORY_CLIENT_ID" </dev/null ||
		echo "kilta-start: could not apply the account administration settings; keeping the previous ones" >&2
fi


kilta lab list
accrue=""
if [ "${KILTA_ACCRUE:-}" = 1 ]; then
	accrue=" -accrue"
fi
exec litestream replicate -config "$config" -exec "kilta serve -addr :${PORT:-8080}$accrue"
