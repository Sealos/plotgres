-- Increases when what the question asks changes: its SQL or definition, its parameters or
-- its connection. A new name or chart leaves it as it is.
ALTER TABLE plotgres.questions ADD COLUMN query_version integer NOT NULL DEFAULT 1 CHECK (query_version > 0);

ALTER TABLE plotgres.connections
    -- Increases when the connection can lead to other data.
    ADD COLUMN source_version integer NOT NULL DEFAULT 1 CHECK (source_version > 0),
    ADD COLUMN forbid_stored_results boolean NOT NULL DEFAULT false;

-- Whether a schedule ran it, and not the person.
ALTER TABLE plotgres.executions ADD COLUMN scheduled boolean NOT NULL DEFAULT false;
CREATE INDEX executions_own_idx ON plotgres.executions (user_id, started_at, id) WHERE NOT scheduled;

-- The questions whose results are stored. Whoever deletes a question also deletes its
-- schedule.
CREATE TABLE plotgres.question_schedules (
    schedule_id uuid PRIMARY KEY REFERENCES plotgres.schedules ON DELETE CASCADE,
    question_id uuid NOT NULL UNIQUE REFERENCES plotgres.questions ON DELETE CASCADE
);

-- The result of a question with its default values. The columns and rows are in chunks.
CREATE TABLE plotgres.question_results (
    id             uuid             PRIMARY KEY,
    question_id    uuid             NOT NULL REFERENCES plotgres.questions ON DELETE CASCADE,
    -- What it is the result of. With other versions, it is not shown.
    query_version  integer          NOT NULL,
    connection_id  uuid             NOT NULL REFERENCES plotgres.connections ON DELETE CASCADE,
    source_version integer          NOT NULL,
    key_id         text             NOT NULL,
    -- Before the query ran, so the data is not older than this.
    started_at     timestamptz      NOT NULL,
    -- Null while it arrives. The rest is known afterwards.
    completed_at   timestamptz,
    -- As it is stored.
    byte_count     bigint           CHECK (byte_count >= 0),
    row_count      bigint           CHECK (row_count >= 0),
    duration_ms    double precision CHECK (duration_ms >= 0),
    -- Why rows are missing at the end, if they are.
    truncation     text             CHECK (truncation <> ''),
    CHECK ((completed_at IS NULL) = (byte_count IS NULL)),
    CHECK ((completed_at IS NULL) = (row_count IS NULL)),
    CHECK ((completed_at IS NULL) = (duration_ms IS NULL))
);

CREATE UNIQUE INDEX question_results_question_id_idx ON plotgres.question_results (question_id) WHERE completed_at IS NOT NULL;
CREATE INDEX question_results_started_at_idx ON plotgres.question_results (started_at);

CREATE TABLE plotgres.question_result_chunks (
    result_id uuid    NOT NULL REFERENCES plotgres.question_results ON DELETE CASCADE,
    position  integer NOT NULL CHECK (position >= 0),
    -- Compressed, then encrypted. Only Plotgres knows what is inside.
    data      bytea   NOT NULL,
    PRIMARY KEY (result_id, position)
);

-- PostgreSQL would try in vain to compress it again.
ALTER TABLE plotgres.question_result_chunks ALTER COLUMN data SET STORAGE EXTERNAL;
