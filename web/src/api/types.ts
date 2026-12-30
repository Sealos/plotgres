/* What the API sends and accepts. docs/api.md describes it. */
import type { Combine } from "../charts/decimal";
import type { DateStyle, NumberStyle } from "../charts/format";
import type { VisualizationType } from "../charts/kinds";
import type { Choices } from "../sql/choices";
import type { ParameterType } from "../sql/parameters";
import type { Role } from "../shell/navigation";
import type { Theme } from "../theme/themes";
import type { SentDefinition } from "./definition";

export type AccessLevel = "none" | "view" | "explore" | "sql";
export type TlsMode = "verify-full" | "verify-ca" | "require" | "disable";

export interface Account {
  id: string;
  email: string;
  name: string;
  role: Role;
  /** Only people themselves get to know their own. */
  theme?: ChosenTheme;
  /** There while an administrator sees Plotgres as this person. The role is then that of a viewer: nobody can change anything. */
  look?: Look;
  /** There only if schedules do not run by themselves: something outside starts them, or nobody does. */
  due_work?: DueWorkState["mode"];
}

/** Whether what is due gets done, for administrators. */
export interface DueWorkState {
  mode: "route" | "off";
  called_at: string | null;
  waiting_since: string | null;
}

/** How an administrator sees Plotgres as somebody else. */
export interface Look {
  id: string;
  /** Who looks. */
  by: Named;
  /** The role that the person has. */
  role: Role;
  /** When it ends by itself, in the time of performance.now(). */
  endsAt: number;
}

/** A theme that a person made, see theme/themes.ts. */
export interface OwnTheme extends Theme {
  id: string;
}

/** One of `readyThemes`, or one of their own. */
export type ChosenTheme = { ready: string; own?: undefined } | { ready?: undefined; own: OwnTheme };

export interface OwnThemes {
  chosen: ChosenTheme;
  themes: readonly OwnTheme[];
  /** How many a person can have. */
  most: number;
}

/** For administrators only. */
export interface UserAccount extends Account {
  active: boolean;
  has_second_factor?: boolean;
  /** False until the person has chosen one with a link. */
  has_password: boolean;
  /** null if none is recorded, which does not mean that there was none. */
  last_sign_in_at: string | null;
  /** Whether they can sign in through an identity provider with the current settings. */
  has_identity: boolean;
  /** Names to show, also of providers that the settings do not let in any more. */
  connected_providers: readonly string[];
  /** Whether the next sign-in through a provider that has their email may connect itself. */
  connect_by_email: boolean;
  /** Whether allowing that would do anything. */
  can_allow_email: boolean;
  /** The groups that give the role. Servers before 0.3 have none of these four. */
  role_groups?: readonly ProviderGroup[];
  /** The role that was given by hand, while something else decides. null if it is the one that they have. */
  role_by_hand?: Role | null;
  /** Why the role stays although no group gives it any more: `last_administrator`, or the provider that has to confirm it. */
  role_held?: string | null;
  /** Whether that provider cannot confirm it any more, because its groups are not read or it changed, so that no sign-in there ends it. */
  role_held_for_good?: boolean;
  /** Set if they have an account only because of a group: active, or ended when they left the last one. */
  group_account?: "active" | "ended" | null;
}

/** A group at a sign-in provider. Its name is text of the provider. */
export interface ProviderGroup {
  /** The identifier of the provider, such as oidc. */
  provider: string;
  group: string;
}

/** A group of either kind. */
export interface AnyGroup {
  /** null if it was made in Plotgres. */
  provider: string | null;
  group: string;
}

/** What a group gives on a connection. */
export interface GroupGrant extends AnyGroup {
  id: string;
  access: AccessLevel;
}

export type GroupProblem = "unreadable" | "too_many" | "not_sent" | "not_answered" | "outdated";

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
  /** When the provider last said in which groups they are, and how many it named. null if it never did, or if it was asked only about some. */
  groups_read_at?: string | null;
  group_count?: number | null;
  /** Why they could not be read at the last sign-in. */
  groups_problem?: string | null;
  /** Whether a sign-in with a password ended what the groups gave, and signing in here can bring it back. */
  groups_ended_by_password?: boolean;
}

