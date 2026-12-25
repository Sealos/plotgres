-- Who visits which customers. The database shows everybody only their own visits: this is row-level security, as in
-- docs/security.md. The connection "Sales team" says who asks with the setting plotgres.user.
CREATE TABLE visits (
  id integer PRIMARY KEY,
  salesperson text NOT NULL,
  customer text NOT NULL,
  country text NOT NULL,
  planned_on date NOT NULL,
  expected numeric(8, 2) NOT NULL
);
COMMENT ON TABLE visits IS 'Each person sees only their own visits. Use the connection Sales team, which tells the database who asks.';

INSERT INTO visits
SELECT row_number() OVER (ORDER BY day, customer)::int, salesperson, customer, country, current_date + day, expected
FROM (VALUES
  ('lena@example.com', 'Café Morgenrot', 'Germany', 1, 420),
  ('lena@example.com', 'Rösterei am Hafen', 'Germany', 2, 1150),
  ('lena@example.com', 'Kaffeehaus Lindner', 'Austria', 5, 640),
  ('lena@example.com', 'Teestube Nord', 'Germany', 8, 280),
  ('lena@example.com', 'Bäckerei Hollmann', 'Austria', 12, 510),
  ('marco@example.com', 'Bar Centrale', 'Italy', 1, 890),
  ('marco@example.com', 'Torrefazione Bassi', 'Italy', 3, 1320),
  ('marco@example.com', 'Salon des Thés', 'France', 6, 450),
  ('marco@example.com', 'Le Petit Moulin', 'France', 9, 730),
  ('visitor@example.com', 'Casa del Té', 'Spain', 2, 360),
  ('visitor@example.com', 'Koffie & Zo', 'Netherlands', 7, 590)
) AS planned (salesperson, customer, country, day, expected);

ALTER TABLE visits ENABLE ROW LEVEL SECURITY;
CREATE POLICY own_visits ON visits USING (salesperson = current_setting('plotgres.user', true));
GRANT SELECT ON visits TO plotgres_reader;
