# Domain model

<!--
title: Domain model of Plotgres: terms, tables and permissions
description: The terms that Plotgres uses, the tables in which it keeps its own data, and the rules that decide who may see and change what.
-->

This document defines Plotgres vocabulary, metadata schema and permission rules. Code, API and interface use the same words. [Words and writing](writing.md) has the names that people read, and how to change one.

## Vocabulary

| Term | Meaning |
|---|---|
| **User** | A person who signs in. Has one role: administrator, editor or viewer. |
| **Theme** | The colours that a user sees: a ready one, or one of their own, made of three colours. |
| **Password link** | A secret URL with which a user chooses a password. It works once and expires. An administrator hands it over, or Plotgres sends it. |
| **Provider** | A service outside of Plotgres that confirms who someone is, such as Google. |
| **Look** | An administrator who sees Plotgres as someone else, for a short time and without changing anything. It belongs to one session. |
| **Identity** | What a provider calls a user: its issuer and a subject. With it, the user signs in without a password. |
| **Group** | People who get the same. One that is **made in Plotgres** has the people that administrators put into it, and gives access levels on connections. One **at a provider** has the people that the provider names, and administrators, or the settings of the server, say what it gives: a role, and access levels. |
| **Delivery** | A message to a person, to a channel of Slack or Microsoft Teams, or to a webhook, which is sent in the background. It has an **owner**: the person who gets it, or whose work it reports. |
| **Connection** | A PostgreSQL database Plotgres can query, with its credentials and limits. |
| **Access level** | What a user may do with a connection: `none`, `view`, `explore` or `sql`. Each level includes the previous ones. |
| **Grant** | An access level given to one user on one connection, by an administrator. Overrides the connection's default level. What a group gives is no grant. |
| **Question** | A saved query on one connection, plus one visualization. Written in SQL or built visually. |
| **Formula** | A number in a built question that is made of others in the same row. |
| **Source** of a built question | The table that it starts from, or another question that it **reads** like a table. |
| **Pasted list** | Rows that someone pasted from a spreadsheet, which questions on one connection read like a table. The interface calls it a list. A **list of values** is something else: what people choose a parameter from. |
| **Parameter** | A typed, named input of a question. |
| **Visualization** | How a question's result is drawn. |
| **Cohort** | Everybody who came for the first time in the same month or week. A built question can show how many of them come back. |
| **Goal** | A line across a chart, with a number that is the same everywhere or comes from a column. |
| **Dashboard** | An arrangement of cards. |
| **Tab** | A part of a dashboard with cards of its own. Filters are for all of them. |
| **Version** | What a question or a dashboard was after somebody saved it. It can be compared and restored. |
| **Library** | All questions and dashboards, in folders. |
| **Folder** | Holds questions, dashboards and other folders of the team. It gives and takes no access. |
| **Personal folder** | What only its owner and administrators can see. Everyone who may create something has one. |
| **Owner** of a question or a dashboard | Who decides whether others see it. At first its author. |
| **Archive** | What was deleted and can be restored. Until then it counts as deleted. |
| **Event** | What happened on a day or at a moment, shown as a line on charts over time. Its folder decides who sees it, and on which charts. |
| **Event address** | Where a program sends events, with a secret. It is for one folder, and works as long as the person who made it may write there. |
| **Event question** | A question whose rows are events. |
| **Tag** | A word on questions and dashboards, across folders. |
| **Card** | A question or a text block placed on a dashboard. |
| **Filter** | A dashboard-wide input, mapped to parameters of its cards. |
| **Part** of a chart | What somebody can press: a bar, a point, a slice or a cell. It stands for rows of the result. |
| **Click** of a card | What pressing a part does: filter the dashboard, open another dashboard or a question with its values, show the rows behind it, or offer next steps. |
| **Next step** | A question that goes on from a part of the result of another one that was built. |
| **Public link** | A revocable secret URL that shows one dashboard, or one card of it, without signing in. |
| **Visitor** | Someone who opened a public link, or an embed. |
| **Embed** | A dashboard that another site shows to its visitors, each with the filter values that the site signed for them. |
| **Access token** | A secret with which a program uses the API. It belongs to a person, or is a **service token**, which belongs to the instance and is nobody. |
| **Scope** | Something that an access token may be used for. |
| **Source** of an import | An installation of Metabase or Redash from which something was imported, or the name of a set of [files](files.md). |
| **Managed** | Something that comes from files is managed by them: the next run makes it like its file again. |
| **Execution** | One run of a query. The history is a list of executions. |
| **Schedule** | When a job runs, and the user whose access it has: its **owner**. |
| **Job** | Work that Plotgres does on a schedule: it runs a question to store its result, checks an alert, or sends a report. |
| **Alert** | A condition for the result of a question, with a schedule, and whom to tell. |
| **Check** | One time that an alert compared a result with its condition. |
| **Report** | A dashboard with values for its filters, which is sent to people on a schedule. |
| **Scheduled run** | One time that a job ran, with all its attempts. |
| **Stored result** | The last result of a scheduled question, with the default values of its parameters. |
| **Audit event** | Something that a person did, such as signing in or changing a role. |
| **Metadata database** | The PostgreSQL database where Plotgres stores all of the above. |

