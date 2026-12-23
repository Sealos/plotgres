-- The requests of Plotgres that a provider with SAML answered. Each one is answered once.
CREATE TABLE plotgres.saml_answers (
    id      text        PRIMARY KEY CHECK (char_length(id) BETWEEN 1 AND 100),
    used_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX saml_answers_used_at ON plotgres.saml_answers (used_at);

-- What the provider at the configured address was called last. People are known by this name,
-- also while the provider cannot be reached.
CREATE TABLE plotgres.saml_provider (
    only_one     boolean PRIMARY KEY DEFAULT true CHECK (only_one),
    metadata_url text    NOT NULL,
    issuer       text    NOT NULL CHECK (char_length(issuer) BETWEEN 1 AND 1000)
);
