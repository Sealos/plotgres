import type { AccessLevel, ConnectionDetails, ConnectionInput, FirstWeekday, TlsMode } from "../api/types";

export interface ConnectionValues {
  name: string;
  host: string;
  port: number;
  database: string;
  username: string;
  /** null keeps what is stored, also if that is none. An empty text removes it. */
  password: string | null;
  tlsMode: TlsMode;
  caCertificate: string;
  /** Empty if the database asks for none. */
  clientCertificate: string;
  /** null keeps what is stored. */
  clientKey: string | null;
  /** Empty for a database that is reached directly. The others about SSH are then empty too. */
  sshHost: string;
  sshPort: number;
  sshUsername: string;
  sshHostKey: string;
  /** null keeps what is stored. */
  sshKey: string | null;
  sshKeyPassphrase: string;
  defaultAccess: AccessLevel;
  maxConnections: number;
  statementTimeoutSeconds: number;
  rowLimit: number;
  byteLimitMegabytes: number;
  timeZone: string;
  firstWeekday: FirstWeekday;
  exposeUserIdentity: boolean;
  /** The key with which the database checks who runs a query. null keeps the stored one, and an empty text is none. */
  identityKey: string | null;
  /** Names the stored key. Not a choice. */
  identityKeyId: string;
  forbidStoredResults: boolean;
  forbidPublicLinks: boolean;
  forbidValueSuggestions: boolean;
  /** Whether the schema may go to the model that helps with SQL. */
  allowSqlHelp: boolean;
  /** Accepts a database user that can take over the database server. */
  allowServerPrograms: boolean;
}

/** What the database role can do that a role for reporting should not. */
export type WarningCode =
  | "superuser"
  | "execute_server_program"
  | "read_server_files"
  | "write_server_files"
  | "write"
  | "read_all_data"
  | "replication"
  | "read_all_stats"
  | "metadata_functions"
  | "metadata_server"
  | "row_security_owner";

export interface ConnectionWarning {
  code: WarningCode;
  /** The role of the connection, or one it can switch to. */
  role: string;
}

export type ConnectionTest =
  | { state: "running" }
  | {
      state: "succeeded";
      serverVersion: string;
      checksIdentity?: boolean;
      unusedKeys?: readonly string[];
      warnings: readonly ConnectionWarning[];
    }
  | { state: "failed"; message: string };

const warningTexts: Record<WarningCode, (role: string) => string> = {
  superuser: (role) =>
    `${role} is a superuser. It can read and change everything on this server, and run programs on it.`,
  execute_server_program: (role) => `${role} can run programs on the database server, even from a read-only query.`,
  read_server_files: (role) => `${role} can read files of the database server.`,
  write_server_files: (role) => `${role} can write files on the database server.`,
  write: (role) =>
    `${role} can change data. Plotgres runs queries in read-only transactions, but some functions work around that.`,
  read_all_data: (role) => `${role} can read every table, also those that are created later.`,
  replication: (role) =>
    `${role} can replicate. It can read every change to the database, whatever its other rights, and keep the server from freeing disk space.`,
  read_all_stats: (role) => `${role} sees the queries that everyone runs on this server, with the values in them.`,
  metadata_functions: (role) =>
    `${role} can call functions that run as someone who can read the data of Plotgres. Check what they show, or use another database.`,
  metadata_server: (role) =>
    `${role} can read foreign tables that may show the data of a Plotgres, because of their server, schema or columns. Check that they do not.`,
  row_security_owner: (role) =>
    `${role} owns tables that do not force row-level security, so their policies do not apply to it.`,
};

export function describeWarning({ code, role }: ConnectionWarning): string {
  // The server can be newer than this page.
  return Object.hasOwn(warningTexts, code)
    ? warningTexts[code](role)
    : `${role} can do more than read (${code}). Reload the page for an explanation.`;
}

/**
 * The server encrypts the password together with these fields, so that nobody can
 * redirect it. Changing one of them needs the password again.
 */
export function needsPasswordAgain(before: ConnectionValues, after: ConnectionValues): boolean {
  return (
    needsSshKey(before, after) ||
    after.sshHost !== before.sshHost ||
    (["host", "port", "username", "tlsMode", "caCertificate"] as const).some((field) => before[field] !== after[field])
  );
}

/** The SSH key is bound to the server where it is used. */
export function needsSshKey(before: ConnectionValues, after: ConnectionValues): boolean {
  return (
    after.sshHost !== "" &&
    (["sshHost", "sshPort", "sshUsername", "sshHostKey"] as const).some((field) => before[field] !== after[field])
  );
}

export const withoutTunnel = {
  sshHost: "",
  sshPort: 22,
  sshUsername: "",
  sshHostKey: "",
  sshKey: null,
  sshKeyPassphrase: "",
} as const;

export const newConnection: ConnectionValues = {
  name: "",
  host: "",
  port: 5432,
  database: "",
  username: "",
  password: "",
  tlsMode: "verify-full",
  caCertificate: "",
  clientCertificate: "",
  clientKey: null,
  ...withoutTunnel,
  defaultAccess: "none",
  maxConnections: 5,
  statementTimeoutSeconds: 60,
  rowLimit: 10_000,
  byteLimitMegabytes: 50,
  timeZone: "UTC",
  firstWeekday: "monday",
  exposeUserIdentity: false,
  identityKey: "",
  identityKeyId: "",
  forbidStoredResults: false,
  forbidPublicLinks: false,
  forbidValueSuggestions: false,
  allowSqlHelp: false,
  allowServerPrograms: false,
};

