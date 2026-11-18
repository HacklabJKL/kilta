-- Managing a lab's accounts at its identity provider: inviting people and
-- changing which groups they are in, from the Access page. Only Keycloak has
-- the admin API this needs, so unlike sign-in this is Keycloak-specific. The
-- server and realm come from oidc_issuer; without a client id and secret here
-- the pages say administration is not set up, and everything else works.

-- +goose Up
-- A confidential client of its own with a service account (the client
-- credentials grant), separate from the sign-in client so its secret can be
-- rotated or revoked on its own.
ALTER TABLE lab ADD COLUMN directory_client_id TEXT;
ALTER TABLE lab ADD COLUMN directory_client_secret TEXT;
-- Group paths, comma-separated, since a group's name may contain spaces.
-- Only these groups are shown or changed; every other group is left alone.
-- The board manages member groups. Board groups grant access to everyone's
-- finances here, so only directory administrators manage them. A group in
-- both lists is a board group.
ALTER TABLE lab ADD COLUMN directory_member_groups TEXT NOT NULL DEFAULT '/members';
ALTER TABLE lab ADD COLUMN directory_board_groups TEXT NOT NULL DEFAULT '/board';
-- Provider roles, space-separated like board_roles, that make someone a
-- directory administrator here: they may change board groups too. A client
-- role is written client:role.
ALTER TABLE lab ADD COLUMN directory_admin_roles TEXT NOT NULL DEFAULT 'realm-management:realm-admin';
-- How long the link in an invitation email works.
ALTER TABLE lab ADD COLUMN directory_invite_seconds INTEGER NOT NULL DEFAULT 604800
  CHECK (typeof(directory_invite_seconds) = 'integer' AND directory_invite_seconds > 0);

-- +goose Down
ALTER TABLE lab DROP COLUMN directory_invite_seconds;
ALTER TABLE lab DROP COLUMN directory_admin_roles;
ALTER TABLE lab DROP COLUMN directory_board_groups;
ALTER TABLE lab DROP COLUMN directory_member_groups;
ALTER TABLE lab DROP COLUMN directory_client_secret;
ALTER TABLE lab DROP COLUMN directory_client_id;