export interface OwnSignIn extends SignInMethods {
  /** `can_connect` is false once everything that the provider has is connected. */
  providers: readonly (SignInProvider & { can_connect: boolean })[];
  has_password: boolean;
  identities: readonly Identity[];
  /** `since` is null without one. */
  second_factor?: { since: string | null; recovery_codes: number; required: boolean };
}

/** What brings a new secret into an authenticator app. With the ticket and a code of the app, the server stores it. */
export interface SecondFactorSetup {
  secret: string;
  address: string;
  ticket: string;
}

/** For administrators only. The settings are environment variables of the server. */
export interface SignInSettings {
  password: boolean;
  providers: readonly (SignInProvider & {
    redirect_url: string;
    /** What Plotgres is called at a provider with SAML, and where it describes itself. */
    entity_id?: string;
    metadata_url?: string;
    /** Why nobody can sign in with it at the moment. */
    problem?: string;
    /** `value` is null for a secret. */
    settings: readonly { variable: string; value: string | null }[];
  })[];
  /** Whether everyone with a password needs one. */
  second_factor_required?: boolean;
  second_factor_set_by_environment?: boolean;
}

/** Shown once. With the token, a person chooses a password. */
export interface PasswordLink {
  token: string;
  expires_at: string;
}

/** How the server sends email. It has no password here. */
export interface EmailSettings {
  host: string;
  port: number;
  tls: "starttls" | "tls" | "disable";
  /** Empty if the server needs none. */
  username: string;
  from: string;
  /** Empty if every domain is allowed. */
  allowed_domains: readonly string[];
}

/** Where messages to Slack go. The token or the address of the webhook is never here. */
export interface SlackSettings {
  /** An administrator can only change what was set in the app. */
  source: "environment" | "app";
  method: "webhook" | "bot_token";
  /** Empty for a webhook, whose channel only Slack knows. */
  default_channel: string;
  /** Includes the default one. */
  channels: readonly string[];
}

/** A message to a person or a channel, which can still be waiting. */
export interface Delivery {
  id: string;
  channel: string;
  kind: string;
  user: Named;
  recipient: string;
  status: "waiting" | "sent" | "failed" | "cancelled";
  attempts: number;
  created_at: string;
  /** null unless it is waiting, and also while it is being sent. */
  next_attempt_at: string | null;
  finished_at: string | null;
  /** Why the last attempt failed. */
  error: string | null;
}

