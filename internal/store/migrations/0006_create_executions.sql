CREATE TABLE plotgres.executions (
    id            uuid             PRIMARY KEY,
    user_id       uuid             NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    -- History outlives connections and questions.
    connection_id uuid             REFERENCES plotgres.connections ON DELETE SET NULL,
    question_id   uuid             REFERENCES plotgres.questions ON DELETE SET NULL,
    kind          text             NOT NULL CONSTRAINT executions_kind_check CHECK (kind IN ('sql')),
    -- As written, so parameters are names and not values.
    sql           text             NOT NULL,
    status        text             NOT NULL DEFAULT 'running'
                                   CHECK (status IN ('running', 'succeeded', 'failed', 'canceled', 'timed_out', 'interrupted')),
    sqlstate      text             CHECK (sqlstate ~ '^[0-9A-Z]{5}$'),
    row_count     bigint           CHECK (row_count >= 0),
    duration_ms   double precision CHECK (duration_ms >= 0),
    started_at    timestamptz      NOT NULL DEFAULT now(),
    -- The instance that runs it renews this. If it stops, the instance is gone.
    last_seen_at  timestamptz      NOT NULL DEFAULT now(),
    -- An interrupted execution ended without anyone seeing how.
    CHECK (CASE WHEN status IN ('running', 'interrupted') THEN row_count IS NULL AND duration_ms IS NULL
                ELSE row_count IS NOT NULL AND duration_ms IS NOT NULL END),
    CHECK (sqlstate IS NULL OR status IN ('failed', 'canceled', 'timed_out'))
);

CREATE INDEX executions_user_id_idx ON plotgres.executions (user_id, started_at, id);
CREATE INDEX executions_started_at_idx ON plotgres.executions (started_at, id);
CREATE INDEX executions_running_idx ON plotgres.executions (last_seen_at) WHERE status = 'running';
CREATE INDEX executions_connection_id_idx ON plotgres.executions (connection_id);
CREATE INDEX executions_question_id_idx ON plotgres.executions (question_id);
