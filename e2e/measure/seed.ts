// What a large installation has. It is written into the database, because the API would take an hour for it.
export const questions = 10_000;
export const dashboards = 500;
export const cards = 20;
export const people = 40;

/** The password of everybody is that of the administrator. */
export const seed = `
  SET search_path = plotgres;
  INSERT INTO users (email, name, role, password_hash)
    SELECT 'person' || n || '@example.com', 'Person ' || n, 'editor', (SELECT password_hash FROM users) FROM generate_series(1, ${String(people)}) n;
  INSERT INTO folders (name, parent_id) SELECT 'Folder ' || n, '00000000-0000-4000-8000-000000000001' FROM generate_series(1, 20) n;
  INSERT INTO questions (connection_id, name, description, kind, sql, created_by, owner_id, folder_id)
    SELECT c.id, (ARRAY['Revenue', 'Orders', 'Returns', 'Customers', 'Stock'])[1 + n % 5] || ' by ' || (ARRAY['region', 'month', 'status', 'team'])[1 + n % 4] || ' ' || n,
      'Weekly figures for the sales team, number ' || n, 'sql', 'SELECT ' || n || ' AS orders', u.id, u.id, f.id
    FROM generate_series(1, ${String(questions)}) n
    CROSS JOIN connections c
    JOIN (SELECT id, row_number() OVER (ORDER BY email) - 1 AS place FROM users) u ON u.place = n % ${String(people + 1)}
    JOIN (SELECT id, row_number() OVER (ORDER BY parent_id NULLS FIRST, name) - 1 AS place FROM folders) f ON f.place = n % 21;
  INSERT INTO question_tags (question_id, name) SELECT id, 'tag ' || (row_number() OVER (ORDER BY id)) % 30 FROM questions;
  INSERT INTO visualizations (question_id, type, stacked, show_legend, show_labels) SELECT id, 'table', false, true, false FROM questions;
  INSERT INTO dashboards (name, description, created_by, owner_id, folder_id)
    SELECT 'Board ' || n, 'Figures ' || n, u.id, u.id, '00000000-0000-4000-8000-000000000001' FROM generate_series(1, ${String(dashboards)}) n CROSS JOIN (SELECT id FROM users WHERE role = 'administrator') u;
  INSERT INTO cards (dashboard_id, kind, question_id, title, x, y, width, height)
    SELECT d.id, 'question', q.id, '', 6 * (q.place % 2), 5 * (q.place / 2), 6, 5
    FROM (SELECT id FROM dashboards WHERE name = 'Board 1') d
    CROSS JOIN (SELECT id, row_number() OVER (ORDER BY created_at, id) - 1 AS place FROM questions LIMIT ${String(cards)}) q;
  ANALYZE;`;