## Relationships

```mermaid
erDiagram
    accTitle: How users, connections, questions, dashboards and share links relate
    USER ||--o{ SESSION : has
    USER ||--o| PASSWORD_LINK : "chooses a password with"
    USER ||--o{ IDENTITY : "signs in with"
    IDENTITY }o--o{ GROUP : "is in"
    GROUP }o--o{ CONNECTION : "gives access to"
    USER ||--o{ PASSWORD_RESET_LINK : "asks for"
    USER ||--o{ DELIVERY : "is told by"
    USER }o--o{ GROUP : "is in"
    USER ||--o{ GRANT : receives
    CONNECTION ||--o{ GRANT : restricts
    CONNECTION ||--o{ QUESTION : answers
    CONNECTION ||--o{ PASTED_LIST : has
    USER ||--o{ PASTED_LIST : owns
    QUESTION }o--o{ PASTED_LIST : "reads by name"
    QUESTION ||--o{ PARAMETER : declares
    QUESTION ||--|| VISUALIZATION : "drawn as"
    DASHBOARD ||--o{ CARD : contains
    DASHBOARD ||--o{ TAB : "is divided into"
    TAB |o--o{ CARD : has
    FOLDER |o--o{ FOLDER : contains
    FOLDER ||--o{ QUESTION : holds
    FOLDER ||--o{ DASHBOARD : holds
    FOLDER |o--o{ EVENT : holds
    FOLDER |o--o{ EVENT_ADDRESS : "gets events by"
    USER ||--o{ EVENT_ADDRESS : makes
    EVENT_ADDRESS |o--o{ EVENT : sent
    QUESTION ||--o{ EVENT_QUESTION : "gives events by"
    SHARE_LINK }o--o{ EVENT : shows
    EMBED }o--o{ EVENT : shows
    QUESTION |o--o{ CARD : "shown in"
    DASHBOARD ||--o{ FILTER : declares
    FILTER ||--o{ FILTER_MAPPING : feeds
    CARD ||--o{ FILTER_MAPPING : receives
    CARD ||--o{ CLICK_VALUE : "sets on a click"
    FILTER |o--o{ CLICK_VALUE : "is set by"
    DASHBOARD ||--o{ SHARE_LINK : "exposed by"
    DASHBOARD ||--o| EMBED : "shown in other sites by"
    EMBED ||--o{ EMBED_FILTER : "signs or opens"
    FILTER |o--o{ EMBED_FILTER : "is chosen in"
    CONNECTION ||--o{ EXECUTION : runs
    QUESTION ||--o{ ALERT : "is watched by"
    USER ||--o{ ALERT : owns
    ALERT ||--o{ ALERT_CHECK : "is checked in"
    DASHBOARD ||--o{ REPORT : "is sent by"
    USER ||--o{ REPORT : owns
    REPORT ||--o{ REPORT_RUN : "ran in"
```

## Metadata schema

