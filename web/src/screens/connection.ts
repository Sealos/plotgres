export type TlsMode = "verify-full" | "verify-ca" | "require" | "disable";
export type AccessLevel = "none" | "view" | "explore" | "sql";

export interface ConnectionValues {
  name: string;
  host: string;
  port: number;
  database: string;
  username: string;
  /** Empty while editing means: keep the stored one. */
  password: string;
  tlsMode: TlsMode;
  caCertificate: string;
  defaultAccess: AccessLevel;
  maxConnections: number;
  statementTimeoutSeconds: number;
  rowLimit: number;
  byteLimitMegabytes: number;
  timeZone: string;
  exposeUserIdentity: boolean;
}

/** What the database role can do that a role for reporting should not. */
export type WarningCode =
  | "superuser"
  | "execute_server_program"
  | "read_server_files"
  | "write_server_files"
  | "write"
  | "row_security_owner";

export interface ConnectionWarning {
  code: WarningCode;
  /** The role of the connection, or one it can switch to. */
  role: string;
}

export type ConnectionTest =
  | { state: "running" }
  | { state: "succeeded"; serverVersion: string; warnings: readonly ConnectionWarning[] }
  | { state: "failed"; message: string };

const warningTexts: Record<WarningCode, (role: string) => string> = {
  superuser: (role) =>
    `${role} is a superuser. It can read and change everything on this server, and run programs on it.`,
  execute_server_program: (role) => `${role} can run programs on the database server, even from a read-only query.`,
  read_server_files: (role) => `${role} can read files of the database server.`,
  write_server_files: (role) => `${role} can write files on the database server.`,
  write: (role) =>
    `${role} can change data. Plotgres runs queries in read-only transactions, but some functions work around that.`,
  row_security_owner: (role) => `${role} owns tables that do not force row-level security, so their policies do not apply to it.`,
};

export function describeWarning({ code, role }: ConnectionWarning): string {
  return warningTexts[code](role);
}

/**
 * The server encrypts the password together with these fields, so that nobody can
 * redirect it. Changing one of them needs the password again.
 */
export function needsPasswordAgain(before: ConnectionValues, after: ConnectionValues): boolean {
  return (["host", "port", "username", "tlsMode", "caCertificate"] as const).some(
    (field) => before[field] !== after[field],
  );
}
