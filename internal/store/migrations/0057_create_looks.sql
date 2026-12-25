-- An administrator who sees Plotgres as somebody else. That is a state of their session: all of its requests are then
-- answered as for the person, and nothing can be changed. Whether a row still counts is decided when it is used, see
-- access.ValidLook. Whoever deletes a row records its end in the audit log. So a session that is deleted leaves its row
-- behind, until the next one looks for ended ones.
CREATE TABLE plotgres.looks (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id uuid        UNIQUE REFERENCES plotgres.sessions ON DELETE SET NULL,
    looker_id  uuid        NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    -- That of the person when it began. With another one, they would see something else.
    role       text        NOT NULL CHECK (role IN ('editor', 'viewer')),
    started_at timestamptz NOT NULL DEFAULT now(),
    ends_at    timestamptz NOT NULL CHECK (ends_at > started_at),
    CHECK (looker_id <> user_id)
);

CREATE INDEX looks_looker_id_idx ON plotgres.looks (looker_id);
CREATE INDEX looks_user_id_idx ON plotgres.looks (user_id);

-- As whom an administrator looked when they ran a query. The query is theirs, and not one of the person.
ALTER TABLE plotgres.executions ADD COLUMN looked_as_id uuid REFERENCES plotgres.users ON DELETE SET NULL;
CREATE INDEX executions_looked_as_id_idx ON plotgres.executions (looked_as_id) WHERE looked_as_id IS NOT NULL;
