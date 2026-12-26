-- Two steps on purpose: the creation date of existing visitors is unknown, so
-- they must get NULL ("show all days") and never the time of this migration.
ALTER TABLE visitors ADD COLUMN created_at DATETIME NULL DEFAULT NULL;
ALTER TABLE visitors MODIFY COLUMN created_at DATETIME NULL DEFAULT CURRENT_TIMESTAMP;
