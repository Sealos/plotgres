# HTTP API

<!--
title: The internal HTTP API of Plotgres
description: Reference for every route behind the Plotgres web app. It can change with any version, so use the public API for your own programs.
-->

This page lists every route that the web app uses to talk to the server. The two are released together, so this API can change with any version. For your own programs, use [the public API](public-api.md), which stays stable.

The routes on this page don't accept access tokens, except the two for [Git sync](#content-in-files). [Development](development.md#add-a-route) covers what all routes share: sessions, errors and content types. The [domain model](domain-model.md#permissions) has the rules behind the access levels.

## Routes

**Role** is the lowest role that can call the route: "any" is every signed-in user, and "public" needs no session. **Level** is the access level the user needs on the connection. Without `view` the response is 404, the same as for something that doesn't exist. If the user has `view` but the level or the role is too low, it is 403.

| Route | Role | Level |
|---|---|---|
| `GET` and `POST /api/setup`, `POST` and `DELETE /api/session` | public | |
| `POST /api/second-factor` | public, with an email and password in the body | |
| `GET /api/map` | any | |
| `POST /api/password-link/check`, `POST /api/password-link` | public, with the token in the body | |
| `POST /api/password-reset` | public | |
| `GET` and `PATCH /api/account`, `PUT /api/account/password` | any | |
| `POST`, `PUT` and `DELETE /api/account/second-factor` | any, for their own | |
| `POST /api/look` | administrator | |
| `DELETE /api/look` | any | |
| `GET` and `DELETE /api/account/sessions`, `DELETE /api/account/sessions/{id}` | any, for their own | |
| `GET` and `POST /api/users`, `PATCH /api/users/{id}` | administrator | |
| `POST /api/users/{id}/password-link`, `POST /api/users/{id}/invitation`, `PUT /api/users/{id}/password`, `DELETE /api/users/{id}/second-factor`, `DELETE /api/users/{id}/sessions` | administrator | |
| `GET /api/users/{id}/connections` | administrator | |
| `GET /api/sign-in`, `POST /api/sign-in/{provider}`, `POST /api/sign-in/{provider}/complete` | public | |
| `POST /api/sign-in/saml/acs`, `GET /api/sign-in/saml/metadata` | public | |
| `GET /api/account/identities`, `POST /api/account/identities/{provider}`, `DELETE /api/account/identities/{id}` | any, for their own | |
| `GET`, `POST /api/groups`, `GET`, `PUT`, `DELETE /api/groups/{id}`, `PUT /api/group-settings` | administrator | |
| `GET`, `POST /api/people-groups`, `GET`, `PATCH`, `DELETE /api/people-groups/{id}` | administrator | |
| `POST /api/people-groups/{id}/members`, `DELETE /api/people-groups/{id}/members/{user_id}` | administrator | |
| `PUT`, `DELETE /api/people-groups/{id}/connections/{connection_id}` | administrator | |
| `GET /api/users/{id}/groups` | administrator | |
| `GET` and `PUT /api/sign-in/settings` | administrator | |
| `GET /api/users/{id}/identities`, `DELETE /api/users/{id}/identities/{identity_id}` | administrator | |
| `GET` and `POST /api/account/themes`, `PUT /api/account/themes/chosen`, `PUT` and `DELETE /api/account/themes/{id}` | any, for their own | |
| `GET` and `POST /api/account/tokens`, `DELETE /api/account/tokens/{id}` | any, for their own | |
| `GET` and `POST /api/tokens`, `DELETE /api/tokens/{id}`, `GET` and `PUT /api/api-settings` | administrator | |
| `POST /api/oauth/check`, `POST /api/oauth/agree` | any | |
| `POST /api/oauth/token` | public, for applications | |
| `GET /api/connections`, `GET /api/connections/{id}` | any | `view` |
| `POST /api/connections`, `PUT` and `DELETE /api/connections/{id}` | administrator | |
| `POST /api/questions/{id}/parameters/{name}/choices` | any | `view` |
| `POST /api/dashboards/{id}/filters/{filter_id}/choices` | any | `view` on the connection of the list |
| `POST /api/choices` | editor | `explore` for a column |
| `POST /api/connections/identity-setup`, `POST /api/connections/ssh-host-key` | administrator | |
| `POST /api/connections/test`, `POST /api/connections/{id}/test` | administrator | |
| `POST /api/connections/{id}/rights` | administrator | |
| `PUT /api/connections/{id}/rights/hidden` | administrator | |
| `GET /api/connections/{id}/grants`, `PUT` and `DELETE /api/connections/{id}/grants/{user_id}` | administrator | |
| `POST /api/connections/{id}/run`, `POST /api/connections/{id}/export` | editor | `sql` |
| `POST /api/connections/{id}/preview` | editor | `explore` |
| `GET /api/connections/{id}/schema`, `POST /api/connections/{id}/schema/refresh` | editor | `explore` |
| `GET /api/connections/{id}/materialized-view` | editor | `explore`, and `sql` for the definition |
| `POST /api/connections/{id}/column-values` | editor | `sql` |
| `GET /api/imports/sources`, `POST /api/imports/preview`, `POST /api/imports` | administrator | |
| `GET /api/connections/{id}/foreign-servers`, `POST .../sql`, `POST .../check` | administrator | |
| `POST /api/connections/{id}/builder/compile`, `.../choices`, `.../steps`, `.../json-keys` | editor | `explore` |
| `POST /api/connections/{id}/builder/run`, `.../builder/export` | editor | `explore` |
| `GET /api/questions`, `GET /api/questions/{id}` | any. Here and below, private questions are only for their owner and administrators | `view` |
| `POST /api/questions`, `PUT` and `DELETE /api/questions/{id}` | editor | `sql`, or `explore` for the kind `builder` |
| `GET /api/questions/{id}/versions`, `POST /api/questions/{id}/versions/{version}/restore` | editor | the level to edit the question, on its current connection and on that of the version |
| `POST /api/questions/{id}/run`, `POST /api/questions/{id}/export` | any | `view` |
| `GET /api/questions/{id}/schedule` | any | `view` |
| `PUT /api/questions/{id}/schedule`, `DELETE /api/questions/{id}/schedule` | editor | the level to edit the question |
| `GET` and `POST /api/questions/{id}/alerts`, `POST /api/questions/{id}/alerts/test` | any | `view` |
| `GET /api/lists`, `POST /api/lists`, `POST /api/lists/read` | editor | `explore` to create one. `GET` returns the lists of connections with `explore` |
| `GET /api/lists/{id}`, `GET /api/lists/{id}/usage` | editor. A private list is only for its owner | `explore` |
| `PUT /api/lists/{id}`, `DELETE /api/lists/{id}`, `POST /api/lists/{id}/share` | editor. A private list is only for its owner | `sql`, or `explore` for the owner |
| `GET /api/alerts` (your own), `GET /api/alerts/{id}`, `GET /api/alerts/{id}/checks`, `DELETE /api/alerts/{id}` | any, for their own. Administrators for all | |
| `PUT /api/alerts/{id}` | the owner | `view` |
| `POST /api/alerts/{id}/mute`, `.../pause`, `.../resume` | the owner | |
| `GET /api/alerts/all` | administrator | |
| `GET /api/dashboards`, `GET /api/dashboards/{id}` | any | |
| `GET` and `POST /api/dashboards/{id}/reports`, `POST /api/dashboards/{id}/reports/preview`, `.../reports/test` | any | `view` for each card that is included |
| `GET /api/reports` (your own), `GET /api/reports/{id}`, `GET /api/reports/{id}/runs`, `DELETE /api/reports/{id}` | any, for their own. Administrators for all | |
| `PUT /api/reports/{id}`, `POST /api/reports/{id}/pause`, `.../resume` | the owner | |
| `GET /api/reports/all` | administrator | |
| `POST /api/dashboards`, `PUT /api/dashboards/{id}` | editor | `view` for each question that is added, and for every card of a filter that is changed |
| `POST /api/dashboards/{id}/copy` | editor | cards without `view` are left out |
| `DELETE /api/dashboards/{id}` | editor | |
| `GET /api/dashboards/{id}/versions`, `POST /api/dashboards/{id}/versions/{version}/restore` | editor | `view` for each card that comes back. The others are left out |
| `POST /api/dashboards/{id}/cards/{card_id}/run` | any | `view` |
| `GET /api/folders` | any | |
| `POST /api/folders`, `PATCH` and `DELETE /api/folders/{id}`, `GET /api/folders/{id}/usage` | editor | |
| `GET /api/events` | any | |
| `POST /api/events`, `PUT` and `DELETE /api/events/{id}` | editor | |
| `POST /api/event-questions`, `PUT` and `DELETE /api/event-questions/{id}` | editor | `view` |
| `POST /api/event-questions/{id}/run` | any | `view` |
| `GET` and `POST /api/event-addresses`, `DELETE /api/event-addresses/{id}` | editor, for their own. Administrators for all | |
| `POST /api/event-addresses/{id}/secret` | the editor who created it | |
| `POST /api/incoming-events`, `POST /api/incoming-events/{secret}` | anyone with the secret of an address. Sessions are ignored | |
| `POST /api/library/move`, `POST /api/library/transfer` | editor. The owner or an administrator for a transfer, and for anything that is or becomes private | the level to edit each question |
| `POST /api/library/move/preview`, `POST /api/library/transfer/preview` | editor | |
| `POST /api/library/archive`, `.../restore`, `.../delete` | editor. The owner or an administrator to delete permanently | the level to edit each question |
| `GET /api/library/archive`, `GET /api/library/owners` | editor | |
| `GET /api/people` | any. Viewers get only themselves | |
| `GET /api/library/search`, `GET /api/library/items`, `GET /api/library/facets` | any | `view` for each question |
| `POST /api/library/favourite`, `GET /api/questions/{id}/usage` | any | `view` |
| `GET /api/dashboards/{id}/usage` | any | |
| `GET /api/dashboards/{id}/audience` | editor | |
| `GET /api/first-steps` | administrator | |
| `GET /api/library/private` | administrator | |
| `POST /api/tags/rename` | administrator | |
| `GET` and `POST /api/dashboards/{id}/share-links` | editor | `view` for each card that a new link would show |
| `DELETE /api/share-links/{id}` | whoever created it, an editor who owns the dashboard, or an administrator | |
| `GET /api/share-links/{id}/tables` | the editor who created it or owns the dashboard, or an administrator, as long as they can see the dashboard | |
| `GET /api/dashboards/{id}/public-tables` | editor | cards without `view` are left out |
| `GET /api/connections/{id}/public-tables` | editor | `explore` |
| `GET /api/share-links`, `GET` and `PUT /api/sharing` | administrator | |
| `GET` and `PUT /api/embedding`, `POST /api/embedding/keys`, `DELETE /api/embedding/keys/{id}` | administrator | |
| `GET`, `PUT` and `DELETE /api/dashboards/{id}/embed` | editor | `view` for each card, to save |
| `GET /api/embed/dashboard`, `GET /api/embed/map`, `POST /api/embed/cards/{key}/run`, `POST /api/embed/filters/{name}/choices` | public, with the signed token of the other site in a header | |
| `GET /api/public/dashboard`, `GET /api/public/map`, `POST /api/public/cards/{key}/run`, `POST /api/public/filters/{name}/choices` | public, with the token of the public link in a header | |
| `GET /api/executions` (your own), `POST /api/executions/{id}/cancel` | any | |
| `GET /api/executions/all` | administrator | |
| `GET /api/schedules`, `PUT /api/schedules/{id}/owner`, `POST /api/schedules/{id}/pause`, `POST /api/schedules/{id}/resume`, `GET /api/schedule-runs` | administrator | |
| `GET /api/audit-events` | administrator | |
| `GET /api/email`, `POST /api/email/test`, `GET /api/deliveries` | administrator | |
| `GET`, `PUT` and `DELETE /api/slack`, `POST /api/slack/test` | administrator | |
| `GET /api/slack/channels` | any | |
| `GET`, `PUT` and `DELETE /api/sql-help`, `POST /api/sql-help/test` | administrator | |
| `POST /api/connections/{id}/sql-help`, `POST /api/connections/{id}/sql-help/preview` | editor | `sql` |
| `GET` and `POST /api/webhooks`, `PUT` and `DELETE /api/webhooks/{id}`, `POST /api/webhooks/test` | administrator | |
| `GET /api/webhooks/names` | any | |
| `POST /api/files/export`, `POST /api/files/apply` | an access token, sent by [the command for Git sync](#content-in-files) | that of the token's owner |
| `GET /api/files/managed/{kind}/{id}` | editor. Administrators for a connection, a group or a user | the level to edit a question |

The `Plotgres-User-Id` header can name the user a request is meant for. All tabs of a browser share one session, so if someone else has signed in since, the response is 409 `other_user` and nothing happens. The web app always sends the header, except when signing in and when asking who is signed in.

A `PUT` replaces the whole resource. Questions and dashboards send back the `version` that was edited, and get 409 `version_conflict` if someone else has saved in the meantime.

## Users

### Accounts

- `POST /api/users` takes `email`, `name` and `role`. It returns the user and a `password_link`: `{"token", "expires_at"}`. With `"send_email": true` the link goes to the user by email and is missing from the response. Scripts can send a `password` instead, and then there is no link. While password sign-in is turned off there is no link either, and the email says how to sign in.
- `PATCH /api/users/{id}` changes any of `email`, `name`, `role` and `active`. A new role applies from the next request. Deactivating someone ends all their sessions, but keeps their grants and everything they made.
- The last administrator who can sign in can't be deactivated or lose the role: 409 `last_administrator`. Someone who hasn't chosen a password yet (`has_password` is false) doesn't count.
- `last_sign_in_at` is null if no sign-in is recorded. The user may still have signed in with an old version that didn't record it, because the update could only use sessions that were still open. Changing your own password counts as a sign-in, since it starts a new session.
- `GET /api/users/{id}/connections` lists every connection with its `default_access`, the user's `grant` (null if the default applies) and the resulting `access`. To change it, use the grant routes of the connection.
- `PATCH /api/account` changes only the `name`. The email is used to sign in and by row-level security, so only administrators can change it.
- `GET /api/account` and the response to a sign-in include the user's `theme`.
- `DELETE /api/account/sessions` ends all your sessions except the current one.

When a session ends or expires, a user is deactivated, or a role or access level becomes too low, the queries that depended on it are cancelled within about a second. A request that was accepted earlier gets 401, 403 or 404 if its body arrives after that. Changes, including those to connections and grants, are refused with 401 or 403 if the session or the administrator role ended while the request was in progress.

### Password links and invitations

A password link opens `/choose-password#<token>`. The part after `#` never reaches a server or a proxy, and the token appears in no other response and in no log. Only its hash is stored.

A link works once, within 24 hours. It stops working earlier if there is a newer link, an administrator sets a password, or the user is deactivated or gets another email or role. A new name doesn't affect it. Every token that doesn't work gets the same 403 `invalid_password_link`, and counts as a failed attempt of its IP address, like a failed sign-in.

- `POST /api/users/{id}/password-link` resets the password. The old password and all sessions of the user end immediately, before the link is used. It returns the new link, or 204 with `"send_email": true`.
  - Send `{"has_password"}` with what the client knows about the user. If that is out of date, the response is 409 `password_changed`, so that you don't remove a password the user has just chosen.
  - `disconnect_providers` decides whether the user's sign-in providers are disconnected too. The default is true if there is a password to reset, and false if there is none.
  - For a deactivated user it is 409 `user_inactive`.
- `PUT /api/users/{id}/password` takes `{"password"}` and is meant for scripts. It ends all sessions and links of the user, and disconnects their sign-in providers unless `disconnect_providers` is false.
- `POST /api/users/{id}/invitation` resends the email that explains how to sign in, while password sign-in is turned off. It returns 204 and replaces an invitation that is still waiting to be sent. Errors: 409 `signed_in_before` if the user has already signed in, `email_does_not_connect` if their email can no longer connect them to a provider, `user_inactive`, and `password_sign_in_on` while passwords work. The errors of `send_email` apply too.
- `send_email` is 409 `email_not_configured` without email, and 422 `recipient_not_allowed` for a domain that isn't allowed. While password sign-in is turned off, creating or inviting a user is 422 `no_provider_for_email` if no provider can connect the email, with or without `send_email`. Nothing is changed in any of these cases.
- `POST /api/password-reset` takes `{"email"}` and returns 204 whether or not the account exists. If it does, the user gets a link that works for one hour, unless they have no password and are connected to a provider. Their password, sessions and any link from an administrator stay valid until the new link is used. Too many requests from one IP address get 429 `too_many_requests`. `password_reset` in `GET /api/setup` says whether resets are available, which needs email and password sign-in.
- `POST /api/password-link/check` takes `{"token"}` and returns the `email` and `name` of its user without using the link. `disconnects_providers` says whether using it will disconnect sign-in providers, which is the case if the user has some and requested the link themselves.
- `POST /api/password-link` takes `{"token", "password"}`. `disconnect_providers` defaults to true for a link the user requested, and to false for one from an administrator. The route doesn't sign the user in. The page does that with `POST /api/session`, unless someone else is signed in at that browser, so a second factor is still asked for.

`PUT /api/account/password` changes your own password and ends all your sessions except the current one. That session gets a new cookie, and the old cookie stops working. Its running queries and requests that were already accepted continue. Administrators also change their own password this way; resetting it is 403 `own_password`.

### Sign-in and two-factor authentication

- `POST /api/session` takes `email`, `password` and, if the user has a [second factor](security.md#two-factor-authentication-2fa), `code`: six digits from the app, or a recovery code. The server keeps no state between attempts, so send everything together. Errors: 403 `second_factor_required` without the code, 403 `wrong_code` for a wrong or used one, and 429 `codes_stopped` after too many wrong ones.
- If a second factor is required and the user has none, it is 403 `second_factor_setup_required`. Then call `POST /api/second-factor` with `email` and `password`. It returns the `secret` for the app, its `address` for a QR code, and a `ticket` that is valid for 15 minutes. `POST /api/session` with this `ticket` and a `code` from the app saves the second factor, signs the user in and returns the `recovery_codes`, which are shown only once.
- `POST /api/account/second-factor` starts the same setup for a signed-in user. It takes the `password`, plus a `code` if there is already a second factor. `PUT` with `ticket` and `code` saves it and returns the `recovery_codes`. `DELETE` takes `password` and `code`, and is 409 `second_factor_is_required` while everyone needs one. `PUT` and `DELETE` end the user's other sessions, but keep their access tokens.
- Creating a token, connecting a provider, allowing an application and creating an embedding key also take a `code`, and are 403 `second_factor_required` without it. `needs_code`, next to `needs_password`, tells you in advance. For a signed-in user, a correct code from the app that was already used is 403 `code_used` instead of `wrong_code`, and doesn't count as a wrong one. A used recovery code is `wrong_code`.
- `DELETE /api/users/{id}/second-factor` lets administrators reset someone else's second factor, and ends that user's sessions. For their own it is 403 `own_second_factor`. `has_second_factor` of a user says whether there is one.
- `PUT /api/sign-in/settings` takes `{"second_factor_required"}` and returns the same as `GET`. It is 409 `own_second_factor_first` if the administrator signed in with only a password, and 409 `set_by_environment` if an env variable decides.
- `POST /api/setup` returns `signed_in`. It is false if a second factor is required, because the first administrator then sets it up while signing in.

### View as someone else

`POST /api/look` takes `{"user_id"}`, lets this session see Plotgres [as that user](security.md#see-plotgres-as-somebody-else), and returns `ends_at`. It is 422 `look_as_administrator` for an administrator, and 404 for someone who isn't active.

From then on, all responses are the ones that user would get, without what is private to them. `GET /api/account` returns the user, with a `look` that has its `id`, `by` (the administrator) and `seconds_left`. Only the routes for looking around work: the lists of the library, dashboards, questions and events, running cards and questions, and the choices of their filters. Everything else is 403 `only_looking`.

`DELETE /api/look` and signing out both end it. In the meantime, a request that names the administrator in `Plotgres-User-Id` gets 409 `other_user`, except for these two routes. Afterwards it is the other way round: a request that still names the user gets the 409.

### Themes

A `theme` is either `{"ready": "fjord"}` for one of the [built-in themes](daily-use.md#colour-themes), or `{"own": {…}}` with one the user made.

- `GET /api/account/themes` returns the current theme as `chosen`, the user's own `themes`, and `most`, the highest number of themes a user can have. The routes that change something return the same.
- `POST /api/account/themes` takes a theme [in the format for sharing](daily-use.md#share-a-theme) and selects it. `PUT /api/account/themes/{id}` replaces one. An invalid field is 422 with its name in the code, such as `invalid_accent`, and an unknown one is `unknown_field`. A theme larger than 4 KB is 413, and one too many is 409 `too_many_themes`.
- `PUT /api/account/themes/chosen` takes `{"ready"}` or `{"id"}`. If you delete the current theme, Plotgres goes back to `butter`.

## Sign-in through a provider

`{provider}` is `oidc`, `google`, `microsoft` or `saml`. One that isn't configured is 404. [Sign-in providers](sign-in.md) has the rules.

1. `GET /api/sign-in` returns `password`, which says whether passwords work, and `providers`, each with `id` and `name`.
2. `POST /api/sign-in/{provider}` takes `{"return_to"}`, a path in Plotgres, and returns the `url` of the provider. It sets a cookie that lasts 10 minutes. A `return_to` that leads outside Plotgres becomes `/`.
3. The provider sends the browser to `/sign-in/{provider}/callback`. That page passes `code`, `state`, `iss` and `error` on to `POST /api/sign-in/{provider}/complete`, which sets the session and returns `return_to`. This works once, and only in the browser that started it.

SAML has a different third step. The provider makes the browser post a form with `SAMLResponse` and `RelayState` to `POST /api/sign-in/saml/acs`. This is the only route that accepts a form from another site. It checks and changes nothing, and returns an HTML page that leads to `/sign-in/saml/callback`; its errors are HTML pages too. The callback page then sends `{"response", "state"}` to `POST /api/sign-in/saml/complete`. `GET /api/sign-in/saml/metadata` describes Plotgres to the provider and needs no session.

- `POST /api/account/identities/{provider}` takes the current `password` and starts the same flow. At the end, the provider is connected to the user who started it, as long as the session is still theirs. It is 401 `sign_in_required` if the session has ended, and 403 `other_person` if someone else is signed in.
- `DELETE` disconnects a provider. If an administrator does it for a user, that user's sessions end too. The email doesn't reconnect the user afterwards. With either route, you can't disconnect your own last way to sign in: 409 `only_way_in`.
- `has_identity` of a user says whether they can sign in through a provider with the current settings. `connected_providers` lists all that are connected.
- `connect_by_email` says whether the user's email can connect their next sign-in. The first connection, a disconnection, a deactivation and an activation all set it to false. To set it to true, send `PATCH /api/users/{id}` with `allow_email`, the user's email. That is 409 `email_changed` if the user has another email, and 409 `user_inactive` if they are deactivated and the same request doesn't activate them. `can_allow_email` says whether it would have any effect.
- `GET /api/sign-in/settings` has a `problem` for a provider nobody can currently sign in with, such as a SAML provider whose metadata has expired.
- While password sign-in is turned off, every route about passwords returns 403 `password_sign_in_off`, and `POST /api/users` returns no `password_link`.

### Groups at a provider

[Groups](sign-in.md#groups) at a provider can give people a role and access to connections. These routes are for administrators.

- `GET /api/groups` returns:
  - `providers`: those whose groups are read
  - `groups`, each with `id`, `provider`, `group` (its name), `role` or null, `role_from_environment`, `members` (how many people were in it at their last sign-in) and `access`, a list of `connection_id`, `name` and `access`
  - `session_hours`: null without a limit
  - `unread`: people whose groups couldn't be read at their last sign-in
  - `kept`: people who are still administrators only because nobody else could sign in as one
- `GET /api/groups/{id}` returns one group and its `people`, each with `id`, `name`, `email`, `role` and `active`.
- `POST /api/groups` takes `{"provider", "group", "role", "access": [{"connection_id", "access"}]}`, with a `role`, `access` or both. It is 409 `group_taken` if the group already exists here, and 422 `administrators_not_allowed` for the administrator role unless a server setting allows it.
- `PUT /api/groups/{id}` replaces `role` and `access`, and `DELETE` removes the group. Both apply immediately to its members, and to anyone who only keeps a role because of it. Errors: 409 `role_from_environment` for a role from the server's configuration, and 409 `last_administrator` if nobody could administer Plotgres afterwards.
- `PUT /api/group-settings` takes `{"session_hours"}`, from 1 to 720, or null.

These fields of a user are about groups:

- `role_groups`: the groups that give them their role
- `role_by_hand`: the role an administrator gave them, while something else decides
- `role_held`: why they keep a role that no group gives them any more
- `role_held_for_good`: true if signing in again won't take that role away, because Plotgres no longer reads the provider's groups or the provider has another issuer
- `group_account`: `active` or `ended` for someone who only has an account because of a group

Changing the `role` is 409 `role_from_group` while a group decides it. If the role is only held, the user gets exactly the role you send, or the same error if a group gives them another one.

An identity has `groups_read_at`, `group_count` (null if the provider was only asked about the groups configured here) and `groups_problem`: `unreadable`, `too_many`, `not_sent`, `not_answered` or `outdated`. `groups_ended_by_password` is true if a sign-in with a password ended what the groups gave, which lasts until the user signs in with the identity again.

`GET /api/users/{id}/connections` has `groups` for each connection. `GET /api/connections/{id}/grants` has `groups` and `members`, one entry for each person and group, separate from the grants. Their `access` is that of the group, before the role limits it, and `active` says whether the person can sign in. [Groups made in Plotgres](#groups-that-are-made-in-plotgres) are included, with a null `provider`.

Signing in is 403 `no_group` for someone whose account ended with their last group.

<a id="groups-that-are-made-in-plotgres"></a>

### Groups made in Plotgres

[ADR 33](adr/0033-groups-of-people.md) has the rules. Every change applies immediately.

- `GET /api/people-groups` returns `groups`, each with `id`, `name`, `created_at`, `members` (how many people are in it) and `access`, a list of `connection_id`, `name` and `access`. `GET /api/people-groups/{id}` returns one group and its `people`.
- `POST /api/people-groups` and `PATCH /api/people-groups/{id}` take `{"name"}`. It is 409 `name_taken` if another group has the name, regardless of case.
- `POST /api/people-groups/{id}/members` takes `{"user_ids"}`, up to 1,000. People who are already in the group stay. If one of the users doesn't exist, it is 404 and nobody is added.
- `PUT /api/people-groups/{id}/connections/{connection_id}` takes `{"access"}`: `view`, `explore` or `sql`. `DELETE` removes that access.
- `GET /api/users/{id}/groups` lists the groups of both kinds that a user is in, including those that give nothing, with `id`, `provider` (null if it was made here) and `group`.

## Email

- `GET /api/email` returns `{"settings"}`, without the password. It is null if email isn't configured.
- `POST /api/email/test` sends a message to the administrator who calls it, and waits for the SMTP server. If that fails, 422 `email_failed` says why. All administrators together can do this 5 times a minute on each instance.
- `GET /api/deliveries` lists the messages, newest first and 50 at a time, with `next_before` as in the [history](#history). `?user_id=` returns only the emails about the account of one user. The text of a message isn't stored. Each entry has:
  - `channel`: `email`, `slack`, `teams` or `webhook`
  - `status`: `waiting`, `sent`, `failed` or `cancelled`
  - `next_attempt_at`: null unless it is waiting for another attempt, so also while it is being sent
  - `error`: why the last attempt failed

## Slack

- `GET /api/slack` returns `{"settings"}`, which is null if Slack isn't connected. The settings are `method` (`webhook` or `bot_token`), `default_channel`, `channels` (which includes the default one) and `source` (`environment` or `app`). For a webhook, `default_channel` and `channels` are empty. The token and the webhook address are never returned.
- `PUT /api/slack` takes `method`, `secret`, `default_channel` and `channels`, and returns the same as `GET`. Leave out `secret` to keep the stored one. If the `method` changes you have to send it: otherwise 422 `secret_required`.
- `DELETE /api/slack` removes everything. It returns 204 even if there is nothing to remove.
- `PUT` and `DELETE` are 409 `slack_set_by_server` if env variables configure Slack. `PUT` and the test are 409 `public_url_required` without `PLOTGRES_PUBLIC_URL`.
- `POST /api/slack/test` takes `{"channel"}`, one from the list, or nothing for the default one, and waits for Slack. If that fails, 422 `slack_failed` says why. All administrators together can do this 5 times a minute on each instance.
- `GET /api/slack/channels` is for anyone who chooses where a message goes. It returns `channels` and `default`, which is null if Slack isn't connected. For a webhook, the only channel is `webhook`.

## Microsoft Teams and webhooks

Both use named addresses, and `channel` is `teams` or `webhook`. [Webhooks](webhooks.md) describes what is sent to them.

- `GET /api/webhooks` returns `teams` and `webhook`. Each has a `source` (`environment` or `app`) and `webhooks` with `id` and `name`. `id` is null if the environment sets them. No response contains an address.
- `POST /api/webhooks` takes `channel`, `name` and `address`. It returns 201 with `id`, `name` and `signing_secret`, which is null for Teams and never shown again. Errors: 422 `invalid_name`, `name_taken` or `invalid_address`, and 409 `too_many_webhooks` above 100 for each channel.
- `PUT /api/webhooks/{id}` takes `address`, or null to keep the stored one, and `new_signing_secret`. It returns the same as `POST`, with a `signing_secret` only if a new one was created. The name can't change, because alerts and reports refer to it. If the encryption key of the stored values is gone, it is 422 `address_required` without an address, and for a webhook `signing_secret_required` without `new_signing_secret`.
- `DELETE /api/webhooks/{id}` also ends the messages waiting for it. They become `failed`, and a new webhook with the same name doesn't get them.
- Changes are 409 `webhooks_set_by_server` if env variables set the addresses of the channel. `POST` and the test are 409 `public_url_required` without `PLOTGRES_PUBLIC_URL`.
- `POST /api/webhooks/test` takes `channel` and `name`, and waits for the response. If it fails, 422 `webhook_failed` says why, without the address. All administrators together can do this 5 times a minute on each instance.
- `GET /api/webhooks/names` is for anyone who chooses where a message goes. It returns the names, as `{"teams": [], "webhook": []}`.

## Connections

### Secrets and TLS

The password is encrypted together with the host, port, user, TLS mode, CA certificate and SSH tunnel. If you change one of these on a connection with a stored password, you have to send the password again: otherwise 422 `password_required`.

- `password` is never returned. `has_password` says whether one is stored. In a `PUT`, `null` or a missing field keeps it, and an empty string removes it. A client whose copy of the connection may be out of date sends `null`.
- `client_certificate` and `client_key` are PEM and belong together. The certificate is returned, with `client_certificate_expires_at`. The key is not.
  - In a `PUT`, `null` or a missing `client_key` keeps the stored one. You have to send it again if the certificate or anything encrypted with the password changes: 422 `client_key_required`. An empty certificate removes both.
  - If the field contains anything other than certificates, such as the key, it is 422 `invalid_client_certificate`. The same check on `ca_certificate` is 422 `invalid_ca_certificate`.
  - If the database refuses the certificate, or it isn't valid at the moment, the response is 422 `data_server_client_certificate`, `data_server_client_certificate_expired` or `data_server_client_certificate_not_yet_valid`.
- `ssh_host`, `ssh_port`, `ssh_username`, `ssh_host_key` and `ssh_key` configure the SSH tunnel. An empty `ssh_host` means no tunnel, and clears the others.
  - The private key is never returned. In a `PUT`, `null` or a missing `ssh_key` keeps the stored one. You have to send it again if one of the other fields changes: 422 `ssh_key_required`. `ssh_key_passphrase` is used once and not stored.
  - `ssh_host_key` is one line with a public key, and is required: 422 `ssh_host_key_required`. The response has its `ssh_host_key_fingerprint`.
  - Tunnel errors are 422 `data_server_ssh_unreachable`, `data_server_ssh_host_key`, `data_server_ssh_authentication`, `data_server_ssh_forwarding` (the SSH server doesn't allow it) and `data_server_ssh_target` (it can't reach the database).
- `POST /api/connections/ssh-host-key` takes `{"host", "port"}` and returns the `host_key` the SSH server currently presents, with its `fingerprint`. Compare the fingerprint with one you trust before you use the key. Nothing is stored, and the call counts as a test.

### Settings

- `allow_server_programs` accepts a role that can run programs or write files on the database server. Without it, tests and queries return 422 `refused_runs_server_programs`.
- `forbid_stored_results` prevents results of questions from being [stored](#stored-results), and deletes the existing ones.
- `first_weekday` is `monday`, `sunday` or `saturday`, for periods such as `this-week`.
- `forbid_public_links` keeps the cards of the connection out of every [public link](#public-links), effective immediately.
- `forbid_value_suggestions` stops `column-values` [below](#schema) from returning any values, effective immediately.
- `allow_sql_help` allows the schema to be sent to the model of the [AI SQL assistant](#ai-sql-assistant).

You can leave out any of these. A `PUT` then keeps the stored value, and a new connection gets false, or `monday` for `first_weekday`.

A changed grant applies to the next request, and to running queries: those the user could no longer start end with `query_canceled`. All other settings apply from the next request.

Only administrators see the settings. Everyone else gets `id`, `name`, `access` and, if they can use the [AI SQL assistant](#ai-sql-assistant), `sql_help: true`.

### Tests

`POST /api/connections/{id}/test` tests the stored settings with the changes in the body, which can be `{}`. The rule about sending the password again applies here too.

A test also sets the time zone on the database server, whose list of time zones can differ from that of the metadata server. If it doesn't know the time zone, the response is 422 `data_server_time_zone`.

Each administrator can test 20 connections a minute: 429 `too_many_tests`. Saving a connection counts as well, unless the administrator has tested or saved the same host and port within the last minute.

### Rights of the role

`POST /api/connections/{id}/rights` checks what the database role of the connection can do besides reading. It changes nothing in the database, and Plotgres stores a summary as `rights_check`.

- `role` is the role of the connection.
- `rights` has one entry for each kind of right:
  - `kind`: `attribute`, `member`, `owner`, `database`, `schema`, `table`, `sequence`, `function` or `file_function`
  - `can`: what it allows
  - `objects`: the first 20, with their total `count`
  - `source`: `itself`, `group` with the name of the `group`, or `public` for what every role has
  - `sql`: the statement that takes the right away. For a right from a group, it removes the role from the group
  - `run_as`: the role that can run this `sql`, or null if only a superuser can
  - `group_sql`: for a right from a group, the statement that takes it from everyone in the group instead. Otherwise null
- `cut` is true if there are more than 2,000 privileges.
- `refusal` says why Plotgres doesn't use the connection, or is null. `warnings` are the ones a test gives about Plotgres's own data.

`GET /api/connections` and `GET /api/connections/{id}` return the summary of the [last check](security.md#check-what-the-role-can-do) to administrators, as `rights_check`:

- `checked_at`: null until the database has responded once
- `excess`: empty if the role can only read. Otherwise one entry for each `kind`, worst first: `controls_server`, `changes_data`, `creates_objects` or `other`. `hidden` is true if someone hid the warning. With `controls_server`, there are no other entries

`PUT /api/connections/{id}/rights/hidden` takes the `kinds` to hide the warning for, and returns 204. Any other kind that was found shows the warning. An unknown kind returns 422 `invalid_kinds`.

### Signed user identity

With `sign_user_identity: true`, the database can [check who runs a query](security.md#let-the-database-check-it).

- `POST /api/connections/identity-setup` returns a new `identity_key`, its `identity_key_id` and the `sql` for the owner of the database. Nothing is stored. `replaces` can list the identifiers of keys the SQL should remove.
- Send the `identity_key` with the connection when you test and save it. If you leave it out, the stored key stays. An empty string removes it, and so does `expose_user_identity: false`. If signing is on and there is no key, sent or stored, the response is 422 `identity_key_required`.
- A connection has the `identity_key_id` of its key, or an empty string. In the response to a test, `checks_identity` says whether it works, and `unused_identity_keys` lists up to 20 identifiers of keys in the database that no connection of this Plotgres uses.

## Schema

`GET /api/connections/{id}/schema` returns the schemas, tables, columns and keys the role of the connection can read. The fields are in `internal/catalog/catalog.go`. The first request reads them from the database, and later ones use a copy in memory until `POST /api/connections/{id}/schema/refresh` reads them again. Both return the same body. Each instance has its own copy, so a refresh doesn't reach the others. Changed connection settings apply everywhere immediately.

- `allowed`, of a column or a type, lists every value a `CHECK` of the table or the domain accepts. It is missing if there is no such constraint, if the list isn't certain, or if a very large schema has too many. Like the labels of an enum, these values are part of the schema and not data.
- A table has `some_columns` if the role can't read all of its columns.
- A foreign table has `foreign`, with the `server` and the `schema` and `table` there. Administrators also get `foreign_servers`, with the `host`, `port` and `database` of each.

Reading the schema can take a while, here and in the builder routes. If the user loses access in the meantime, it stops within about a second, and the response is 401, 403 or 404.

`GET /api/connections/{id}/materialized-view?schema=public&name=monthly_sales` reads the details of one materialized view: `size_bytes` including its indexes, `populated`, `analyzed_at` if the database knows when it last gathered statistics, and the `definition` for users with `sql`. If the view is locked for more than five seconds, for example by a refresh, the response is 422 `query_timed_out`.

`POST /api/connections/{id}/preview` takes `{"schema", "table"}` and returns a [result stream](#result-stream) with the first 100 rows of a table or view, in no particular order, and the columns the role can read. The limits of the connection apply, and the query is in the history as a built one. If the table doesn't exist or the role can't read it, the response is 422 `invalid_definition`. A materialized view that was never filled fails with `view_not_filled`.

### Column values

`POST /api/connections/{id}/column-values` takes `{"schema", "table", "column"}` and returns the `values` of a text or number column with at most 50 different ones, the most frequent first. `source` is `statistics` if PostgreSQL already knew them, and `rows` if they were read from the table.

Plotgres reads the table only if there are no usable statistics, for about a second at most, and only if the planner expects no more than 100,000 rows and no more work than reading about 80 MB. It never reads a foreign table that wasn't analyzed.

`values` is empty if:

- there are too many different values, or each occurs fewer than three times on average
- one of them has more than 60 characters or a line break
- the column is a number in a primary, unique or foreign key
- the type isn't text, a whole number or `numeric`
- reading takes too long
- the role can't read the column

With row-level security, everyone gets the values from their own rows. A response is cached in memory for five minutes for the user who asked, or until someone refreshes the schema.

<a id="help-with-sql"></a>

## AI SQL assistant

[ADR 54](adr/0054-help-with-sql.md) explains the design, and the code is in `internal/sqlhelp`.

`POST /api/connections/{id}/sql-help/preview` returns what would be sent and to whom, without sending it. `POST /api/connections/{id}/sql-help` sends it. Both take:

- `kind`: `describe`, `explain` or `correct`
- `question`: at most 2,000 characters. `describe` requires it, except in a preview
- `sql`: everything in the editor. `explain` and `correct` require it. It can take up at most half the size limit of a request: otherwise 422 `sql_too_long`. If everything together is too much, it is 422 `too_long`
- `error`, for `correct`: the `sqlstate`, and the `position` in `sql` as a character from 1, or 0
- `receiver`, for sending: the one from the preview. If it has changed since, the response is 409 `receiver_changed`, so nothing goes to a provider the user hasn't agreed to

Any other field is refused with 400, so that no data is sent by mistake.

A preview has the `receiver` with its `host` and `model`, and the `instructions` and the `message`, which are all the model gets. `tables_sent`, `tables_total` and `left_out` (at most 200 names) say which tables are described. `incomplete` is set if the database has more tables than Plotgres reads.

The response to sending is NDJSON. `{"state": "waiting"}` comes immediately and then every 10 seconds. The last line has either `answer` and `sent`, or `error` in the usual form. `answer` has `text` and `sql`, which is empty if the model proposed none, and `sent` has the same form as a preview. Closing the connection cancels the request to the model, and so does losing access.

Errors are 409 `sql_help_not_allowed` if the connection doesn't allow it, 409 `sql_help_off` without a model, and 429 `too_many_requests` above a limit.

For administrators:

- `GET /api/sql-help` returns `settings`, which is null without a model, and otherwise has `source` (`environment` or `app`), `provider`, `address`, `host`, `model` and `has_key`. It always returns `limits`, the names of the `connections` that allow the assistant, and the `usage` of the last `days`: 30, or fewer if the history is kept for less time.
- `PUT /api/sql-help` takes `provider`, `address`, `model` and `key`, and returns the same as `GET`. If you leave out `key`, the stored one stays, as long as the provider and address are the same: otherwise 422 `key_required`. An empty key means that the server needs none.
- `DELETE /api/sql-help` removes everything. `PUT` and `DELETE` are 409 `sql_help_set_by_server` if env variables configure the assistant.
- `POST /api/sql-help/test` takes `{}` and asks the model for one word. If it fails, 422 `sql_help_failed` says why. All administrators together can do this 5 times a minute on each instance.

## Other databases

These routes help to [combine databases](combine-databases.md) with `postgres_fdw`. They change nothing in a database: you run the SQL they return yourself.

- `GET /api/connections/{id}/foreign-servers` returns the `servers` of `postgres_fdw` in the database of the connection, each with `name`, `host`, `port`, `database`, `tables` and `readable_tables`. `available` says whether the extension is installed or can be.
- `POST .../foreign-servers/sql` writes the SQL for a new server.
  - It takes `host`, `port`, `database`, `tls_mode`, `certificate_file`, `server`, `local_schema` and `schemas`, a list of `{"name", "tables"}`. An empty list of tables means the whole schema.
  - `remote_role` is optional. Without it, each setup gets a new role name. To get the SQL of an earlier setup again, send its `setup` code.
  - It returns `there`, `here`, `undo_here` and `undo_there`, in the order in which you run them, plus the `setup`, the `remote_role`, the `owner` of the new tables and `notices` to read first.
  - The SQL contains `<password>` where a password belongs, and `<path of the certificate>` if `certificate_file` is needed and empty.
  - It is 422 `foreign_metadata` if a schema has the data of a Plotgres installation.
- `POST .../foreign-servers/check` takes `{"server"}` and reads one row from each of up to 50 of its tables. It returns `works` and `findings`. Each finding has a `state` (`ok`, `warning` or `failed`), a `message`, and sometimes `advice` and the `detail` from PostgreSQL.

## Imports

[ADR 41](adr/0041-import-from-other-products.md) explains the design.

`POST /api/imports/preview` reads Metabase or Redash and returns what an import would do. It takes `product` (`metabase` or `redash`), `address`, `key`, and these choices:

- `folder_id`: `personal`, or the folder that will contain the folders of the other product. Without it, everything is private.
- `connections`: a list of `{"id", "action", "connection_id"}`, where `id` is the database in the other product and `action` is `create`, `use` or `left_out`. The server proposes one for a database without an entry.
- `leave_out` and `overwrite`: lists of `{"kind", "id"}`. `overwrite` names items that were changed or deleted in Plotgres and should be imported again.
- `same_as`: the identifier of an earlier source whose address has changed.

It returns `connections`, `questions`, `dashboards` and `other`, messages to show to people about what is never imported. `problem` says why the import would fail, if the dry run found a reason. `tested` is true for versions 58 to 66 of Metabase, and for 10, 25 and 26 of Redash.

Each question and dashboard has:

- `result`: `converted`, `approximated` or `skipped`
- `action`: `create`, `update`, `unchanged`, `changed_here`, `archived_here`, `deleted_here`, `closed_there`, `left_out` or `none`
- `notes`, with a `text` and a `todo`
- `private`, with a `private_reason`
- `moves`: whether it leaves the personal folder
- `publishes`: whether an update shows others something that not everyone can see in the other product
- `ends` and `outside`: messages about what an update removes or stops, and about who else sees the item, as for a [restored version](#versions)
- `local_id`, once it is in Plotgres

`POST /api/imports` takes the same body plus `plan`, the fingerprint from the preview. It reads everything again, and is 409 `import_changed` if it would do something other than what the preview showed. The response has the same form as the preview. Either everything is imported or nothing.

Problems with the other product are 502: `source_unreachable`, `source_redirects`, `source_refused`, `source_certificate`, `source_too_slow`, `source_too_large` or `source_unexpected`. While another import is reading, it is 409 `import_busy`.

`GET /api/imports/sources` lists the installations something was imported from.

<a id="content-in-files"></a>

## Git sync

The [Git sync guide](files.md) describes the file format and the scopes, and [ADR 55](adr/0055-content-in-files.md) the design. The `plotgres` command uses the first two routes. They take a personal access token and no session, and the scope it needs depends on the `part`.

- `POST /api/files/export` takes `source`, the name for the files, and optionally `repository`, `part` (`library` or `administration`) and `only_managed`. It returns `files`, each with `kind`, `id`, `path` and `content`, and `left_out`, messages about what they don't include.
- `POST /api/files/apply` takes `files`, a list of `{"path", "content"}`, and optionally `part`, `archive_missing` and `take_over`. Without a `plan` it is a dry run. Send the `plan` from the dry run to apply the changes. If they would now be different, it is 409 `files_changed`.
  - It returns `source`, `plan`, `applied`, `changes`, and `problems`, each with a `path` and a `message`.
  - A change has `kind`, `id`, `name`, `path`, an `action` (`create`, `update`, `unchanged`, `stays`, `gone` or `archive`), the `fields` that get another value, `changed_here`, and `notes`, `ends` and `outside`, as for an import. `problem` says why it can't be applied. A single problem means that nothing is applied.
  - One request can have up to 5,000 files and 20 MB.
- `GET /api/files/managed/{kind}/{id}` is for the note in the web app. It returns `managed` with the `source`, the `repository` and the `path` of the file, or null if no file has the item. The kind is `folder`, `user`, `group`, `connection`, `question`, `dashboard` or `event`.

## Visualizations

The `visualization` of a question refers to columns of its result by name. Whether the result has them only shows when the question runs. Any setting you leave out is off, empty or the first of its choices.

`type` is `table`, `line`, `area`, `bar`, `pie`, `scatter`, `kpi`, `pivot`, `map`, `cohort`, `funnel`, `gauge`, `boxplot`, `histogram` or `regions`. These fields say what is drawn:

- `series` is a list of `{"column", "label", "color", "as_line", "right_axis"}`. It is required for every type except `map`, `boxplot`, `histogram` and `table`. A `table` can't have any.
- `x_column` is required for every type except `table`, `kpi`, `gauge`, `map`, `boxplot`, `histogram` and `cohort`.
- `group_column` splits the values into groups. `combine` says what to do with several rows for the same place on the chart, such as the same x value and group: `none`, `sum`, `average`, `min` or `max`.
- `compare_column` is for `kpi`, `show_totals` and `show_shading` are for `pivot`, and `stacked` is for `area` and `bar`.

### Chart types

- `funnel`: the steps are in `x_column`, in the order of the rows. It has one series.
- `gauge` shows its only series from the first row, between `y_min` and `y_max`. If one of them is missing, the number decides that end. `ranges` divides the gauge into up to 8 parts, `{"from", "label", "color"}`, sorted from the lowest to the highest `from`. Each part ends where the next one starts. `color` is `red`, `orange`, `green`, `blue` or `gray`. A gauge can have one entry in `goals`.
- `boxplot` draws a result with the columns `low`, `q1`, `median`, `q3`, `high`, `outliers`, `outlier_count` and `value_count`. You don't name them, and `series` is empty. `x_column` has the names of the boxes. Without it there is one box, from the first row. `y_min` and `y_max` are the ends of its scale.
- `histogram` draws a result with the columns `bin_from`, `bin_to` and `value_count`, one row per group. You don't name them, `series` is empty, and there is no `x_column`. All groups need the same width, and empty ones can be left out.
- `regions`: `x_column` has countries, by ISO code or name. It has one series, and `combine` applies if a country has several rows.
- `cohort` draws a result with the columns `cohort`, `people_in_cohort`, `periods_later`, `people`, `percent` and `is_over`. You don't name them, except for the only series, which is `percent` or `people`.
- `map` has its places in `x_column`, or in `latitude_column` and `longitude_column`. `size_column` sets the size of the points, `group_column` their colours, and `series` what is shown for a place.

A definition with a `cohort` can use the types `cohort` and `table`. It can also be a `line`, `area`, `bar` or `scatter` with `periods_later` as `x_column` and `cohort` as `group_column`, or a `pivot` of these two. `stacked`, `show_totals` and all other types are 422 `invalid_visualization`.

### Axes and formats

- `x_title`, `y_title`, `y_min` and `y_max` are for the axes. `show_legend` and `show_labels` turn on the legend and the labels.
- `right_axis` puts a series of a `line`, `area` or `bar` chart on the axis on the right. `as_line` draws a series of a `bar` chart as a line, and is required there for `right_axis`. Neither works with a `group_column`, and at least one series has to stay on the left. The right axis has its own `right_title`, `right_number_style`, `right_decimals`, `right_number_prefix` and `right_number_suffix`.
- `goals` is a list of up to 4 lines across a `line`, `area`, `bar` or `scatter` chart, or of one on a `gauge`: `{"label", "value", "column", "right_axis"}`, with either a `value` or a `column`.
- `hide_events` hides the [event markers](#events) on a chart over time. A dashboard has the same setting for all its charts.
- `number_style` is `auto`, `plain`, `compact` or `percent`, with `decimals` from 0 to 10, `number_prefix` and `number_suffix`. `date_style` is `auto`, `iso`, `short`, `long`, `month` or `year`.

### Table columns

`columns` has the settings of the table, in the order of its columns. Every type can have them. Each entry is `{"column", "label", "hidden", "width", "link", "colors"}`, plus the five settings for numbers and dates above. A column that isn't listed follows the one before it in the result.

`link` is null, `{"kind": "url", "url"}` or `{"kind": "dashboard", "dashboard_id", "filters"}`.

- A URL starts with `https://`, `http://` or `/`. The host has to be fixed, and values can come after it, as in `https://example.org/{{id}}`. An empty URL uses the value itself.
- For a dashboard, `filters` is a list of `{"filter_id", "column"}`. Responses also have the `dashboard_name`, and the `name` and `type` of each filter. If there is no `dashboard_name` or a `filter_id` is null, the link doesn't work, and only users who can edit the question get it.

`colors` is a list of `{"operator", "value", "color"}`, and the first rule that matches wins. The operator is `equals`, `not_equals`, `less`, `less_or_equal`, `greater`, `greater_or_equal`, `contains` or `is_empty`. The colour is `red`, `orange`, `green`, `blue` or `gray`.

## Dashboards

`cards` has all cards, on a grid of 12 columns.

- A card with an `id` is an existing one. Apart from its position, whatever you leave out stays as it is. Its kind and question can't change, so `question_id` is refused.
- A card without an `id` is new: `{"kind": "question", "question_id"}` or `{"kind": "text", "body"}`.
- Existing cards that aren't in the list are removed.

The `format` of a text card is `plain` or `markdown`, which supports [part of Markdown](daily-use.md#texts-on-a-dashboard). The default for a new card is `markdown`.

The `status` of a card is `ready`, `no_access`, `question_archived` or `question_deleted`. Unless it is `ready`, the card has only its identifier, kind and position, because even a title can reveal something.

### Tabs

`tabs` lists the tabs in order, each with an `id` and a `name`. It is empty if all cards are on one page. In responses, each card has a `tab_id`, and the cards are sorted by tab.

When you save a dashboard, send all `tabs`. One without an `id`, or whose `id` no longer exists, is new. Those missing from the list are removed. If the `tabs` field itself is missing, the tabs stay as they are.

The `tab` of a card is the name of a tab in the same request. If an existing card leaves it out, it stays where it is. A new card without one, and a card whose tab is removed, goes to the first tab. A duplicate name, or a card on a tab that doesn't exist, is 422 `invalid_tab`.

### Clicks

`click` on a question card says what happens when someone clicks on part of its chart. By default, a card offers the drill-down of questions made in the visual query builder. [ADR 46](adr/0046-going-deeper-with-a-click.md) explains the design.

```json
{"kind": "dashboard", "dashboard_id": "0f3c…", "values": [{"column": "country", "filter_id": "7b1d…"}, {"column": "month", "filter_id": "91aa…", "period": "month"}]}
```

- `kind` is one of:
  - `steps`: the default, drill-down
  - `none`
  - `rows`: shows the rows behind the part. It needs a `builder` question and `explore` on its connection
  - `filter`: sets filters of this dashboard
  - `dashboard`, with a `dashboard_id`
  - `question`, with a `question_id`
- `values` has at most 20 entries. Each names a `column` of the result and what receives its value: `filter` for the kind `filter` (the name of a filter of this dashboard in the same request), `filter_id` for `dashboard`, or `parameter` for `question`. If the target is a filter of the type `period` and the question doesn't say what a date stands for, set `period` to `day`, `week`, `month`, `quarter` or `year`.
- An existing card that leaves out `click` keeps the one it has. To remove it, send `{"kind": "steps"}`.
- An invalid click is 422 `invalid_click`, whether the target doesn't exist or the user can't see it. It is 409 `private_target` if others can open the dashboard but not the target.

In responses, `works` is set if a click does everything its author intended. Each value then has the `name`, `type` and `multiple` of what it sets, and `target_name` is the name of the target. `archived` means that the target is in an archive the user can see (`GET /api/library/archive`), and `target_name` is included then too. `hidden` means that the user can't see the target. Viewers only get clicks that work for them.

Visitors of public links and embeds only get `{"values": [{"column", "filter", "period"}]}`, and only if they can change each of these filters.

### Copies

`POST /api/dashboards/{id}/copy` takes a `name`, a `folder_id`, which can be `personal`, and `with_questions`. It returns 201 with the `id` and `name` of the copy, and what is different in it:

- `cards_left_out`
- `lists_left_out`: lists of values whose source the user can't use
- `clicks_left_out`: [clicks](#clicks) with a target the copy can't lead to
- `questions_shared`: questions the user can't copy

It is 409 `private_question` if a private question would end up on a dashboard that someone else can see. [ADR 37](adr/0037-richer-dashboards.md) has the rules.

### Filters

A filter passes its value to parameters of the questions on the cards. `filters` lists them in display order, at most 20:

```json
{"id": "0f3c…", "name": "since", "label": "From", "type": "date", "default_value": "2026-01-01", "locked": false}
```

- `id` identifies the filter. `name` is what mappings, runs and the URL of the page use, and has to be unique on the dashboard.
- Types and values are those of [parameters](#parameters), and so are `multiple` and `default_values`. An empty string counts as no value. A filter with several values needs parameters that accept several, and one with a single value fits both.
- A question card has `mappings`, such as `[{"parameter": "ordered_since", "filter": "since"}]`. A parameter can have one filter, and a filter can have many parameters, all of its own type. Anything else is 422 `invalid_filter`. A parameter that is declared but not used in the SQL or the definition counts as missing.

When you save a dashboard:

- A filter with an `id` changes the existing one, including its name. A filter without one, or whose `id` no longer exists, is new. Leave out `locked`. The names in `mappings` are the ones in the same request.
- `known_filters` has the `id` of every filter the client had loaded. A filter is removed only if it is in `known_filters` and not in `filters`. Any other missing filter stays, because access can change while someone edits. So without `known_filters`, no filter is removed.
- If `filters` is missing, the filters stay as they are, and so do the `mappings` of a card that leaves them out. The `mappings` of a card whose question is hidden or deleted are ignored.

To run a card, send `{"version": 3, "filters": {"since": "2026-02-01"}}`:

- `version` is that of the dashboard the client shows. If it is out of date, the response is 409 `version_conflict`, because the filters, defaults and mappings may have changed. Load the dashboard again. Without `version`, the card runs with the current state of the dashboard.
- A filter you leave out uses its default. If it has none, the default of the parameter applies. You can't set the parameters directly.
- The server checks the values: 422 `unknown_filter` for a filter the card doesn't have, `filter_required` if a required parameter gets no value, and `invalid_parameter_value`.
- A question can change after a filter was mapped to it. If it no longer uses the parameter, or the parameter has another type, the card returns 422 `filter_outdated` as long as the filter has a value or the parameter needs one. Otherwise its rows would be unfiltered without anyone noticing.

Some filters act on cards that a user can't see:

- A filter that only acts on such cards, or on cards whose question was deleted, isn't in the response. It stays when they save, whatever they send, and mappings to it are ignored. It is removed with the last card it acts on.
- An editor who gives another filter the same name gets 422 `filter_name_taken`. That way they can find out that a hidden filter has the name, but not its label, type, default or cards.
- If the filter also acts on a card they can see, it is `locked`: changing it or its mappings is 403 `filter_locked`.

## Versions

`GET /api/questions/{id}/versions` and `GET /api/dashboards/{id}/versions` return at most 11 `versions`, newest first, beginning with the current one. For the next page, pass `next_before` as `?before=`. It is null on the last page. `hidden` says whether there are versions the user can't see. [ADR 39](adr/0039-versions.md) explains the design.

Each version has its number as `version`, `saved_at`, `saved_by` with `id` and `name` (null if unknown), `saved_with_token`, `restored_from` (the version it restored, or null), and `content`:

- For a question, `content` has the fields that `PUT` takes, the `connection` with its name, and `source_question` with the `id` and name of the question it reads, if the user can currently see that. Dashboards that links lead to have their current names, or none.
- For a dashboard, it has `name`, `description`, `refresh_seconds`, `tags`, `filters`, `tabs` and `cards` as in `GET /api/dashboards/{id}`. The `question` of a card has only its `id` and current `name`.

`POST .../versions/{version}/restore` takes `{"version"}`, the current one, and saves the earlier version as the next one. It returns the same as `PUT` and has the same errors, including `version_conflict`. It adds three lists of messages to show to people:

- `left_out`: what couldn't be restored, such as a list of values whose question is gone, or a card the user can't see
- `ends`: what is removed or stops working, such as cards, tabs and filters the version doesn't have, public links to only a card that is removed, reports that use a removed filter, and embeds that show nothing afterwards
- `outside`: who else sees or uses it, such as people without an account through public links and embeds, and for a question also whatever reads its result

With `"preview": true` it changes nothing and returns only these three lists. Whatever would block a restore blocks its preview with the same error.

## Folders and tags

[ADR 17](adr/0017-library.md) explains the design.

### Folders

- `GET /api/folders` returns all `folders`: `{"id", "name", "parent_id"}`. The first one is the top folder, with a null `parent_id`. It can't be changed.
- `POST /api/folders` takes `name` and `parent_id`, which defaults to the top folder. `PATCH` takes either or both. Names are unique within a folder, regardless of case: 409 `folder_name_taken`. Folders can be 4 levels deep: 422 `folder_too_deep`.
- `DELETE /api/folders/{id}` is 409 `folder_not_empty` if the folder contains anything, which can be a question you can't see. With `?contents=move`, everything in it moves to the parent folder. With `?contents=archive`, its subfolders are deleted too, and everything you can edit goes to the archive. The rest moves to the parent folder.
- Questions and dashboards have a `folder_id`, also in lists. `POST` accepts it and `PUT` ignores it: use `POST /api/library/move`.
- The folder `personal` is the owner's own, visible only to them and to administrators. For everyone else, anything in it is 404. `owner` is the owner of a question or a dashboard, initially its author.

### Tags

An item can have 20 tags of up to 50 characters each, stored in lower case.

- `POST` and `PUT` of questions and dashboards accept `tags`. If a `PUT` leaves them out, they stay as they are.
- `known_tags` has the tags the client started from. If one of them has since disappeared, for example because it was renamed, it doesn't come back, and tags added in the meantime stay. For a new item, known tags are dropped if nothing you can see has them.
- `POST /api/tags/rename` takes `from` and `to`. If something already has the tag `to`, it is 409 `tag_exists`, unless `merge` is true.

### Move and transfer

`POST /api/library/move` moves up to 500 items into a folder, all or none. `folder_id` is required, so that nothing is shared by accident: `{"folder_id": "…", "items": [{"kind": "question", "id": "…"}, {"kind": "dashboard", "id": "…"}]}`.

- Only the owner and administrators can move something to `personal`, and they become its owner: 403 `not_owner` for anyone else. If an administrator takes a private dashboard, its private questions come along as in a transfer. A question on a dashboard that others can see is 409 `on_shared_dashboard`.
- Moving a dashboard with private questions out of `personal` is 409 `private_question`, unless `with_questions` is true, which moves them too. Adding a private question to a shared dashboard gives the same code. A question that is private to another user is 409 `private_to_others`.

`POST /api/library/transfer` takes the same `items`, an `owner_id` and `with_questions`. It is for the owner and administrators. Private items stay private, now to the new owner. With `with_questions`, the private questions on private dashboards are transferred too. If another private dashboard, a schedule or an alert of the old owner needs one of them, the new owner gets a copy and the dashboard uses that. The limit is 100 copies: 409 `too_many_copies`.

`POST /api/library/transfer/preview` takes `items` and returns what would happen: `moved` and `copied`, each with `id` and `name`. It also returns what stays with the person who created it: `reports` and `alerts` (your own, or all for an administrator), and the number of `public_links`. `GET /api/library/owners` lists everyone who can become an owner.

`GET /api/library/private` lists other people's private items, with their `kind` and `owner`.

### Archive

- `DELETE /api/questions/{id}`, `DELETE /api/dashboards/{id}` and, for several `items`, `POST /api/library/archive` move something to the archive. After that, all its routes return 404.
- `GET /api/library/archive` lists what you can restore, with `archived_at` and `archived_by`.
- `POST /api/library/restore` takes `items`. A private question can be on a dashboard that was shared while the question was in the archive. Restoring it is then 409 `restored_question_private`, unless `private_questions` is `share`, which puts it into the folder of the dashboard, or `remove`, which takes it off the dashboard.
- `POST /api/library/delete` takes `items` and deletes them permanently. It is for the owner and administrators.

### Lists and search

`GET /api/questions` and `GET /api/dashboards` return the first 200 items by name. `more` says whether there are others, and `total` how many there are altogether. Each item has `favourite` for the current user, and `updated_by`, which is null if unknown. A dashboard also has `has_questions`, which says whether a card shows a question that isn't in the archive.

`GET /api/library/items` returns all items in pages of 100, or of `limit`, up to 200. Pass `next_after` as `after` to get the next page, and don't interpret its value. The `items` look the same as in the lists above, and questions also have a `visualization_type`. `order` is one of:

- `name`
- `folder`: the order of the folder tree
- `fit`: first the item named `q`, then names that begin with it, then names whose words begin with the words of `q`

These parameters filter the items, and an item has to match all of them:

- `kind`: `question` or `dashboard`
- `folder`, and `inside=true` to include its subfolders
- `author`, `connection` and `type`
- `question_kind`: `sql` or `builder`
- `tag`, which can be repeated
- `own=true` and `favourite=true`
- `q`: finds what the search below finds, including with typos, and also items that have each word anywhere in their name, description, tags, connection or folder
- `item=question/…` or `item=dashboard/…`, up to 200 times: only looks at these items. `q` then corrects no typos

`GET /api/library/facets` counts the items for each filter value: `folders`, `tags`, `types`, `connections` and `authors`, each with `id`, `name` and `count`, and the `total`. `kind` limits it to questions or dashboards.

`GET /api/library/search?q=…` returns the `kind` and `id` of the items you can see that match all words of `q`, best first, at most 1,000. A word matches the beginning of another. If nothing matches, it looks for the words inside others and for typos, see [ADR 45](adr/0045-searching-with-typing-errors.md). It searches names, descriptions, tags, authors, owners and connections, and the SQL on connections where you have the level `sql`.

These lists and `GET /api/folders` have an `ETag`. If you send it as `If-None-Match` and nothing has changed, the response is 304.

`POST /api/library/favourite` takes a `kind`, an `id` and `favourite`.

### Usage and access

- `GET /api/questions/{id}/usage` returns what depends on a question:
  - `dashboards`: those with the question that you can see
  - `filters`: those that use it for their list of values, directly or through a question that reads it, each with its `name` and `dashboard`. A filter is left out if you aren't allowed to know where its list comes from
  - `alerts`: your own, or all for an administrator
  - `questions`: those that read it
  - `clicks`: the dashboards where a click opens it. A dashboard is left out if you aren't allowed to know where its click leads
- `GET /api/dashboards/{id}/usage` returns the `reports` of a dashboard (your own, or all for an administrator) and the same `clicks`. `public_links` counts the links to it that work, or would work if public links were turned on, and is 0 for viewers. `embedded` says the same about embeds in other sites.
- `GET /api/dashboards/{id}/audience` shows who can't see all of a dashboard. It is empty for a private one, and leaves out connections the editor can't use.
  - `connections` lists each connection of its cards that some active people have no access to, with the ids of those `cards` and the `count` of people. Administrators also get the first 100 of them as `people`.
  - `filters` has the ids of filters whose list of values comes from that connection, which these people don't get. `cards` can be empty in that case.
- A dashboard has `ask` if the user has no access to one of its cards: the names of up to three administrators.
- `GET /api/people` lists the `people` who can receive alerts and reports by email, each with `name` and `email`, starting with the current user. It returns at most 1,000. Viewers only get themselves, and the list is empty if email isn't configured. People whose domain isn't in `PLOTGRES_SMTP_ALLOWED_DOMAINS` are left out.
- `GET /api/first-steps` says how far a new installation has got with showing a dashboard to a colleague.
  - `seen` says whether anyone other than its owner has ever got a result on a dashboard in a team folder. Plotgres stores only the time, without the person or the dashboard, see [ADR 60](adr/0060-when-the-first-steps-end.md).
  - `others` says whether anyone else has an active account.
  - Until `seen` is true, `dashboard` is one you could show, or null if no dashboard with a question is in a team folder. `has_access` says whether anyone else can see data on it.

## Events

These are the event markers on charts. [ADR 48](adr/0048-events-on-charts.md) explains the design.

`GET /api/events` returns the latest 1,000 `events` written by people that you can see, and the latest 2,000 sent by programs. `more` and `more_from_programs` say whether there are others of each. With `?folder=…`, it returns only what is drawn on questions and dashboards in this folder, or in `personal`. This includes at most 10 questions, and `more_questions` says whether there are others.

- An event has `id`, `name`, `description`, `folder_id` (`personal` if it is private), `author`, `by_program` and `updated_at`. It has either `day`, such as `2026-03-12`, or `at`, a time in UTC. `outside` says whether a public link or an embed can show it, and is always false for viewers.
- `questions` lists the questions whose rows are events: `id`, `question`, `time_column`, `name_column`, `folder_id` and `author`. Questions you can't see are left out without notice.
- `archived_questions` lists those whose events are missing because the question is in the archive, each with its `name`, except for viewers.

To write events:

- `POST /api/events` and `PUT /api/events/{id}` take `name`, `description`, `folder_id` and either `day` or `at` with a UTC offset. Any other time is 422 `invalid_time`. Making someone else's event private is 403 `not_owner`, and more than 5,000 events of your own are 409 `too_many_events`.
- `POST /api/event-questions` takes `question_id`, `time_column`, `name_column` and `folder_id`. It is 422 `private_question` if the question is private and the folder belongs to the team.
- `POST /api/event-questions/{id}/run` takes an empty object. It returns up to 500 `events`, `more`, and `skipped`, the number of rows without a name or a time. An event has `day`, `at`, or `local` for a column without a time zone, such as `2026-03-12T09:30:00`. It is 422 `missing_column` or `invalid_time_column` if the columns no longer fit. If the query fails, the response has the code of that error.

### Events from programs

Programs send events to an address with a secret. [ADR 56](adr/0056-events-from-programs.md) explains the design.

- `GET /api/event-addresses` returns `addresses`, each with `id`, `name`, `folder_id` (null if the folder was deleted), `owner`, `state` (`works`, `folder_deleted`, `person_inactive` or `role_too_low`), the number of `events`, `created_at`, `last_used_at` and `may_replace`.
- `POST /api/event-addresses` takes `name` and `folder_id`. It returns the `address` and its `secret`, which is shown only once. A personal folder is 422 `personal_folder`, and more than 20 addresses are 409 `too_many_event_addresses`.
- `POST /api/event-addresses/{id}/secret` takes an empty object, replaces the secret and returns the same.
- `DELETE /api/event-addresses/{id}` takes `?events=delete` to delete the events it sent as well.
- `POST /api/incoming-events` takes `name`, and optionally `description`, `day` or `at`, and `id`. It returns 204. Send the secret in the header `Authorization: Bearer`, or at the end of the URL. The author of the event is the address, and `by_program` is true. Any problem with the secret is 401 `invalid_secret`. An invalid field is 422 with its code, and more than 32 KB is 413. Too many requests are 429 `too_many_requests`, and more than 100 new events in 24 hours are 429 `too_many_events`, both with `Retry-After`.

### Events and visitors

`GET /api/folders/{id}/usage` returns the `visitor_events` of all dashboards inside a folder: those that public links and embeds show, with `id`, `name` and `folder_id`. The usage of a dashboard has them too, for editors, and the usage of a question has `gives_events`, which says whether its rows are events.

`POST /api/library/move/preview` takes the `items` of a move and returns the `visitor_events` of all of them. If an event is no longer drawn on a dashboard after a move, visitors lose it permanently. Deleting a folder moves its events to the parent folder, whatever `contents` says.

## Public links

[ADR 18](adr/0018-public-links.md) explains the design.

- `GET /api/sharing` returns `enabled` and `embed_origins`, the sites that can show links in a frame. `enabled_source` and `embed_origins_source` are `environment` or `app`. `PUT` takes `enabled`, `embed_origins` or both. It is 409 `set_by_environment` for a setting that comes from the environment. It is 422 `invalid_embed_origins` for anything that isn't the origin of a site, and for a host that a content security policy can't name: an IPv6 address, or a name with an underscore.
- `GET /api/share-links` lists everyone's links in pages of 50, like the history.
- `works` of a link is false if it has expired, if its creator can no longer share, or while its dashboard isn't shown to anyone through it. In that last case `stopped` is `private` or `archive`. Otherwise it is null.

`POST /api/dashboards/{id}/share-links` creates a link and returns `{"link", "token"}`. The token is never shown again. It takes:

- `card_id`, or null for the whole dashboard
- `expires_in_days`, or null for a link that doesn't expire
- `show_lists`: if true, visitors get the [lists of values](#lists-of-values) of the filters
- `events`: up to 200 [events](#events) that visitors see on charts, as a list of `{"id", "updated_at"}` with the `updated_at` you read. It is 409 `events_changed` if one of them has changed since, isn't in a team folder, or isn't drawn on the dashboard. A link returns them as `events` too

The other errors are 403 `public_links_off`, 409 `private_dashboard` for a dashboard in a personal folder, 422 `share_no_access` if the user can't see all of it, 422 `share_nothing` if no connection of the cards allows it, and 422 `too_many_links` if the dashboard already has 50 links that haven't expired. The message says if other people created them.

`GET /api/dashboards/{id}/share-links` returns:

- `enabled` and `embed_origins`
- `public`: whether any link works
- `private`: whether a link is impossible because the dashboard is private
- `embedded`: whether another site can currently show the dashboard with signed tokens
- `fixed_filters`: the filters that visitors of a new link couldn't change, each with a `name` and a `card_id`, the card the link would be for, or null for the whole dashboard. `with_lists` says that this is so even if the link shows the lists
- `blocked_cards`: the cards whose data visitors would never see, because a filter they can't change has no value, each with a `card_id` and `with_lists`
- `links`: the ones the user can revoke, which are their own, or all of them for administrators and for an editor who owns the dashboard

### Which tables are public

[ADR 28](adr/0028-public-tables.md) explains how Plotgres finds this out.

`GET /api/connections/{id}/public-tables` returns the tables that public links read, including through questions of another connection to the same database.

`places` are the questions on dashboards with links that haven't expired:

- `dashboard` and `question`: null if the user can't see it
- `links`: how many show it
- `paused`: whether nobody can open them at the moment
- `doubt`: why the question may read more tables than the ones listed for it: `function`, `statistics`, `failed`, `unavailable`, `too_many`, `parts`, `connection` or `stored`, or empty. `connection` means that an SSH tunnel makes it impossible to tell whether another connection leads to the same database
- `functions`: the function names behind the doubt, for users with `sql`
- `list`: set if the place is the list of a filter. It has the name of the `filter`, or null, and `from`, which is `column` or `question`

`tables` have a `schema`, a `name` and the indexes of their `places`. If a place that isn't paused has a doubt, any other table can be public too.

`GET /api/dashboards/{id}/public-tables` returns the same kind of information for a link the user could create, and `GET /api/share-links/{id}/tables` for an existing one. Each of the `connections` has:

- `tables`. One has no `name` if the user isn't allowed to know it, which takes `explore`, or `sql` for a table that isn't in the schema
- `cards`, with the indexes of their `tables` and the `doubt`
- `lists`, with the same fields, the name of the `filter` and the `cards` it acts on. For a link that doesn't exist yet, these are the lists it would show with `show_lists`

`pasted` has the team's lookup tables that the questions read, whose values reach visitors. Each of the `cards` and `lists` has the indexes of its own in `pasted`. Without `explore`, a lookup table has no `name`.

### Routes for visitors

These routes take the token in the header `Plotgres-Link` and ignore the session.

- `GET /api/public/dashboard` returns the name, texts, filters and cards. A card has a `key` that is only valid for this link, and the names of its `filters`. Filters that no longer fit its question are also in `outdated_filters`, and the card refuses their values. A filter with `"fixed": true` always keeps its default, because it only takes values from a list the link doesn't show. Any value other than the default is 422 `filter_fixed`, whether or not the list has it.
- `GET /api/public/map` returns the same as `GET /api/map`: `tiles_url` and `attribution` for the background of maps. Both are empty if none is configured.
- `POST /api/public/cards/{key}/run` takes the `version` of the dashboard, and `filters`. It returns a shorter form of the [result stream](#result-stream):
  - `{"stored_at"}` if the result was stored, and `{"state": "waiting"}` or `{"state": "running"}`
  - `{"columns"}`, without the time zone and with shorter titles for values inside JSON, and then the rows. Unless the visualization is a table, these are only the columns that it draws, and a KPI card or a gauge gets only the first row
  - `{"row_count", "truncated", "has_gaps", "limited", "unsorted", "first_row", "error"}` at the end. `limited` is missing if the result certainly has only one row
  - `first_row` is set if a KPI card or a gauge has other rows and the first one isn't the latest. Its `place` is `oldest`, or missing if it is only known to be the first. The number of rows and the date are never sent
- If the result doesn't have the columns to draw, no columns are sent, and the error is `card_failed`.

If a link or card isn't available, the response is 404 `link_not_found` whatever the reason. The other errors are 409 `dashboard_changed`, 429 `busy`, 422 `card_slow`, 422 `card_empty` if there is no data yet, 422 `card_failed`, and those about filter values. After the first line of the stream, errors are in the last line.

<a id="other-sites"></a>

## Signed embedding

[The guide](embedding.md) describes the token, and [ADR 40](adr/0040-signed-embedding.md) the design.

- `GET /api/embedding` returns `enabled`, `enabled_source`, `embed_origins`, the `keys` without their secrets, the `embeds` of all dashboards, and `needs_password` and `needs_code` for creating a key. `PUT` takes `enabled`, and is 409 `set_by_environment` if the setting comes from the environment.
- `last_used_at` of a key is accurate to a minute, and null if it was never used. `readable` is false if the server doesn't have the encryption key for it.
- `POST /api/embedding/keys` takes a `name` and, like a [new token](#access-tokens), the `password` and the `code`. It returns `{"key", "secret"}`. The secret is never shown again. More than 20 keys are 422 `too_many_keys`.

`GET /api/dashboards/{id}/embed` returns `enabled`, `embed_origins`, `private`, the `filters` you can choose from, and `embed`, or null. An embed has:

- `id`, `works`, `events` and `saved_by`, the person whose access it runs with
- `filters`, with `signed` and the `name` in the token. `filter_id` is null for a filter that was deleted or that you can't see. In the second case `hidden` is true and there is no name
- `left_out`: the cards visitors don't get, with the signed `filters` that don't act on them. That list is empty if there is another reason. `has_hidden` says that filters you can't see don't act on a card
- `removable`: whether you can remove it

`PUT` creates or changes the embed. It takes `signed` and `open`, lists of filter identifiers, and `events` as for a public link. An event that visitors already see only needs its `id`. Without `events` they stay as they are, and an empty list shows none. Errors:

- 403 `embedding_off` and 409 `private_dashboard`
- 422 `nothing_signed` and `invalid_filter`
- 422 `share_no_access` and `share_nothing`, as for a public link
- 422 `cards_not_filtered`, with the names of the cards
- 422 `filter_name_taken` if the token already uses this name for another signed filter, which had it before

`DELETE` removes it. This is 403 `embed_of_others` for anyone but the person who saved it, the owner of the dashboard and administrators.

The routes for visitors take the token in the header `Plotgres-Embed`. They are the same as for [public links](#routes-for-visitors), with `/api/embed` instead of `/api/public`, and these differences:

- 401 `embed_expired` asks for a new token.
- `filters` can only have those that visitors can change. None of them is `fixed`: they accept every value, even one that isn't in their list.
- Anything else that is wrong is 404 `link_not_found`, and the server log has the reason.

## Access tokens

[The guide](public-api.md) lists the routes that accept a token, and [ADR 23](adr/0023-public-api.md) explains the design.

- `GET /api/api-settings` returns `enabled`, `max_days`, `sign_in_days`, `mcp` and `application_hosts`, each with a `_source` of `environment` or `app`. It also returns `needs_password` and `needs_code` for creating a service token, and `can_sign_in`, which says whether the public address of the server allows `application_hosts`. `PUT` takes one or more of the five settings, and is 409 `set_by_environment` for one that comes from the environment.
- `GET /api/account/tokens` returns the user's `tokens`, and what applies to a new one: `enabled`, `mcp`, `max_days`, `needs_password` and `needs_code`. `application_hosts` lists the hosts whose applications can currently connect.
- `POST /api/account/tokens` takes `name`, `scopes` and `expires_in_days`. It returns `{"token", "secret"}`, and the secret is never shown again.
  - If `needs_password` is true it also takes the `password`: otherwise 403 `wrong_password`. It is 409 `password_changed` if the password changed in the meantime.
  - If `needs_code` is true it also takes a `code` of the [second factor](security.md#two-factor-authentication-2fa). Errors: 403 `second_factor_required`, `wrong_code`, `code_used` for a correct code from the app that was already used, and 429 `codes_stopped`.
  - It is 403 `api_tokens_off` if tokens are turned off, and 409 `too_many_tokens` for someone who has 50.
- `POST /api/tokens` creates a service token. It takes a `role` (`editor` or `viewer`) and `grants`, such as `[{"connection_id": "5b1e…", "access": "view"}]`. `GET /api/tokens` lists everyone's tokens in pages of 50, like the history. A service token has a null `user`.
- `DELETE` revokes a token. Expired tokens stay in the lists for 30 days.

Each token has `pauses_at`, when it stops working until its owner signs in again (null if it never does), `paused`, and `has_groups`, which says whether its owner gets anything from a group. [When people leave](public-api.md#when-people-leave) explains this. `application` is the host of the application the token was created for by signing in, and otherwise null. `stopped` says whether that host is no longer allowed.

### Applications that sign in

Applications such as MCP clients get tokens through OAuth. [ADR 34](adr/0034-sign-in-for-applications.md) explains the design. While no application can connect, the two `.well-known` routes are 404, and the others 403.

- `GET /.well-known/oauth-protected-resource/api/mcp` and `GET /.well-known/oauth-authorization-server` describe the MCP server and how to get a token for it. A 401 from `/api/mcp` refers to the first one. If Plotgres runs [below a path](reverse-proxy.md#below-a-path), the standards put the path at the end: `/.well-known/oauth-protected-resource/analytics/api/mcp` and `/.well-known/oauth-authorization-server/analytics`. Both also respond below the path, like every other route.
- `POST /api/oauth/check` is for the page `/connect` and takes the `query` of its URL. It returns the `name` and `host` of the application, `on_computer`, the `scopes` it asks for that the user can grant, `max_days`, `needs_password`, `needs_code`, `has_groups` as for a token, and `decline_url`, which leads back without granting anything.
  - If `problem` isn't null, nobody can agree. If `paused` is true, the user's tokens are paused, and they have to sign in again first.
  - Errors: 422 `invalid_request`, `invalid_client` or `invalid_redirect_uri` if there is no valid address to send the user back to, 403 `application_not_allowed` for a host that isn't on the list, and 502 `client_unavailable` if the application's metadata document can't be read.
- `POST /api/oauth/agree` takes the `query`, `scopes`, `expires_in_days` and, if needed, the `password` and the `code`. It returns the `url` that leads back to the application, with an authorization code. It has the errors of a new token, plus 403 `sign_in_again` while the user's tokens are paused, and 409 `too_many_waiting` if 10 of the user's approvals are still waiting for their applications. These don't count towards the 50 tokens.
- `POST /api/oauth/token` is called by the application. It takes a form as in OAuth 2.1, with the `grant_type` `authorization_code` or `refresh_token`. Its errors follow that standard: `{"error", "error_description"}`.

## Built questions

A question has the `kind` `sql`, with its `sql`, or `builder`, with a `definition` from which the server generates the SQL. The kind never changes. `internal/builder/definition.go` documents the definition:

```json
{
  "source": {"alias": "orders", "schema": "public", "table": "orders"},
  "columns": [{"alias": "orders", "column": "ordered_at", "time_bucket": "month"}, {"aggregate": "count"}],
  "filters": [{"alias": "orders", "column": "status", "operator": "in", "operands": ["paid", "shipped"]}],
  "sorts": [{"column": 0}]
}
```

### Definition

- The `parameters` belong to the question and are not part of the definition. A filter refers to one in `parameter`. If it has no value, the filter is left out.
- The operator `in_period` is for dates and times. Its operand, or its parameter of the type `period`, is a [period](#parameters). `in` and `not_in` can take a parameter that is `multiple`.
- With `match_any`, a row has to match one filter instead of all of them. Filters with the same `group`, a number from 1, count as one filter. Within a group it is the reverse: a row has to match one of its filters, or all of them with `match_any`.
- `json_lenient` in a column or a filter turns a value inside JSON into NULL if it doesn't fit its `json_type`. Without it, such a value makes the query fail.
- `formulas` calculates numbers from others in the same row: `[{"name": "gross", "operands": [{"alias": "orders", "column": "total"}, {"operator": "times", "number": "1.19"}]}]`. The operators are `plus`, `minus`, `times` and `divide`, evaluated from first to last without precedence. An operand is a column, `{"formula": "..."}` for an earlier formula, or a `number` as a string. `empty_as_zero` uses 0 for a missing value. Columns and filters refer to a formula with `formula` instead of `alias` and `column`.
- `source` can have a `question_id` instead of `schema` and `table`. That question also has to be `builder` and on the same connection, and is read with its default values. If it is missing or hidden, the response is 422 `invalid_definition` in both cases. A question that others can see can't read a private one: saving it, or moving or transferring either of them, is 409 `reads_private`. [ADR 32](adr/0032-calculations-and-questions-as-a-source.md) has the rules.
- `each_element` in a column creates a group for each value of a list.
- `fill_periods` adds periods without rows between two that have some, if they are at most 1,000 periods apart and all periods and groups together are at most a million. It only has an effect if exactly one column has a `time_bucket` and another has an `aggregate`.
- `cohort` calculates retention, and replaces `columns`, `sorts`, `row_limit` and `fill_periods`: `{"who": {"alias": "orders", "column": "customer_id"}, "time": {"alias": "orders", "column": "ordered_at"}, "period": "month", "periods": 12}`. `period` is `week` or `month`, and `periods` is from 2 to 60. The result has a row for each cohort and each period that has begun. Filters on the `time` column only select which cohorts are shown, and can't be combined with others by "or". It doesn't support `behind` or drill-down. [ADR 51](adr/0051-cohorts.md) has the rules.
- `box` calculates the distribution of a number: `{"alias": "orders", "column": "total"}`, or `{"formula": "gross"}`. It replaces aggregates, `sorts`, `row_limit` and `fill_periods`. `columns` has at most one column, which forms the groups. The result has that column and those a `boxplot` draws. It supports `behind`, but not `compare`.
- `histogram` counts how often the values of a number occur, in groups of equal width: `{"alias": "orders", "column": "total", "groups": 30}`. `groups` is the approximate number of groups, from 2 to 200, and `width` sets the width of each one instead. With neither, there are about 20. It replaces `columns`, `sorts`, `row_limit` and `fill_periods`. The result has the columns a `histogram` draws. If some rows have no value, a last row without borders counts them. In `behind`, columns 0 and 1 are `bin_from` and `bin_to`, and you need both.

The definition is compiled against what the role of the connection can read, and a question that doesn't work isn't saved: 422 `invalid_definition` says why. This check is skipped if a change leaves the connection, the definition and the parameters as they are, such as a new name. A question that stops working because a table or column is gone can still be opened, and gives the same error when it runs. Only users with `explore` are told the names.

Users with `view` get neither the definition nor the SQL.

### Builder routes

The routes under `/api/connections/{id}/builder` work on definitions that aren't saved. `compile`, `choices` and `steps` take `{"definition", "parameters"}`. When editing a saved question, also send its `question_id`, because a question can't read itself. If the definition continues from a saved question without changing it, send the id of that question as `starts_from`. For a question that others have too, a [lookup table](#lookup-tables) then always means the one of the team, even if the user has a private one with the same name. `run` and `export` take both fields too.

- `compile` returns the `sql`, the names of the `columns` and `warnings`. If something is wrong, `sql` is null, and `problems` has each `message` with its `part`, such as `filters[2].operands[0]`.
- `choices` returns what can be added to the definition:
  - `joins` suggested along foreign keys, and for foreign tables also by names and types, with an empty `foreign_key`
  - `multiplying_joins`: the positions of existing joins that can repeat rows
  - the operators, aggregates and time buckets for each type: `types` by the `type_oid` of a column, `json_types` for values inside JSON, and `rows` for aggregates without a column
  - `source`, if the definition reads another question: its `name`, and its result as a `table` with `types`, as in the schema. The name of that table is the identifier of the question
- `steps` returns the options for drill-down, see below.
- `json-keys` takes `{"schema", "table", "column", "path"}` and returns the `keys` found at that path in the rows the user can see. The column has to be `json` or `jsonb`. It reads up to 1,000 rows for at most five seconds, and stores nothing. `rows` is how many it read. Each key has its `types`, the number of `rows` that have it, and `values`, the number of values that were compared with the types: the first 100 that aren't null. `read_as` is the type that fits at least 95% of them, or `text`, and `unfit` says for each type except `text` how many of them would become NULL.
- `run` and `export` take `{"definition", "parameters", "values"}` and return the same as the routes for SQL.

To continue in SQL, create a new question of the kind `sql` with the `sql` from `compile`. Make its parameters required, because plain SQL doesn't leave out a filter without a value.

### Drill-down

The builder's `run` and `export` take `behind` and then return the rows behind part of the result: `{"groups": [{"column": 0, "values": ["2026-07-01 00:00:00+00"]}, {"column": 1, "empty": true}]}`. `column` is the position of a grouping column in the definition, from 0. `values` has up to 1,000 values as they are in the result, and `empty` selects the NULL group. Groups you leave out can have any value. The response has every column of the tables. `run` returns at most 1,000 rows, and `export` as many as any other export.

`compare`, instead of `behind`, shows what changed a count or a sum between two periods: `{"part": {"groups": [...]}, "with": "2026-06-01", "measure": 1, "by": {"alias": "customers", "column": "country"}}`.

- `part` has the form of `behind`, with exactly one value for the only column that has a `time_bucket`.
- `with` is the start of the other period, `measure` the position of the column with the number, and `by` a column to group by.
- The response has the columns `value`, `is_rest`, `now`, `before` and `groups`. There is a row for each of the eight values that changed most, and one with `is_rest` for all others, where `groups` says how many they are. `now` or `before` is null if the period has nothing.
- `measure` has to be a count or a sum: otherwise 422 `invalid_definition`.

`behind` and `part` can have `first_days`, from 1 to 366, to count only that many days of each period.

`steps` also takes `behind`, `measure` and the `values` of the parameters in that result. It returns `steps`: definitions that continue from that part, with ordinary filters. Each has a `definition` and a `kind`: `finer` has the `time_bucket` it uses, `split` the column in `split_by`, and `only` the `column` whose value it fixes, as a position from 0.

`measure` is the position of the column that was clicked, or by default the first number. If the part can be compared with another period, the response has `compare`: the positions of the `period` and the `measure`, `with` (the start of the previous period), `today` in the time zone of the connection, and the `columns` you can use as `by`, each with a `field` and a `title`. The first `tried` of them probably have few values. `over_time` is a definition with the number for each period, if ordinary filters can describe the same part.

## Parameters

SQL contains `{{name}}`. Placeholders inside strings, quoted identifiers, dollar quoting and comments are ignored, so write `now() - {{days}} * interval '1 day'` instead of `interval '{{days}} days'`. A placeholder can't touch a word or a number, as in `orders_{{year}}`. The full grammar is in `web/src/sql/parameterGrammar.ts`. Each parameter is declared:

```json
{"name": "since", "label": "Since", "type": "date", "default_value": "2026-01-01", "required": true}
```

- `type` is `text`, `integer`, `number`, `boolean` (`true` or `false`), `date` (`2026-01-31`), `timestamp` (`2026-01-31 09:30`, optionally with seconds and an offset), `uuid` or `period`. It validates the value. PostgreSQL infers the type it uses from the SQL, so an ambiguous place needs a cast, such as `{{n}}::int`. It does this for each place separately. If it then refuses the query because two expressions with the same parameter aren't equal, for example in `SELECT` and `GROUP BY`, Plotgres gives the parameter one type everywhere.
- Values are sent as strings by name: `{"values": {"since": "2026-02-01"}}`. A missing parameter uses its default. `null` is NULL, which a required parameter refuses.
- With `"multiple": true`, a parameter can have up to 1,000 values. Its default is then in `default_values`, a list of strings, and `default_value` is null. In `values`, send a list: `{"countries": ["IT", "DE"]}`. A single string counts as a list of one, and an empty list as no value. PostgreSQL gets one array, for `country = ANY({{countries}})`. `IN ({{countries}})`, `IN ('FR', {{countries}})` and comparisons such as `= {{countries}}` are refused with 422 `invalid_parameters`, because PostgreSQL would silently find nothing. A `boolean` or a `period` can't be `multiple`.
- `choices` is a [list of values](#lists-of-values) to choose from, for every type except `boolean` and `period`.
- `[[ AND country = {{country}} ]]` is an optional part, left out while one of its parameters is NULL. It has to contain a parameter, and optional parts can't be nested. `[[` right after `ARRAY`, or after `[` or a comma inside brackets, is an array, as in PostgreSQL. Anywhere else inside brackets it is an error.
- Syntax errors are 422 `invalid_placeholder`. Error positions refer to the SQL as it was sent.

A `period` is used as `{{name.start}}` and `{{name.end}}`, and only like that. Its value is one of:

- `today` or `yesterday`
- `this-week` or `last-week`, and the same with `month`, `quarter` and `year`
- `last-7-days`, with any number up to 9999 and `days`, `weeks`, `months`, `quarters` or `years`. It ends before today. `last-7-days-including-current` includes today
- two days, such as `2026-01-01..2026-01-31`, one of which can be missing

PostgreSQL gets the first day and the day after the last one, as dates without a time, or `-infinity` and `infinity`. The server calculates them when the request arrives, in the time zone of the connection. For a saved question, the first line of the response has them in `periods`: `{"name": {"start": "2026-12-16", "end": "2026-12-23"}}`.

The body of `/api/connections/{id}/run` is `{"sql", "parameters", "values"}`. For a saved question it is `{"values"}` or `{}`. A card has [filters](#filters) instead. Saved questions and cards also take [`stored`](#stored-results).

A value is sent to PostgreSQL once for each place that uses it. These limits also apply when a question is saved:

- 100 parameters and 1,000 places in the SQL: otherwise 422 `invalid_placeholder`
- 1,000,000 bytes for the values of all places together: otherwise 422 `parameter_values_too_large`
- 50,000 bytes for all default values together: otherwise 422 `invalid_parameters`

<a id="pasted-lists"></a>

### Lookup tables

`{{list:name}}` in SQL is a [lookup table](daily-use.md#lookup-tables-csv), which queries read like any other table. In a definition, a join has `"list": "name"` instead of `schema` and `table`, and a filter with `in` or `not_in` has `"list"` and `"list_column"` instead of `operands`. `.../builder/choices` returns all available `lists` in the form of tables. [ADR 49](adr/0049-pasted-lists.md) explains the design.

`POST /api/lists/read` parses a text without storing anything:

```json
{"text": "customer\tgoal\n1\t2,5", "is_file": false}
```

```json
{"separator": "tab", "header": true, "columns": [{"name": "customer", "type": "integer"}, {"name": "goal", "type": "number"}],
 "asks_numbers": true, "numbers": "comma", "asks_days": false, "days": "", "row_count": 1, "rows": [["1", "2.5"]], "problems": [], "problem_count": 0}
```

- `separator` (`tab`, `semicolon`, `comma` or `nothing`), `header`, `numbers` (`point` or `comma`), `days` (`day` or `month`) and `columns` with `name` and `type` say how to read the text. Whatever you leave out is detected.
- `asks_numbers` and `asks_days` say whether the format of numbers or dates makes a difference. If `numbers` or `days` is empty in that case, it couldn't be detected. The same goes for an empty `separator`.
- `problems` has the first 20 values that don't fit, with `row`, `column`, `value` and `message`. Rows count from 1, including the header.

`POST /api/lists` takes the same plus `connection_id`, `name` and `private`. `PUT /api/lists/{id}` takes the same plus the `version` it replaces. Both refuse a text with problems. `GET /api/lists/{id}` returns the first 100 `rows`, or `null` if the server doesn't have the encryption key for them.

`may_change` of a list says whether the user can replace, share and delete it. `GET /api/lists/{id}/usage` returns the `questions` that use it, each with `gives_events` if its rows are events on charts, and the `dashboards` that visitors can see, with `public_link` and `embedded`.

Error codes:

- `unknown_list`: there is no such list, or the user can't see it
- `ambiguous_list`: the user has a private list with the same name as one of the team
- `list_key_missing`: this server doesn't have the encryption key of the list, for example while the key is being replaced
- `missing_list`: the team would get a question, for example by moving it, that reads a list the team never had. If it is a private list of the user, the code is `reads_private`
- `name_used`: a deleted list of the team had this name, and the user doesn't have the level `sql`. A private list can use the name
- `list_changed`: someone replaced the list during a run
- `name_taken`, `invalid_list` and `list_unreadable`

### Lists of values

A parameter or a filter can have `choices`:

```json
{"from": "column", "schema": "public", "table": "places", "value_column": "city", "label_column": "", "only": true,
 "depends_on": [{"on": "country", "target": "country_code"}]}
```

- `from` is `values`, `column` or `question`.
  - With `values`, the field `values` has up to 1,000 entries of `{"value", "label"}`. All lists of a question or a dashboard together can have 100,000 bytes.
  - With `column`, a filter also has a `connection_id`. A parameter uses the connection of its question.
  - With `question`, there is a `question_id`. `value_column` and `label_column` are optional, and default to the first two columns.
- With `only`, a value that isn't in the list is 422 `value_not_listed`, except for the default, including that of a filter. Plotgres looks for the value in the whole table or result and compares it as text. If the question that provides the list reaches the row or time limit of its connection, the list is incomplete, and a value that isn't in it is accepted. A user without access to the source of the list gets 422 `choices_failed` for every value but the default.
- `depends_on` names other parameters, or filters by their names. `target` is the column of the same table that has their value, or the parameter of the question that receives it. One without a value doesn't narrow the list. Circular dependencies are refused.
- To save a list from a column you need `explore` on its connection, and for one from a question you need to see that question. Otherwise it is 403, or 422 `invalid_choices`. A list that doesn't change isn't checked again.
- A user who isn't allowed to know where a list comes from gets `{"from": "", "hidden": true}`, with `only`, `has_labels` and the names in `depends_on`. An editor who sends this back keeps the list.

To search a list:

- `POST /api/questions/{id}/parameters/{name}/choices` and `POST /api/dashboards/{id}/filters/{filter_id}/choices` take `{"search", "selected", "refresh"}` and the values the list depends on, in `values` or `filters`.
  - They return at most 100 `choices`, exact matches first, and `more` if there are others.
  - `selected` has the requested values that are in the list, with their labels. `unchecked` has those that couldn't be checked, because the list is too long.
  - `refresh` skips what this user read in the last two minutes. A list that took too long isn't tried again for 30 seconds, even with `refresh`.
- `POST /api/choices` does the same for a list that isn't saved. It takes all `parameters`, and the name of one of them in `parameter`. A list from a column requires `explore` on its connection.
- `POST /api/public/filters/{name}/choices` is for visitors, with `filters`, if the link has `show_lists`.

The queries behind lists count towards the limits of the connection. Administrators see them in the history, where they can take up at most a fifth, and `GET /api/executions` leaves them out. If a list can't be read, the response is 422 `choices_failed`.

## Result stream

The `run` routes return `application/x-ndjson`, with one JSON value per line:

```
{"execution_id":"0f3c…","state":"waiting_for_own"}
{"execution_id":"0f3c…","state":"running"}
{"execution_id":"0f3c…","columns":[{"name":"id","type":"bigint"},{"name":"city","type":"text"}]}
["9007199254740993","Rome"]
["2",null]
{"row_count":2,"duration_ms":12.4,"truncated":false}
```

1. For a saved question or a card, the first line says what runs: `{"connection_id":"5b1e…","question_version":3}`. The version can be newer than the one the client loaded. This line is sent before the query gets a slot, so it is there even if the query fails. Unsaved SQL doesn't have it. If the result was stored, the line also has `stored`, see [stored results](#stored-results).
2. If the request has the header `Plotgres-Result-States: 1`, lines with `state` follow: `waiting_for_own`, `waiting_for_others` or `running`. One is sent at each change and every 15 seconds until the end, even between rows, so that reverse proxies don't close the connection as idle. A query can wait again after `running`, for example after the schema was read again.
3. The next line describes the columns, with types as PostgreSQL names them. A query that fails before it has a row doesn't have this line.
   - Names can repeat.
   - For a built question, a column can also have a `title` for display, such as `Month of ordered at`, and the `period` its dates were truncated to.
   - `newest_first` is true if the question certainly sorts by this column first, in descending order. Otherwise it is missing.
   - `time_zone` is that of the connection, and decides where days and months begin.
4. Each array is a row. A value is PostgreSQL's text output, or `null`.
5. The last line is an object with `row_count`. If it is missing, the connection was lost and the result is incomplete.

The last line can also have these fields. All except `truncated` are missing if they don't apply:

- `truncated` is true if rows are missing at the end. `truncation_reason` is then `row_limit`, `byte_limit` or `row_too_large`.
- `has_gaps`: a built question should show periods without rows, but some are missing because there would be too many.
- `limited`: the result has as many rows as the question itself allows, through its row limit or a `LIMIT` at the end of its SQL, so more rows can exist. It is also true if that SQL has an `OFFSET`, or a limit that isn't written as a number.
- `single_row`: appears with `limited` if the SQL certainly returns only one row anyway, such as `SELECT count(*) FROM orders LIMIT 1`. Nothing is missing then.
- `unsorted`: rows are or may be missing, as `truncated` or `limited` say, and the question certainly has no sort order. The database decided which rows you got.
- `error`: the query failed, possibly after some rows.

### Errors in the stream

`error` has a `code` and a `message`.

- An error from PostgreSQL has the code `sql_error`, and `sqlstate` for users who can see the SQL.
- Users who can edit the question also get `detail`, `hint` and `position`, if there are any. The position counts characters of the SQL as it was written, from 1, in Unicode code points and not UTF-16 units. Built questions have no `position`. Everyone else gets a general `message`, because PostgreSQL's messages quote the query.
- Texts from PostgreSQL longer than 10,000 bytes are cut and end with `…`.
- `view_not_filled` means that the query reads a materialized view that was never refreshed. Its `message` says so only to users with the level `sql`.
- If a foreign table was read and the other database failed, the code begins with `foreign_server_`, such as `foreign_server_unreachable`. Only administrators get its address.
- `request_id` is included if the server log has more about the error.

Problems found before the first line, such as a missing parameter, have an HTTP status and the usual error body. After the first line the status is always 200, and `error` in the last line has the same `code`. So check for `sign_in_required` there too.

### Waiting and cancelling

The number of queries that run at once is [limited](adr/0005-query-execution.md) for each person, dashboard and connection. A query that has to wait isn't in the history yet, and `state` says what it waits for:

- `waiting_for_own`: only the person's own queries have used up a limit, such as that of the dashboard. It waits up to 5 minutes, in order of arrival.
- `waiting_for_others`: it waits up to 10 seconds.

After that, the error is `too_many_queries`. If the user loses access while the query waits, the error is `sign_in_required`, `forbidden` or `not_found`. Once it runs, it is `query_canceled`.

One person can have 50 waiting requests on an instance, including those that share a query as described below. Another one gets 429 `too_many_queries` immediately.

A built question may first need the schema of the database, and reading that takes a slot too. Nothing is sent before the first line in the meantime. If the schema is read again later, `state` stays `running`.

An export sends nothing while it waits. Its errors have an HTTP status: 429, 401, 403 or 404.

To cancel a query, whether it waits or runs, close the connection or call `POST /api/executions/{id}/cancel`. The id is in the header `Plotgres-Execution-Id`, which arrives with the first line. The response is 204. You can cancel your own queries, and administrators everyone's. Any other query is 404, as if it weren't running. If another instance runs the query, that one stops it about a second later, unless it finishes first. While a query is waiting, only its own instance knows it, and the others return 404.

### Shared queries

If a person runs a saved question, or a card with it, while the same version with the same values is still waiting for its first row, the query runs only once. Different people share a query only once it is running, and only if the connection doesn't tell the database who asks: see [ADR 61](adr/0061-queries-that-several-people-share.md). Queries are never shared between two questions or two dashboards, for unsaved SQL, for exports, or between instances.

- All requests of the person who started the query, or took it over, get the same execution and the same header, and cancelling it affects all of them. A request that joins someone else's query has an execution id of its own. Cancelling that ends only this request, and it keeps the id if it has to run the query itself after all.
- Every request gets the `state` lines, and the rows once the query has ended. Closing one connection doesn't stop the query for the others. If a session ends, only its own requests end. If the person who started the query loses access while others are still waiting for it, the query continues, and the request of the person who lost access gets `query_canceled` at the end.
- The rows are kept until the query ends, so that a slow client doesn't hold up the others. A client has 30 seconds to read them.
- If the rows need more than about 512 KB of memory, the second request runs the query again on its own, and waits for its own slot. The `execution_id` in its next lines can then differ from the one in the header. The same can happen if two requests of one person joined someone else's query and one of them takes it over.

The first row is sent immediately, and later ones at most 50 milliseconds after they arrive. PostgreSQL itself holds back about 8 KB of rows until it has more or the query ends.

## Export

The `export` routes take the same bodies as `run`. `format` is `csv`, the default, or `xlsx`.

- A CSV file has a header row. NULL is an empty field and an empty string is `""`, as in PostgreSQL, except that a row whose only field is NULL is also `""`.
- With `xlsx`, the response is an Excel workbook with the columns of the table. `columns` can override their settings, in the form used by a [visualization](#table-columns). [What Excel can't represent](daily-use.md#export-as-excel) is listed on a separate sheet.

An export is limited by `PLOTGRES_EXPORT_MAX_ROWS` and `PLOTGRES_EXPORT_MAX_MEGABYTES` instead of the limits of the connection. One that reaches them ends with a row that starts with `INCOMPLETE:`.

If the export fails before the first row, the response has an HTTP status. After that, the connection is cut, so that the download fails instead of looking complete. A workbook that was cut can't be opened. A CSV file also gets a last row that starts with `INCOMPLETE: the export failed`, for HTTP/1.0 clients such as some reverse proxies, which can't tell a cut connection from the end. The row has one field more than the header, so it can't be mistaken for part of the result. A client that had stopped reading when the export ended doesn't get it. The reason is in the history.

In CSV files, text that a spreadsheet would run as a formula gets a `'` in front. This only protects spreadsheets that split fields at commas. Where semicolons are expected, the second half of `a;=1+1`, or a new line inside a text, can end up in its own cell and run as a formula. Fields with a semicolon or a tab are quoted, but that only helps in the first column, and their content isn't changed because lists and indented lines look the same. If you don't trust the data, import the file with the comma as the only separator instead of opening it.

## Stored results

A question with `"scheduled": true` runs on a [schedule](#schedule-of-a-question), and Plotgres stores its last result with the default values.

- With `{"stored": true}` in the body, `run` returns the stored result if there is one for these values. Otherwise the query runs. `export` does the same, unless the stored result was cut at a limit of the connection.
- Without `stored`, the query runs. If it succeeds with the default values, its result replaces the stored one for everyone. A query that was cancelled, or whose client left, replaces nothing.

For a stored result, the first line of the response has `"stored": {"at": "2026-01-31T06:00:04Z", "old": false}`. `at` is when its query started. `old` is true if there should be a newer one by now, because the last run failed, is late or was paused. `problem` says why, for the owner of the schedule, administrators and users who can edit the question. No query runs, so there is no `execution_id` and no `state` line, and the columns come next. `duration_ms` is that of the original query.

Access is checked as for a query, including while the rows are sent. If it ends, the last line has the error `sign_in_required`, `not_found` or `forbidden`, and an export is cut. If the result is replaced while it is being read, the last line has the error `stored_result_replaced`. Send the request again.

## History

`GET /api/executions` returns your own queries, newest first and at most 50 at a time, or fewer if they have more than 1 MB of SQL together. Pass `next_before` as `?before=` to get the next page, and don't interpret its value.

Parameters:

- `connection_id`. A connection without `view` is 404
- `q`, up to 200 characters. It finds an entry if each word is somewhere in its SQL or in the name of its question, regardless of case. The first 20 different words count, and anything that is `null` in an entry isn't searched. Each page searches 100,000 entries, so it can have few results or none even though there is a `next_before`

Fields of an entry:

- `status` is `running`, `succeeded`, `failed`, `canceled`, `timed_out` or `interrupted`. The last one means that the instance running the query stopped without recording how it ended. Plotgres notices this after two minutes.
- Anything the user's current access doesn't allow is `null`. Without `view`, an entry has only its status, SQLSTATE, start and duration. Seeing the SQL takes the level its `kind` needs: `sql`, or `explore` for a built query. If the question is now private to someone else, its name and SQL are `null` too.
- `looked_as` has the `id` and `name` of the person an administrator was [viewing Plotgres as](#view-as-someone-else) when they ran the query, and is otherwise null.
- `token` has the `id` and `name` of the access token that ran the query, and is otherwise null. Your own history includes the queries of your tokens. For a service token, `user` is null.

`run` and `export` on a connection, including those of the builder, take a `question_id`. The history then names that question, if the user can see it and its query is exactly the one that was sent, apart from an `EXPLAIN` in front. Otherwise the field has no effect.

When a dashboard refreshes by itself, it runs its cards with `"refresh": true`. The history keeps these separately, without their SQL, and keeps fewer of them.

`GET /api/executions/all` returns everyone's queries, for administrators. They see all the SQL, because their level is `sql` on every connection.

- It takes `user_id`, `connection_id` and `status`. `order=slowest` sorts by duration, and leaves out queries without one.
- `status=running&order=oldest` returns all running queries at once, the oldest first. Their SQL is cut after 10,000 characters, and after 200 once the entries before have more than 1 MB of it together. `sql_cut` says so.
- These fields mark queries that `GET /api/executions` leaves out:
  - `public`: a visitor ran it through a public link of the user, or in an [embed](#signed-embedding), and then `embedded` is true too. It has `question_version`, the version of the question that ran, instead of `sql`
  - `refreshed`: a dashboard ran it because it refreshes by itself. It has `question_version` instead of `sql` too
  - `scheduled`: a schedule of the user ran it
  - `for_list`: it read a [list of values](#lists-of-values)

[Configuration](configuration.md#history-and-audit-log) says when old entries are deleted.

## Schedules

[ADR 11](adr/0011-scheduled-jobs.md) describes how they work.

### Schedule of a question

`PUT /api/questions/{id}/schedule` creates or changes the schedule and makes the user its owner. It takes the fields of `schedule` below, and returns the same as `GET`. `DELETE` removes the schedule and the stored result. It returns 204, even if there is none.

```json
{
  "schedule": {"frequency": "daily", "time": "07:00", "time_zone": "Europe/Rome"},
  "owner": {"id": "5b1e…", "name": "Ada", "active": true},
  "next_run_at": "2026-02-01T06:00:00Z", "paused": null, "last_run": null,
  "result": {"at": "2026-01-31T06:00:04Z", "old": false, "row_count": 12},
  "refusal": null
}
```

- Without a schedule, everything is null. `refusal` tells users who could create one why it isn't possible.
- `interval_minutes` is at least 5 here.
- `error` in `last_run` is null for people who can't edit the question, unless they are the owner or an administrator.
- `PUT` errors: 422 `schedule_identity` if the connection tells the database who runs a query, `stored_results_forbidden` if an administrator doesn't allow stored results there, `schedule_needs_defaults` if a required parameter has no default, and 409 `too_many_schedules` if the user has reached the [limit](configuration.md#stored-results).

### All schedules

`GET /api/schedules` returns all schedules, the next one to run first:

```json
{
  "id": "7c1d…", "kind": "question_result", "title": "Sales by month",
  "subject": {"kind": "question", "id": "9d2b…", "name": "Sales by month"},
  "owner": {"id": "5b1e…", "name": "Ada", "active": true},
  "schedule": {"frequency": "weekly", "time": "08:30", "weekdays": [1, 5], "time_zone": "Europe/Rome"},
  "next_run_at": "2026-02-02T07:30:00Z",
  "paused": null,
  "last_run": {
    "id": "0f3c…", "status": "failed", "failures": 5, "error": "The connection is busy.",
    "scheduled_for": "2026-01-30T07:30:00Z", "started_at": "2026-01-30T07:30:01Z", "ended_at": "2026-01-30T07:45:20Z"
  }
}
```

- `kind` is `question_result`, `alert` or `report`. `subject` is what the schedule is about, and null for a kind that this version doesn't know.
- `frequency` is `interval` with `interval_minutes` from 1 to 1440, `daily`, `weekly` with `weekdays` from 1 for Monday to 7 for Sunday, or `monthly` with `month_day`. All but the first have a `time` and a `time_zone`, a name from `pg_timezone_names`. `UTC+2` is refused, because PostgreSQL reads it as two hours behind UTC.
- If the owner isn't `active`, the schedule doesn't run, and `next_run_at` can be in the past.
- `last_run` is null before the first run, and after old runs are deleted. Its `error` is null while another attempt runs. `failures` counts the attempts that failed or were lost with their instance. `status` is one of:
  - `running`, `succeeded` or `failed`
  - `waiting`: for another attempt
  - `canceled`: the owner was deactivated
  - `replaced`: the next regular time came before it ended

`paused` is null, or has `at`, `by` and a `reason` to show to people. `by` is one of:

- `owner`: the owner of an alert or a report paused it
- `administrator`
- `plotgres`: the server stopped five times in a row while the job ran
- `archive`: what the schedule is about is in the archive. This only ends when someone restores it

Except for `archive`, a paused schedule stays paused until an administrator gives it to another owner or calls `POST /api/schedules/{id}/resume`. If `plotgres` paused it, changing it also starts it again.

- `POST /api/schedules/{id}/pause` and `resume` return 204, even if nothing changes. A run in progress continues. Pausing doesn't stop an editor from deleting the schedule and creating a new one. To prevent that, use `forbid_stored_results` of the [connection](#connections).
- `PUT /api/schedules/{id}/owner` takes `{"owner_id"}` and returns 204. Someone who isn't active is 422 `invalid_owner`, even if they are already the owner.
- `GET /api/schedule-runs` returns the runs, newest first and 50 at a time, with `next_before` as in the history. It takes `schedule_id` and `status`.

## Alerts

[ADR 16](adr/0016-alerts.md) describes how they work. `POST /api/questions/{id}/alerts` creates an alert, and `PUT /api/alerts/{id}` replaces it:

```json
{
  "name": "Stock is low",
  "condition": {"kind": "below", "column": "pieces", "lower": "20"},
  "schedule": {"frequency": "interval", "interval_minutes": 60},
  "repeat": {"kind": "after_pause", "pause_minutes": 1440},
  "include": {"question": true, "condition": true, "value": false},
  "destinations": [{"channel": "email", "recipient": "ada@example.com"}]
}
```

- `kind` of the condition is `above` with `upper`, `below` with `lower`, `outside` with both, or `rows`, `no_rows` or `failure` without any other field. The first three compare the `column` in one row: the one with the latest date or time up to now in the column `latest_by`, or without that field the first row. The numbers are strings, so that they stay exact.
- `first_row_meant` can be true for an alert without `latest_by`. The web app then stops warning that the first row is the oldest.
- `repeat` is `once`, `every_check` or `after_pause` with `pause_minutes` from 5 to 43200.
- `schedule` has the form described in [all schedules](#all-schedules), with an interval of at least 5 minutes.
- `destinations` has 0 to 10 entries. `channel` is `email`, `slack` with a `recipient` from `GET /api/slack/channels`, or `teams` or `webhook` with one from `GET /api/webhooks/names`.

Errors:

- 422 `alert_identity`: the connection tells the database who runs a query
- 422 `alert_question_private`: the question is private to someone else, which only an administrator can see
- 422 `alert_needs_defaults`: a required parameter has no default
- 422 `alert_value_forbidden`: `include` has the value, and an administrator doesn't allow stored results on the connection
- 422 `recipient_not_allowed` for email, or `channel_not_allowed` for the other channels: messages to a recipient aren't allowed
- 409 `email_not_configured`: there is no email
- 409 `too_many_alerts`: the user has reached the [limit](configuration.md#all-settings)

Responses have the same fields, plus these:

```json
{
  "id": "7c1d…", "question": {"id": "9d2b…", "name": "Stock"}, "owner": {"id": "5b1e…", "name": "Ada", "active": true},
  "titles": {}, "oldest_by": null, "first_row_meant": false,
  "state": "triggered", "state_since": "2026-01-31T09:00:01Z",
  "muted_until": null, "paused": null, "next_run_at": "2026-01-31T10:00:00Z",
  "last_check": {"id": "0f3c…", "checked_at": "2026-01-31T09:00:01Z", "state": "triggered", "value": "12", "date": null, "problem": null, "notified": true, "dropped": 0}
}
```

- `state` is `normal`, `triggered` or `failed`, and null before the first check of this condition. A check can also be `cancelled`, because someone cancelled its query. The alert then keeps its state.
- `problem` says why a check failed or was cancelled, or why the question failed. `dropped` is how many messages weren't created, because the owner's alerts had already created 200 within a day.
- `date` is that of the row with the value, formatted for people, such as `Dec 2026` or `Dec 2026 (not over yet)`. It is null if the row has none. For the first row, it is only included if its column can make the result a time series, or if the first row is the oldest one.
- `titles` has the display names of columns, for built questions.
- `oldest_by` is set if the alert reads the first row, and at the last check that was the oldest row by this column while a later one existed. The result doesn't have to be a time series.
- `question` and every `value` are null for an owner who can no longer see the question. If the question was on another connection at the time of a check, its `value` is also null without access to that connection.

Other routes:

- `GET /api/questions/{id}/alerts` returns the user's `alerts` on a question, or all of them for an administrator. `refusal` says why there can't be one. `channels` has `email` if it is configured. The other channels are in `GET /api/slack/channels` and `GET /api/webhooks/names`. `may_include_value` is false if messages can't contain the value.
- `POST /api/questions/{id}/alerts/test` takes `{"condition"}` and runs the question as the user, without storing or sending anything. It returns `state`, `value`, `date`, `problem`, `oldest_by`, `series_by`, the names of the `columns`, and the same columns as `fields` with `name`, `type`, `title` and `period`. `series_by` is the column that makes the result a time series, or null. `oldest_by` is what an alert on the first row would have, even if the condition uses another row or none.
- `POST /api/alerts/{id}/mute` takes `{"until"}`, a time within the next year, or null to unmute. `pause` and `resume` stop and restart the checks. All three return 204. `resume` is 409 `paused_by_administrator` if an administrator paused the alert.
- Administrators pause, resume and reassign other people's alerts through the routes of [all schedules](#all-schedules). The identifier is the same. For them, `PUT`, `mute`, `pause` and `resume` on someone else's alert are 403. For everyone else they are 404.
- `GET /api/alerts/{id}/checks` returns the checks, newest first and 50 at a time, with `next_before` as in the history. Each also has `messages` with `channel`, `recipient`, `status` as in `GET /api/deliveries`, and for administrators the `error`. Messages are deleted after 30 days.

## Reports

[ADR 21](adr/0021-scheduled-reports.md) describes how they work. `POST /api/dashboards/{id}/reports` creates a report, and `PUT /api/reports/{id}` replaces it:

```json
{
  "name": "Sales of the week",
  "schedule": {"frequency": "weekly", "weekdays": [1], "time": "07:00", "time_zone": "Europe/Rome"},
  "filters": {"country": "IT"},
  "include_files": true,
  "destinations": [{"channel": "email", "recipient": "ada@example.com"}, {"channel": "slack", "recipient": "#sales"}]
}
```

- `filters` has values by the names of the dashboard's [filters](#filters). Those you leave out use their defaults. An unknown name is 422 `unknown_filter`, and a missing value that a card needs is 422 `filter_required`.
- `schedule` has the form described in [all schedules](#all-schedules), with an interval of at least 60 minutes.
- `destinations` has 1 to 10 entries, with the same form and errors as those of [alerts](#alerts). Without any, it is 422 `recipients_required`.
- It is 422 `report_refused` if no card can be included, or if an administrator tries it with a dashboard that is private to someone else. It is 409 `too_many_reports` if the user has reached the [limit](configuration.md#all-settings).

Responses have the same fields, plus these:

```json
{
  "id": "7c1d…", "dashboard": {"id": "4a8e…", "name": "Sales"}, "owner": {"id": "5b1e…", "name": "Ada", "active": true},
  "paused": null, "next_run_at": "2026-02-02T06:00:00Z",
  "last_run": {"id": "0f3c…", "ran_at": "2026-01-26T06:00:02Z", "problem": null, "missing": 1, "missed": false, "dropped": 0}
}
```

- `problem` says why nothing was sent, `missing` is how many cards couldn't be included, and `dropped` is how many messages weren't created, because the owner's reports had already created 200 within a day.
- `missed` is true if the next time came before the report was done. `ran_at` is then when it should have run. `problem` says why, and how many missed runs the entry stands for if there were several in a row.
- `lost_filters` is how many values the report has for filters the user can't see on the dashboard. Nothing is sent until someone saves the report again. The lists of all reports have neither this nor `filters`.
- `dashboard` is null if the user can no longer see it, or if it is in the archive.

Other routes:

- `GET /api/dashboards/{id}/reports` returns the user's `reports` of a dashboard, or all of them for an administrator. `refusal` says why there can't be one. `channels` has `email` if it is configured, and `may_test` says whether the user can receive a test.
- `POST /api/dashboards/{id}/reports/preview` takes the same body and runs the cards as the user. It returns `title`, `html`, `text`, the `files` with their `name` and `bytes`, and `omitted` with the `title` and `reason` of each missing card. Charts are images in `html`, as `data:` URLs.
- `POST /api/dashboards/{id}/reports/test` sends the same as an email to the user, and returns 204.
- The preview and the test ignore the recipients and store nothing. They can take minutes, and each user can only run one at a time: 429 `too_many_previews`.
- `pause` and `resume` return 204 and work as for alerts. Administrators use the routes of [all schedules](#all-schedules), where `kind` is `report`.
- `GET /api/reports/{id}/runs` returns the runs, newest first and 50 at a time, with `next_before` as in the history. Each also has `omitted`, where `title` is null if the user can't see the card, and `messages` as for the checks of an alert.

## Audit events

`GET /api/audit-events` returns `events`, newest first and 50 at a time, and `next_before` as in the history.

```json
{
  "id": "9d2b…", "occurred_at": "2026-01-31T09:30:00Z", "action": "user_changed",
  "actor": {"id": "5b1e…", "name": "Ada"},
  "target": {"kind": "user", "id": "0f3c…", "name": "Bo"},
  "connection": null,
  "changes": [{"field": "role", "old": "viewer", "new": "editor"}, {"field": "email", "old": null, "new": null}],
  "ip_address": "192.0.2.1"
}
```

It takes these parameters:

- `user_id` finds what a user did and what was done to them.
- `kind` is `sign_in`, `user`, `access`, `schedule`, `alert`, `report`, `connection`, `slack`, `webhook`, `sql_help`, `sharing`, `api`, `export`, `library` or `deletion`.
- `from` and `to` are times such as `2026-01-31T00:00:00Z`. `to` itself is excluded.

`internal/audit/audit.go` lists the actions. A request that changes nothing creates no event.

- `token` is the access token that was used, or null. With a service token, there is no `actor`.
- `actor` is null if nobody was signed in.
- `target` is null if it is the same as the actor, for a renamed tag, and after a failed sign-in with an unknown email. That email isn't recorded.
- `connection` is the connection involved if it isn't the target, for example that of an exported question.
- Names are as they were at the time, and what they refer to may no longer exist.

`changes` names the changed fields. Only these have values, and all others are null:

- people and access: `role`, `active`, `connect_by_email`, `access`, the `group` and its `provider`, `group_session_hours`, and `second_factor_required`
- a connection: `default_access`, `forbid_public_links`, `forbid_value_suggestions`, `allow_sql_help` and `allow_server_programs`
- the end of [viewing as someone else](#view-as-someone-else): the `reason`, which is `ended`, `time`, `signed_out` or `access`
- the `owner` of a schedule, a question or a dashboard, the `recipients` of an alert or a report, the `dashboard` of a new report, and a renamed `tag`
- public links: `public_links` and `embed_origins`, the `share_link` with its `share_card`, `expires_at`, `share_lists` and `share_link_maker`, and the name of a `question` that changed on a public or embedded dashboard, or that provides the list of a filter there
- signed embedding: `signed_embedding`, the `embed` with its `signed_filters`, and the name and identifier of a key, as `embed_key` and `embed_key_id`
- what an access token can do, who owns it and when it ends, the settings for the API, the method and channels for Slack, the channel of a webhook, and the provider, address and model for the AI SQL assistant
- an import: the `product`, its `address`, and how many items it created or changed, as `questions_created`, `questions_updated`, `dashboards_created` and `dashboards_updated`. A count of zero is left out
