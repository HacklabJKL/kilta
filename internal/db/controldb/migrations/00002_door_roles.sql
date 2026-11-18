-- Roles at the identity provider, space-separated, that may ask whether a
-- credential opens the door (POST /api/access/check) and nothing else: the
-- role a door controller's own OAuth client carries. The board may always ask.
-- A client role is written client:role.

-- +goose Up
ALTER TABLE lab ADD COLUMN door_roles TEXT NOT NULL DEFAULT 'door';

-- +goose Down
ALTER TABLE lab DROP COLUMN door_roles;
