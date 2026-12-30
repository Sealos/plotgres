import type { AccessLevel, AuditEvent, ExcessKind } from "../api/types";
import { accessNames } from "../connections/access";
import { excessWords } from "../connections/rights";
import { type Role, roleNames } from "../shell/navigation";
import { scopeName } from "../tokens/types";

/** The groups of events that the server can filter by. */
export const eventKinds = [
  { value: "sign_in", label: "Signing in and out" },
  { value: "user", label: "Users and passwords" },
  { value: "access", label: "Access" },
  { value: "look", label: "Viewing as someone else" },
  { value: "schedule", label: "Schedules" },
  { value: "alert", label: "Alerts" },
  { value: "report", label: "Reports" },
  { value: "connection", label: "Connections" },
  { value: "slack", label: "Slack" },
  { value: "sql_help", label: "AI SQL assistant" },
  { value: "webhook", label: "Teams and webhooks" },
  { value: "sharing", label: "Public links" },
  { value: "api", label: "API and access tokens" },
  { value: "export", label: "Exports" },
  { value: "library", label: "Library" },
  { value: "list", label: "Lookup tables" },
  { value: "deletion", label: "Deletions" },
];

/** What happened. `target` is undefined if someone did it to themselves. */
const sentences: Record<string, (target: string | undefined, connection: string | undefined) => string> = {
  signed_in: () => "Signed in",
  sign_in_failed: (target) =>
    target === undefined ? "Failed sign-in with an unknown email" : `Failed sign-in as ${target}`,
  account_started: () => "Got an account by signing in through a provider",
  identity_added: () => "Connected their account to a provider",
  identity_removed: (target) =>
    target === undefined ? "Disconnected their account from a provider" : `Disconnected ${target} from a provider`,
  second_factor_asked: (target) =>
    `Someone entered the right password of ${target ?? ""}, and was asked for a code of their two-factor authentication`,
  signed_out: () => "Signed out",
  sessions_ended: (target) => (target === undefined ? "Ended their own sessions" : `Ended the sessions of ${target}`),
  look_started: (target) => `Started to see Plotgres as ${target ?? ""}`,
  look_ended: (target) => `Stopped seeing Plotgres as ${target ?? ""}`,
  setup_completed: () => "Completed the setup",
  user_created: (target) => `Added the user ${target ?? ""}`,
  user_changed: (target) => (target === undefined ? "Changed their own account" : `Changed the user ${target}`),
  password_changed: () => "Changed their own password",
  password_set: (target) => `Set a password for ${target ?? ""}`,
  password_link_created: (target) => `Created a password link for ${target ?? ""}`,
  password_reset: (target) => `Removed the password of ${target ?? ""}, for a new one`,
  password_email_requested: (target) => `Asked for an email with a password link to ${target ?? ""}`,
  invitation_requested: (target) => `Asked for an email that tells ${target ?? ""} how to sign in`,
  password_forgotten: (target) => `Someone asked for a new password for ${target ?? ""}`,
  password_chosen: () => "Chose a password with a link",
  second_factor_added: () => "Set up two-factor authentication",
  second_factor_removed: () => "Turned off their two-factor authentication",
  second_factor_reset: (target) => `Reset the two-factor authentication of ${target ?? ""}`,
  recovery_code_used: () => "Signed in with a recovery code, or used one to change their two-factor authentication",
  sign_in_settings_changed: () => "Changed whether everyone needs two-factor authentication",
  access_granted: (target, connection) => `Set the access of ${target ?? ""} to ${connection ?? ""}`,
  access_removed: (target, connection) =>
    `Set the access of ${target ?? ""} to ${connection ?? ""} back to the default`,
  group_mapping_created: (target) => `Added the group ${target ?? ""} of a sign-in provider`,
  group_mapping_changed: (target, connection) =>
    connection === undefined
      ? `Changed the role that the group ${target ?? ""} gives`
      : `Changed the access that the group ${target ?? ""} gives to ${connection}`,
  group_mapping_deleted: (target) => `Removed the group ${target ?? ""} of a sign-in provider`,
  group_settings_changed: () => "Changed after how long people with something from a group sign in again",
  group_joined: () => "Got what a group gives, by signing in",
  group_left: (target) => (target === undefined ? "Lost what a group gave" : `${target} lost what a group gave`),
  group_role_changed: (target) =>
    target === undefined
      ? "Got another role because of their groups"
      : `${target} got another role because of their groups`,
  group_role_kept: (target) =>
    target === undefined
      ? "Kept a role that no group gives any more"
      : `${target} kept a role that no group gives any more`,
  group_account_ended: (target) =>
    target === undefined
      ? "Lost their account, because they are in no group any more"
      : `${target} was deactivated, because no group gives them an account any more`,
  group_account_returned: (target) =>
    target === undefined ? "Got their account back with a group" : `${target} got their account back with a group`,
  people_group_created: (target) => `Created the group ${target ?? ""}`,
  people_group_renamed: (target) => `Renamed the group ${target ?? ""}`,
  people_group_deleted: (target) => `Deleted the group ${target ?? ""}`,
  people_group_access_changed: (target, connection) =>
    `Changed the access that the group ${target ?? ""} gives to ${connection ?? ""}`,
  people_group_member_added: (target) => `Added ${target ?? "themselves"} to a group`,
  people_group_member_removed: (target) => `Took ${target ?? "themselves"} out of a group`,
  schedule_created: (target, connection) =>
    `Scheduled ${target ?? ""} on ${connection ?? ""}, so its results are stored`,
  schedule_changed: (target) => `Changed the schedule of ${target ?? ""}`,
  schedule_deleted: (target) => `Removed the schedule of ${target ?? ""} and its stored result`,
  schedule_paused: (target) => `Paused the schedule of ${target ?? ""}`,
  schedule_reassigned: (target) => `Gave the schedule of ${target ?? ""} to someone else`,
  schedule_resumed: (target) => `Started the paused schedule of ${target ?? ""} again`,
  alert_created: (target, connection) => `Created the alert ${target ?? ""} on ${connection ?? ""}`,
  alert_changed: (target) => `Changed the alert ${target ?? ""}`,
  alert_deleted: (target) => `Deleted the alert ${target ?? ""}`,
  alert_muted: (target) => `Muted the alert ${target ?? ""}`,
  alert_unmuted: (target) => `Ended the mute of the alert ${target ?? ""}`,
  alert_paused: (target) => `Paused the alert ${target ?? ""}`,
  alert_resumed: (target) => `Started the paused alert ${target ?? ""} again`,
  report_created: (target) => `Created the report ${target ?? ""}`,
  report_changed: (target) => `Changed the report ${target ?? ""}`,
  report_deleted: (target) => `Deleted the report ${target ?? ""}`,
  report_paused: (target) => `Paused the report ${target ?? ""}`,
  report_resumed: (target) => `Started the paused report ${target ?? ""} again`,
  report_tested: (target) => `Asked for a test of a report of ${target ?? ""}`,
  connection_created: (target) => `Added the connection ${target ?? ""}`,
  connection_changed: (target) => `Changed the connection ${target ?? ""}`,
  connection_deleted: (target) => `Deleted the connection ${target ?? ""}`,
  slack_connected: () => "Connected Slack",
  slack_changed: () => "Changed the settings for Slack",
  slack_disconnected: () => "Disconnected Slack",
  sql_help_connected: () => "Turned on the AI SQL assistant",
  sql_help_changed: () => "Changed the settings of the AI SQL assistant",
  sql_help_disconnected: () => "Turned off the AI SQL assistant",
  webhook_created: (target) => `Added the address ${target ?? ""} for messages`,
  webhook_changed: (target) => `Changed the address ${target ?? ""} for messages`,
  webhook_deleted: (target) => `Removed the address ${target ?? ""} for messages`,
  public_links_changed: () => "Changed the settings for public links",
  share_link_created: (target) => `Created a public link to ${target ?? ""}`,
  share_link_revoked: (target) => `Revoked a public link to ${target ?? ""}`,
  public_dashboard_changed: (target) => `Changed ${target ?? ""}, which has a public link`,
  public_event_changed: (target) => `Changed or deleted the event ${target ?? ""}, which visitors can see`,
  event_address_created: (target) => `Created the address ${target ?? ""}, to which programs send events`,
  event_address_replaced: (target) => `Gave the address ${target ?? ""} for events a new secret`,
  event_address_withdrawn: (target) => `Revoked the address ${target ?? ""} for events`,
  embedding_changed: () => "Changed whether other sites can show dashboards with signed tokens",
  embed_key_created: () => "Created a key for another site",
  embed_key_deleted: () => "Deleted a key of another site",
  embed_saved: (target) => `Let other sites show ${target ?? ""} with signed tokens`,
  embed_removed: (target) => `Stopped other sites from showing ${target ?? ""}`,
  embedded_dashboard_changed: (target) => `Changed ${target ?? ""}, which other sites can show`,
  api_settings_changed: () => "Changed the settings for the API",
  token_created: (target) => `Created the access token ${target ?? ""}`,
  token_revoked: (target) => `Revoked the access token ${target ?? ""}`,
  result_exported: (target, connection) =>
    connection === undefined
      ? `Started an export of a query on ${target ?? ""}`
      : `Started an export of ${target ?? ""} from ${connection}`,
  list_created: (target, connection) => `Pasted the lookup table ${target ?? ""} for ${connection ?? ""}`,
  list_replaced: (target, connection) => `Replaced the lookup table ${target ?? ""} on ${connection ?? ""}`,
  list_shared: (target, connection) => `Shared the lookup table ${target ?? ""} on ${connection ?? ""} with the team`,
  list_deleted: (target, connection) => `Deleted the lookup table ${target ?? ""} on ${connection ?? ""}`,
  question_deleted: (target, connection) => `Deleted the question ${target ?? ""} on ${connection ?? ""}`,
  dashboard_deleted: (target) => `Deleted the dashboard ${target ?? ""}`,
  question_archived: (target) => `Moved the question ${target ?? ""} to the archive`,
  question_restored: (target) => `Restored the question ${target ?? ""}`,
  dashboard_archived: (target) => `Moved the dashboard ${target ?? ""} to the archive`,
  dashboard_restored: (target) => `Restored the dashboard ${target ?? ""}`,
  library_shared: (target) => `Shared ${target ?? ""}, which was private`,
  library_made_private: (target) => `Moved ${target ?? ""} to their personal folder`,
  library_transferred: (target) => `Gave ${target ?? ""} to another owner`,
  files_applied: () => "Applied files",
  library_imported: () => "Imported questions and dashboards from another product",
  folder_deleted: (target) => `Deleted the folder ${target ?? ""}`,
  tag_renamed: () => "Renamed a tag",
};

