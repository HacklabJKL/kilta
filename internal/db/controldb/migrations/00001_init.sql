-- The control database: which labs exist, which hostnames serve them, and how
-- their members sign in. No member data lives here.

-- +goose Up
CREATE TABLE lab (
  id                 INTEGER PRIMARY KEY,
  -- Names the lab's database file, so only lower case letters, digits and
  -- dashes, starting with a letter or digit.
  slug               TEXT NOT NULL UNIQUE
                     CHECK (slug GLOB '[a-z0-9]*' AND slug NOT GLOB '*[^a-z0-9-]*' AND length(slug) <= 40),
  name               TEXT NOT NULL,
  -- Which languages exist is checked in Go.
  default_language   TEXT NOT NULL DEFAULT 'fi',
  -- The lab's IANA time zone. "Today", and so the month a charge falls in,
  -- is always the lab's own day, never the server's.
  time_zone          TEXT NOT NULL DEFAULT 'Europe/Helsinki',
  -- Sign-in: any OIDC provider. Kilta does not need to know it is Keycloak,
  -- or which realm: the issuer URL says everything. A lab without these can
  -- only be used with -dev-open.
  oidc_issuer        TEXT,
  oidc_client_id     TEXT,
  oidc_client_secret TEXT,
  oidc_scopes        TEXT NOT NULL DEFAULT 'openid profile email roles',
  -- Roles at the identity provider, space-separated, that make someone the
  -- board here: they see every member and may change things. Being on the
  -- board matters to a lab's other services too, so it is decided there.
  -- A client role is written client:role.
  board_roles        TEXT NOT NULL DEFAULT 'board',
  -- OAuth clients, space-separated, whose access tokens the API accepts as
  -- Authorization: Bearer. A token another service got for itself is not
  -- accepted even though the same provider signed it.
  api_clients        TEXT NOT NULL DEFAULT '',
  created_at         TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
                     CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%SZ', created_at))
);

-- The hostnames a lab answers on, without port: jyvaskyla.kilta.hacklab.fi.
CREATE TABLE lab_host (
  host   TEXT PRIMARY KEY CHECK (host = lower(host)),
  lab_id INTEGER NOT NULL REFERENCES lab(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE lab_host;
DROP TABLE lab;