/** What a user may do with a connection, and why. */
export interface UserConnection extends Named {
  default_access: AccessLevel;
  /** null if the default applies. */
  grant: AccessLevel | null;
  /** Those of the user that give something here. */
  groups?: readonly GroupGrant[];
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

/** Holds questions and dashboards, and other folders. */
export interface Folder extends Named {
  /** null only for the one at the top. */
  parent_id: string | null;
}

/** How the library organises something. */
export interface Filed {
  /** "personal" if only the owner and administrators can see it. */
  folder_id: string;
  owner: Named;
  /** In lower case, and sorted. */
  tags: readonly string[];
  /** Who changed it last. null if nobody knows. */
  updated_by?: Named | null;
  /** Whether a program did that, with an access token. */
  updated_with_token?: boolean;
  /** Whether this person marked it. Only in the lists. */
  favourite?: boolean;
}

/** What everyone who may use a connection sees. */
export interface ConnectionSummary extends Named {
  access: AccessLevel;
  /** Whether this person can get help with SQL on it. Absent if not. */
  sql_help?: boolean;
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
  /** With which day a week begins. Servers before 0.3.0 leave it out. */
  first_weekday?: FirstWeekday;
  expose_user_identity: boolean;
  /** Older servers do not know these two. They can still answer during an update. */
  forbid_stored_results?: boolean;
  /** Absent from servers that do not have it. */
  forbid_public_links?: boolean;
  forbid_value_suggestions?: boolean;
  allow_sql_help?: boolean;
  allow_server_programs?: boolean;
  client_certificate?: string;
  /** Empty without an SSH tunnel, as the others about it. */
  ssh_host?: string;
  ssh_port?: number;
  ssh_username?: string;
  ssh_host_key?: string;
}

export interface ConnectionInput extends ConnectionSettings {
  name: string;
  /** null keeps the stored one, and an empty text removes it. */
  password: string | null;
  /** Left out, it keeps the stored one. An empty text removes it. */
  identity_key?: string;
  /** Whether the page counts on a key. The server refuses it if there is none, because someone removed it since. */
  sign_user_identity?: boolean;
  /** null keeps the stored one. Without a certificate there is none. */
  client_key: string | null;
  /** null keeps the stored one. Without an SSH host there is none. */
  ssh_key: string | null;
  ssh_key_passphrase: string;
}

/** For administrators only. */
export type FirstWeekday = "monday" | "saturday" | "sunday";

export interface ConnectionDetails extends ConnectionSummary, ConnectionSettings {
  has_password: boolean;
  /** null without a client certificate. */
  client_certificate_expires_at?: string | null;
  ssh_host_key_fingerprint?: string;
  /** Names the key with which the database checks who runs a query. Empty without one. */
  identity_key_id?: string;
  /** Only in the answers to GET. */
  rights_check?: RightsCheck;
}

/** The sorts of rights that a database user for reading does not need, the worst first. docs/adr/0068-watching-database-users.md says what belongs to each. */
export type ExcessKind = "controls_server" | "changes_data" | "creates_objects" | "other";

/** What Plotgres found when it last looked at the rights of the user of a connection. */
export interface RightsCheck {
  /** null until the database answered once. */
  checked_at: string | null;
  /** Empty if the user can only read. The worst comes first. */
  excess: readonly { kind: ExcessKind; /** Whether an administrator wants no warning about it. */ hidden: boolean }[];
}

/** What makes a database check who runs a query. The key is on the page only until it is saved. */
export interface IdentitySetup {
  identity_key: string;
  identity_key_id: string;
  sql: string;
}

/** Which of the two the server sent depends on the role it knew, not on the one that this page knows. */
export const hasDetails = (connection: ConnectionSummary): connection is ConnectionDetails =>
  "has_password" in connection;

export interface Grant {
  user_id: string;
  name: string;
  email: string;
  role: Role;
  access: AccessLevel;
}

/** Who may use a connection beside its default: by hand, and through groups. */
export interface Grants {
  grants: readonly Grant[];
  groups?: readonly GroupGrant[];
  /** One for each person and group. */
  members?: readonly (Grant & AnyGroup & { id: string; active?: boolean })[];
}

export interface Parameter {
  name: string;
  label: string;
  type: ParameterType;
  default_value: string | null;
  /** Whether it can have several values. Its default is then in default_values. */
  multiple?: boolean;
  default_values?: readonly string[];
  /** The list from which people choose. */
  choices?: Choices | undefined;
  required: boolean;
}

export type { VisualizationType } from "../charts/kinds";

export interface Visualization {
  type: VisualizationType;
  x_column: string | null;
  group_column: string | null;
  /** The rings of a sunburst after the first two. */
  level_columns: readonly string[];
  compare_column: string | null;
  latitude_column: string | null;
  longitude_column: string | null;
  size_column: string | null;
  combine: Combine;
  stacked: boolean;
  show_legend: boolean;
  show_labels: boolean;
  show_totals: boolean;
  x_title: string;
  y_title: string;
  y_min: number | null;
  y_max: number | null;
  number_style: NumberStyle;
  decimals: number | null;
  number_prefix: string;
  number_suffix: string;
  date_style: DateStyle;
  series: readonly VisualizationSeries[];
  goals: readonly VisualizationGoal[];
  /** The parts of a gauge, between y_min and y_max. */
  ranges: readonly VisualizationRange[];
  right_title: string;
  right_number_style: NumberStyle;
  right_decimals: number | null;
  right_number_prefix: string;
  right_number_suffix: string;
  show_shading: boolean;
  /** Leaves out what happened on a chart over time. */
  hide_events: boolean;
  /** The settings of the table, which a question also has beside a chart. */
  columns: readonly TableColumn[];
}

export interface VisualizationSeries {
  column: string;
  label: string;
  color: number | null;
  /** The server always says these. */
  as_line?: boolean;
  right_axis?: boolean;
}

/** It has either a value or a column. */
export interface VisualizationGoal {
  label: string;
  value: number | null;
  column: string | null;
  right_axis: boolean;
}

/** It ends where the next one starts. */
export interface VisualizationRange {
  from: number;
  label: string;
  color: RuleColor;
}

/** How a table shows a column of the result. The order of these is that of the table. */
export interface TableColumn {
  column: string;
  /** What people read in place of the name, or empty. */
  label: string;
  hidden: boolean;
  /** In pixels. */
  width: number | null;
  number_style: NumberStyle;
  decimals: number | null;
  number_prefix: string;
  number_suffix: string;
  date_style: DateStyle;
  link: TableLink | null;
  colors: readonly TableRule[];
}

export interface TableLink {
  kind: "url" | "dashboard";
  /** With the names of columns in it, as in https://example.org/{{id}}. If it is empty, the value is the address. */
  url: string;
  /** null once the dashboard was deleted. */
  dashboard_id: string | null;
  /** There if the dashboard can be opened. */
  dashboard_name: string | null;
  filters: readonly TableLinkFilter[];
}

export interface TableLinkFilter {
  /** null once the filter was deleted. */
  filter_id: string | null;
  column: string;
  name?: string;
  type?: ParameterType;
}

export type RuleOperator =
  | "equals"
  | "not_equals"
  | "less"
  | "less_or_equal"
  | "greater"
  | "greater_or_equal"
  | "contains"
  | "is_empty";
export type RuleColor = "red" | "orange" | "green" | "blue" | "gray";

export interface TableRule {
  operator: RuleOperator;
  value: string;
  color: RuleColor;
}

/** Written in SQL, or built visually. */
/** What the first page of the questions or the dashboards says about the others. */
export interface Rest {
  /** Whether there are others. They are in the pages of /api/library/items. */
  more?: boolean;
  total?: number;
}

/** A value that things in the library have in common, and how many have it. */
export interface Facet extends Named {
  count: number;
}

/** By what the library can be narrowed, the most frequent first. */
export interface LibraryFacets {
  total: number;
  /** Without what is in the folders inside. They and the types have no names. */
  folders: readonly Facet[];
  tags: readonly Facet[];
  types: readonly Facet[];
  connections: readonly Facet[];
  authors: readonly Facet[];
}

export type QuestionKind = "sql" | "builder";

export interface QuestionSummary extends Named, Filed {
  connection: Named;
  access: AccessLevel;
  description: string;
  kind: QuestionKind;
  visualization_type: VisualizationType;
  created_by: Named;
  updated_at: string;
}

export interface Question extends Named, Filed {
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
  /** Whether it runs on a schedule, so that its last result is stored. */
  scheduled?: boolean;
}

export type Frequency = "interval" | "daily" | "weekly" | "monthly";

/** When something runs, with only the fields of its frequency. */
export interface ScheduleTimes {
  frequency: Frequency;
  interval_minutes?: number;
  /** Such as 07:00, in the time zone. */
  time?: string;
  /** From 1 for Monday to 7 for Sunday. */
  weekdays?: readonly number[];
  /** A shorter month has it on the last day. */
  month_day?: number;
  time_zone?: string;
}

export type RunStatus = "running" | "waiting" | "succeeded" | "failed" | "canceled" | "replaced";

export interface LastRun {
  id: string;
  status: RunStatus;
  /** Attempts that failed. */
  failures: number;
  scheduled_for: string;
  started_at: string;
  ended_at: string | null;
  /** null also for people who may not know why it failed. */
  error: string | null;
}

export interface ScheduleOwner extends Named {
  /** Its schedules stand still if not. */
  active: boolean;
}

export interface SchedulePause {
  at: string;
  /** Only an administrator ends the pause of one. In the archive, it ends when the question comes back. */
  by: "owner" | "administrator" | "plotgres" | "archive";
  reason: string;
}

/** The schedule of a question. Everything is null if it has none. */
export interface QuestionSchedule {
  schedule: ScheduleTimes | null;
  owner: ScheduleOwner | null;
  next_run_at: string | null;
  paused: SchedulePause | null;
  last_run: LastRun | null;
  result: { at: string; old: boolean; row_count: number } | null;
  /** Why it cannot have one, for those who could make it. */
  refusal: string | null;
}

/** For administrators only. */
export interface ScheduleState {
  id: string;
  title: string;
  /** What it is about. null for a kind that this version does not know. */
  subject: (Named & { kind: string }) | null;
  owner: ScheduleOwner;
  schedule: ScheduleTimes;
  next_run_at: string;
  paused: SchedulePause | null;
  last_run: LastRun | null;
}

export interface ScheduleRun extends LastRun, Pick<ScheduleState, "title" | "subject" | "owner"> {
  schedule_id: string;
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
  /** Only for a new question. Without it, the question goes to the top. */
  folder_id?: string;
  tags?: readonly string[];
  /** Those from which this person began. One that is gone since does not come back. */
  known_tags?: readonly string[];
  /** The one that was edited. A new question has none. */
  version?: number;
}

export interface DashboardSummary extends Named, Filed {
  description: string;
  refresh_seconds: number | null;
  /** Whether its charts leave out what happened. */
  hide_events?: boolean;
  version: number;
  created_by: Named;
  updated_at: string;
  /** Whether a card shows a question. */
  has_questions?: boolean;
}

/** An input for a whole dashboard. Its name is in the address of the page. */
export interface Filter {
  /** Absent for one that is not saved yet. */
  id?: string;
  name: string;
  label: string;
  type: ParameterType;
  default_value: string | null;
  multiple?: boolean;
  default_values?: readonly string[];
  /** The list from which people choose. */
  choices?: Choices | undefined;
}

/** Without those that act only on cards which the user cannot see. */
export interface DashboardFilter extends Filter {
  /** It also acts on such a card, so this user cannot change it. */
  locked: boolean;
}

/** Which filter gives a parameter of a card its value. */
export interface FilterMapping {
  parameter: string;
  filter: string;
}

/** On a grid of 12 columns. */
export interface Place {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** How a text is read. What was written before there was any formatting is plain. */
export type TextFormat = "markdown" | "plain";

/** What a click on a part of a card does. Without one, it offers the next steps of a question that was made without SQL. */
export type ClickKind = "steps" | "none" | "filter" | "dashboard" | "question" | "rows";

export interface CardClick {
  kind: ClickKind;
  /** Where it leads. Absent also once that was deleted. */
  dashboard_id?: string;
  question_id?: string;
  values?: readonly ClickValue[];
  /** There if the target can be opened, or is in the archive. */
  target_name?: string;
  /** Whether there is a target that this person cannot see. */
  hidden?: boolean;
  /** Whether the target is in the archive, where this person can see it. */
  archived?: boolean;
  /** Whether it does all that its author wanted. */
  works?: boolean;
}

/** Gives a filter or a parameter the value that a column of the result has in the part. */
export interface ClickValue {
  column: string;
  /** The name of a filter of the same dashboard. */
  filter?: string;
  /** Of a filter of another one. */
  filter_id?: string;
  parameter?: string;
  /** What a date stands for, if the question does not say it. */
  period?: "day" | "week" | "month" | "quarter" | "year";
  /** Those of the filter or the parameter, if they are there. */
  name?: string;
  type?: ParameterType;
  multiple?: boolean;
}

export interface Card extends Place {
  id: string;
  kind: "question" | "text";
  /** Unless it is ready, the card has only its kind and its place. */
  status: "ready" | "no_access" | "question_deleted" | "question_archived";
  title?: string;
  body?: string;
  /** Of a text. Without it, every character means only itself. */
  format?: TextFormat;
  /** null if the dashboard has no tabs. */
  tab_id?: string | null;
  question?: Question;
  /** There if the question is. */
  mappings?: readonly FilterMapping[];
  click?: CardClick;
}

export interface Dashboard extends DashboardSummary {
  filters: readonly DashboardFilter[];
  /** Pages with cards of their own, in their order. Without any, all cards are on one. */
  tabs?: readonly Named[];
  cards: readonly Card[];
  /** The names of administrators, for a person who has no access to a card. */
  ask?: readonly string[];
}

export type CardInput = Place & {
  /** The name of its tab in the same request. */
  tab?: string;
} & (
    | {
        id: string;
        title?: string;
        body?: string;
        format?: TextFormat;
        mappings?: readonly FilterMapping[];
        click?: CardClick;
      }
    | { kind: "question"; question_id: string; title: string; mappings?: readonly FilterMapping[]; click?: CardClick }
    | { kind: "text"; body: string; format: TextFormat; title: string }
  );

export interface DashboardInput {
  name: string;
  description: string;
  refresh_seconds: number | null;
  /** Whether its charts leave out what happened. */
  hide_events?: boolean;
  /** They stay as they are if this is absent. */
  filters?: readonly Filter[];
  /** The ids of those that this person saw. The others stay. */
  known_filters?: readonly string[];
  /** All of them. They stay as they are if this is absent. */
  tabs?: readonly { id?: string; name: string }[];
  cards: readonly CardInput[];
  /** Only for a new dashboard. */
  folder_id?: string;
  tags?: readonly string[];
  /** Those from which this person began. One that is gone since does not come back. */
  known_tags?: readonly string[];
  version?: number;
}

export type ExecutionStatus = "running" | "succeeded" | "failed" | "canceled" | "timed_out" | "interrupted";

/** What the current access of the user does not allow is null. */
export interface HistoryEntry {
  id: string;
  /** Who ran it. null if a service token did. */
  user: Named | null;
  /** As whom an administrator saw Plotgres when they ran it. */
  looked_as?: Named | null;
  /** The access token that ran it, if one did. */
  token?: Named | null;
  status: ExecutionStatus;
  sqlstate: string | null;
  started_at: string;
  duration_ms: number | null;
  row_count: number | null;
  kind: QuestionKind | null;
  connection: Named | null;
  question: Named | null;
  /** Also null if a visitor or a refresh ran it. Then it is the SQL of `question_version` of the question. */
  sql: string | null;
  question_version?: number | null;
  /** Whether `sql` is only the beginning, which only happens in the list of running queries. */
  sql_cut: boolean;
  /** Whether a schedule of the person ran it. */
  scheduled?: boolean;
  /** Whether a visitor ran it through a public link of the person. */
  public?: boolean;
  /** Whether that visitor came from another site, with a signed token and no public link. */
  embedded?: boolean;
  /** Whether it read the values of a list to choose from. */
  for_list?: boolean;
  /** Whether a dashboard ran it because it refreshes by itself. */
  refreshed?: boolean;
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
  /** The access token with which it was done, if there was one. */
  token?: Named | null;
}

/** Where a question is used, as far as the person may see it. */
export interface QuestionUsage {
  dashboards: readonly Named[];
  /** The filters whose list it gives. */
  filters: readonly { dashboard: Named; name: string }[];
  /** Those of the person, or all for an administrator. */
  alerts: readonly Named[];
  /** Those that read it, also through others. */
  questions: readonly Named[];
  /** The dashboards where a click opens it. */
  clicks: readonly Named[];
  /** Whether charts show its rows as events. */
  gives_events?: boolean;
}

/** What depends on a dashboard. */
export interface DashboardUsage {
  /** Those of the person, or all for an administrator. */
  reports: readonly Named[];
  /** The other dashboards where a click opens it. */
  clicks: readonly Named[];
  /** How many public links show it. Viewers are not told. */
  public_links: number;
  /** Whether other sites can show it with signed tokens. Viewers are not told. */
  embedded?: boolean;
  /** The events that people without an account see on it. Viewers are not told. */
  visitor_events?: readonly VisitorEvent[] | null;
}

/** An event that people without an account see. Its folder tells where a dashboard can go without losing it. */
export interface VisitorEvent extends Named {
  folder_id: string;
}
