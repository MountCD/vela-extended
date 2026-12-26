-- Legacy entries remain independently restorable. Group metadata lives on
-- each entry so individual restores and retention need no separate cleanup.
ALTER TABLE trash ADD COLUMN group_id TEXT NOT NULL DEFAULT '';
ALTER TABLE trash ADD COLUMN group_base TEXT NOT NULL DEFAULT '';
ALTER TABLE trash ADD COLUMN group_kind TEXT NOT NULL DEFAULT '';
CREATE INDEX trash_group ON trash (group_id) WHERE group_id <> '';
