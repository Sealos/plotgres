-- A language model can help with SQL. The settings of the server win over what an administrator entered in the app. There is
-- at most one.
CREATE TABLE plotgres.sql_help_settings (
    only_one   boolean     PRIMARY KEY DEFAULT true CHECK (only_one),
    provider   text        NOT NULL CHECK (provider IN ('anthropic', 'chat_completions')),
    address    text        NOT NULL,
    model      text        NOT NULL,
    -- Encrypted like the password of a connection. A server on one's own network can do without a key.
    ciphertext bytea,
    key_id     text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((ciphertext IS NULL) = (key_id IS NULL))
);

-- Whether the schema of a database may go to that model.
ALTER TABLE plotgres.connections ADD COLUMN allow_sql_help boolean NOT NULL DEFAULT false;

-- One row for each request to the model, for the limits and to count them. Nothing here says what was asked or answered.
CREATE TABLE plotgres.sql_help_uses (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        REFERENCES plotgres.users ON DELETE SET NULL,
    kind          text        NOT NULL CHECK (kind IN ('describe', 'explain', 'correct')),
    asked_at      timestamptz NOT NULL DEFAULT now(),
    sent_bytes    integer     NOT NULL,
    -- As the model counts them. Null if it did not say, or did not answer.
    input_tokens  integer,
    output_tokens integer
);

CREATE INDEX sql_help_uses_asked_at_idx ON plotgres.sql_help_uses (asked_at);
CREATE INDEX sql_help_uses_user_id_idx ON plotgres.sql_help_uses (user_id, asked_at);
