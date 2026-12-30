# Domain model

<!--
title: Domain model of Plotgres: terms, tables and permissions
description: What the terms in Plotgres mean, which tables its metadata database has, and which role and access level each operation needs.
-->

Look up what a term in Plotgres means, how its metadata is stored, and who is allowed to do what. For the wording of the interface, see [Words and writing](writing.md).

## Vocabulary

| Term | Meaning |
|---|---|
| **User** | A person who signs in. Has one role: administrator, editor or viewer. |
| **Theme** | The colours of the interface: a built-in theme, or the user's own, made of three colours. |
| **Password link** | A secret URL for choosing a password. It works once and expires. An administrator passes it on, or Plotgres sends it. |
| **Provider** | An external service that confirms who someone is, such as Google. |
| **Look** | A short, read-only period in which an administrator sees Plotgres as someone else. It belongs to one session. |
| **Identity** | A user's account at a provider: the issuer and a subject. It lets the user sign in without a password. |
| **Group** | People who are given access together. A group **made in Plotgres** gives access levels on connections, and administrators manage its members. A group **at a provider** has its members managed there, and administrators or the server settings map it to a role and access levels. |
| **Delivery** | A message to a person, a Slack or Microsoft Teams channel, or a webhook, sent in the background. Its **owner** is the person who receives it, or whose work it reports on. |
| **Connection** | A PostgreSQL database that Plotgres can query, with its credentials and limits. |
| **Access level** | What a user may do with a connection: `none`, `view`, `explore` or `sql`. Each level includes the previous ones. |
| **Grant** | An access level that an administrator gives to one user on one connection. It overrides the connection's default level. Access through a group is not a grant. |
| **Question** | A saved query on one connection, plus one visualization. Written in SQL or built visually. |
| **Formula** | A number in a built question, calculated from other numbers in the same row. |
| **Source** of a built question | The table it starts from, or another question that it **reads** like a table. |
| **Lookup table** | Rows pasted from a spreadsheet, which questions on one connection can read like a table. The code, the API and the database call it a list. A **list of values** is something else: the choices for a parameter or filter. |
| **Parameter** | A typed, named input of a question. |
| **Visualization** | How a question's result is drawn. |
| **Cohort** | Everyone who first appeared in the same month or week. A built question can show how many of them come back. |
| **Goal** | A line across a chart, at a fixed number or at the values of a column. |
| **Dashboard** | An arrangement of cards. |
| **Tab** | A part of a dashboard with its own cards. Filters apply to all tabs. |
| **Version** | The state of a question or dashboard after a save. You can compare and restore versions. |
| **Library** | All questions and dashboards, in folders. |
| **Folder** | Holds the team's questions, dashboards and other folders. It has no effect on access to connections. |
| **Personal folder** | Visible only to its owner and administrators. Everyone who can create content has one. |
| **Owner** of a question or dashboard | The person who decides whether others see it. Initially its author. |
| **Archive** | Where deleted questions and dashboards go. They count as deleted until someone restores them. |
| **Event** | Something that happened on a day or at a moment, shown as a line on charts over time. Its folder decides who sees it and on which charts. |
| **Event address** | An endpoint, with a secret, to which a program sends events. It belongs to one folder and works as long as the person who created it may write there. |
| **Event question** | A question whose rows are events. |
| **Tag** | A label on questions and dashboards, independent of folders. |
| **Card** | A question or a text block placed on a dashboard. |
| **Filter** | A dashboard-wide input, mapped to parameters of its cards. |
| **Part** of a chart | Something you can click: a bar, a point, a slice or a cell. It stands for rows of the result. |
| **Click** of a card | What clicking a part does: filter the dashboard, open another dashboard or a question with its values, show the rows behind it, or offer next steps. |
| **Next step** | A follow-up question that Plotgres offers for a part of a chart, if the question behind the chart was built visually. |
| **Public link** | A revocable secret URL that shows one dashboard, or one card of it, without signing in. |
| **Visitor** | Someone who opens a public link or an embed. |
| **Embed** | A dashboard shown in another site, which signs the filter values for each of its visitors. |
| **Access token** | A secret that lets a program use the API. It belongs to a person, or is a **service token**, which belongs to the instance and not to a user. |
| **Scope** | One thing that an access token may be used for. |
| **Source** of an import | The Metabase or Redash installation that something was imported from, or the name of a set of [files](files.md). |
| **Managed** | Defined in a file. The next time the files are applied, changes made in the interface are overwritten. |
| **Execution** | One run of a query. The history is a list of executions. |
| **Schedule** | When a job runs. Its **owner** is the user whose access the job has. |
| **Job** | Scheduled work: running a question to store its result, checking an alert or sending a report. |
| **Alert** | A condition on the result of a question, with a schedule and the recipients to notify. |
| **Check** | One comparison of a result with an alert's condition. |
| **Report** | A dashboard with fixed filter values, sent to people on a schedule. |
| **Scheduled run** | One run of a job, including all its attempts. |
| **Stored result** | The last result of a scheduled question, with the default values of its parameters. |
| **Audit event** | A recorded action, such as a sign-in or a change of role. |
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

