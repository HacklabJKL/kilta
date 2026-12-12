-- +goose Up
-- The kinds of credential a lab's door takes, space-separated: neither the
-- board nor a member can give anyone a kind the lab does not use. Which kinds
-- exist at all is checked in Go (access.Kinds). Every lab so far took all
-- four, so they keep doing so until someone changes it.
ALTER TABLE lab ADD COLUMN credential_kinds TEXT NOT NULL DEFAULT 'ssh nfc phone mxid';

-- Who changed which of a lab's settings in Kilta, and from what to what.
-- Secrets are never settings here, so values can be kept as they were.
CREATE TABLE lab_setting_change (
  id         INTEGER PRIMARY KEY,
  lab_id     INTEGER NOT NULL REFERENCES lab(id) ON DELETE CASCADE,
  at         TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
             CHECK (at IS strftime('%Y-%m-%dT%H:%M:%SZ', at)),
  actor      TEXT NOT NULL,
  setting    TEXT NOT NULL,
  old_value  TEXT NOT NULL,
  new_value  TEXT NOT NULL
);
CREATE INDEX lab_setting_change_lab ON lab_setting_change (lab_id, id);

-- +goose Down
DROP TABLE lab_setting_change;
ALTER TABLE lab DROP COLUMN credential_kinds;
