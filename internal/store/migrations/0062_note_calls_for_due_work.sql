-- When somebody last called the route that does what is due, for installations where nothing runs by itself.
ALTER TABLE plotgres.instance_settings ADD COLUMN due_work_called_at timestamptz;
