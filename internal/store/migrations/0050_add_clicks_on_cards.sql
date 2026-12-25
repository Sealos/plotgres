-- What a click on a part of a card does. 'steps' offers the next steps of a question that was made without SQL, and is what
-- every card had to begin with.
ALTER TABLE plotgres.cards
    ADD COLUMN click text NOT NULL DEFAULT 'steps' CHECK (click IN ('steps', 'none', 'filter', 'dashboard', 'question', 'rows')),
    -- Null once the target was deleted. Then a click does nothing until somebody chooses another one.
    ADD COLUMN click_dashboard_id uuid REFERENCES plotgres.dashboards ON DELETE SET NULL,
    ADD COLUMN click_question_id uuid REFERENCES plotgres.questions ON DELETE SET NULL,
    ADD CONSTRAINT cards_click_question_check CHECK (click = 'steps' OR kind = 'question'),
    ADD CONSTRAINT cards_click_target_check CHECK (
        (click_dashboard_id IS NULL OR click = 'dashboard') AND (click_question_id IS NULL OR click = 'question'));

CREATE INDEX cards_click_dashboard_idx ON plotgres.cards (click_dashboard_id) WHERE click_dashboard_id IS NOT NULL;
CREATE INDEX cards_click_question_idx ON plotgres.cards (click_question_id) WHERE click_question_id IS NOT NULL;

-- Which filter or parameter gets a value of the part, and from which column of the result.
CREATE TABLE plotgres.card_click_values (
    card_id        uuid    NOT NULL REFERENCES plotgres.cards ON DELETE CASCADE,
    position       integer NOT NULL CHECK (position BETWEEN 1 AND 20),
    column_name    text    NOT NULL CHECK (char_length(column_name) BETWEEN 1 AND 63),
    -- Of this dashboard or of the target. Null once it was deleted, and for a parameter.
    filter_id      uuid    REFERENCES plotgres.dashboard_filters ON DELETE SET NULL,
    parameter_name text    CHECK (char_length(parameter_name) BETWEEN 1 AND 63),
    -- What the dates of the column stand for, if somebody had to say it. Only a filter for a period needs it.
    period         text    CHECK (period IN ('day', 'week', 'month', 'quarter', 'year')),
    PRIMARY KEY (card_id, position),
    CHECK (filter_id IS NULL OR parameter_name IS NULL)
);

CREATE INDEX card_click_values_filter_idx ON plotgres.card_click_values (filter_id) WHERE filter_id IS NOT NULL;
