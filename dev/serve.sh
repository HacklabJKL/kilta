#!/bin/sh
# Runs Kilta for local development, with a fixed session secret so a restart
# does not sign everyone out. The secret is public: never use it anywhere else.
set -eu
cd "$(dirname "$0")/.."
export KILTA_SESSION_SECRET="${KILTA_SESSION_SECRET:-local-development-only-this-is-not-a-secret}"
exec go run ./cmd/kilta serve -addr 127.0.0.1:8080 "$@"