/** The key of a client certificate belongs to it, and is bound to the same fields as the password. */
export function needsClientKey(before: ConnectionValues, after: ConnectionValues): boolean {
  return (
    after.clientCertificate !== "" &&
    (before.clientCertificate !== after.clientCertificate || needsPasswordAgain(before, after))
  );
}

/** What to save or test. `before` is what is stored, or a new connection. */
export function toConnectionInput(values: ConnectionValues, before: ConnectionValues): ConnectionInput {
  return {
    name: values.name,
    host: values.host,
    port: values.port,
    database: values.database,
    username: values.username,
    password: values.password,
    tls_mode: values.tlsMode,
    ca_certificate: values.caCertificate,
    client_certificate: values.clientCertificate,
    client_key: values.clientKey,
    ssh_host: values.sshHost,
    ssh_port: values.sshPort,
    ssh_username: values.sshUsername,
    ssh_host_key: values.sshHostKey,
    ssh_key: values.sshKey,
    ssh_key_passphrase: values.sshKeyPassphrase,
    max_connections: values.maxConnections,
    statement_timeout_seconds: values.statementTimeoutSeconds,
    row_limit: values.rowLimit,
    byte_limit_megabytes: values.byteLimitMegabytes,
    time_zone: values.timeZone,
    default_access: values.defaultAccess,
    expose_user_identity: values.exposeUserIdentity,
    ...(values.identityKey === before.identityKey ? {} : { identity_key: values.identityKey ?? "" }),
    ...(values.identityKey === "" ? {} : { sign_user_identity: true }),
    // Left out if they stay, because older servers refuse what they do not know.
    ...(values.forbidStoredResults === before.forbidStoredResults
      ? {}
      : { forbid_stored_results: values.forbidStoredResults }),
    ...(values.firstWeekday === before.firstWeekday ? {} : { first_weekday: values.firstWeekday }),
    ...(values.forbidPublicLinks === before.forbidPublicLinks ? {} : { forbid_public_links: values.forbidPublicLinks }),
    ...(values.forbidValueSuggestions === before.forbidValueSuggestions
      ? {}
      : { forbid_value_suggestions: values.forbidValueSuggestions }),
    ...(values.allowSqlHelp === before.allowSqlHelp ? {} : { allow_sql_help: values.allowSqlHelp }),
    ...(values.allowServerPrograms === before.allowServerPrograms
      ? {}
      : { allow_server_programs: values.allowServerPrograms }),
  };
}

export function toConnectionValues(connection: ConnectionDetails): ConnectionValues {
  return {
    name: connection.name,
    host: connection.host,
    port: connection.port,
    database: connection.database,
    username: connection.username,
    password: null,
    tlsMode: connection.tls_mode,
    caCertificate: connection.ca_certificate,
    clientCertificate: connection.client_certificate ?? "",
    clientKey: null,
    sshHost: connection.ssh_host ?? "",
    sshPort: connection.ssh_port ?? 22,
    sshUsername: connection.ssh_username ?? "",
    sshHostKey: connection.ssh_host_key ?? "",
    sshKey: null,
    sshKeyPassphrase: "",
    defaultAccess: connection.default_access,
    maxConnections: connection.max_connections,
    statementTimeoutSeconds: connection.statement_timeout_seconds,
    rowLimit: connection.row_limit,
    byteLimitMegabytes: connection.byte_limit_megabytes,
    timeZone: connection.time_zone,
    firstWeekday: connection.first_weekday ?? "monday",
    exposeUserIdentity: connection.expose_user_identity,
    identityKey: (connection.identity_key_id ?? "") === "" ? "" : null,
    identityKeyId: connection.identity_key_id ?? "",
    forbidStoredResults: connection.forbid_stored_results ?? false,
    forbidPublicLinks: connection.forbid_public_links ?? false,
    forbidValueSuggestions: connection.forbid_value_suggestions ?? false,
    allowSqlHelp: connection.allow_sql_help ?? false,
    allowServerPrograms: connection.allow_server_programs ?? false,
  };
}

/** The field that each error of the server is about. */
export const connectionErrorFields: Readonly<Record<string, string>> = {
  invalid_name: "name",
  invalid_port: "port",
  invalid_database: "database",
  invalid_username: "username",
  invalid_password: "password",
  password_required: "password",
  password_unreadable: "password",
  invalid_ca_certificate: "caCertificate",
  invalid_identity_key: "signUserIdentity",
  identity_key_required: "signUserIdentity",
  identity_key_unreadable: "signUserIdentity",
  invalid_client_certificate: "clientCertificate",
  invalid_client_key: "clientKey",
  client_key_required: "clientKey",
  client_key_unreadable: "clientKey",
  invalid_ssh_port: "sshPort",
  invalid_ssh_username: "sshUsername",
  invalid_ssh_host_key: "sshHostKey",
  ssh_host_key_required: "sshHostKey",
  invalid_ssh_key: "sshKey",
  ssh_key_required: "sshKey",
  ssh_key_unreadable: "sshKey",
  invalid_ssh_key_passphrase: "sshKeyPassphrase",
  invalid_max_connections: "maxConnections",
  invalid_statement_timeout_seconds: "statementTimeoutSeconds",
  invalid_row_limit: "rowLimit",
  invalid_byte_limit_megabytes: "byteLimitMegabytes",
  invalid_time_zone: "timeZone",
  invalid_first_weekday: "firstWeekday",
};