export function describeEvent({ action, target, connection, changes }: AuditEvent): string {
  if (action === "sign_in_failed" && target === null && changes.some(({ field }) => field === "provider")) {
    return "Refused someone who came from a provider";
  }
  if (action === "sign_in_failed" && target !== null && changes.some(({ field }) => field === "second_factor")) {
    return `Failed sign-in as ${target.name}, with the right password but no valid code`;
  }
  const sentence = sentences[action];
  // Another instance can already have a newer version, with events that this page does not know.
  return sentence === undefined ? action.replaceAll("_", " ") : sentence(target?.name, connection?.name);
}

/** The names of the fields in the forms where they are changed. */
const fieldNames: Record<string, string> = {
  active: "Active",
  second_factor: "Two-factor authentication",
  second_factor_required: "Two-factor authentication for everyone with a password",
  access: "Access",
  default_access: "Default access",
  username: "Database user",
  tls_mode: "TLS mode",
  ca_certificate: "CA certificate",
  client_certificate: "Client certificate",
  client_key: "Key of the client certificate",
  ssh_host: "SSH host",
  ssh_port: "SSH port",
  ssh_username: "SSH user",
  ssh_host_key: "Public key of the SSH server",
  ssh_key: "SSH key",
  statement_timeout_seconds: "Query time limit",
  byte_limit_megabytes: "Size limit",
  connect_by_email: "Connecting to a provider by email",
  first_weekday: "First day of the week",
  expose_user_identity: "Telling the database who runs a query",
  identity_key: "Key for checking who runs a query",
  forbid_stored_results: "Not storing results",
  forbid_public_links: "Never in public links and other sites",
  forbid_value_suggestions: "Not suggesting values of the data",
  public_links: "Public links",
  embed_origins: "Sites that may show dashboards",
  signed_embedding: "Allowed",
  embed_key: "Key",
  embed_key_id: "Identifier",
  embed: "Identifier",
  signed_filters: "Signed filters",
  share_link: "Link",
  share_link_maker: "Made by",
  share_card: "Only the card",
  share_lists: "Lists of the filters",
  share_events: "Events",
  event_address: "By a program, through the address",
  events_deleted: "Its events were deleted",
  group_session_hours: "Hours until they sign in again",
  api_tokens: "Access tokens",
  token_max_days: "Maximum lifetime of a token in days",
  token_sign_in_days: "Days without a sign-in until tokens pause",
  mcp: "MCP server",
  application_hosts: "Applications that people connect by signing in",
  application: "Application of",
  scopes: "Used for",
  expires_at: "End",
  allow_sql_help: "AI SQL assistant may send its schema",
  hidden_rights: "Hidden warnings about the database user",
  allow_server_programs: "Allowing a user that can control the database server",
  include_files: "CSV files",
  slack_method: "Connected with",
  slack_default_channel: "Default channel",
  slack_channels: "Channels that may be used",
  slack_secret: "Token or address of the webhook",
  sql_help_provider: "Provider",
  sql_help_address: "Address",
  sql_help_model: "Model",
  sql_help_key: "Key",
  webhook_channel: "Channel",
  webhook_address: "Address",
  webhook_secret: "Signing secret",
};

