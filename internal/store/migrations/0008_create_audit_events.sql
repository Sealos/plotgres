-- What people did, for administrators. Nothing here refers to other tables, because
-- an event outlives what it is about: names are as they were at that time.
CREATE TABLE plotgres.audit_events (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Not now(), which is the same for all events of a transaction and would lose their order.
    occurred_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- Not a list of values, so that a new kind of event needs no migration.
    action          text        NOT NULL CHECK (action ~ '^[a-z]+(_[a-z]+)*$'),
    -- Null if nobody was signed in, as in a failed sign-in.
    actor_id        uuid,
    actor_name      text,
    -- What it was done to. Null if that is the actor.
    target_kind     text        CHECK (target_kind ~ '^[a-z]+(_[a-z]+)*$'),
    target_id       uuid,
    target_name     text,
    -- The connection that is involved, if it is not the target.
    connection_id   uuid,
    connection_name text,
    -- Null if it is unknown.
    ip_address      inet,
    CHECK (num_nulls(actor_id, actor_name) IN (0, 2)),
    CHECK (num_nulls(target_kind, target_id, target_name) IN (0, 3)),
    CHECK (num_nulls(connection_id, connection_name) IN (0, 2))
);

CREATE INDEX audit_events_occurred_at_idx ON plotgres.audit_events (occurred_at, id);
CREATE INDEX audit_events_action_idx ON plotgres.audit_events (action, occurred_at, id);

-- Which fields changed. The values are there only for those that decide what someone
-- may do, such as a role.
CREATE TABLE plotgres.audit_event_changes (
    event_id  uuid    NOT NULL REFERENCES plotgres.audit_events ON DELETE CASCADE,
    position  integer NOT NULL CHECK (position > 0),
    field     text    NOT NULL CHECK (field <> ''),
    old_value text,
    new_value text,
    PRIMARY KEY (event_id, position)
);

-- Set by any instance to ask the one that runs an execution to cancel it.
ALTER TABLE plotgres.executions ADD COLUMN cancel_requested_at timestamptz;
