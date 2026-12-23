-- A dashboard that is sent to people. The schedule says when, and with whose access. Whoever
-- deletes a dashboard also deletes the schedules of its reports.
CREATE TABLE plotgres.reports (
    schedule_id   uuid    PRIMARY KEY REFERENCES plotgres.schedules ON DELETE CASCADE,
    dashboard_id  uuid    NOT NULL REFERENCES plotgres.dashboards ON DELETE CASCADE,
    name          text    NOT NULL CHECK (name ~ '\S'),
    -- Whether an email has a CSV file for each result.
    include_files boolean NOT NULL
);

CREATE INDEX reports_dashboard_id_idx ON plotgres.reports (dashboard_id);

-- The values of filters that the owner chose. The others have their defaults. A value stays
-- after its filter is gone, so that the report stops instead of sending more than it should.
CREATE TABLE plotgres.report_filters (
    report_id uuid NOT NULL REFERENCES plotgres.reports ON DELETE CASCADE,
    filter_id uuid NOT NULL,
    value     text NOT NULL CHECK (char_length(value) BETWEEN 1 AND 10000),
    PRIMARY KEY (report_id, filter_id)
);

CREATE TABLE plotgres.report_destinations (
    report_id uuid    NOT NULL REFERENCES plotgres.reports ON DELETE CASCADE,
    position  integer NOT NULL CHECK (position > 0),
    -- As in plotgres.deliveries.
    channel   text    NOT NULL CHECK (channel <> ''),
    recipient text    NOT NULL CHECK (recipient <> ''),
    PRIMARY KEY (report_id, channel, recipient)
);

CREATE TABLE plotgres.report_runs (
    -- That of the scheduled run, so that one which is repeated counts once. One that was missed
    -- before it began has its own.
    id            uuid        PRIMARY KEY,
    report_id     uuid        NOT NULL REFERENCES plotgres.reports ON DELETE CASCADE,
    -- Whose access it had. If the report has another owner by now, its messages are not sent.
    owner_id      uuid        NOT NULL REFERENCES plotgres.users,
    scheduled_for timestamptz NOT NULL,
    ran_at        timestamptz NOT NULL DEFAULT now(),
    -- Why nothing was sent, for people.
    problem       text        CHECK (char_length(problem) BETWEEN 1 AND 1000),
    -- Whether the next regular time came before it was done. Then ran_at is when it should have
    -- run, and one row can stand for several times in a row that nobody began.
    missed        boolean     NOT NULL DEFAULT false,
    -- Whether an email about it has files.
    files         boolean     NOT NULL DEFAULT false,
    -- How many rows of report_contents belong to it. If some are gone, nothing is sent any more.
    parts         integer     NOT NULL CHECK (parts >= 0),
    -- How many messages were not made, because the owner had as many as allowed.
    dropped       integer     NOT NULL DEFAULT 0 CHECK (dropped >= 0),
    CHECK ((problem IS NULL) = (parts > 0)),
    CHECK (NOT missed OR problem IS NOT NULL)
);

CREATE INDEX report_runs_report_id_idx ON plotgres.report_runs (report_id, ran_at, id);
CREATE INDEX report_runs_ran_at_idx ON plotgres.report_runs (ran_at, id);

-- The cards that a run could not include. A card can be gone since.
CREATE TABLE plotgres.report_omissions (
    run_id  uuid NOT NULL REFERENCES plotgres.report_runs ON DELETE CASCADE,
    card_id uuid NOT NULL,
    reason  text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 1000),
    PRIMARY KEY (run_id, card_id)
);

-- What a run found, until its last message is sent. Compressed, then encrypted. Only Plotgres
-- knows what is inside.
CREATE TABLE plotgres.report_contents (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id        uuid        NOT NULL REFERENCES plotgres.report_runs ON DELETE CASCADE,
    position      integer     NOT NULL CHECK (position >= 0),
    -- Where it is from. Null for what is not from a connection.
    connection_id uuid        REFERENCES plotgres.connections ON DELETE CASCADE,
    -- The question can be gone since. A reference would lock it, in another order than whoever archives a
    -- dashboard, which stops its reports after locking its questions.
    question_id   uuid,
    -- Whether it has no data, but the name of a card that is missing. Its owner needs the access
    -- for that too.
    only_name     boolean     NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    data          bytea       NOT NULL,
    UNIQUE (run_id, position)
);

CREATE INDEX report_contents_created_at_idx ON plotgres.report_contents (created_at, id);
CREATE INDEX report_contents_connection_id_idx ON plotgres.report_contents (connection_id);

-- PostgreSQL would try in vain to compress it again.
ALTER TABLE plotgres.report_contents ALTER COLUMN data SET STORAGE EXTERNAL;

-- The subject of such a message is a run. The user is the owner of the report, and the
-- recipient can be anybody.
ALTER TABLE plotgres.deliveries
    DROP CONSTRAINT deliveries_kind_check,
    ADD CONSTRAINT deliveries_kind_check CHECK (kind IN ('invitation', 'password_reset', 'password_forgotten', 'delivery_failed', 'alert', 'report')),
    ADD CHECK (kind <> 'report' OR subject_id IS NOT NULL);

CREATE INDEX deliveries_reports_idx ON plotgres.deliveries (subject_id) WHERE kind = 'report';

-- When an instance last took it, for the kinds of jobs whose owners take turns.
ALTER TABLE plotgres.schedules ADD COLUMN claimed_at timestamptz;
