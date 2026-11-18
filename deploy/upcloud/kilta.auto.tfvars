# Fill both in before the first plan. They are not secret.

# Every hostname Kilta answers on, e.g. ["kilta.example.org"]. Caddy gets a
# certificate for each, so their DNS must point at the server_ipv4 output.
hostnames = []

# Public keys (one "ssh-ed25519 AAAA... comment" string each) for the admin
# user, who has sudo on the server.
admin_ssh_keys = []
