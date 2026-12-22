-- When a job runs, and as whom. What it does is in a table of its kind, which refers
-- to this one.
CREATE TABLE plotgres.schedules (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Not a list of values, so that a new kind of job needs no change here.
    kind             text        NOT NULL CHECK (kind ~ '^[a-z]+(_[a-z]+)*$'),
    -- The job has the access of this user when it runs.
    owner_id         uuid        NOT NULL REFERENCES plotgres.users,
    frequency        text        NOT NULL CHECK (frequency IN ('interval', 'daily', 'weekly', 'monthly')),
    interval_minutes integer     CHECK (interval_minutes BETWEEN 1 AND 1440),
    -- The type also allows 24:00.
    time_of_day      time(0)     CHECK (time_of_day < '24:00'),
    -- From 1 for Monday to 7 for Sunday.
    weekdays         smallint[]  CHECK (cardinality(weekdays) BETWEEN 1 AND 7 AND weekdays <@ '{1,2,3,4,5,6,7}'),
    -- In a shorter month, the last day.
    month_day        smallint    CHECK (month_day BETWEEN 1 AND 31),
    time_zone        text        CHECK (time_zone <> ''),
    -- The next regular time.
    next_run_at      timestamptz NOT NULL,
    -- When an instance has to do something: the next regular time, the next attempt of
    -- a run that failed, or the time when a run counts as lost unless it is renewed.
    due_at           timestamptz NOT NULL,
    -- How often in a row an instance disappeared while it ran this. The job can be the
    -- reason, so after too many the schedule is paused until someone acts.
    losses           integer     NOT NULL DEFAULT 0 CHECK (losses >= 0),
    paused_at        timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CHECK ((frequency = 'interval') = (interval_minutes IS NOT NULL)),
    CHECK ((frequency = 'interval') = (time_of_day IS NULL)),
    CHECK ((frequency = 'interval') = (time_zone IS NULL)),
    CHECK ((frequency = 'weekly') = (weekdays IS NOT NULL)),
    CHECK ((frequency = 'monthly') = (month_day IS NOT NULL))
);

CREATE INDEX schedules_due_at_idx ON plotgres.schedules (due_at);

CREATE TABLE plotgres.schedule_runs (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    schedule_id   uuid        NOT NULL REFERENCES plotgres.schedules ON DELETE CASCADE,
    -- Whose access the last attempt had.
    owner_id      uuid        NOT NULL REFERENCES plotgres.users,
    scheduled_for timestamptz NOT NULL,
    -- One that waits will be tried again. One is replaced if the next regular time came
    -- before it ended.
    status        text        NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'waiting', 'succeeded', 'failed', 'canceled', 'replaced')),
    -- How often an instance took it, which tells each one whether it is still its own.
    claims        integer     NOT NULL DEFAULT 1 CHECK (claims > 0),
    -- Attempts that failed, or were lost with their instance.
    failures      integer     NOT NULL DEFAULT 0 CHECK (failures >= 0),
    started_at    timestamptz NOT NULL DEFAULT now(),
    ended_at      timestamptz,
    -- For people. The log has the details.
    error         text        CHECK (char_length(error) BETWEEN 1 AND 1000),
    CHECK ((status IN ('running', 'waiting')) = (ended_at IS NULL)),
    CHECK (error IS NULL OR status <> 'succeeded')
);

-- A schedule never has two runs at the same time.
CREATE UNIQUE INDEX schedule_runs_open_idx ON plotgres.schedule_runs (schedule_id) WHERE ended_at IS NULL;
CREATE INDEX schedule_runs_schedule_id_idx ON plotgres.schedule_runs (schedule_id, started_at, id);
CREATE INDEX schedule_runs_started_at_idx ON plotgres.schedule_runs (started_at, id);
CREATE INDEX schedule_runs_failed_idx ON plotgres.schedule_runs (started_at, id) WHERE status = 'failed';