/** Why somebody did not see Plotgres as somebody else any more. */
const lookEnds: Record<string, string> = {
  ended: "stopped by hand",
  signed_out: "one of them signed out",
  time: "the time was over",
  access: "one of them got another role or was deactivated",
};

const nameOfField = (field: string) => {
  const words = field.replaceAll("_", " ");
  return fieldNames[field] ?? words.charAt(0).toUpperCase() + words.slice(1);
};

function nameOfValue(field: string, value: string): string {
  if (field === "application_hosts" && value === "") {
    return "none";
  }
  if (field === "recipients" || field === "embed_origins") {
    return value === "" ? "nobody" : value;
  }
  if (field === "identity_key") {
    return value === "" ? "none" : value;
  }
  if (
    [
      "product",
      "address",
      "questions_created",
      "questions_updated",
      "source",
      "items_created",
      "items_updated",
      "items_archived",
      "dashboards_created",
      "dashboards_updated",
      "group",
      "provider",
      "group_session_hours",
      "owner",
      "tag",
      "dashboard",
      "question",
      "list",
      "slack_default_channel",
      "slack_channels",
      "sql_help_provider",
      "sql_help_address",
      "sql_help_model",
      "share_link",
      "share_link_maker",
      "share_card",
      "share_events",
      "event_address",
      "expires_at",
      "application",
      "application_hosts",
      "embed_key",
      "embed_key_id",
      "embed",
      "signed_filters",
    ].includes(field)
  ) {
    return value; // A name, whatever it is.
  }
  if (field === "scopes") {
    return value.split(", ").map(scopeName).join(", ");
  }
  if (field === "hidden_rights") {
    return value === ""
      ? "none"
      : value
          .split(", ")
          .map((kind) => (Object.hasOwn(excessWords, kind) ? excessWords[kind as ExcessKind].short : kind))
          .join(", ");
  }
  if (field === "webhook_channel") {
    return value === "teams" ? "Microsoft Teams" : "a webhook";
  }
  if (field === "slack_method") {
    return value === "webhook" ? "a webhook" : "a bot token";
  }
  if (
    [
      "active",
      "connect_by_email",
      "allow_server_programs",
      "allow_sql_help",
      "forbid_public_links",
      "forbid_value_suggestions",
      "public_links",
      "signed_embedding",
      "share_lists",
      "api_tokens",
      "mcp",
    ].includes(field)
  ) {
    return value === "true" ? "yes" : "no";
  }
  if (field === "reason") {
    return lookEnds[value] ?? value;
  }
  // Values of a newer version stay as they are.
  const names: Record<string, string> =
    field === "role" ? (roleNames satisfies Record<Role, string>) : (accessNames satisfies Record<AccessLevel, string>);
  return names[value] ?? value;
}

