/* What the API sends and accepts. docs/api.md describes it. */
import type { SentDefinition } from "../builder/definition";
import type { ParameterType } from "../sql/parameters";
import type { Role } from "../shell/navigation";

export type AccessLevel = "none" | "view" | "explore" | "sql";
export type TlsMode = "verify-full" | "verify-ca" | "require" | "disable";

export interface Account {
  id: string;
  email: string;
  name: string;
  role: Role;
}

/** For administrators only. */
export interface UserAccount extends Account {
  active: boolean;
  /** False until the person has chosen one with a link. */
  has_password: boolean;
  /** null if none is recorded, which does not mean that there was none: see docs/api.md. */
  last_sign_in_at: string | null;
  /** Whether they can sign in through an identity provider with the current settings. */
  has_identity: boolean;
  /** Names to show, also of providers that the settings do not let in any more. */
  connected_providers: readonly string[];
  /** Whether the next sign-in through a provider that has their email may connect itself. */
  connect_by_email: boolean;
  /** Whether allowing that would do anything. */
  can_allow_email: boolean;
}

export interface SignInProvider {
  /** oidc, google or microsoft. */
  id: string;
  name: string;
}

/** What everyone may know before they sign in. */
export interface SignInMethods {
  password: boolean;
  providers: readonly SignInProvider[];
}

/** With whom someone signs in at a provider. */
export interface Identity {
  id: string;
  /** Only to show it. null if the provider is not configured any more. */
  provider: string | null;
  issuer: string;
  created_at: string;
  last_used_at: string | null;
}

export interface OwnSignIn extends SignInMethods {
  /** `can_connect` is false once everything that the provider has is connected. */
  providers: readonly (SignInProvider & { can_connect: boolean })[];
  has_password: boolean;
  identities: readonly Identity[];
}

/** For administrators only. The settings are environment variables of the server. */
export interface SignInSettings {
  password: boolean;
  providers: readonly (SignInProvider & {
    redirect_url: string;
    /** `value` is null for a secret. */
    settings: readonly { variable: string; value: string | null }[];
  })[];
}

/** Shown once. With the token, a person chooses a password. */
export interface PasswordLink {
  token: string;
  expires_at: string;
}

/** What a user may do with a connection, and why. */
export interface UserConnection extends Named {
  default_access: AccessLevel;
  /** null if the default applies. */
  grant: AccessLevel | null;
  access: AccessLevel;
}

export interface OwnSession {
  id: string;
  created_at: string;
  last_seen_at: string;
  /** The one of this browser. */
  current: boolean;
}

export interface Named {
  id: string;
  name: string;
}

/** What everyone who may use a connection sees. */
export interface ConnectionSummary extends Named {
  access: AccessLevel;
}

/** What an administrator chooses. */
export interface ConnectionSettings {
  host: string;
  port: number;
  database: string;
  username: string;
  tls_mode: TlsMode;
  ca_certificate: string;
  max_connections: number;
  statement_timeout_seconds: number;
  row_limit: number;
  byte_limit_megabytes: number;
  time_zone: string;
  default_access: AccessLevel;
  expose_user_identity: boolean;
}

export interface ConnectionInput extends ConnectionSettings {
  name: string;
  /** null keeps the stored one, and an empty text removes it. */
  password: string | null;
}

/** For administrators only. */
export interface ConnectionDetails extends ConnectionSummary, ConnectionSettings {
  has_password: boolean;
}

/** Which of the two the server sent depends on the role it knew, not on the one that this page knows. */
export const hasDetails = (connection: ConnectionSummary): connection is ConnectionDetails => "has_password" in connection;

export interface Grant {
  user_id: string;
  name: string;
  email: string;
  role: Role;
  access: AccessLevel;
}

export interface Parameter {
  name: string;
  label: string;
  type: ParameterType;
  default_value: string | null;
  required: boolean;
}

export type VisualizationType = "table" | "line" | "area" | "bar" | "pie" | "scatter";

export interface Visualization {
  type: VisualizationType;
  x_column: string | null;
  group_column: string | null;
  stacked: boolean;
  show_legend: boolean;
  show_labels: boolean;
  series: readonly { column: string; label: string; color: number | null }[];
}

/** Written in SQL, or built visually. */
export type QuestionKind = "sql" | "builder";

export interface QuestionSummary extends Named {
  connection: Named;
  access: AccessLevel;
  description: string;
  kind: QuestionKind;
  visualization_type: VisualizationType;
  created_by: Named;
  updated_at: string;
}

export interface Question extends Named {
  connection: Named;
  access: AccessLevel;
  description: string;
  kind: QuestionKind;
  /** Of a question that was written. Absent for people who may not see it. */
  sql?: string;
  /** Of a question that was built. Absent for people who may not see it. */
  definition?: SentDefinition;
  parameters: readonly Parameter[];
  visualization: Visualization;
  version: number;
  created_by: Named;
  updated_at: string;
}

export interface QuestionInput {
  connection_id: string;
  name: string;
  description: string;
  kind: QuestionKind;
  sql?: string;
  definition?: SentDefinition;
  parameters: readonly Parameter[];
  visualization: Visualization;
  /** The one that was edited. A new question has none. */
  version?: number;
}

export interface DashboardSummary extends Named {
  description: string;
  refresh_seconds: number | null;
  version: number;
  created_by: Named;
  updated_at: string;
}

/** On a grid of 12 columns. */
export interface Place {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface Card extends Place {
  id: string;
  kind: "question" | "text";
  /** Unless it is ready, the card has only its kind and its place. */
  status: "ready" | "no_access" | "question_deleted";
  title?: string;
  body?: string;
  question?: Question;
}

export interface Dashboard extends DashboardSummary {
  cards: readonly Card[];
}

export type CardInput = Place &
  (
    | { id: string; title?: string; body?: string }
    | { kind: "question"; question_id: string; title: string }
    | { kind: "text"; body: string; title: string }
  );

export interface DashboardInput {
  name: string;
  description: string;
  refresh_seconds: number | null;
  cards: readonly CardInput[];
  version?: number;
}

export type ExecutionStatus = "running" | "succeeded" | "failed" | "canceled" | "timed_out" | "interrupted";

/** What the current access of the user does not allow is null. */
export interface HistoryEntry {
  id: string;
  /** Who ran it. */
  user: Named;
  status: ExecutionStatus;
  sqlstate: string | null;
  started_at: string;
  duration_ms: number | null;
  row_count: number | null;
  kind: QuestionKind | null;
  connection: Named | null;
  question: Named | null;
  sql: string | null;
  /** Whether `sql` is only the beginning, which only happens in the list of running queries. */
  sql_cut: boolean;
}

/** Something that a person did, for administrators only. Names are as they were at that time. */
export interface AuditEvent {
  id: string;
  occurred_at: string;
  /** See activity/audit.ts. */
  action: string;
  /** null if nobody was signed in. */
  actor: Named | null;
  /** null if it is the actor, or if there is none. */
  target: (Named & { kind: string }) | null;
  /** The one that is involved, if it is not the target. */
  connection: Named | null;
  /** The values are null, except for those that decide what someone may do. */
  changes: readonly { field: string; old: string | null; new: string | null }[];
  ip_address: string | null;
}