All tables are in one schema of the metadata database, called `plotgres` unless [the configuration](configuration.md#the-schema) names another. Tables with an `id` use a `uuid`, except `saml_answers`. Most child tables use their parent's ID plus a position or name as the primary key. Times are `timestamptz`.

Definitions are stored in typed columns and child tables. Only the [earlier versions](adr/0039-versions.md) of questions and dashboards are JSON. The table leaves out most `id`, `created_at` and `updated_at` columns.

| Table | Main columns |
|---|---|
| `users` | email (unique, case-insensitive), name, password_hash (null until the user chooses one), role, role_by_hand (the role that an administrator set, kept while a group decides), role_held (why the role stays although no group gives it any longer), group_account (`active` or `ended`, for accounts that exist only through a group), needs_invitation (the account was created from a file, and no administrator has invited the person yet), active, connect_by_email, last_sign_in_at, groups_confirmed_at, ready_theme, own_theme_id (only one is in use: ready_theme has its default value while own_theme_id is set) |
| `user_themes` | user_id, name, accent, ground, rail (colours like `#a8d1f7`), high_contrast. A user's own colour themes, at most 20 |
| `sessions` | token_hash, user_id, expires_at, last_seen_at, password_only (whether the user signed in with only a password) |
| `looks` | session_id (null once the session is gone), looker_id (the administrator), user_id (the person they look as), role (that person's role at the start), started_at, ends_at. At most one per session. Code that deletes a row must record the end |
| `second_factors` | user_id (at most one per user), id, secret (encrypted), last_period, failures, stopped_until |
| `recovery_codes` | user_id, code_hash. Deleted when used |
| `password_links` | user_id (one link per user), token_hash, expires_at |
| `password_reset_links` | the same columns, for links requested on the sign-in page. A user can have several |
| `delivery_pauses` | channel, until |
| `recipient_pauses` | channel, recipient, until. For a single webhook or channel in Teams that asked for a pause |
| `slack_workspace` | method, ciphertext, key_id, updated_at. At most one row |
| `slack_channels` | channel, position, is_default |
| `webhooks` | channel (`teams` or `webhook`) and name (unique together, case-insensitive), address_ciphertext, address_key_id, secret_ciphertext, secret_key_id (null for Teams), created_at, updated_at. Alerts, reports and deliveries refer to them by name |
| `sql_help_settings` | provider (`anthropic` or `chat_completions`), address, model, ciphertext and key_id (null without a key), updated_at. At most one row |
| `sql_help_uses` | user_id, kind (`describe`, `explain` or `correct`), asked_at, sent_bytes, input_tokens, output_tokens (null if the model did not count). One row per request to the model, without its content. Kept as long as the history |
| `deliveries` | channel, kind, user_id, subject_id, recipient, status, attempts, sending, next_attempt_at, expires_at, finished_at, error |
| `user_identities` | user_id, issuer, subject (unique together), domain, last_used_at, groups_read_at, group_count, groups_problem, groups_ended_by_password. One per user and issuer |
| `group_mappings` | provider, group_name (unique together), role (or null), role_from_environment |
| `group_mapping_access` | mapping_id, connection_id, access (never `none`) |
| `people_groups` | name (unique, case-insensitive). Groups made in Plotgres |
| `people_group_members` | group_id, user_id |
| `people_group_access` | group_id, connection_id, access (never `none`) |
| `role_holds` | user_id, issuer, subject, mapping_id. Groups that gave a role and ended without the provider saying that the person left. A lower role from such a group stays in effect until the same identity is confirmed again, or an administrator chooses a role or removes the group |
| `identity_groups` | identity_id, mapping_id. The mapped groups that the provider last reported for a person. A sign-in that does not confirm a membership ends it. Groups without a mapping are not stored |
| `saml_answers` | id of a request to a SAML provider, used_at. Kept for a day, so that no response can be used twice |
| `saml_provider` | metadata_url, issuer (the last known issuer of the SAML provider). At most one row |
| `connections` | name, host, port, database, username, password_ciphertext, key_id, tls_mode, ca_certificate, client_certificate, client_key_ciphertext, client_key_key_id, ssh_host (empty without a tunnel), ssh_port, ssh_username, ssh_host_key, ssh_key_ciphertext, ssh_key_key_id, max_connections, statement_timeout_seconds, row_limit, byte_limit_megabytes, time_zone, first_weekday, default_access, expose_user_identity, allow_server_programs, forbid_stored_results, forbid_public_links, forbid_value_suggestions, allow_sql_help, source_version, rights_due_at (when to check the rights of the database user next), rights_checked_at |
| `connection_excess_rights` | connection_id, kind (`controls_server`, `changes_data`, `creates_objects` or `other`), hidden. What the database user can do besides reading, from the last check |
| `connection_identity_keys` | connection_id, name, ciphertext, key_id. The encrypted key with which the database checks who runs a query. At most one per connection |
| `connection_grants` | connection_id, user_id, access |
| `folders` | parent_id (null only for the top folder), name |
| `chart_events` | folder_id (null in a personal folder), owner_id (the author), name, description, happened_on or happened_at, address_id (the event address that sent it, or null), address_key (the program's own identifier for it) |
| `event_addresses` | name, folder_id (null once the folder was deleted: the address then stops working), owner_id, secret_hash (null once revoked: the row stays for the name shown with its events), last_used_at |
| `event_questions` | question_id, folder_id, owner_id, time_column, name_column |
| `question_tags`, `dashboard_tags` | question_id or dashboard_id, name |
| `question_favourites`, `dashboard_favourites` | user_id, question_id or dashboard_id |
| `questions` | connection_id, folder_id (null in a personal folder), owner_id (null while the author owns it), updated_by, updated_with_token (whether the last change was made with an access token), restored_from, archived_at, archived_by, name, description, kind (`sql` or `builder`), sql, search, sql_search, version, query_version, created_by |
| `question_versions` | question_id, version, content (`json`), connection_id (not a foreign key), private_to (the owner, if it was in their personal folder), saved_at, saved_by, saved_with_token, restored_from, replaced_at |
| `question_parameters` | question_id, position, name, label, type, default_value, required, multiple, default_values |
| `builder_sources` | question_id, alias, schema_name and table_name, or source_question_id, row_limit, fill_periods, match_any; for cohorts cohort_who_alias, cohort_who_column, cohort_time_alias, cohort_time_column, cohort_period, cohort_periods; and for distributions box_alias and box_column, or box_formula, box_json_path, box_json_type, box_json_lenient |
| `builder_histograms` | question_id, source_alias and column_name, or formula_name, json_path, json_type, json_lenient, and group_count or group_width |
| `builder_joins` | question_id, position, type, left_alias, alias, schema_name and table_name, or list_name |
| `builder_join_columns` | question_id, join_position, position, left_column, right_column |
| `builder_formulas` | question_id, position, name |
| `builder_formula_operands` | question_id, formula_position, position, operator, and one of source_alias and column_name, formula_name or number; json_path, json_type, json_lenient, empty_as_zero |
| `builder_columns` | question_id, position, source_alias, column_name, formula_name, json_path, json_type, aggregate, time_bucket, window_function, label, json_lenient, each_element |
| `builder_filters` | question_id, position, group_number, source_alias, column_name, formula_name, json_path, json_type, operator, parameter_name, json_lenient, list_name, list_column |
| `builder_filter_operands` | question_id, filter_position, position, value |
| `builder_sorts` | question_id, position, column_position, descending |
| `lists` | The lookup tables: connection_id, name (unique within the team, and among each owner's private lists), is_private, owner_id, version, row_count, key_id, data (encrypted), updated_by |
| `list_columns` | list_id, position, name, type (`text`, `integer`, `number`, `date`, `timestamp` or `boolean`), is_unique |
| `team_list_names` | connection_id, name. Every name that a team list has or had. Questions of the team can use only these names |
| `question_lists` | question_id, name. The lookup tables that a question reads |
| `visualizations` | question_id, type, x_column, group_column, compare_column, combine, stacked, show_legend, show_labels, show_totals, x_title, y_title, y_min, y_max, number_style, decimals, number_prefix, number_suffix, date_style, right_title, right_number_style, right_decimals, right_number_prefix, right_number_suffix, show_shading, latitude_column, longitude_column, size_column, hide_events, level_columns |
| `visualization_series` | question_id, position, column_name, label, color, as_line, right_axis |
| `visualization_goals` | question_id, position, label, value or column_name, right_axis |
| `visualization_ranges` | question_id, position, starts_at, label, color. The ranges of a gauge |
| `visualization_columns` | question_id, position, column_name (unique within the question), label, hidden, width, number_style, decimals, number_prefix, number_suffix, date_style, link_kind (`none`, `url` or `dashboard`), link_url, link_dashboard_id. How a column is displayed in the question's table |
| `visualization_column_filters` | question_id, column_position, position, filter_id, value_column. Filters set by a link to a dashboard |
| `visualization_column_colors` | question_id, column_position, position, operator, value, color |
| `dashboards` | folder_id, owner_id, updated_by, updated_with_token (as for questions), restored_from, archived_at, archived_by, name, description, search, refresh_seconds, hide_events, version, created_by |
| `dashboard_versions` | the same as `question_versions`, with dashboard_id and without connection_id |
| `dashboard_tabs` | dashboard_id, name (unique within the dashboard), position |
| `cards` | dashboard_id, tab_id (null if the dashboard has no tabs), kind (`question` or `text`), question_id, title, body, format (only for text: `markdown` or `plain`), click (`steps`, `none`, `filter`, `dashboard`, `question` or `rows`), click_dashboard_id, click_question_id, x, y, width, height |
| `card_click_values` | card_id, position, column_name, filter_id or parameter_name, period. What a click sets, and which result column the value comes from |
| `dashboard_filters` | id, dashboard_id, name, position, label, type, default_value, multiple, default_values |
| `filter_mappings` | card_id, parameter_name, dashboard_id, filter_id |
| `choice_lists` | question_id and parameter_name, or filter_id, source (`values`, `column` or `question`), only_listed, connection_id, schema_name, table_name, list_question_id, value_column, label_column |
| `choice_values` | list_id, position, value, label |
| `choice_dependencies` | list_id, position, depends_on (the name of a parameter or filter), target |
| `import_sources` | product, instance (what the installation calls itself, or its address; for files, the name of the source), address, last_imported_at |
| `imported_items` | source_id, kind (`connection`, `question`, `dashboard`, `card`, `filter`, and for files also `folder`, `event`, `group` or `user`), external_id, a reference for each kind, such as connection_id (null once the item was deleted), path (of the file), version (written by the import), content_hash, was_private, present (whether the source still had it at the last import) |
| `connection_secret_places` | connection_id, secret, place (`env` or `file`), name. Where the server finds a secret, according to a file. Never the secret itself |
| `share_links` | token_hash, dashboard_id, card_id (null for the whole dashboard), created_by, expires_at, show_lists |
| `share_link_events`, `embed_events` | link_id or embed_id, event_id. Exactly the events that visitors can see |
| `embed_origins` | origin, position. The sites that may embed public links and dashboards |
| `embeds` | dashboard_id, created_by. One per dashboard that other sites can show with signed tokens |
| `embed_filters` | embed_id, is_signed, name (in the token), filter_id (null once the filter was deleted, which stops the embed if the filter is signed) |
| `embed_keys` | name, ciphertext, key_id, created_by, last_used_at. The keys that other sites sign tokens with |
| `api_tokens` | token_hash (null for an application), application_host (only for an application that a user authorized by signing in), user_id (null for a service token), role (only for a service token), name, created_by, expires_at, last_used_at |
| `api_token_scopes` | token_id, scope: library:read, library:write, schema:read, sql:run, schedule:write, files:write, admin:read or admin:write |
| `api_token_grants` | token_id, connection_id, access. Only for service tokens |
| `api_token_applications` | token_id, client_id, code_hash, code_expires_at, code_used_at, code_challenge, redirect_uri, access_hash, access_expires_at, family_hash, refresh_hash, previous_hash, refreshed_at. Only for applications |
| `application_hosts` | host, position. Hosts whose applications users can connect by signing in |
| `executions` | user_id (null for a service token), token_id, token_name, share_link_id, connection_id, question_id, question_version (only for visitors and refreshes), kind, sql (not for those), status, sqlstate, row_count, duration_ms, started_at, last_seen_at, cancel_requested_at, scheduled, for_list, refreshed (by the automatic refresh of a dashboard), looked_as_id (the person an administrator looked as; user_id is then the administrator), embedded (by a visitor of an embed; share_link_id is then the ID of the embed), private_to (the owner of a deleted private question) |
| `schedules` | kind, owner_id, frequency (`interval`, `daily`, `weekly` or `monthly`), interval_minutes, time_of_day, weekdays, month_day, time_zone, next_run_at, due_at, losses, claimed_at, paused_at, paused_by_owner, suspended_at |
| `schedule_runs` | schedule_id, owner_id, scheduled_for, status, claims, failures, started_at, ended_at, error |
| `question_schedules` | schedule_id, question_id (one schedule per question) |
| `question_results` | question_id, query_version, connection_id, source_version, key_id, started_at, completed_at, byte_count, row_count, duration_ms, truncation, has_gaps, asked_on, tables_doubt |
| `question_result_chunks` | result_id, position, data |
| `question_result_tables` | result_id, relation_id, schema_name, table_name |
| `alerts` | schedule_id, question_id, name, condition, column_name, latest_by, oldest_by, first_row_meant, lower_bound, upper_bound, condition_since, repeat, pause_minutes, include_question, include_condition, include_value, state, state_since, muted_until |
| `alert_destinations` | alert_id, position, channel, recipient, told_state, told_for |
| `alert_checks` | id (same as the scheduled run), alert_id, connection_id, scheduled_for, checked_at, state, value and row_date (encrypted), problem, notified, dropped |
| `reports` | schedule_id, dashboard_id, name, include_files |
| `report_filters` | report_id, filter_id, position (not a foreign key), value |
| `report_destinations` | report_id, position, channel, recipient |
| `report_runs` | id (same as the scheduled run), report_id, owner_id, scheduled_for, ran_at, problem, missed, parts, files, dropped |
| `report_omissions` | run_id, card_id, reason |
| `report_contents` | run_id, position, connection_id, question_id (not a foreign key), only_name, created_at, data (encrypted). Kept only until the last message is sent |
| `audit_events` | occurred_at, action, actor_id, actor_name, target_kind, target_id, target_name, connection_id, connection_name, ip_address, token_id, token_name |
| `audit_event_changes` | event_id, position, field, old_value, new_value |
| `instance_settings` | one row: public_links_enabled, embedding_enabled, api_tokens_enabled, api_token_max_days, api_token_sign_in_days, mcp_enabled, setup_token_hash, group_session_hours, second_factor_required, dashboard_seen_at (when someone other than its owner first saw a result on a team dashboard, or null. Set once, without recording who or which dashboard) |

The code also enforces these rules, which the schema does not show.

### Rules for questions and visualizations

- In a pivot table, `x_column` gives the rows, and the values of `group_column` become the columns.
- A question has either columns or cohorts. Cohort results have fixed column names, so their visualization names only the column that it shows. See [ADR 51](adr/0051-cohorts.md).
- For a distribution, the measured field is in `builder_sources`, and the question has at most one column, which forms the groups. The result has fixed column names, so a box plot names only the group column. See [ADR 57](adr/0057-funnels-gauges-boxes-and-regions.md).
- A treemap has the names of its areas in `x_column`, and `group_column` can split each of them.
- The rings of a sunburst are its `x_column`, its `group_column` and then up to two `level_columns`, from the middle outwards.
- For a histogram, the measured field is in `builder_histograms`, and the question has no columns. The result has fixed column names, so the visualization names none. See [ADR 67](adr/0067-five-more-kinds-of-charts.md).
- The flows of a Sankey diagram start at its `x_column` and end at its `group_column`, and it needs both.
- The steps of a waterfall are its `x_column`, and `show_totals` says whether the total is drawn after them. The total is calculated when the chart is drawn and is not part of the result.
- `y_min` and `y_max` are also the lowest and highest values of a gauge, and the ends of a box plot's scale.
- A map takes its places from `x_column`, or from `latitude_column` and `longitude_column`. `group_column` sets the colours. The series are the columns shown for a place, and can have any type.
- A `jsonb` path yields text, so `json_type` records the type to cast it to before filtering or aggregating.
- Definitions refer to tables and columns by name. If a table or column is missing, the question says which one, and an editor can repair it.
- Window functions need no extra columns: they are ordered by the question's time bucket and partitioned by its other groups.
- Questions that read each other cannot form a cycle. If a source question is permanently deleted, `source_question_id` becomes null in the `builder_sources` rows that referred to it, and their `schema_name` and `table_name` are null too. See [ADR 32](adr/0032-calculations-and-questions-as-a-source.md).
- List names in `question_lists`, `builder_joins` and `builder_filters` are not foreign keys. Which list a name refers to depends on who runs the question. See [ADR 49](adr/0049-pasted-lists.md).

### Rules for dashboards and the library

- A table can link to a dashboard only if everyone who can open the question can also open the dashboard: either the dashboard is in a team folder, or both are private to the same person. All filters that the link sets must still exist. Otherwise the link does not work. People who can edit the question see that there is a broken link, without the dashboard's name. Nobody else is told about it. See [ADR 29](adr/0029-tables.md).
- The click of a card follows the same rule for its target, and stops working if a filter or parameter that it sets is gone. See [ADR 46](adr/0046-going-deeper-with-a-click.md).
- A filter mapping refers to a parameter by name. If an edit removes the parameter or changes its type, the mapping stays, and the card fails instead of showing unfiltered rows.
- If a dashboard has tabs, every card is on one of them. Anyone who can open the dashboard can see the names of its tabs. See [ADR 37](adr/0037-richer-dashboards.md).
- Items without a folder are in their owner's personal folder. A dashboard in a team folder cannot contain a private question.
- Folders form a tree with at most 4 levels below the top one. Changes to the tree run one at a time. See [ADR 17](adr/0017-library.md).
- `archived_at` marks items in the archive. Their schedules, alerts and reports have `suspended_at` set and do not run.
- A connection cannot be deleted while it has questions, including archived ones. Deleting a question that is on a dashboard leaves a card that says so, without its title.
- Questions and dashboards have a `version`. Saving with an outdated version fails.
- `question_versions` and `dashboard_versions` hold only the states that were replaced, and those rows never change. The current state is in the tables of the question or dashboard. See [ADR 39](adr/0039-versions.md).
- The search columns of `questions` and `dashboards` are generated. `sql_search` is used only for people with the level `sql`, because matches would reveal what the SQL contains.

### Rules for users, links and history

- `role` is always the role in effect. While it comes from a group, `role_by_hand` keeps the role that an administrator set. See [ADR 24](adr/0024-groups-of-providers.md).
- An execution with a `share_link_id` was run by a visitor, with the access of `user_id`, who created the link. The link may no longer exist. These executions record the version of the question instead of the SQL.
- An expired public link is deleted after 7 days, and a revoked one immediately. A link is also deleted with its card, its creator, or its dashboard when that is permanently deleted. While the dashboard is private or archived, the link only stops working.
- `token_id` in `executions` and `audit_events` is not a foreign key, because the history outlives revoked tokens. `token_name` keeps the name from that time.
- `executions` does not store parameter values, because they may be personal data.
- The instance that runs an execution keeps renewing its `last_seen_at`. An execution that is no longer renewed ends as `interrupted`.
- Only the instance that runs an execution can cancel it. Other instances ask it to by setting `cancel_requested_at`.
- The instance that runs an execution stops it as soon as its user would no longer be allowed to start it, because the session ended or expired, the user was deactivated, or their access level is now too low.
- Audit events have no foreign keys to what they describe, because they outlive it. Each one is stored in the same transaction as the change.
- Executions, scheduled runs, alert checks, report runs and audit events are deleted after a [configurable time](configuration.md#history-and-audit-log).

### Rules for schedules and messages

- A schedule has at most one unfinished run. `due_at` says when an instance has to look at it next, and the instance that runs it keeps moving that time forward. See [ADR 11](adr/0011-scheduled-jobs.md).
- A job runs with the access that the schedule's owner has at that moment. When a user is deactivated, their schedules are paused.
- Results are stored, encrypted, only for questions with a schedule, and for a report until it is sent. In all other cases, opening a question runs the query. See [ADR 14](adr/0014-stored-results.md).
- `query_version` increases when a question's query changes, including through a question that it reads. `source_version` increases when a change to the connection could lead to different data. A stored result records both versions. It is deleted when either changes, and never shown for other versions.
- A delivery does not store the text of its message, which can contain a link that opens an account. The text is generated when the message is sent.
- An alert has the same ID as its schedule. `state` is the result of the last check, and `told_state` is what a recipient was last told. A check records which connection it read, and that connection's rules apply to its value. See [ADR 16](adr/0016-alerts.md).
- A report has the same ID as its schedule. If a dashboard filter is deleted, the report keeps the value it had for that filter and stops running. The stored contents of a run are deleted once its last message is sent. See [ADR 21](adr/0021-scheduled-reports.md).

## Permissions

A user's access level on a connection starts with their grant, or with the connection's default if they have none. If any of their groups gives a higher level, that one applies. The role then sets the upper limit. See [ADR 33](adr/0033-groups-of-people.md).

| Role | Highest access level | Manages instance |
|---|---|---|
| Administrator | `sql`, always, on every connection | yes |
| Editor | as granted | no |
| Viewer | `view` | no |

A private question or dashboard is one in a personal folder. For every operation on it, you must be its owner or an administrator, and also meet the requirement in this table.

| Operation | Requires |
|---|---|
| Ask for a link for a forgotten password | no sign-in |
| Sign in, change own name and password, connect a provider, see and end own sessions, see own history, cancel own queries | any user |
| List and open questions, run them, export their result | `view` on the connection. To run a question, also access to every question that it reads |
| Browse the schema, preview rows, see the size and state of materialized views, run and save builder questions, see the SQL generated from them, see the rows behind a value, what changed between two periods and the next steps | editor with `explore` |
| Write, run, explain and save SQL; see the SQL of an SQL query and of a materialized view; convert a question of the query builder to SQL | editor with `sql` |
| Use the AI SQL assistant | editor with `sql`, on a connection that allows it |
| Delete a question, which moves it to the archive, and restore it | editor with the level needed to edit it |
| Permanently delete something in the archive | its owner or an administrator, who must also be able to edit it |
| Duplicate a question | editor with the level needed to edit it |
| Find a question by its SQL | editor with `sql` |
| Mark favourites, see where something is used | anyone who can open it. Alerts and reports are listed only for their owner and administrators |
| Create a lookup table, see and use those of the team | editor with `explore` |
| Replace, share and delete a lookup table | its owner, as an editor with `explore`. Lookup tables of the team can also be changed by editors with `sql` and by administrators. A private one is visible only to its owner, not even to administrators |
| Run a question that reads a lookup table | the same as without it. If the lookup table is private, only its owner, and only if the question is private too |
| Schedule a question, change or remove its schedule | editor with the level needed to edit it. Whoever saves the schedule becomes its owner |
| See a stored result, and when the question runs | `view` on the connection, checked each time |
| Create an alert on a question, test and change one's own | `view` on the connection, also for every check |
| Mute, pause and delete one's own alerts | any user |
| Create a report of a dashboard, preview and change one's own | any user. Each run includes only cards on connections where its owner has `view`. If the dashboard is private, only its owner |
| Pause and delete one's own reports | any user |
| Create, rename and delete dashboards; arrange, retitle and remove cards; edit text cards | editor |
| See the folders | any user |
| Create, rename, move and delete folders | editor |
| See events, on charts and in the list | any user. Private events are shown only to their author, but an administrator who has the ID can change or delete one. Events from a question also need access to that question |
| Create, change and delete events, use a question as a source of events | editor who can see them. Only the author and administrators can make one private |
| Create an address for events, replace its secret, see and revoke one's own | editor. Administrators see and revoke all of them, but only the person who created one can replace its secret |
| Move something to another folder, which can share it, and change its tags | anyone who can edit it |
| Move something to one's own personal folder, give it to another owner | its owner or an administrator, who must also be able to edit it |
| Let a question read a private one | only if both are private to the same person |
| Add a private question to a dashboard | only if the dashboard is private to the same person |
| List what is private to others | administrator |
| See the library, dashboards and questions as an editor or a viewer, without that person's private items | administrator who is signed in, not a token. Until the look ends, everything else is refused |
| See which excessive rights a connection's database user has | administrator |
| Rename and merge tags | administrator |
| Add a question to a dashboard | editor with `view` on the question's connection |
| Add, change, map or delete a filter | editor with `view` on the connection of every card that the filter is mapped to, before or after the change |
| Choose what a click on a card does | editor with `view` on the question's connection, who can open the target. For the rows behind a value, `explore` |
| Follow a click | anyone who can open the target, which checks access again. The rows behind a value need `explore` |
| Open a dashboard | any user. A private one, only its owner and administrators |
| See the names of its tabs | anyone who can open the dashboard |
| See a dashboard's cards | `view` on each card's connection; other cards show "no access" |
| See how many people cannot see the cards of a dashboard | editor, for the connections where they have `view`. Only administrators see the names |
| Show events to visitors | whoever creates the public link or saves the embed, for events in a team folder that are drawn on the dashboard |
| Create a public link | editor with `view` on every connection of what it shows, when public links are enabled and the dashboard is not private |
| See whether a dashboard has a working public link | editor |
| List and revoke public links | the link's creator, an editor who owns the dashboard, or an administrator |
| Embed a dashboard in other sites with signed tokens | editor with `view` on every connection of its cards, when embedding is enabled and the dashboard is not private |
| See the embed of a dashboard | editor who can see the dashboard |
| Stop the embed | whoever saved it last, the owner of the dashboard, or an administrator |
| Enable embedding, and create and delete the keys of other sites | administrator |
| Copy a dashboard | editor who can open it. The copy has the cards whose questions they have `view` for, and can include copies of the questions that they can edit |
| See which tables public links use | `explore` on the connection |
| Create, see and revoke one's own personal access tokens | any user, when tokens are enabled |
| Export files, or see what applying them would do | editor with a token that has `library:read`, for what they can see and change. For connections, groups and people, administrator with a token that has `admin:read` |
| Apply files with questions, dashboards, folders and events | editor with a token that has `files:write`, including for public content |
| Apply files with connections, groups and people | administrator with a token that has `admin:write`. It cannot create or change administrators |
| Create service tokens, see and revoke all tokens | administrator |
| Import from Metabase or Redash | administrator |
| Manage connections, users, grants, groups and settings; see all history, schedules and audit events; change the owner of a schedule, an alert or a report, pause it and start it again; delete an alert or a report; cancel anyone's query | administrator |

### Roles and access levels

- While a group decides someone's role, nobody can change it by hand. A group can give the administrator role only if the operator allows it.
- A sign-in never takes the role from the last administrator who can sign in.
- Resources that a user cannot access return `404`, the same as missing ones. `403` is only for users who can see a resource but may not perform the operation.
- Editing a question needs the level for its kind on both its current and its new connection. Any editor with that level can edit it, not only its author.
- The schema browser and the query builder leave out `pg_catalog`, `information_schema` and other system schemas. `pg_stat_activity`, for example, would show other people's SQL to someone who only has `explore`.
- PostgreSQL errors can quote the query, so people who may not see a question's SQL get a general message. The SQLSTATE is in the history for administrators, and in responses of the public API.
- The history shows an execution's SQL only if the user's current level allows it: `explore` for builder runs, `sql` for SQL runs. It shows the question's name only with `view`. Without these, an entry has only the time, duration and outcome. If the question is now private to someone else, its name and SQL are hidden, even after it was permanently deleted. Searching your own history finds only what you can see there.
- While an administrator looks as someone else, the session has that person's role, access and email, but shows nobody's private items. Only routes that explicitly allow it work. The look ends when its time is up, or when either person signs out, is deactivated or gets a different role.
- Concurrent runs of the same saved question with the same parameter values can share one query. Between different people, this happens only on connections that do not expose the user's identity, so row-level security cannot leak rows from one user to another. Each person's access is still checked. Runs with access tokens are shared only within one token, and runs by visitors only within one public link or embed.

### Public links and embeds

- Every request through a public link checks that public links are enabled, that the link has not expired, that its dashboard is neither private nor archived, and that its creator is still an active editor or administrator.
- Visitors always have the role `viewer`. A public link runs with its creator's current access, capped at `view`. If the creator loses access to a connection, its cards are left out, and a link with no questions left to show stops working.
- For an embed, the signed token replaces the link. Plotgres checks its key, its expiry, the embed, and a value for each signed filter. Visitors can change only the filters that the embed leaves open to them. They see a card with a question only if every signed filter applies to it.
- Visitors can use the click of a card only if all it does is set filters that they can see and change.
- A request through a public link can set only the dashboard's filters. All other parameters keep their defaults.
- Changing what a shared dashboard shows requires access to the data involved, so nobody can publish data they cannot see through someone else's link. The editor shows when a dashboard is public, and each change to a public dashboard is an audit event. Content added by someone who later loses access stays until it is removed or the link's creator loses access.
- Cards are never shown through a public link if their connection forbids it or exposes the user's identity, because a visitor has no identity to select rows by.

### Access tokens

- A personal token has the access that its owner has at that moment. A service token has its own role and grants, and neither groups nor the default level of a connection apply to it. Both are limited to their scopes.
- An administrator's token acts with the role of an editor and the level `sql` on every connection. A token sees private items only if they belong to its own user.
- Some tokens work only for `api_token_sign_in_days` after `users.last_sign_in_at`: those of people who have no password, cannot use it, or had access from a group at a provider after their last sign-in (`users.groups_confirmed_at`). With access from a group, they also work only for `group_session_hours` after the provider last confirmed the groups. When the first of these times is up, the token pauses until the next sign-in. This is computed on each use and not stored.
- When a person authorizes an application, it gets a token of theirs. It works only at the MCP server, and only while the application's host is in `application_hosts` or `PLOTGRES_MCP_APPLICATION_HOSTS`. Until the application fetches the token, it appears in no list and does not count towards the token limit. A person can have 10 of these waiting. Any that are never fetched are deleted when a new token is created after their code has expired.
