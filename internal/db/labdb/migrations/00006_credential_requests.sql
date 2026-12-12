-- +goose Up
-- A credential a member sends in themselves waits for the board before it
-- opens anything: pending = 1, with active = 0, so the door's check never
-- sees it. Approving it makes it active; rejecting or withdrawing it deletes
-- the row, since it never opened anything, and frees the value for whoever
-- really holds it. The member's change log keeps both.
ALTER TABLE access_token ADD COLUMN pending INTEGER NOT NULL DEFAULT 0 CHECK (pending IN (0, 1));
CREATE INDEX access_token_pending ON access_token (member_id) WHERE pending = 1;

-- +goose Down
-- A lab's database is never migrated down; restore from a backup instead.
SELECT 1;
