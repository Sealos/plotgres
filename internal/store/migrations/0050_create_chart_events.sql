-- What happened on a day or at a moment, drawn as lines on charts over time.
CREATE TABLE plotgres.chart_events (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- As for a question: null in the personal folder of the owner. Otherwise everybody sees it, and it is drawn on what
    -- is in the folder and in those inside.
    folder_id   uuid        REFERENCES plotgres.folders ON DELETE RESTRICT,
    owner_id    uuid        NOT NULL REFERENCES plotgres.users,
    name        text        NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 200),
    description text        NOT NULL DEFAULT '' CHECK (char_length(description) <= 2000),
    -- A whole day is the same day in every time zone.
    happened_on date        CHECK (happened_on BETWEEN '0001-01-01' AND '9999-12-31'),
    happened_at timestamptz CHECK (happened_at BETWEEN '0001-01-02 00:00:00+00' AND '9999-12-30 00:00:00+00'),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chart_events_one_time_check CHECK (num_nonnulls(happened_on, happened_at) = 1)
);

CREATE INDEX chart_events_folder_id_idx ON plotgres.chart_events (folder_id);
CREATE INDEX chart_events_owner_id_idx ON plotgres.chart_events (owner_id);

-- Questions whose rows are events. They run with the access of whoever looks at a chart.
CREATE TABLE plotgres.event_questions (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    question_id uuid        NOT NULL REFERENCES plotgres.questions ON DELETE CASCADE,
    folder_id   uuid        REFERENCES plotgres.folders ON DELETE RESTRICT,
    owner_id    uuid        NOT NULL REFERENCES plotgres.users,
    time_column text        NOT NULL CHECK (char_length(time_column) BETWEEN 1 AND 63),
    name_column text        NOT NULL CHECK (char_length(name_column) BETWEEN 1 AND 63),
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX event_questions_question_id_idx ON plotgres.event_questions (question_id);
CREATE INDEX event_questions_folder_id_idx ON plotgres.event_questions (folder_id);
CREATE INDEX event_questions_owner_id_idx ON plotgres.event_questions (owner_id);

-- Exactly the events that somebody read and chose to show to visitors. Later ones are not there.
CREATE TABLE plotgres.share_link_events (
    link_id  uuid NOT NULL REFERENCES plotgres.share_links ON DELETE CASCADE,
    event_id uuid NOT NULL REFERENCES plotgres.chart_events ON DELETE CASCADE,
    PRIMARY KEY (link_id, event_id)
);

CREATE INDEX share_link_events_event_id_idx ON plotgres.share_link_events (event_id);

CREATE TABLE plotgres.embed_events (
    embed_id uuid NOT NULL REFERENCES plotgres.embeds ON DELETE CASCADE,
    event_id uuid NOT NULL REFERENCES plotgres.chart_events ON DELETE CASCADE,
    PRIMARY KEY (embed_id, event_id)
);

CREATE INDEX embed_events_event_id_idx ON plotgres.embed_events (event_id);

ALTER TABLE plotgres.dashboards ADD COLUMN hide_events boolean NOT NULL DEFAULT false;
ALTER TABLE plotgres.visualizations ADD COLUMN hide_events boolean NOT NULL DEFAULT false;
