# Fill both in before the first plan. They are not secret.

# Every hostname Kilta answers on, e.g. ["kilta.example.org"]. Caddy gets a
# certificate for each, so their DNS must point at the server_ipv4 output.
hostnames = ["kilta.jkl.hacklab.fi"]

# Public keys (one "ssh-ed25519 AAAA... comment" string each) for the admin
# user, who has sudo on the server.
admin_ssh_keys = [
  "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAjvYXha2uRnqK8JuEWVVWoZZbV7ytRkim+j9F1x6OCg Hacklab ",
]

# Warsaw: UpCloud trial accounts can create nothing in either Helsinki zone,
# nor, since November 2026, in Stavanger (no-svg1).
zone = "pl-waw1"
