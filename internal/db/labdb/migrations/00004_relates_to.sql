-- +goose Up
-- What an entry was made about, when it is about another entry without
-- undoing all of it: the fee a discount or a write-off is for, the payment
-- a refund gives back or that moved to another member, the unmatched
-- payment a match takes out of suspense. Unlike reverses_id, many entries
-- may relate to the same one, and each may cover only part of it. A page
-- uses it to say "written off" or "refunded 20,00" beside the original, and
-- allocation to set the two against each other.
ALTER TABLE journal_entry ADD COLUMN relates_to_id INTEGER REFERENCES journal_entry(id);
CREATE INDEX journal_entry_relates_to ON journal_entry (relates_to_id) WHERE relates_to_id IS NOT NULL;

-- +goose Down
-- A lab's database is never migrated down; restore from a backup instead.
SELECT 1;
