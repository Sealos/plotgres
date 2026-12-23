-- Whether the owner paused it, and so may start it again. It counts only while paused_at is set.
ALTER TABLE plotgres.schedules ADD COLUMN paused_by_owner boolean NOT NULL DEFAULT false;

-- What to look for in the result of a question, and whom to tell. The schedule says when, and
-- with whose access. Whoever deletes a question also deletes the schedules of its alerts.
CREATE TABLE plotgres.alerts (
    schedule_id       uuid        PRIMARY KEY REFERENCES plotgres.schedules ON DELETE CASCADE,
    question_id       uuid        NOT NULL REFERENCES plotgres.questions ON DELETE CASCADE,
    name              text        NOT NULL CHECK (name ~ '\S'),
    condition         text        NOT NULL CHECK (condition IN ('above', 'below', 'outside', 'rows', 'no_rows', 'failure')),
    -- The column whose value in the first row is compared, by its name.
    column_name       text        CHECK (column_name <> ''),
    -- The condition is met below the lower one and above the upper one, not at them.
    lower_bound       numeric,
    upper_bound       numeric,
    -- Results of checks that began before this say nothing about the condition.
    condition_since   timestamptz NOT NULL DEFAULT now(),
    -- How often to say the same again.
    repeat            text        NOT NULL CHECK (repeat IN ('once', 'every_check', 'after_pause')),
    pause_minutes     integer     CHECK (pause_minutes > 0),
    -- What messages have besides the name of the alert.
    include_question  boolean     NOT NULL,
    include_condition boolean     NOT NULL,
    include_value     boolean     NOT NULL,
    -- What the last check found. Null before the first one.
    state             text        CHECK (state IN ('normal', 'triggered', 'failed')),
    state_since       timestamptz,
    -- Until then, checks go on and nobody is told.
    muted_until       timestamptz,
    CHECK ((condition IN ('above', 'below', 'outside')) = (column_name IS NOT NULL)),
    CHECK ((condition IN ('below', 'outside')) = (lower_bound IS NOT NULL)),
    CHECK ((condition IN ('above', 'outside')) = (upper_bound IS NOT NULL)),
    CHECK (lower_bound <= upper_bound),
    CHECK ((repeat = 'after_pause') = (pause_minutes IS NOT NULL)),
    CHECK ((state IS NULL) = (state_since IS NULL))
);

CREATE INDEX alerts_question_id_idx ON plotgres.alerts (question_id);

CREATE TABLE plotgres.alert_destinations (
    alert_id   uuid        NOT NULL REFERENCES plotgres.alerts ON DELETE CASCADE,
    position   integer     NOT NULL CHECK (position > 0),
    -- As in plotgres.deliveries.
    channel    text        NOT NULL CHECK (channel <> ''),
    recipient  text        NOT NULL CHECK (recipient <> ''),
    -- What the last message to this recipient said, and the regular time of its check. Null if
    -- there was none.
    told_state text        CHECK (told_state IN ('normal', 'triggered', 'failed')),
    told_for   timestamptz,
    PRIMARY KEY (alert_id, channel, recipient),
    CHECK ((told_state IS NULL) = (told_for IS NULL))
);

CREATE TABLE plotgres.alert_checks (
    -- That of the scheduled run, so that one which is repeated counts once.
    id            uuid        PRIMARY KEY,
    alert_id      uuid        NOT NULL REFERENCES plotgres.alerts ON DELETE CASCADE,
    -- The one that it read. The question can have moved to another one since.
    connection_id uuid        NOT NULL REFERENCES plotgres.connections ON DELETE CASCADE,
    scheduled_for timestamptz NOT NULL,
    checked_at    timestamptz NOT NULL DEFAULT now(),
    -- A check whose query somebody cancelled says nothing, and the alert keeps its state.
    state         text        NOT NULL CHECK (state IN ('normal', 'triggered', 'failed', 'cancelled')),
    -- The number that was compared, or how many rows there were. Encrypted, as stored results.
    value         bytea,
    -- Why it failed, for people.
    problem       text        CHECK (char_length(problem) BETWEEN 1 AND 1000),
    -- Whether messages were made.
    notified      boolean     NOT NULL,
    -- How many more there would have been, if their owner had not had as many as allowed.
    dropped       integer     NOT NULL DEFAULT 0 CHECK (dropped >= 0),
    CHECK (state NOT IN ('failed', 'cancelled') OR problem IS NOT NULL),
    CHECK (state <> 'cancelled' OR NOT notified AND value IS NULL)
);

CREATE INDEX alert_checks_alert_id_idx ON plotgres.alert_checks (alert_id, checked_at, id);
CREATE INDEX alert_checks_checked_at_idx ON plotgres.alert_checks (checked_at, id);
CREATE INDEX alert_checks_connection_id_idx ON plotgres.alert_checks (connection_id);

-- The subject of such a message is a check. The user is the owner of the alert, and the
-- recipient can be anybody.
ALTER TABLE plotgres.deliveries
    DROP CONSTRAINT deliveries_kind_check,
    ADD CONSTRAINT deliveries_kind_check CHECK (kind IN ('invitation', 'password_reset', 'password_forgotten', 'delivery_failed', 'alert')),
    ADD CHECK (kind <> 'alert' OR subject_id IS NOT NULL);

CREATE INDEX deliveries_alerts_idx ON plotgres.deliveries (subject_id) WHERE kind = 'alert';
CREATE INDEX deliveries_alert_recipients_idx ON plotgres.deliveries (recipient, channel) WHERE kind = 'alert';
