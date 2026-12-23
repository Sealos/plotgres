-- Slack is a second channel. Messages can also be about something else than an account,
-- which subject_id names. It has no foreign key, because each kind has a table of its own.
ALTER TABLE plotgres.deliveries
    DROP CONSTRAINT deliveries_channel_check,
    ADD CONSTRAINT deliveries_channel_check CHECK (channel IN ('email', 'slack')),
    DROP CONSTRAINT deliveries_kind_check,
    ADD CONSTRAINT deliveries_kind_check CHECK (kind IN ('invitation', 'password_reset', 'password_forgotten', 'delivery_failed')),
    ADD COLUMN subject_id uuid;

-- Until when a channel takes no message, because it said so. It holds for all instances, and
-- also for messages that are added meanwhile.
CREATE TABLE plotgres.delivery_pauses (
    channel text        PRIMARY KEY,
    until   timestamptz NOT NULL
);

-- The workspace that an administrator connected in the app. The settings of the server win
-- over it. There is at most one.
CREATE TABLE plotgres.slack_workspace (
    only_one   boolean     PRIMARY KEY DEFAULT true CHECK (only_one),
    method     text        NOT NULL CHECK (method IN ('webhook', 'bot_token')),
    -- The address of the webhook or the token, encrypted like the password of a connection.
    ciphertext bytea       NOT NULL,
    key_id     text        NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Where messages may go with a bot token. A webhook has one channel, which Slack knows.
CREATE TABLE plotgres.slack_channels (
    channel    text    PRIMARY KEY CHECK (channel <> ''),
    position   integer NOT NULL,
    is_default boolean NOT NULL
);

CREATE UNIQUE INDEX slack_channels_default_idx ON plotgres.slack_channels (is_default) WHERE is_default;
