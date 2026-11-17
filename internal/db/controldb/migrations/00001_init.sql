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
  -- Any OIDC provider. Kilta does not need to know it is Keycloak, or which
  -- realm: the issuer URL says everything.
  oidc_issuer        TEXT,
  oidc_client_id     TEXT,
  oidc_client_secret TEXT,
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
