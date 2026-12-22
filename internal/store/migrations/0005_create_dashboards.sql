CREATE TABLE plotgres.dashboards (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name            text        NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 200),
    description     text        NOT NULL DEFAULT '' CHECK (char_length(description) <= 2000),
    -- Null means that it is not refreshed.
    refresh_seconds integer     CHECK (refresh_seconds BETWEEN 10 AND 86400),
    version         integer     NOT NULL DEFAULT 1 CHECK (version > 0),
    created_by      uuid        NOT NULL REFERENCES plotgres.users,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

-- A dashboard is a grid of 12 columns.
CREATE TABLE plotgres.cards (
    id           uuid     PRIMARY KEY DEFAULT gen_random_uuid(),
    dashboard_id uuid     NOT NULL REFERENCES plotgres.dashboards ON DELETE CASCADE,
    kind         text     NOT NULL CHECK (kind IN ('question', 'text')),
    -- Null in a question card means that the question was deleted.
    question_id  uuid     REFERENCES plotgres.questions ON DELETE SET NULL,
    title        text     NOT NULL DEFAULT '' CHECK (char_length(title) <= 200),
    body         text     CHECK (char_length(body) <= 10000),
    x            smallint NOT NULL CHECK (x BETWEEN 0 AND 11),
    y            integer  NOT NULL CHECK (y BETWEEN 0 AND 10000),
    width        smallint NOT NULL CHECK (width BETWEEN 1 AND 12),
    height       smallint NOT NULL CHECK (height BETWEEN 1 AND 100),
    CHECK (x + width <= 12),
    CHECK ((kind = 'text') = (body IS NOT NULL)),
    CHECK (kind = 'question' OR question_id IS NULL)
);

CREATE INDEX cards_dashboard_id_idx ON plotgres.cards (dashboard_id);
CREATE INDEX cards_question_id_idx ON plotgres.cards (question_id);