/** Such as "Role: from Viewer to Editor", or only "Host" if the values are not recorded. */
export function describeChange({ field, old, new: current }: AuditEvent["changes"][number]): string {
  const name = nameOfField(field);
  if (old === null && current === null) {
    return name;
  }
  if (old === null || current === null) {
    // The level of a grant that did not exist before, or that is gone.
    return old === null ? `${name}: ${nameOfValue(field, current ?? "")}` : `${name}: was ${nameOfValue(field, old)}`;
  }
  return `${name}: from ${nameOfValue(field, old)} to ${nameOfValue(field, current)}`;
}

/** The server reads years with four digits. */
const firstTime = "0001-01-01T00:00:00.000Z";
const lastTime = "9999-12-31T23:59:59.999Z";

/**
 * The start of a day where the person is, as the server reads it. `days` later if given.
 * What the server cannot read becomes the first or the last time that it can.
 */
export function startOfDay(day: string, days = 0): string | undefined {
  const [year = NaN, month = NaN, date = NaN] = day.split("-").map(Number);
  const start = new Date(2000, 0);
  start.setFullYear(year, month - 1, date + days); // The constructor takes the year 26 for 1926.
  if (Number.isNaN(start.getTime())) {
    return undefined;
  }
  if (start.getTime() < Date.parse(firstTime)) {
    return firstTime;
  }
  return start.getTime() > Date.parse(lastTime) ? lastTime : start.toISOString();
}
