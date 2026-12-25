-- The colour themes that a person made. All other colours are worked out from these three in the browser.
CREATE TABLE plotgres.user_themes (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        NOT NULL REFERENCES plotgres.users ON DELETE CASCADE,
    name          text        NOT NULL CHECK (name ~ '\S'),
    accent        text        NOT NULL CHECK (accent ~ '^#[0-9a-f]{6}$'),
    ground        text        NOT NULL CHECK (ground ~ '^#[0-9a-f]{6}$'),
    rail          text        NOT NULL CHECK (rail ~ '^#[0-9a-f]{6}$'),
    high_contrast boolean     NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX user_themes_user_id_idx ON plotgres.user_themes (user_id);

-- What a person uses: one that everybody has, or one of their own. Without their own, because it was deleted, it is
-- the default again.
ALTER TABLE plotgres.users
    ADD COLUMN ready_theme text NOT NULL DEFAULT 'butter' CHECK (ready_theme IN ('butter', 'fjord', 'meadow', 'lilac', 'rose', 'ink')),
    ADD COLUMN own_theme_id uuid REFERENCES plotgres.user_themes ON DELETE SET NULL,
    ADD CONSTRAINT users_theme_check CHECK (own_theme_id IS NULL OR ready_theme = 'butter');

CREATE INDEX users_own_theme_id_idx ON plotgres.users (own_theme_id);
