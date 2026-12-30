import type { ConnectionDetails } from "../api/types";

/** A connection as administrators see it. */
export const testConnection = (changes: Partial<ConnectionDetails> = {}): ConnectionDetails => ({
  id: "c1",
  name: "Shop",
  access: "sql",
  host: "db.example.com",
  port: 5432,
  database: "shop",
  username: "reader",
  tls_mode: "verify-full",
  ca_certificate: "",
  max_connections: 5,
  statement_timeout_seconds: 60,
  row_limit: 10_000,
  byte_limit_megabytes: 50,
  time_zone: "UTC",
  default_access: "none",
  expose_user_identity: false,
  has_password: true,
  rights_check: { checked_at: "2026-01-01T00:00:00Z", excess: [] },
  ...changes,
});