All tables live in one schema of the metadata database, called `plotgres` unless [the configuration](configuration.md#the-schema) names another. Primary keys are `uuid`, except in the single row of `instance_settings`. Times are `timestamptz`. Every definition has a known shape, so it is stored in typed columns and child tables. The only JSON columns have the [earlier versions](adr/0039-versions.md) of questions and dashboards, which are written and read only as a whole.

| Table | Main columns |
|---|---|
| `users` | email (unique, case-insensitive), name, password_hash (null until one is chosen), role, role_by_hand (the one that an administrator gave, while a group decides), role_held (why the role stays although no group gives it any more), group_account (`active` or `ended`, for accounts that exist only because of a group), needs_invitation (a file made the account, and no administrator has invited the person yet), active, connect_by_email, last_sign_in_at, groups_confirmed_at, ready_theme, own_theme_id (one of the two is in use: ready_theme is the default while own_theme_id is there) |
| `user_themes` | user_id, name, accent, ground, rail (colours like `#a8d1f7`), high_contrast. The colour themes that a person made, at most 20 |
| `sessions` | token_hash, user_id, expires_at, last_seen_at, password_only (whether it began with a password and nothing else) |
| `looks` | session_id (null once that is gone), looker_id (the administrator), user_id (as whom), role (that of the person when it began), started_at, ends_at. At most one for each session. Whoever deletes a row records the end |
| `second_factors` | user_id (at most one for each), id, secret (encrypted), last_period, failures, stopped_until |
| `recovery_codes` | user_id, code_hash. Deleted when they are used |
| `password_links` | user_id (one link each), token_hash, expires_at |
| `password_reset_links` | the same, for links that someone asked for at the sign-in. A user can have several |
| `delivery_pauses` | channel, until |
| `slack_workspace` | method, ciphertext, key_id, updated_at. At most one row |
| `slack_channels` | channel, position, is_default |
| `webhooks` | channel (`teams` or `webhook`) and name (unique together, case-insensitive), address_ciphertext, address_key_id, secret_ciphertext, secret_key_id (null for Teams), created_at, updated_at. Alerts, reports and deliveries refer to them by the name |
| `sql_help_settings` | provider (`anthropic` or `chat_completions`), address, model, ciphertext and key_id (null without a key), updated_at. At most one row |
| `sql_help_uses` | user_id, kind (`describe`, `explain` or `correct`), asked_at, sent_bytes, input_tokens, output_tokens (null if the model did not count). One row for each request to the model, without what was asked. Kept as long as the history |
| `deliveries` | channel, kind, user_id, subject_id, recipient, status, attempts, sending, next_attempt_at, expires_at, finished_at, error |
| `user_identities` | user_id, issuer, subject (unique together), domain, last_used_at, groups_read_at, group_count, groups_problem, groups_ended_by_password. One for each user and issuer |
| `group_mappings` | provider, group_name (unique together), role (or null), role_from_environment |
| `group_mapping_access` | mapping_id, connection_id, access (never `none`) |
| `people_groups` | name (unique, case-insensitive). The groups that were made in Plotgres |
| `people_group_members` | group_id, user_id |
| `people_group_access` | group_id, connection_id, access (never `none`) |
| `role_holds` | user_id, issuer, subject, mapping_id. Groups that gave a role and ended without the provider saying that the person left them. A lower role from there goes on |
| `identity_groups` | identity_id, mapping_id. Which mapped groups a person was in when the provider last said so. A sign-in that does not confirm them ends them. Others are not stored |
| `saml_answers` | id of a request to a provider with SAML, used_at. Kept for a day, so that no answer works twice |
| `saml_provider` | metadata_url, issuer: what the provider with SAML was called last. At most one row |
| `connections` | name, host, port, database, username, password_ciphertext, key_id, tls_mode, ca_certificate, client_certificate, client_key_ciphertext, client_key_key_id, ssh_host (empty without a tunnel), ssh_port, ssh_username, ssh_host_key, ssh_key_ciphertext, ssh_key_key_id, max_connections, statement_timeout_seconds, row_limit, byte_limit_megabytes, time_zone, first_weekday, default_access, expose_user_identity, allow_server_programs, forbid_stored_results, forbid_public_links, forbid_value_suggestions, allow_sql_help, source_version |
| `connection_identity_keys` | connection_id, name, ciphertext, key_id. The key with which the database checks who runs a query, encrypted. At most one for each connection |
| `connection_grants` | connection_id, user_id, access |
| `folders` | parent_id (null only for the one at the top), name |
| `chart_events` | folder_id (null in a personal folder), owner_id (the author), name, description, happened_on or happened_at |
| `event_questions` | question_id, folder_id, owner_id, time_column, name_column |
| `question_tags`, `dashboard_tags` | question_id or dashboard_id, name |
| `question_favourites`, `dashboard_favourites` | user_id, question_id or dashboard_id |
| `questions` | connection_id, folder_id (null in a personal folder), owner_id (null while it is the author), updated_by, updated_with_token (whether the last change came from a program), restored_from, archived_at, archived_by, name, description, kind (`sql` or `builder`), sql, search, sql_search, version, query_version, created_by |
| `question_versions` | question_id, version, content (`json`), connection_id (not a foreign key), private_to (the owner, if it was in their personal folder), saved_at, saved_by, saved_with_token, restored_from, replaced_at |
| `question_parameters` | question_id, position, name, label, type, default_value, required, multiple, default_values |
| `builder_sources` | question_id, alias, schema_name and table_name, or source_question_id, row_limit, fill_periods, match_any; and for cohorts cohort_who_alias, cohort_who_column, cohort_time_alias, cohort_time_column, cohort_period, cohort_periods; and for boxes box_alias and box_column, or box_formula, box_json_path, box_json_type, box_json_lenient |
| `builder_histograms` | question_id, source_alias and column_name, or formula_name, json_path, json_type, json_lenient, and group_count or group_width. The field of a histogram |
| `builder_joins` | question_id, position, type, left_alias, alias, schema_name and table_name, or list_name |
| `builder_join_columns` | question_id, join_position, position, left_column, right_column |
| `builder_formulas` | question_id, position, name |
| `builder_formula_operands` | question_id, formula_position, position, operator, and one of source_alias and column_name, formula_name or number; json_path, json_type, json_lenient, empty_as_zero |
| `builder_columns` | question_id, position, source_alias, column_name, formula_name, json_path, json_type, aggregate, time_bucket, window_function, label, json_lenient, each_element |
| `builder_filters` | question_id, position, group_number, source_alias, column_name, formula_name, json_path, json_type, operator, parameter_name, json_lenient, list_name, list_column |
| `builder_filter_operands` | question_id, filter_position, position, value |
| `builder_sorts` | question_id, position, column_position, descending |
| `lists` | connection_id, name (unique among those of the team, and for each owner among the private ones), is_private, owner_id, version, row_count, key_id, data (encrypted), updated_by |
| `list_columns` | list_id, position, name, type (`text`, `integer`, `number`, `date`, `timestamp` or `boolean`), is_unique |
| `team_list_names` | connection_id, name. Every name that a list of the team has or had. A question of the team has no other names |
| `question_lists` | question_id, name. The lists that a question reads |
| `visualizations` | question_id, type, x_column, group_column, compare_column, combine, stacked, show_legend, show_labels, show_totals, x_title, y_title, y_min, y_max, number_style, decimals, number_prefix, number_suffix, date_style, right_title, right_number_style, right_decimals, right_number_prefix, right_number_suffix, show_shading, latitude_column, longitude_column, size_column, hide_events |
| `visualization_series` | question_id, position, column_name, label, color, as_line, right_axis |
| `visualization_goals` | question_id, position, label, value or column_name, right_axis |
| `visualization_ranges` | question_id, position, starts_at, label, color. The parts of a gauge |
| `visualization_columns` | question_id, position, column_name (unique together with the question), label, hidden, width, number_style, decimals, number_prefix, number_suffix, date_style, link_kind (`none`, `url` or `dashboard`), link_url, link_dashboard_id. How the table of a question shows a column |
| `visualization_column_filters` | question_id, column_position, position, filter_id, value_column. The filters that a link to a dashboard sets |
| `visualization_column_colors` | question_id, column_position, position, operator, value, color |
| `dashboards` | folder_id, owner_id, updated_by, updated_with_token (whether the last change came from a program), restored_from, archived_at, archived_by, name, description, search, refresh_seconds, hide_events, version, created_by |
| `dashboard_versions` | the same, with dashboard_id and without connection_id |
| `dashboard_tabs` | dashboard_id, name (unique in the dashboard), position |
| `cards` | dashboard_id, tab_id (null if the dashboard has no tabs), kind (`question` or `text`), question_id, title, body, format (only of a text: `markdown` or `plain`), click (`steps`, `none`, `filter`, `dashboard`, `question` or `rows`), click_dashboard_id, click_question_id, x, y, width, height |
| `card_click_values` | card_id, position, column_name, filter_id or parameter_name, period. What a click sets, and from which column of the result |
| `dashboard_filters` | id, dashboard_id, name, position, label, type, default_value, multiple, default_values |
| `filter_mappings` | card_id, parameter_name, dashboard_id, filter_id |
| `choice_lists` | question_id and parameter_name, or filter_id, source (`values`, `column` or `question`), only_listed, connection_id, schema_name, table_name, list_question_id, value_column, label_column |
| `choice_values` | list_id, position, value, label |
| `choice_dependencies` | list_id, position, depends_on (the name of a parameter or filter), target |
| `import_sources` | product, instance (what the installation calls itself, or its address; for files the name of the source), address, last_imported_at |
| `imported_items` | source_id, kind (`connection`, `question`, `dashboard`, `card`, `filter`, and for files also `folder`, `event`, `group` or `user`), external_id, a reference for each kind, such as connection_id (null once it was deleted), path (of the file), version (the one that the import wrote), content_hash, was_private, present (whether it was still there at the last import) |
| `connection_secret_places` | connection_id, secret, place (`env` or `file`), name: where a file says that the server finds a secret. Never the secret |
| `share_links` | token_hash, dashboard_id, card_id (null for the whole dashboard), created_by, expires_at, show_lists |
| `share_link_events`, `embed_events` | link_id or embed_id, event_id. Exactly the events that visitors see |
| `embed_origins` | origin, position. The sites that may show public links and embeds |
| `embeds` | dashboard_id, created_by. One for each dashboard that other sites can show with signed tokens |
| `embed_filters` | embed_id, is_signed, name in the token, filter_id. Null for a filter that was deleted: the embed stops then |
| `embed_keys` | name, ciphertext, key_id, created_by, last_used_at. What other sites sign with |
| `api_tokens` | token_hash (null for an application), application_host (only of an application for which its person signed in), user_id (null for a service token), role (only of a service token), name, created_by, expires_at, last_used_at |
| `api_token_scopes` | token_id, scope: library:read, library:write, schema:read, sql:run, schedule:write, files:write, admin:read or admin:write |
| `api_token_grants` | token_id, connection_id, access. Only of service tokens |
| `api_token_applications` | token_id, client_id, code_hash, code_expires_at, code_used_at, code_challenge, redirect_uri, access_hash, access_expires_at, family_hash, refresh_hash, previous_hash, refreshed_at. Only of applications |
| `application_hosts` | host, position. Those whose applications people can connect by signing in |
| `executions` | user_id (null for a service token), token_id, token_name, share_link_id, connection_id, question_id, question_version (only of visitors and refreshes), kind, sql (not of these), status, sqlstate, row_count, duration_ms, started_at, last_seen_at, cancel_requested_at, scheduled, for_list, refreshed (by a dashboard that does so by itself), looked_as_id (the person as whom an administrator looked, who is then in user_id), embedded (of a visitor in another site: share_link_id is then that of the embed), private_to (the owner of a private question that was deleted) |
| `schedules` | kind, owner_id, frequency (`interval`, `daily`, `weekly` or `monthly`), interval_minutes, time_of_day, weekdays, month_day, time_zone, next_run_at, due_at, losses, claimed_at, paused_at, paused_by_owner, suspended_at |
| `schedule_runs` | schedule_id, owner_id, scheduled_for, status, claims, failures, started_at, ended_at, error |
| `question_schedules` | schedule_id, question_id (one schedule each) |
| `question_results` | question_id, query_version, connection_id, source_version, key_id, started_at, completed_at, byte_count, row_count, duration_ms, truncation, has_gaps, asked_on, tables_doubt |
| `question_result_chunks` | result_id, position, data |
| `question_result_tables` | result_id, relation_id, schema_name, table_name |
| `alerts` | schedule_id, question_id, name, condition, column_name, latest_by, oldest_by, first_row_meant, lower_bound, upper_bound, condition_since, repeat, pause_minutes, include_question, include_condition, include_value, state, state_since, muted_until |
| `alert_destinations` | alert_id, position, channel, recipient, told_state, told_for |
| `alert_checks` | id (that of the scheduled run), alert_id, connection_id, scheduled_for, checked_at, state, value and row_date (encrypted), problem, notified, dropped |
| `reports` | schedule_id, dashboard_id, name, include_files |
| `report_filters` | report_id, filter_id, position (not a foreign key), value |
| `report_destinations` | report_id, position, channel, recipient |
| `report_runs` | id (that of the scheduled run), report_id, owner_id, scheduled_for, ran_at, problem, missed, parts, files, dropped |
| `report_omissions` | run_id, card_id, reason |
| `report_contents` | run_id, position, connection_id, question_id (not a foreign key), only_name, created_at, data (encrypted). Only until the last message is sent |
| `audit_events` | occurred_at, action, actor_id, actor_name, target_kind, target_id, target_name, connection_id, connection_name, ip_address, token_id, token_name |
| `audit_event_changes` | event_id, position, field, old_value, new_value |
| `instance_settings` | one row: public_links_enabled, embedding_enabled, api_tokens_enabled, api_token_max_days, api_token_sign_in_days, mcp_enabled, setup_token_hash, group_session_hours, second_factor_required, dashboard_seen_at (when somebody else than its owner first saw a result on a dashboard of the team, or null. Set once, without who it was or which dashboard) |

Rules that the schema alone does not express:

- The rows of a pivot table are its `x_column`, and its columns are the values of its `group_column`.
- A question has either columns or cohorts. Cohorts have columns with fixed names, so their visualization names only the one that is shown. See [ADR 51](adr/0051-cohorts.md).
- A question about how values spread has the field in its source, and at most one column, which forms the groups. The columns of its result have fixed names, so a box plot names only the one of the groups. See [ADR 57](adr/0057-funnels-gauges-boxes-and-regions.md).
- The steps of a waterfall are its `x_column`, and `show_totals` says whether the total is drawn after them. The total is calculated when the chart is drawn and is not part of the result.
- A question about how often values occur has its field in `builder_histograms`, and no columns. The columns of its result have fixed names, so a histogram names none. See [ADR 67](adr/0067-five-more-kinds-of-charts.md).
- The lowest and the highest value of a gauge, and the ends of the scale of a box plot, are `y_min` and `y_max`.
- The places of a map are its `x_column`, or its `latitude_column` and `longitude_column`. Its `group_column` has the colours, and its series are what people read of a place, of any type.
- A link in a table to a dashboard works only if everybody who may open the question may also open the dashboard: it is in a folder of the team, or both are private to the same person. It also has to have all its filters. Otherwise only those who can edit the question learn that there is one, without its name. See [ADR 29](adr/0029-tables.md).
- A click of a card works only if everybody who may open the dashboard may also open its target, as a link in a table, and if nothing that it sets is gone. See [ADR 46](adr/0046-going-deeper-with-a-click.md).
- A `jsonb` path yields text, so `json_type` records the type to cast it to before filtering or aggregating.
- A definition names tables and columns. Their OIDs would be others after the database is restored from a dump. If one is gone, the question says which, and an editor can repair it.
- Window functions need no extra columns: they are ordered by the question's time bucket and partitioned by its other groups.
- `role` of a user is always the one that applies. `role_by_hand` keeps the other one while something else decides. See [ADR 24](adr/0024-groups-of-providers.md).
- An execution with a `share_link_id` was run by a visitor, with the access of `user_id`, who made the link. The link can be gone by now. It has the version of the question in place of the SQL.
- A public link that ended is deleted a week later, and one that is revoked at once. It is also deleted with its card, its maker and its dashboard, if that is deleted for good. While the dashboard is private or in the archive, the link only stops.
- `token_id` refers to nothing with a foreign key, because the history outlives a token that was revoked. Its name is as it was then.
- Parameter values are not stored in `executions`, because they may be personal data.
- The instance that runs an execution renews its `last_seen_at`. An execution that nobody renews ends as `interrupted`, so a crash leaves none running.
- An execution is cancelled by the instance that runs it. Others ask it with `cancel_requested_at`.
- An execution ends when its user could not start it any more: the session is gone or expired, the user is not active, or the level is too low. The instance that runs it looks for that.
- A schedule has at most one run that has not ended. `due_at` says when an instance has to look at it, and an instance that runs it keeps moving that time. See [ADR 11](adr/0011-scheduled-jobs.md).
- A job has the access that the owner of its schedule has when it runs. Schedules of a deactivated user are paused.
- Audit events refer to nothing with foreign keys, because they outlive it. They are stored in the transaction of the change.
- Executions, scheduled runs, checks of alerts, runs of reports and audit events are deleted after a time that is [configured](configuration.md#history-and-audit-log).
- A delivery does not have the text of its message, because that can contain a link which opens an account. The text is made when it is sent.
- An alert has the identifier of its schedule. `state` is what the last check found, and `told_state` what a recipient was told last. A check names the connection that it read, whose rules its value keeps. See [ADR 16](adr/0016-alerts.md).
- A report has the identifier of its schedule. The value of a filter stays after the filter is gone, and then stops the report. What a run found is deleted with its last message. See [ADR 21](adr/0021-scheduled-reports.md).
- The results of questions with a schedule are stored, encrypted. No others are, except for what a report found until it is sent: every view of them runs the query. See [ADR 14](adr/0014-stored-results.md).
- `query_version` increases when a question asks something else, also because one that it reads does, and `source_version` when a connection can lead to other data. A stored result belongs to one of each. It is deleted with the change, and never shown with other ones.
- A filter mapping names a parameter, which can disappear or change its type when the question is edited. The mapping stays, and the card fails instead of showing rows that are not filtered.
- The search columns of `questions` and `dashboards` are generated. `sql_search` counts only for people with the level `sql`, because it would tell others what the SQL has.
- If a dashboard has tabs, each of its cards is on one. The name of a tab is no secret for whoever may open the dashboard. See [ADR 37](adr/0037-richer-dashboards.md).
- A version has what was replaced, and never changes. What there is now is only in the tables of the question or the dashboard. See [ADR 39](adr/0039-versions.md).
- `archived_at` marks what is in the archive. Its schedules, alerts and reports have `suspended_at`, and do not run.
- What has no folder is in the personal folder of its owner. A dashboard with a folder has no question without one.
- What questions read makes no circle. If a question that others read is deleted for good, their `source_question_id` is null, and so are the names of a table. See [ADR 32](adr/0032-calculations-and-questions-as-a-source.md).
- The name of a list in `question_lists`, `builder_joins` and `builder_filters` is no foreign key. Which list it means depends on who runs the question: see [ADR 49](adr/0049-pasted-lists.md).
- Folders make a tree of at most 4 levels below the one at the top. Everyone who changes it waits for the others. See [ADR 17](adr/0017-library.md).
- Questions and dashboards carry a `version`. Saving with an old version fails instead of overwriting someone else's edit.
- Deleting a connection that still has questions is refused. That includes those in the archive. Deleting a question that is on a dashboard leaves a card that says so, without its title.

## Permissions

The effective access level of a user on a connection is the grant if there is one, otherwise the connection's default. If a group of theirs gives more, of either kind, it is that. Then it is capped by role. See [ADR 33](adr/0033-groups-of-people.md):

| Role | Highest access level | Manages instance |
|---|---|---|
| Administrator | `sql`, always, on every connection | yes |
| Editor | as granted | no |
| Viewer | `view` | no |

| Operation | Requires |
|---|---|
| Ask for a link for a forgotten password | nobody needs to be signed in |
| Sign in, change own name and password, connect a provider, see and end own sessions, see own history, cancel own queries | any user |
| List and open questions, run them, export their result | `view` on the connection. If the question is private, also its owner or an administrator, for this and everything below. To run it, the same for each question that it reads |
| Browse the schema, preview rows, see the size and state of materialized views, run and save builder questions, see the SQL generated from them, see the rows behind a value, what changed between two periods and the next steps | editor with `explore` |
| Write, run, explain and save SQL; see the SQL of an SQL query and of a materialized view; convert a question of the query builder to SQL | editor with `sql` |
| Delete a question, which moves it to the archive, and restore it | editor with the level needed to edit it |
| Delete something in the archive permanently | its owner or an administrator, who may also edit it |
| Duplicate a question | editor with the level needed to edit it |
| Find a question by its SQL | editor with `sql` |
| Mark favourites, see where something is used | whoever may open it. Of alerts and reports only one's own, or all as an administrator |
| Make a lookup table, see and use those of the team | editor with `explore` |
| Replace, share and delete a lookup table | editor with `explore` who owns it. One of the team also an editor with `sql`, and administrators. A private one only its owner, for this and everything else |
| Run a question that reads a list | the same as without it. If the list is private, only its owner, and only if the question is private too |
| Schedule a question, change or remove its schedule | editor with the level needed to edit it. Whoever saves the schedule becomes its owner |
| See a stored result, and when the question runs | `view` on the connection, each time |
| Make an alert on a question, try and change one's own | `view` on the connection. Every check needs it too |
| Mute, pause and delete one's own alerts | any user |
| Make a report of a dashboard, preview and change one's own | any user. Each time, it has the cards for whose connections its owner has `view`. If the dashboard is private, only its owner |
| Pause and delete one's own reports | any user |
| Create, rename and delete dashboards; arrange, retitle and remove cards; edit text cards | editor |
| See the folders | any user |
| Create, rename, move and delete folders | editor |
| See events, on charts and in the list | any user. A private one only its author. An administrator can change or delete it with its identifier. Those of a question need what the question needs |
| Write, change and delete events, let them come from a question | editor who may see them. Only the author and administrators make one private |
| Move something to another folder, which can share it, and change its tags | whoever may edit it |
| Move something to the own personal folder, give it to another owner | its owner or an administrator, who may also edit it |
| Let a question read a private one | only if it is private to the same person |
| Add a private question to a dashboard | only if the dashboard is private to the same person |
| List what is private to others | administrator |
| See the library, dashboards and questions as an editor or a viewer, without what is private to them | administrator, with a session. Everything else is refused meanwhile |
| See what the user of a connection may do too much | administrator |
| Rename and merge tags | administrator |
| Add a question to a dashboard | editor with `view` on the question's connection |
| Add, change, map or delete a filter | editor with `view` on the connection of every card the filter is or becomes mapped to |
| Choose what a click on a card does | editor with `view` on the question's connection, who may open the target. For the rows behind a value, `explore` |
| Follow a click | whoever may open the target, which checks it again. The rows behind a value need `explore` |
| Open a dashboard | any user. A private one its owner or an administrator, for this and everything else |
| See the names of its tabs | whoever may open the dashboard |
| See a dashboard's cards | `view` on each card's connection; other cards show "no access" |
| Learn how many people do not see the cards of a dashboard | editor, for the connections with `view`. Only administrators learn who they are |
| Show events to visitors | whoever makes the public link or saves the embed, for those in a folder of the team that are drawn on the dashboard |
| Create a public link | if the dashboard is not private, editor with `view` on every connection of what it shows, when public links are enabled |
| See whether a dashboard has a public link that works | editor |
| List and revoke public links | the link's creator, an editor who owns the dashboard, or an administrator |
| Let other sites show a dashboard with signed tokens | if the dashboard is not private, editor with `view` on every connection of its cards, when that is enabled |
| See that | editor who may see the dashboard |
| Stop that | whoever saved it last, the owner of the dashboard, or an administrator |
| Allow it, and make and delete keys of other sites | administrator |
| Copy a dashboard | editor who may open it. The copy has the cards for whose questions they have `view`, and copies of the questions that they may edit |
| See which tables public links use | `explore` on the connection |
| Make an access token with one's own access, see and revoke one's own | any user, when tokens are enabled |
| Export files, or see what applying them would do | editor with a token for that, for what they can see and change |
| Apply files with questions, dashboards, folders and events | editor with a token with files:write, also for what is public |
| Apply files with connections, groups and people | administrator with a token with admin:write. It makes and changes no administrator |
| Make service tokens, see and revoke all tokens | administrator |
| Import from Metabase or Redash | administrator |
| Manage connections, users, grants, groups and settings; see all history, schedules and audit events; change the owner of a schedule, an alert or a report, pause it and start it again; delete an alert or a report; cancel anyone's query | administrator |

Further rules:

- A role that a group gives cannot be changed by hand while it does. A group can give the role administrator only if the operator allows it.
- A sign-in never takes the role from the last administrator who can sign in.
- Resources a user cannot access answer `404`, the same as missing ones. `403` is used only when the user can see a resource but not perform the operation.
- Editing a question needs the level for its kind on both its current and its new connection. Any such editor may edit it, not only its author.
- The schema browser and the query builder do not offer `pg_catalog`, `information_schema` or other system schemas, because `pg_stat_activity` would reveal other people's SQL to someone with only `explore`.
- An error of PostgreSQL can quote the query, so someone who may not see the SQL of a question gets only a general message. The code of the error, its SQLSTATE, is in the history for administrators, and in the answers of the public API.
- History shows the SQL of an execution only if the user's current level allows it for that execution's `kind`: `explore` for builder runs, `sql` for SQL runs. The question's name is shown only with `view`. Otherwise the entry shows just its time, duration and outcome. If the question is private to someone else now, its name and its SQL are hidden, also after it was deleted for good. The search in the own history finds only what is shown.
- Every request through a public link checks that public links are enabled, the link has not ended, its dashboard is neither private nor in the archive, and its creator is still an active editor or administrator. Turning the setting off therefore stops existing links.
- A visitor has the role `viewer`, whoever made the link, and is never an administrator. A public link runs with its creator's current access, but never with more than `view`. If the creator loses access to a connection, its cards are left out. A link that has no question left to show does not work.
- A visitor of an embed is one of a public link, except that the token of another site is checked in place of the link: the key, the time, the embed, and a value for each signed filter. Only the filters that the embed opens can be set by them. A card on which a signed filter does not act is never shown to them.
- A visitor gets the click of a card only if it sets filters that they see and can change, and nothing else.
- A request through a public link can set only the dashboard's filters. Every other parameter keeps its default.
- While an administrator looks as somebody else, their session has the role, the access and the email of that person, and nothing that is private to anybody. Only routes that say so work. It ends when the time is over, and when one of the two is not active, has another role than at the beginning, or signs out.
- An access token has the access that its person has at that moment, or its own if it is a service token, and only for what its scopes name. An administrator has the role of an editor with a token, and the level `sql` on every connection. A token sees what is private only to its own person.
- The token of a person who has no password, cannot use it, or had something from a group at a provider after the last sign-in (`users.groups_confirmed_at`) works only for `api_token_sign_in_days` after `users.last_sign_in_at`. With something from a group, it also works only for `group_session_hours` after that time. It pauses then, and works again after the next sign-in. This is computed and stored nowhere.
- What a person allows an application is a token of theirs. It works only at the MCP server, and only while its host is in `application_hosts` or the environment. Until the application fetched it, it is in no list and does not count for the limit of tokens. A person can have 10 of these. If it never does, it is deleted when the next token is made.
- The default level of a connection and groups do not apply to service tokens.
- Changing what a shared dashboard shows requires access to the data involved, so nobody can use another person's link to publish data they cannot see. The editor shows when a dashboard is public, and each change to a public dashboard is an audit event. Content added by someone who later loses access stays until it is removed or the link's creator loses access.
- Cards on a connection that exposes the user's identity are never shown through a public link, because there is no user whose rows they could show. Neither are those of a connection that forbids it.
- Identical concurrent queries, with the same parameter values, are merged only for the same user or the same public link, so row-level security cannot leak rows between users.

## MVP acceptance

The MVP is complete when these journeys pass as automated tests against the production image:

1. Start Plotgres with Docker and create the administrator.
2. Connect an existing PostgreSQL database with a read-only role over TLS.
3. Write a SQL query with a parameter, chart it, save it and add it to a dashboard.
4. As an editor without SQL access, build a grouped, joined and filtered question and add it to the same dashboard.
5. Filter the whole dashboard, resize its cards and reload it with the state preserved.
6. Share the dashboard publicly, open it signed out, revoke the link and see it stop working.
7. As a viewer, open the dashboard, and fail to reach the editor, the schema and connections without access.
8. Cancel a long query and confirm that PostgreSQL stopped running it.
