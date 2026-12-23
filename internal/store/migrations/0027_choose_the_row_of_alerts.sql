-- The column of dates or times by which an alert finds the latest row. Without one it reads the
-- first row, as every alert did before.
ALTER TABLE plotgres.alerts
    ADD COLUMN latest_by text CHECK (latest_by <> ''),
    -- By which column the first row was the oldest one at the last check, if it was. Then the alert
    -- is probably not what its owner meant, and the app says so.
    ADD COLUMN oldest_by text CHECK (oldest_by <> ''),
    -- Whether the owner said that the first row is meant, also if it is the oldest.
    ADD COLUMN first_row_meant boolean NOT NULL DEFAULT false,
    ADD CHECK (latest_by IS NULL OR oldest_by IS NULL);

-- The date of the row that was read, for people. Encrypted, as the value. No constraint ties it to
-- the value, or latest_by to the column: an instance of the version before, which runs for a moment
-- during an update, knows neither and must still be able to delete values and save alerts.
ALTER TABLE plotgres.alert_checks ADD COLUMN row_date bytea;
