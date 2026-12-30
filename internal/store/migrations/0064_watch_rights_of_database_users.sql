-- Plotgres looks regularly at what the user of each connection may do besides reading. rights_due_at is when it looks next. An
-- instance that begins sets it to a later time, so that no other one looks too. rights_checked_at is when the database last
-- answered. It is null if it never did since the connection was made, or got another database user.
ALTER TABLE plotgres.connections
    ADD COLUMN rights_due_at     timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN rights_checked_at timestamptz;

-- What the last check found that is too much, by its sort. Without a row, the user can only read.
CREATE TABLE plotgres.connection_excess_rights (
    connection_id uuid    NOT NULL REFERENCES plotgres.connections ON DELETE CASCADE,
    kind          text    NOT NULL CHECK (kind IN ('controls_server', 'changes_data', 'creates_objects', 'other')),
    -- Whether an administrator knows it and wants no warning about it.
    hidden        boolean NOT NULL DEFAULT false,
    PRIMARY KEY (connection_id, kind)
);
