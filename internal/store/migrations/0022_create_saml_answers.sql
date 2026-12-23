-- The requests of Plotgres that a provider with SAML answered. Each one is answered once.
CREATE TABLE plotgres.saml_answers (
    id      text        PRIMARY KEY CHECK (char_length(id) BETWEEN 1 AND 100),
    used_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX saml_answers_used_at ON plotgres.saml_answers (used_at);
