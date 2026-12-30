# HTTP API

<!--
title: The internal HTTP API of Plotgres
description: Every route of the server that the web app of Plotgres uses. It can change with any version, so your own programs should use the public API.
-->

The web app and the server are one release, so this API can change with any version. For your own programs, use [the public API](public-api.md), which stays. The addresses here accept no access token, except the two for [files](#content-in-files). [Development](development.md#add-a-route) describes what all routes share: sessions, errors and content types. The [domain model](domain-model.md#permissions) has the rules behind the access levels.

## Routes

Level is what the user needs on the connection. Without `view` the answer is 404, the same as for something that does not exist. With a level that is too low, or a role that is too low, it is 403.

| Route | Role | Level |
|---|---|---|
| `GET` and `POST /api/setup`, `POST` and `DELETE /api/session` | nobody needs to be signed in | |
| `GET /api/map` | any | |
| `POST /api/password-link/check`, `POST /api/password-link` | nobody needs to be signed in: the token in the body counts | |
| `POST /api/password-reset` | nobody needs to be signed in | |
| `GET` and `PATCH /api/account`, `PUT /api/account/password` | any | |
| `POST /api/look` | administrator | |
| `DELETE /api/look` | any | |
| `GET` and `DELETE /api/account/sessions`, `DELETE /api/account/sessions/{id}` | any, for their own | |
| `GET` and `POST /api/users`, `PATCH /api/users/{id}` | administrator | |
| `POST /api/users/{id}/password-link`, `POST /api/users/{id}/invitation`, `PUT /api/users/{id}/password`, `DELETE /api/users/{id}/sessions` | administrator | |
| `GET /api/users/{id}/connections` | administrator | |
| `GET /api/sign-in`, `POST /api/sign-in/{provider}`, `POST /api/sign-in/{provider}/complete` | nobody needs to be signed in | |
| `GET /api/account/identities`, `POST /api/account/identities/{provider}`, `DELETE /api/account/identities/{id}` | any, for their own | |
| `GET`, `POST /api/groups`, `GET`, `PUT`, `DELETE /api/groups/{id}`, `PUT /api/group-settings` | administrator | |
| `GET`, `POST /api/people-groups`, `GET`, `PATCH`, `DELETE /api/people-groups/{id}` | administrator | |
| `POST /api/people-groups/{id}/members`, `DELETE /api/people-groups/{id}/members/{user_id}` | administrator | |
| `PUT`, `DELETE /api/people-groups/{id}/connections/{connection_id}` | administrator | |
| `GET /api/users/{id}/groups` | administrator | |
| `GET /api/sign-in/settings` | administrator | |
| `GET /api/users/{id}/identities`, `DELETE /api/users/{id}/identities/{identity_id}` | administrator | |
| `GET` and `POST /api/account/themes`, `PUT /api/account/themes/chosen`, `PUT` and `DELETE /api/account/themes/{id}` | any, for their own | |
| `GET` and `POST /api/account/tokens`, `DELETE /api/account/tokens/{id}` | any, for their own | |
| `GET` and `POST /api/tokens`, `DELETE /api/tokens/{id}`, `GET` and `PUT /api/api-settings` | administrator | |
| `GET /api/connections`, `GET /api/connections/{id}` | any | `view` |
| `POST /api/connections`, `PUT` and `DELETE /api/connections/{id}` | administrator | |
| `POST /api/questions/{id}/parameters/{name}/choices` | any | `view` |
| `POST /api/dashboards/{id}/filters/{filter_id}/choices` | any | `view` on the connection of the list |
| `POST /api/choices` | editor | `explore` for a column |
| `POST /api/connections/identity-setup` | administrator | |
| `POST /api/connections/test`, `POST /api/connections/{id}/test` | administrator | |
| `GET /api/connections/{id}/rights` | administrator | |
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
| `GET /api/questions`, `GET /api/questions/{id}` | any. Private ones only for their owner and administrators, here and below | `view` |
| `POST /api/questions`, `PUT` and `DELETE /api/questions/{id}` | editor | `sql`, or `explore` for the kind `builder` |
| `GET /api/questions/{id}/versions`, `POST /api/questions/{id}/versions/{version}/restore` | editor | the level to edit the question, now and on the connection of the version |
| `POST /api/questions/{id}/run`, `POST /api/questions/{id}/export` | any | `view` |
| `GET /api/questions/{id}/schedule` | any | `view` |
| `PUT /api/questions/{id}/schedule`, `DELETE /api/questions/{id}/schedule` | editor | the level to edit the question |
| `GET` and `POST /api/questions/{id}/alerts`, `POST /api/questions/{id}/alerts/test` | any | `view` |
| `GET /api/lists`, `POST /api/lists`, `POST /api/lists/read` | editor | `explore` to make one. The list has those of connections with `explore` |
| `GET /api/lists/{id}`, `GET /api/lists/{id}/usage` | editor | `explore`. A private one only its owner |
| `PUT /api/lists/{id}`, `DELETE /api/lists/{id}`, `POST /api/lists/{id}/share` | editor | `sql`, or `explore` as the owner. A private one only its owner |
| `GET /api/alerts` (one's own), `GET /api/alerts/{id}`, `GET /api/alerts/{id}/checks`, `DELETE /api/alerts/{id}` | any, for their own. Administrators for all | |
| `PUT /api/alerts/{id}` | the owner | `view` |
| `POST /api/alerts/{id}/mute`, `.../pause`, `.../resume` | the owner | |
| `GET /api/alerts/all` | administrator | |
| `GET /api/dashboards`, `GET /api/dashboards/{id}` | any | |
| `GET` and `POST /api/dashboards/{id}/reports`, `POST /api/dashboards/{id}/reports/preview`, `.../reports/test` | any | `view` for each card that is included |
| `GET /api/reports` (one's own), `GET /api/reports/{id}`, `GET /api/reports/{id}/runs`, `DELETE /api/reports/{id}` | any, for their own. Administrators for all | |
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
| `GET` and `POST /api/event-addresses`, `DELETE /api/event-addresses/{id}` | editor. One's own, and an administrator those of everybody | |
| `POST /api/event-addresses/{id}/secret` | the editor who made it | |
| `POST /api/incoming-events`, `POST /api/incoming-events/{secret}` | whoever has the secret of an address. A session does not count | |
| `POST /api/library/move`, `POST /api/library/transfer` | editor. The owner or an administrator for what is or becomes private, and for a transfer | the level to edit each question |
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
| `DELETE /api/share-links/{id}` | who made it, an editor who owns the dashboard, or an administrator | |
| `GET /api/share-links/{id}/tables` | the editor who made it or owns the dashboard, or an administrator, while they may see the dashboard | |
| `GET /api/dashboards/{id}/public-tables` | editor | cards without `view` are left out |
| `GET /api/connections/{id}/public-tables` | editor | `explore` |
| `GET /api/share-links`, `GET` and `PUT /api/sharing` | administrator | |
| `GET` and `PUT /api/embedding`, `POST /api/embedding/keys`, `DELETE /api/embedding/keys/{id}` | administrator | |
| `GET`, `PUT` and `DELETE /api/dashboards/{id}/embed` | editor | `view` for each card, to save |
| `GET /api/embed/dashboard`, `GET /api/embed/map`, `POST /api/embed/cards/{key}/run`, `POST /api/embed/filters/{name}/choices` | nobody needs to be signed in: the token of another site in the header counts | |
| `GET /api/public/dashboard`, `GET /api/public/map`, `POST /api/public/cards/{key}/run`, `POST /api/public/filters/{name}/choices` | nobody needs to be signed in: the public link in the header counts | |
| `GET /api/executions` (one's own), `POST /api/executions/{id}/cancel` | any | |
| `GET /api/executions/all` | administrator | |
| `GET /api/schedules`, `PUT /api/schedules/{id}/owner`, `POST /api/schedules/{id}/pause`, `POST /api/schedules/{id}/resume`, `GET /api/schedule-runs` | administrator | |
| `GET /api/audit-events` | administrator | |
| `GET /api/email`, `POST /api/email/test`, `GET /api/deliveries` | administrator | |
| `GET`, `PUT` and `DELETE /api/slack`, `POST /api/slack/test` | administrator | |
| `GET /api/slack/channels` | everyone | |
| `GET`, `PUT` and `DELETE /api/sql-help`, `POST /api/sql-help/test` | administrator | |
| `POST /api/connections/{id}/sql-help`, `POST /api/connections/{id}/sql-help/preview` | editor | `sql` |
| `GET` and `POST /api/webhooks`, `PUT` and `DELETE /api/webhooks/{id}`, `POST /api/webhooks/test` | administrator | |
| `GET /api/webhooks/names` | everyone | |
| `POST /api/files/export`, `POST /api/files/apply` | only [the command for files](#content-in-files), with an access token | as the person of the token |
| `GET /api/files/managed/{kind}/{id}` | editor. Administrators for a connection, a group or a person | the level to edit a question |

The header `Plotgres-User-Id` can name the user for whom a request is sent. If the session belongs to someone else, because all tabs of a browser share one, the answer is 409 `other_user` and nothing is done. The web app always sends it, except to sign in and to ask who is signed in.

A `PUT` replaces the whole resource. Questions and dashboards send back the `version` that was edited, and get 409 `version_conflict` if someone else saved in the meantime.

## Users

- `POST /api/users` takes `email`, `name` and `role`, and answers with the user and a `password_link`: `{"token", "expires_at"}`. With a `password` in the request, for scripts, there is no link. With `"send_email": true` the link is sent to the user, and the answer does not have it. While passwords are turned off, there is no link, and the message says how to sign in.
- `POST /api/users/{id}/password-link` takes `{"has_password"}`, what the caller knows about the user, and is 409 `password_changed` if that is not true any more. Otherwise a new link for someone who seems to have no password could remove one that they have just chosen.
- It resets a password. The old one stops working and every session of the user ends at once, not only when the link is used. It answers with the new link, or with 204 if `"send_email": true` asks to send it. `disconnect_providers` decides whether the sign-in providers of the user are disconnected too. The default is true if there is a password to reset, and false if there is none. For a deactivated user it is 409 `user_inactive`.
- `PUT /api/users/{id}/password` takes `{"password"}`, for scripts. It ends every session and link of the user. It also disconnects their sign-in providers, unless `disconnect_providers` is false.
- `POST /api/users/{id}/invitation` sends the message that says how to sign in once more, while passwords are turned off, and answers 204. It replaces one that still waits. It is 409 `signed_in_before` for someone who has signed in, 409 `email_does_not_connect` if their email cannot connect them any more, 409 `user_inactive` for a deactivated user, and 409 `password_sign_in_on` while passwords work. The errors of `send_email` below apply too.
- The link that a person opens is `/choose-password#<token>`. The part after `#` never reaches a server or a proxy. A token is in no other answer and no log: only its hash is stored.
- A link works once and for 24 hours. A newer link, a password that an administrator sets, a deactivation and a changed email or role end it, because whoever has it got it for the earlier address and role. A changed name does not. All tokens that do not work get the same 403 `invalid_password_link`, and count as failed attempts of their address, as failed sign-ins do.
- `send_email` is 409 `email_not_configured` without email, and 422 `recipient_not_allowed` for a domain that may not get any. While passwords are turned off, a new user is 422 `no_provider_for_email` if no provider can connect the email, with `send_email` or without, and so is an invitation. Then nothing changes.
- `POST /api/password-reset` takes `{"email"}` and always answers 204, whether there is an account or not. If there is one, it gets a link that works for one hour, except if the user has no password and is connected to a provider. The password, the sessions and a link from an administrator stay until it is used. Too many requests from one address get 429 `too_many_requests`. `GET /api/setup` says in `password_reset` whether people can ask for one: there is email, and passwords are not turned off.
- `POST /api/password-link/check` takes `{"token"}` and answers with the `email` and `name` of its user, without using it. `disconnects_providers` says whether using it disconnects sign-in providers: the user has some, and asked for the link. `POST /api/password-link` takes `{"token", "password"}`. It does not sign in: the page does that with `POST /api/session`, unless somebody else is signed in at that browser, so a second factor is asked for as always. `disconnect_providers` decides about the providers. The default is true for a link that the user asked for, and false for one from an administrator.
- `POST /api/session` takes `email`, `password` and, if the person has a [second factor](security.md#two-factor-authentication-2fa), `code`: six digits from the app, or a recovery code. Nothing is kept between requests, so everything comes at once. It is 403 `second_factor_required` without the code, 403 `wrong_code`, also for one that was used, and 429 `codes_stopped` after too many wrong ones.
- If a second factor is required and the person has none, it is 403 `second_factor_setup_required`. `POST /api/second-factor` then takes `email` and `password`, and answers with the `secret` for the app, its `address` for a QR code, and a `ticket` for 15 minutes. `POST /api/session` with this `ticket` and a `code` of the app stores it, signs in, and answers with the `recovery_codes`, once.
- `POST /api/account/second-factor` takes the `password`, and a `code` if there is a second factor already, and answers in the same way. `PUT` with `ticket` and `code` stores it and answers with the `recovery_codes`. `DELETE` takes `password` and `code`. Both end the other sessions, and not the access tokens. Making a token, connecting a provider, allowing an application and making a key for another site also take a `code`, and are 403 `second_factor_required` without it. `needs_code` beside `needs_password` says so before. For somebody who is signed in, a code of the app that was right but used before is 403 `code_used`, in place of `wrong_code`, and does not count as a wrong one. `DELETE` is 409 `second_factor_is_required` while everybody needs one.
- `DELETE /api/users/{id}/second-factor` is for administrators, and not for themselves: 403 `own_second_factor`. It ends the sessions of the user. `has_second_factor` of a user says whether there is one.
- `PUT /api/sign-in/settings` takes `{"second_factor_required"}` and answers as `GET`. It is 409 `own_second_factor_first` if the administrator signed in with only a password, and 409 `set_by_environment` if a variable decides.
- `POST /api/setup` answers with `signed_in`. It is false if a second factor is required, because the first administrator then sets it up while signing in.
- `PATCH /api/users/{id}` changes `email`, `name`, `role` and `active`, and leaves out what stays. Deactivating ends all sessions. What the user made, and their grants, stay. A changed role applies to the next request.
- What a user runs is cancelled within about a second if their session ended or expired, they were deactivated, or their role or access level is too low for it now. A request that was accepted before gets 401, 403 or 404 when its body arrives later.
- The last administrator who can sign in cannot lose the role or be deactivated: 409 `last_administrator`. Someone who has not chosen a password yet (`has_password` is false) does not count.
- Administrators cannot reset their own password, but change it as everyone does: 403 `own_password`.
- `last_sign_in_at` is null if no sign-in is recorded. Someone may still have signed in before Plotgres recorded it: the update took over only the sessions that had not ended. Changing one's own password counts, because the session starts anew.
- `GET /api/users/{id}/connections` lists every connection with its `default_access`, the user's `grant` (null if the default applies) and the resulting `access`. The routes for grants below change it.
- `PATCH /api/account` changes only the `name`. The email is what people sign in with, and what row-level security sees, so only administrators change it.
- `GET /api/account` also has the `theme` of the user, and so has the answer to a sign-in: `{"ready": "fjord"}` for one of the [ready themes](daily-use.md#colour-themes), or `{"own": {…}}` with a theme that the user made.
- `POST /api/look` takes `{"user_id"}`, lets this session see Plotgres [as that user](security.md#see-plotgres-as-somebody-else), and answers with `ends_at`. It is 422 `look_as_administrator` for an administrator, and 404 for somebody who is not active. Then all answers are those for the user, without what is private to them. `GET /api/account` is the user's, with `look`: its `id`, `by` (who looks) and `seconds_left`.
- Until it ends, only what is needed for looking works: the lists of the library, dashboards, questions and events, running cards and questions, and the lists of their filters. Everything else is 403 `only_looking`. `DELETE /api/look` ends it, and so does signing out. A request that names the administrator with `Plotgres-User-Id` gets 409 `other_user` then, except for these two, and one that names the user gets it after the end.
- `GET /api/account/themes` has the theme in use as `chosen`, the user's own `themes`, and `most`, how many there can be. The routes that change something answer with the same.
- `POST /api/account/themes` takes a theme [as people share it](daily-use.md#share-a-theme), and uses it from then on. `PUT /api/account/themes/{id}` replaces one. A wrong field is 422 with its name in the code, such as `invalid_accent`, and one that a theme does not have is `unknown_field`. More than 4 KB is 413, and a theme too many 409 `too_many_themes`.
- `PUT /api/account/themes/chosen` takes `{"ready"}` or `{"id"}`. Deleting the theme in use goes back to `butter`.
- `PUT /api/account/password` ends all of one's own sessions except the one that asks. That one gets a new cookie, and the old cookie stops working. What it runs, and requests that were accepted before, go on.
- `DELETE /api/account/sessions` ends all of one's own sessions except the one that asks.
- A change, also of a connection or a grant, is refused with 401 or 403 if the session, or the role of the administrator, ended while the request was in progress.

## Sign-in through a provider

`{provider}` is `oidc`, `google`, `microsoft` or `saml`. One that is not configured is 404. [Sign-in providers](sign-in.md) has the rules.

1. `GET /api/sign-in` answers with `password`, whether passwords work, and `providers`, each with `id` and `name`.
2. `POST /api/sign-in/{provider}` takes `{"return_to"}`, a path in Plotgres, and answers with the `url` of the provider. It sets a cookie that lasts 10 minutes. A `return_to` that leads elsewhere becomes `/`.
3. The provider sends the browser to the page `/sign-in/{provider}/callback`, which passes `code`, `state`, `iss` and `error` on to `POST /api/sign-in/{provider}/complete`. This sets the session and answers with `return_to`. It works once, and only in the browser that started.

For `saml`, the third step is different. The provider lets the browser send a form with `SAMLResponse` and `RelayState` to `POST /api/sign-in/saml/acs`. It is the only route that takes a form, and a request from another site. It checks and changes nothing, and answers with a page that leads to `/sign-in/saml/callback`. If it refuses the form, it answers with a page too, and not with JSON. This page sends `{"response", "state"}` to `POST /api/sign-in/saml/complete`. `GET /api/sign-in/saml/metadata` describes Plotgres for the provider, without a session.

- `POST /api/account/identities/{provider}` takes the current `password` and starts the same way. At the end, the provider is connected to the user who asked, if the session is still theirs. It is 401 `sign_in_required` if the session ended meanwhile, and 403 `other_person` if someone else is signed in.
- With `DELETE`, an administrator also ends the sessions of the user. The email does not connect the user again. Nobody can disconnect their own last way in, with either route: 409 `only_way_in`.
- `has_identity` of a user says whether they can sign in through a provider with the current settings, and `connected_providers` names all that are connected. `connect_by_email` says whether their email can connect the next sign-in. It becomes false with the first connection, a disconnection, a deactivation and an activation. `PATCH /api/users/{id}` with `allow_email`, the email of the user, makes it true. It is 409 `email_changed` if the user has another email, and 409 `user_inactive` if they are deactivated and not activated by the same request. `can_allow_email` says whether that would do anything.
- `GET /api/sign-in/settings` has a `problem` for a provider with which nobody can sign in at the moment, such as one with SAML whose metadata has expired.
- While passwords are turned off, every route about them answers 403 `password_sign_in_off`, and `POST /api/users` answers without a `password_link`.

### Groups at a provider

[Groups](sign-in.md#groups) at a provider give a role and access. These routes are for administrators.

- `GET /api/groups` answers with `providers`, those whose groups are read, and `groups`. Each of these has `id`, `provider`, `group` (its name), `role` or null, `role_from_environment`, `members` (how many people were in it at their last sign-in) and `access`, a list of `connection_id`, `name` and `access`. `session_hours` is null without a limit. `unread` are people whose groups could not be read at their last sign-in, and `kept` those who are administrator only because nobody else could sign in as one.
- `GET /api/groups/{id}` answers with one of them and its `people`, each with `id`, `name`, `email`, `role` and `active`.
- `POST /api/groups` takes `{"provider", "group", "role", "access": [{"connection_id", "access"}]}`, with a `role`, `access`, or both. It is 409 `group_taken` if the group is there already, and 422 `administrators_not_allowed` for the role administrator without the setting of the server.
- `PUT /api/groups/{id}` replaces `role` and `access`, and `DELETE` removes the group. Both apply at once to its members, and to those whose role is only held because of it. They are 409 `role_from_environment` for a role that the server was started with, and 409 `last_administrator` if nobody could administer Plotgres afterwards.
- `PUT /api/group-settings` takes `{"session_hours"}`, from 1 to 720, or null.
- A user has `role_groups`, the groups that give their role, `role_by_hand`, the role that an administrator gave while something else decides, `role_held`, why a role stays although no group gives it any more, `role_held_for_good`, whether no sign-in ends that, because the groups of the provider are not read any more or it has another issuer, and `group_account`, which is `active` or `ended` for someone with an account only because of a group. Changing the `role` is 409 `role_from_group` while a group decides. If the role is only held, the user gets exactly the one that you send, or the same refusal if a group gives another one.
- An identity has `groups_read_at`, `group_count`, which is null if the provider was asked only about the groups here, and `groups_problem`: `unreadable`, `too_many`, `not_sent`, `not_answered` or `outdated`. `groups_ended_by_password` is true if a sign-in with a password ended what they gave, until the person uses the identity again.
- `GET /api/users/{id}/connections` has `groups` for each connection, and `GET /api/connections/{id}/grants` has `groups` and `members`, one for each person and group. Their `access` is that of the group, before the role limits it, and `active` says whether the person can sign in. They are apart from the grants. The [groups that are made in Plotgres](#groups-that-are-made-in-plotgres) are there too: their `provider` is null.
- A sign-in is 403 `no_group` for someone whose account ended with their last group.

### Groups that are made in Plotgres

[ADR 33](adr/0033-groups-of-people.md) has the rules. Every change applies at once.

- `GET /api/people-groups` answers with `groups`. Each has `id`, `name`, `created_at`, `members` (how many people are in it) and `access`, a list of `connection_id`, `name` and `access`. `GET /api/people-groups/{id}` answers with one, and its `people`.
- `POST /api/people-groups` and `PATCH /api/people-groups/{id}` take `{"name"}`. It is 409 `name_taken` if another group has the name, in upper or lower case.
- `POST /api/people-groups/{id}/members` takes `{"user_ids"}`, up to 1,000. Who is in the group already stays. If one of the users does not exist, it is 404 and nobody is added.
- `PUT /api/people-groups/{id}/connections/{connection_id}` takes `{"access"}`: `view`, `explore` or `sql`. `DELETE` ends it.
- `GET /api/users/{id}/groups` lists the groups of both kinds that a user is in, also those that give nothing, with `id`, `provider` (null if it was made here) and `group`.

## Email

- `GET /api/email` answers with `{"settings"}`, which is null if email is not configured. They have no password.
- `POST /api/email/test` sends a message to the administrator who asks, and waits for the answer of the SMTP server. If it fails, 422 `email_failed` says why. All administrators together can do this 5 times a minute on each instance.
- `GET /api/deliveries` lists the messages, newest first and 50 at a time, with `next_before` as the [history](#history) does. `?user_id=` has those about the account of one user, so only emails. `channel` is `email`, `slack`, `teams` or `webhook`. `status` is `waiting`, `sent`, `failed` or `cancelled`. `next_attempt_at` is null unless it waits for one, so also while it is being sent. `error` is why the last attempt failed. The text of a message is not stored.

## Slack

- `GET /api/slack` answers with `{"settings"}`, which is null if Slack is not connected. They have `method`, which is `webhook` or `bot_token`, `default_channel` and `channels`, which includes the default one. Both are empty for a webhook. `source` is `environment` or `app`. The token and the address of the webhook are never returned.
- `PUT /api/slack` takes `method`, `secret`, `default_channel` and `channels`, and answers as `GET`. Without a `secret`, the stored one stays, but only for the same `method`: otherwise 422 `secret_required`. `DELETE /api/slack` removes everything, and answers 204 also if there is nothing.
- Both are 409 `slack_set_by_server` if environment variables set up Slack. `PUT` and the test are 409 `public_url_required` without `PLOTGRES_PUBLIC_URL`.
- `POST /api/slack/test` takes `{"channel"}`, one of the list, or nothing for the default one. It waits for the answer of Slack. If it fails, 422 `slack_failed` says why. All administrators together can do this 5 times a minute on each instance.
- `GET /api/slack/channels` is for whoever chooses where a message goes. It answers with `channels` and `default`, which is null if Slack is not connected. For a webhook the only one is `webhook`.

## Microsoft Teams and webhooks

Both have addresses with names. `channel` is `teams` or `webhook`. [Webhooks](webhooks.md) has what they get.

- `GET /api/webhooks` answers with `teams` and `webhook`. Each has a `source`, which is `environment` or `app`, and `webhooks` with `id` and `name`. `id` is null if the environment sets them. No answer has an address.
- `POST /api/webhooks` takes `channel`, `name` and `address`, and answers 201 with `id`, `name` and `signing_secret`, which is null for Teams. No other answer has that secret. It is refused with 422 `invalid_name`, `name_taken` or `invalid_address`, and with 409 `too_many_webhooks` above 100 for each channel.
- `PUT /api/webhooks/{id}` takes `address`, or null to keep the stored one, and `new_signing_secret`. It answers as `POST`, with a `signing_secret` only if it made one. The name cannot change, because alerts and reports refer to it. If what is stored was encrypted with a key that is gone, it is 422 `address_required` without an address, and for a webhook `signing_secret_required` without `new_signing_secret`.
- `DELETE /api/webhooks/{id}` also ends the messages that wait for it.
- Changes are 409 `webhooks_set_by_server` if environment variables set the addresses of the channel. `POST` and the test are 409 `public_url_required` without `PLOTGRES_PUBLIC_URL`.
- `POST /api/webhooks/test` takes `channel` and `name`, and waits for the answer. If it fails, 422 `webhook_failed` says why, without the address. All administrators together can do this 5 times a minute on each instance.
- `GET /api/webhooks/names` is for whoever chooses where a message goes. It answers with the names, as `{"teams": [], "webhook": []}`.

## Connections

- `password` is never returned: `has_password` tells whether one is stored. In a `PUT`, `null` or nothing keeps it, an empty text removes it. A client that only knows an old state of the connection sends `null`.
- The password is encrypted together with the host, port, user, TLS mode, CA certificate and SSH tunnel. Changing one of them without the password answers 422 `password_required`, if a password is stored.
- `client_certificate` and `client_key` are in PEM form and belong together. The certificate is returned, with `client_certificate_expires_at`, and the key is not. With anything else than certificates in it, such as the key, it is 422 `invalid_client_certificate`, and `ca_certificate` is 422 `invalid_ca_certificate`. In a `PUT`, `client_key` is `null` or left out to keep the stored one. It is needed again if the certificate changes, or anything that the password is encrypted with: 422 `client_key_required`. An empty certificate removes both. If the database refuses the certificate, or it is not valid now, the answer is 422 `data_server_client_certificate`, `data_server_client_certificate_expired` or `data_server_client_certificate_not_yet_valid`.
- `ssh_host`, `ssh_port`, `ssh_username`, `ssh_host_key` and `ssh_key` are the SSH tunnel. An empty `ssh_host` means none, and removes the others. The private key is never returned. In a `PUT`, `ssh_key` is `null` or left out to keep the stored one, and is needed again if one of the others changes: 422 `ssh_key_required`. `ssh_key_passphrase` is used once and not stored. `ssh_host_key` is one line with a public key, and is required: 422 `ssh_host_key_required`. The answer has its `ssh_host_key_fingerprint`.
- `GET /api/connections/{id}/rights` looks at what the user of the connection may do besides reading. `role` is this user. Each of the `rights` has a `kind` (`attribute`, `member`, `owner`, `database`, `schema`, `table`, `sequence`, `function` or `file_function`), what it `can` do, the first 20 `objects` and their `count`, its `source` (`itself`, `group` with the name of the `group`, or `public` for what every role has), and the `sql` that takes it away. For a right from a group, `sql` takes the user out of the group, and `group_sql` takes the right from everybody in it instead. It is null otherwise. `run_as` is the role that can run it besides a superuser, or null. `cut` is true if there are more than 2,000 privileges. `refusal` says why Plotgres does not use the connection, or is null, and `warnings` are those of a test about the data of Plotgres. Nothing is changed.
- `POST /api/connections/ssh-host-key` takes `{"host", "port"}` and answers with the `host_key` that this SSH server shows now, and its `fingerprint`. It stores nothing. Compare it before you use it. It counts as a test.
- Failures of the tunnel are 422 `data_server_ssh_unreachable`, `data_server_ssh_host_key`, `data_server_ssh_authentication`, `data_server_ssh_forwarding` (the SSH server does not allow it) and `data_server_ssh_target` (it cannot reach the database).
- `POST /api/connections/{id}/test` tests the stored settings with the changes in the body, which can be `{}`. The same rule applies to the password.
- `POST /api/connections/identity-setup` answers with a new `identity_key`, its `identity_key_id` and the `sql` for the owner of the database, so that it can [check who runs a query](security.md#let-the-database-check-it). Nothing is stored. `replaces` can have the identifiers of keys that the SQL takes away. Send the `identity_key` with the connection when you test and save it. Without this field the stored key stays, and an empty text removes it, as does `expose_user_identity: false`. With `sign_user_identity: true` the answer is 422 `identity_key_required` if there is no key, sent or stored. A connection has the `identity_key_id` of its key, or an empty text, and `checks_identity` in the answer of a test says whether it works. `unused_identity_keys` has the identifiers of keys in the database that no connection of this Plotgres has, at most 20.
- A test also applies the time zone on the data server, whose list of time zones can differ from that of the metadata server. It answers 422 `data_server_time_zone` if that server does not know it.
- Each administrator can test 20 connections a minute. Saving a connection with a host and port that the administrator did not test or save within the last minute counts too: 429 `too_many_tests`.
- Everyone else sees only `id`, `name`, `access` and, if there is the [AI SQL assistant](#ai-sql-assistant) for them, `sql_help: true`.
- A changed grant applies to the next request, and to queries that run: those that the user could not start any more end with `query_canceled`. Other changed settings apply to the next request only.
- `allow_server_programs` accepts a role that can run programs or write files on the database server. Without it, tests and queries answer 422 `refused_runs_server_programs`. If it is left out, a change keeps what is stored, and it is false for a new connection.
- `forbid_stored_results` keeps the results of questions from being [stored](#stored-results), and deletes those that are. It can be left out in the same way.
- `first_weekday` is `monday`, `sunday` or `saturday`, for periods such as `this-week`. If it is left out, it stays, and is `monday` for a new connection.
- `forbid_public_links` keeps its cards out of every [public link](#public-links), at once. It can be left out too.
- `forbid_value_suggestions` keeps `column-values` [below](#schema) from answering with any value, at once. It can be left out too.
- `allow_sql_help` lets the schema go to the model for the [AI SQL assistant](#ai-sql-assistant). If it is left out, a change keeps what is stored, and it is false for a new connection.

## Schema

`GET /api/connections/{id}/schema` describes the schemas, tables, columns and keys that the role of the connection can read. `internal/catalog/catalog.go` lists the fields. The first request reads them from the database, and later ones come from memory until `POST /api/connections/{id}/schema/refresh` reads them again. Both answer with the same body. Each instance has its own copy, so a refresh does not reach the others. Changed settings of the connection apply at once everywhere.

`GET /api/connections/{id}/materialized-view?schema=public&name=monthly_sales` asks the database about one materialized view: `size_bytes` with its indexes, `populated`, `analyzed_at` if the database knows when it made the statistics, and the `definition` for those who may write SQL. If the view is locked for more than five seconds, for example by a refresh, the answer is 422 `query_timed_out`.

Reading can take a while, here and for the routes of the builder below. If the access of the user ends meanwhile, it stops within about a second, and the answer is 401, 403 or 404.

`POST /api/connections/{id}/preview` takes `{"schema", "table"}` and answers with a [result stream](#result-stream) of the first 100 rows of a table or a view, in no particular order. It has the columns that the role can read. The query has the limits of the connection, and is in the history as a built one. If the role cannot read such a table, the answer is 422 `invalid_definition`. A materialized view that was never filled fails with the code `view_not_filled`.

`allowed`, of a column or of a type, lists every value that a `CHECK` of the table or of the domain accepts. It is absent if there is none, if the list is not certain, or if a very large schema has too many of them. Like the labels of an enum, it belongs to the schema and not to the data.

`POST /api/connections/{id}/column-values` takes `{"schema", "table", "column"}` and answers with the `values` of a text or a number that has at most 50 different ones, the most frequent first. `source` is `statistics` if PostgreSQL knew them already, and `rows` if they were read. It reads a table only without usable statistics, for at most about a second, and only if the planner expects at most 100,000 rows and no more work than reading about 80 MB. `values` is empty if there are too many, if they occur fewer than three times on average, or if one has more than 60 characters or a line break. It is empty for a number in a primary, unique or foreign key and for types other than text, whole numbers and `numeric`, if reading takes too long, and if the role cannot read the column. With row-level security, everybody gets the values of their own rows. A foreign table that was never analyzed is not read. An answer is kept in memory for five minutes, for the person who asked, or until somebody refreshes the schema.

A table has `some_columns` if the role may not read all of it. A foreign table has `foreign`, with the `server` and the `schema` and `table` there. Administrators also get `foreign_servers`, with the `host`, `port` and `database` of each.

<a id="help-with-sql"></a>

## AI SQL assistant

[ADR 54](adr/0054-help-with-sql.md) has the reasons. `internal/sqlhelp` has all of it.

- `POST /api/connections/{id}/sql-help/preview` answers with what would be sent, and to whom. It sends nothing. `POST /api/connections/{id}/sql-help` sends it. Both take:
  - `kind`, which is `describe`, `explain` or `correct`
  - `question`, at most 2,000 characters. `describe` needs one, except for a preview
  - `sql`, which is all that is in the editor. The other two kinds need it. At most half of the size of a request, otherwise 422 `sql_too_long`. All of it together can also be too much: 422 `too_long`
  - `error`, for `correct`: the `sqlstate` and the `position` in `sql`, as a character from 1, or 0
  - `receiver`, for sending: that of the preview. If it is another one by now, the answer is 409 `receiver_changed`, so nothing goes to somebody whom the person did not agree to
- **Any other field is refused** with 400, so that no data gets there by mistake.
- A preview has the `receiver` with its `host` and `model`, the `instructions` and the `message`, which is all that the model gets, `tables_sent`, `tables_total`, `left_out` with at most 200 names, and `incomplete` if the database has more tables than Plotgres reads.
- The answer to the other one is NDJSON. `{"state": "waiting"}` comes at once and every 10 seconds. The last line has either `answer`, with `sql`, which is empty if there is none, and `text`, and `sent`, which is as a preview, or `error`, as in other answers. Closing the connection ends the request to the model. So does losing the access.
- It is 409 `sql_help_not_allowed` if the connection does not allow it, 409 `sql_help_off` without a model, and 429 `too_many_requests` above a limit.
- `GET /api/sql-help` answers with `settings`, which is null without a model, and has `source` (`environment` or `app`), `provider`, `address`, `host`, `model` and `has_key`. `limits`, the names of the `connections` that allow it, and the `usage` of the last `days`, which are 30 or as many as the history is kept, are there in any case.
- `PUT /api/sql-help` takes `provider`, `address`, `model` and `key`, and answers as `GET`. Without a `key`, the stored one stays, but only for the same provider and address: otherwise 422 `key_required`. An empty one means that the server wants none. `DELETE` removes everything. Both are 409 `sql_help_set_by_server` if environment variables set it.
- `POST /api/sql-help/test` takes `{}` and asks the model for one word. If it fails, 422 `sql_help_failed` says why. All administrators together can do this 5 times a minute on each instance.

## Other databases

[Combine databases](combine-databases.md) explains what these are for. They change nothing: the SQL is for someone else to run.

- `GET /api/connections/{id}/foreign-servers` answers with the `servers` of `postgres_fdw` in the database of the connection, each with `name`, `host`, `port`, `database`, `tables` and `readable_tables`. `available` says whether the extension is there or can be installed.
- `POST .../foreign-servers/sql` takes `host`, `port`, `database`, `tls_mode`, `certificate_file`, `server`, `local_schema` and `schemas`, a list of `{"name", "tables"}`. An empty list of tables means the whole schema. `remote_role` is optional: without it, there is a new name for each setup. `setup` is the code of an earlier setup, to get its SQL again. It answers with `there`, `here`, `undo_here` and `undo_there`, in this order of use, with the `setup`, the `remote_role` and the `owner` of the new tables, and with `notices` to read before. The SQL has `<password>` where a password belongs, and `<path of the certificate>` if `certificate_file` is needed and empty. It is 422 `foreign_metadata` if a schema has the data of a Plotgres.
- `POST .../foreign-servers/check` takes `{"server"}`, reads one row of up to 50 of its tables, and answers with `works` and `findings`. Each has a `state`, which is `ok`, `warning` or `failed`, a `message`, and maybe `advice` and the `detail` that PostgreSQL gave.

## Imports

[ADR 41](adr/0041-import-from-other-products.md) has the reasons.

- `POST /api/imports/preview` reads another product and answers with what an import would do. It takes `product`, which is `metabase` or `redash`, `address`, `key`, and what the person chose:
  - `folder_id`: `personal`, or the folder into which the folders of the other product come. Without it, everything is private.
  - `connections`: a list of `{"id", "action", "connection_id"}` with the identifier of the database there. The action is `create`, `use` or `left_out`. Without an entry, the server proposes one.
  - `leave_out` and `overwrite`: lists of `{"kind", "id"}`. The second one has what was changed or deleted here and is taken from there again.
  - `same_as`: the identifier of an earlier source whose address changed.
- The answer has `connections`, `questions`, `dashboards` and `other`, which is what is never imported, in sentences. A question or a dashboard has a `result`, which is `converted`, `approximated` or `skipped`, an `action`, which is `create`, `update`, `unchanged`, `changed_here`, `archived_here`, `deleted_here`, `closed_there`, `left_out` or `none`, `notes` with a `text` and a `todo`, `private` with its `private_reason`, `moves`, which is whether it leaves the personal folder, `publishes`, which is whether an update shows others what not everybody may see there, `ends`, which is what goes or stops here with an update, and `outside`, which is who else sees it, both in sentences as for a restored version, and `local_id` once it is in Plotgres. `problem` is why the import would fail, if the dry run found that out. `tested` is true for the versions 58 to 66 of Metabase, and for 10, 25 and 26 of Redash.
- `POST /api/imports` takes the same and `plan`, the fingerprint from the preview. It reads everything again, and is 409 `import_changed` if it would do something else than was shown. It answers as the preview does. All of it is imported, or nothing.
- What is wrong with the other product is 502: `source_unreachable`, `source_redirects`, `source_refused`, `source_certificate`, `source_too_slow`, `source_too_large` or `source_unexpected`. While another import reads, it is 409 `import_busy`.
- `GET /api/imports/sources` has the installations from which something was imported.

## Content in files

[ADR 55](adr/0055-content-in-files.md) has the reasons, and [the guide](files.md) the format of the files and the scopes. The command `plotgres` uses the first two addresses. They take an access token of a person and no session. Which scope it needs depends on the `part`.

- `POST /api/files/export` takes `source`, the name for the files, and optionally `repository`, `part`, which is `library` or `administration`, and `only_managed`. It answers with `files`, each with `kind`, `id`, `path` and `content`, and `left_out`, which is what is not in them, in sentences.
- `POST /api/files/apply` takes `files`, a list of `{"path", "content"}`, and optionally `part`, `archive_missing` and `take_over`. Without a `plan`, it is a dry run. With the `plan` that the dry run answered, it does the same for real, and is 409 `files_changed` if it would do something else.
  - The answer has `source`, `plan`, `applied`, `problems`, each with a `path` and a `message`, and `changes`.
  - A change has `kind`, `id`, `name`, `path`, an `action`, which is `create`, `update`, `unchanged`, `stays`, `gone` or `archive`, the `fields` that get another value, `changed_here`, and `notes`, `ends` and `outside` in sentences, as for an import. `problem` is why it cannot be applied. If there is one anywhere, nothing is applied.
  - One request has up to 5,000 files and 20 MB.
- `GET /api/files/managed/{kind}/{id}` is for the note in the web app. It answers with `managed`, which has the `source`, the `repository` and the `path` of the file, or null if no file has the item. The kind is `folder`, `user`, `group`, `connection`, `question`, `dashboard` or `event`.

## Visualizations

The `visualization` of a question names columns of its result. Whether the result has them is only known after a run. What is left out is off, empty or the first of its choices.

- `type` is `table`, `line`, `area`, `bar`, `pie`, `scatter`, `kpi`, `pivot`, `map`, `cohort`, `funnel`, `gauge`, `boxplot`, `histogram`, `waterfall` or `regions`. A table has no axis and no series. Every other type but `map`, `boxplot` and `histogram` needs `series`, a list of `{"column", "label", "color", "as_line", "right_axis"}`, and all but `kpi`, `gauge`, `map`, `boxplot`, `histogram` and `cohort` need `x_column`.
- A `funnel` has its steps in `x_column`, in the order of the rows, and one series.
- A `gauge` shows its only series from the first row, between `y_min` and `y_max`. Without one of them, the number decides. `ranges` divides it into up to 8 parts, `{"from", "label", "color"}`, from the lowest to the highest `from`. A part ends where the next one starts. `color` is `red`, `orange`, `green`, `blue` or `gray`. It can have one of `goals`.
- A `boxplot` draws a result with the columns `low`, `q1`, `median`, `q3`, `high`, `outliers`, `outlier_count` and `value_count`, and names none of them. `series` is empty. `x_column` has the names of the boxes, and without it there is one, from the first row. `y_min` and `y_max` are the ends of its scale.
- A `histogram` draws a result with the columns `bin_from`, `bin_to` and `value_count`, and names none of them. All groups need the same width, and those without a value can be missing. `series` is empty, and there is no `x_column`.
- A `waterfall` has its steps in `x_column`, in the order of the rows, and the change of each step in its only series. `show_totals` adds a bar with the sum of all steps, so the result should not have a row for it.
- `regions` has countries in `x_column`, by their ISO code or name, and one series. `combine` is for several rows of one country.
- A `cohort` draws a result with the columns `cohort`, `people_in_cohort`, `periods_later`, `people`, `percent` and `is_over`, and names none of them. Its only series is `percent` or `people`. A definition with a `cohort` can also be a `table`, a `line`, `area`, `bar` or `scatter` with `periods_later` as `x_column` and `cohort` as `group_column`, or a `pivot` of these two. It cannot have `stacked` or `show_totals`, and every other type is 422 `invalid_visualization`.
- A `map` has its places in `x_column`, or in `latitude_column` and `longitude_column`. `size_column` is for it too. Its `group_column` has the colours, and its `series` what is shown of a place.
- `group_column` splits the values. `combine` says what becomes of several rows for one place: `none`, `sum`, `average`, `min` or `max`.
- `as_line` draws a series of a `bar` chart as a line. `right_axis` gives a series of a `line`, `area` or `bar` chart the axis on the right, and needs `as_line` too in a `bar` chart. Neither is possible with a `group_column`, and one series has to stay on the left. `right_title`, `right_number_style`, `right_decimals`, `right_number_prefix` and `right_number_suffix` are for that axis.
- `goals` is a list of up to 4 lines across a `line`, `area`, `bar` or `scatter` chart, or of one on a `gauge`: `{"label", "value", "column", "right_axis"}`, with either a `value` or a `column`.
- `hide_events` leaves out the [events](#events) on a chart over time. A dashboard has the same setting for all of its charts.
- `compare_column` is for `kpi`, `show_totals` for `pivot` and `waterfall`, `show_shading` for `pivot`, and `stacked` for `area` and `bar`.
- `x_title`, `y_title`, `y_min` and `y_max` belong to the axes, `show_legend` and `show_labels` to what is drawn.
- `number_style` is `auto`, `plain`, `compact` or `percent`, with `decimals` from 0 to 10, `number_prefix` and `number_suffix`. `date_style` is `auto`, `iso`, `short`, `long`, `month` or `year`.
- `columns` are the settings of the table, in the order of its columns. Every type can have them. Each is `{"column", "label", "hidden", "width", "link", "colors"}` with the five settings for numbers and dates above. A column that is left out follows the one before it in the result.
- `link` is null, `{"kind": "url", "url"}` or `{"kind": "dashboard", "dashboard_id", "filters"}`. An address starts with `https://`, `http://` or `/`, names its host itself, and can have values behind it, as in `https://example.org/{{id}}`. An empty one stands for the value itself. `filters` is a list of `{"filter_id", "column"}`. An answer also has the `dashboard_name`, and the `name` and `type` of each filter. Without a `dashboard_name`, or with a `filter_id` that is null, the link does not work, and only those who may edit the question get it.
- `colors` is a list of `{"operator", "value", "color"}`. The first one that is true counts. The operator is `equals`, `not_equals`, `less`, `less_or_equal`, `greater`, `greater_or_equal`, `contains` or `is_empty`, and the colour `red`, `orange`, `green`, `blue` or `gray`.

## Dashboards

`cards` has all cards, on a grid of 12 columns. A card with an `id` is an existing one, and what it leaves out, apart from its place, stays as it is. Its kind and its question cannot change, so `question_id` is refused. A card without one is new: `{"kind": "question", "question_id"}` or `{"kind": "text", "body"}`. Existing cards that are not in the list are removed.

The `format` of a text is `markdown`, for the [part of it](daily-use.md#texts-on-a-dashboard) that Plotgres knows, or `plain`. A new text is `markdown` if it is left out.

The `status` of a card is `ready`, `no_access`, `question_archived` or `question_deleted`. Unless it is `ready`, the card has only its identifier, kind and place, because even a title can reveal something.

### Tabs

`tabs` has the tabs in their order, each with an `id` and a `name`. It is empty if all cards are on one page. The answer has the `tab_id` of each card, and the cards of one tab after those of the tab before.

To save a dashboard, send all `tabs`. One without an `id`, or whose `id` is gone, is new. Those that are left out of the list are removed. If `tabs` is absent, they stay as they are. A card says its `tab` with the name that it has in the same request. An existing card that leaves it out stays where it is. A new one, and one whose tab is removed, goes to the first tab. A name that is there twice, or a card on a tab that is not there, is 422 `invalid_tab`.

### Clicks

`click` of a card with a question says what a click on a part of its chart does. Without it, the card offers the next steps of a question that was made without SQL. [ADR 46](adr/0046-going-deeper-with-a-click.md) has the reasons.

```json
{"kind": "dashboard", "dashboard_id": "0f3c…", "values": [{"column": "country", "filter_id": "7b1d…"}, {"column": "month", "filter_id": "91aa…", "period": "month"}]}
```

- `kind` is `steps`, which is how every card begins, `none`, `rows`, which shows the rows behind the part, `filter`, `dashboard` with a `dashboard_id`, or `question` with a `question_id`. `rows` needs a question that is `builder`, and `explore` on its connection.
- `values` has at most 20. Each names a `column` of the result, and what gets its value: `filter`, the name of a filter of this dashboard in the same request, for the kind `filter`; `filter_id` for `dashboard`; and `parameter` for `question`. `period` says what a date stands for, `day`, `week`, `month`, `quarter` or `year`, for a filter of the type `period` if the question does not say it.
- An existing card that leaves `click` out keeps what it has. To take it away, send `{"kind": "steps"}`.
- What does not fit is 422 `invalid_click`. A target that does not exist and one that the user cannot see give the same answer. It is 409 `private_target` if others can open the dashboard and not the target.
- In answers, `works` is there if a click does all that its author wanted, and then each value has the `name`, the `type` and `multiple` of what it sets, and `target_name` is the name of the target. With `archived`, the target is in the archive, where the user can see it (`GET /api/library/archive`), and `target_name` is there too. With `hidden`, there is a target that the user cannot see. Viewers get only clicks that work for them.
- Visitors of public links and of other sites get only `{"values": [{"column", "filter", "period"}]}`, and only if they can change each of these filters.

### Copies

`POST /api/dashboards/{id}/copy` takes a `name`, a `folder_id`, which can be `personal`, and `with_questions`. It answers with 201, the `id` and the `name` of the copy, and with what is not in it: `cards_left_out`, `lists_left_out`, which are lists of values whose source the user may not use, `clicks_left_out`, which are [clicks](#clicks) that lead to what the copy cannot lead to, and `questions_shared`, which are questions that the user may not copy. It is 409 `private_question` if a private question would be on a dashboard that somebody else can see. [ADR 37](adr/0037-richer-dashboards.md) has the rules.

### Filters

A filter gives its value to parameters of the questions on the cards. `filters` has them in the order in which they are shown, at most 20:

```json
{"id": "0f3c…", "name": "since", "label": "From", "type": "date", "default_value": "2026-01-01", "locked": false}
```

- `id` identifies the filter. `name` is what mappings, runs and the address of the page call it, and no two filters of a dashboard have the same. Types and values are those of [parameters](#parameters). An empty text is no value. `multiple` and `default_values` are those of parameters too. A filter with several values needs parameters that can have several. One with a single value fits both.
- A question card has `mappings`, such as `[{"parameter": "ordered_since", "filter": "since"}]`. A parameter has one filter at most, and a filter can have many parameters, all of its own type. Otherwise the answer is 422 `invalid_filter`. A parameter that is declared but not used, in the SQL or in the definition, counts as missing.

To save a dashboard:

- A filter with an `id` changes that one, also its name. A filter without one, or whose `id` is gone because somebody removed it, is new. Leave out `locked`. The names in `mappings` are those of the same request.
- `known_filters` has the `id` of every filter that the client had loaded. One that is in it but not in `filters` is removed. Every other filter that is missing from `filters` stays, because access can change while somebody edits. So without `known_filters` no filter is removed.
- If `filters` is absent, they stay as they are, and so do the `mappings` of a card that leaves them out. The `mappings` of a card whose question is hidden or deleted are ignored.

To run a card, send `{"version": 3, "filters": {"since": "2026-02-01"}}`:

- `version` is that of the dashboard which the client shows. If it is not the current one, the answer is 409 `version_conflict`, because the filters, their defaults and their mappings can be others. Load the dashboard again. Without `version`, the card runs with what the dashboard has now.
- A filter that is absent has its default. Without a default it changes nothing, so the parameter has its own default. The parameters themselves cannot be set.
- The server checks the values. It answers 422 `unknown_filter` for one that the card does not have, `filter_required` if a required parameter gets no value, and `invalid_parameter_value`.
- A question can change after a filter was mapped to it. If the question does not use the parameter any more, or the parameter has another type, the card answers 422 `filter_outdated` as long as the filter has a value or the parameter needs one, because its rows would not be filtered.

Some filters act on cards that a person cannot see:

- If a filter acts only on such cards, or on cards whose question was deleted, it is not in the answer. It stays when they save, whatever they send, and mappings to it are ignored. It goes with the last card that it acts on.
- An editor who gives another filter the same name gets 422 `filter_name_taken`. So they can learn that a hidden filter has a name, by trying it, but not its label, type, default or cards.
- If the filter also acts on a card that they can see, it is `locked`: an editor who changes it, or its mappings, gets 403 `filter_locked`.

## Versions

[ADR 39](adr/0039-versions.md) has the reasons. `GET /api/questions/{id}/versions` and `GET /api/dashboards/{id}/versions` answer with at most 11 `versions`, the newest first. The first one is what there is now. `?before=` takes the `next_before` of the page before, which is null on the last one. `hidden` is whether there are versions that the user may not see.

Each has its number as `version`, `saved_at`, `saved_by` with `id` and `name`, or null if nobody knows, `saved_with_token`, `restored_from`, which is the version that it repeats or null, and `content`:

- For a question, the fields that `PUT` takes, the `connection` with its name, and `source_question` with the `id` and the name of the question that it reads, if the user can see that now. Dashboards that links lead to have their present names, or none.
- For a dashboard, `name`, `description`, `refresh_seconds`, `tags`, `filters`, `tabs` and `cards` as `GET /api/dashboards/{id}` has them. The `question` of a card has only its `id` and its present `name`.

`POST .../versions/{version}/restore` takes `{"version"}`, the one that is there now, and saves the earlier one as the next. It answers as `PUT` does, and is refused for the same reasons, also with `version_conflict`. It adds three lists of sentences for people:

- `left_out`: what could not come back, such as a list of values whose question is gone, or a card that the user cannot see.
- `ends`: what goes or stops, such as cards, tabs and filters that the version does not have, public links to a single card that goes, reports that use such a filter, and embeds that show nothing afterwards.
- `outside`: who else sees or uses it: people without an account, through public links and embeds, and for a question also what reads its result.

With `"preview": true` it changes nothing, and answers only with these three lists. What stops a restore stops its preview with the same error.

## Folders and tags

[ADR 17](adr/0017-library.md) has the reasons. `GET /api/folders` answers with all `folders`: `{"id", "name", "parent_id"}`. The first one is at the top, with `parent_id` null. It cannot be changed.

- `POST /api/folders` takes `name` and `parent_id`, which is the top if it is left out. `PATCH` takes one of them or both. Names are unique in a folder, whatever their case is: 409 `folder_name_taken`. Folders are at most 4 levels deep: 422 `folder_too_deep`.
- `DELETE /api/folders/{id}` answers 409 `folder_not_empty` if something is in it, which can be a question that you may not see. With `?contents=move`, everything in it moves to the folder above. With `?contents=archive`, the folders in it are deleted too, and everything goes to the archive that you may edit. The rest moves to the folder above.
- Questions and dashboards have a `folder_id` and `tags`, also in the lists. `POST` accepts both. A `PUT` accepts `tags`, which stay as they are if they are left out, and ignores `folder_id`. `known_tags` has the tags from which the client began: one of them that is gone since, for example because it got another name, does not come back, and tags that were added since stay. For something new, those that nothing has that you may see are left out.
- The folder `personal` is the one of the owner, which only they and administrators see. For everyone else, what is in it answers 404. `owner` has the owner of a question or a dashboard, who is at first its author.
- `POST /api/library/move` puts up to 500 items into a folder, all of them or none. It needs a `folder_id`, so that nothing is shared by accident: `{"folder_id": "…", "items": [{"kind": "question", "id": "…"}, {"kind": "dashboard", "id": "…"}]}`.
- Moving something to `personal` is for its owner and administrators, and makes them its owner: 403 `not_owner`. An administrator who takes a private dashboard gets its private questions as with a transfer, see below. It answers 409 `on_shared_dashboard` for a question on a dashboard that others see. The other way, a dashboard with private questions answers 409 `private_question`, unless `with_questions` is true, which moves these too. Adding a private question to a shared dashboard has the same code. 409 `private_to_others` is for a question that is private to another person.
- `POST /api/library/transfer` takes the same `items`, an `owner_id` and `with_questions`. It is for the owner and administrators. Private items stay private, for the new owner. With `with_questions`, the private questions on private dashboards go along. If another private dashboard, a schedule or an alert of the old owner needs one, the new owner gets a copy, and the dashboard uses it. That is limited to 100 copies: 409 `too_many_copies`. `POST /api/library/transfer/preview` takes `items` and says before what happens: `moved` and `copied`, each with `id` and `name`. It also has what stays with the person who made it: `reports` and `alerts`, those of the user or all for an administrator, and the number of `public_links`. `GET /api/library/owners` has everyone who can be one.
- `GET /api/library/private` has the private items of others, with their `kind` and `owner`.
- `DELETE /api/questions/{id}`, `DELETE /api/dashboards/{id}` and, for several `items`, `POST /api/library/archive` move something to the archive. After that, every address of it answers 404. `GET /api/library/archive` has what you may restore, with `archived_at` and `archived_by`. `POST /api/library/restore` and `POST /api/library/delete`, which deletes for good and is for the owner and administrators, take `items` too. A private question can be on a dashboard that was shared while it was in the archive. Restoring it then answers 409 `restored_question_private`, unless `private_questions` is `share`, which puts it into the folder of the dashboard, or `remove`, which takes it off.
- `GET /api/people` has the `people` to whom alerts and reports can go by email, each with `name` and `email`, beginning with the user. It has at most 1,000, for viewers only themselves, and nobody if email is not set up. Those with a domain that `PLOTGRES_SMTP_ALLOWED_DOMAINS` does not list are left out.
- `POST /api/library/favourite` takes a `kind`, an `id` and `favourite`. The lists have `favourite` for whoever asks, and `updated_by`, which is null if nobody knows. A dashboard also has `has_questions`: whether a card shows a question that is not in the archive.
- `GET /api/questions/{id}/usage` has the `dashboards` with the question that you may see, the `filters` whose list it gives, also through a question that reads it, each with its `name` and `dashboard`, its `alerts`, the `questions` that read it, and `clicks`, the dashboards where a click opens it. A filter is left out for whoever may not know where its list comes from. `GET /api/dashboards/{id}/usage` has the `reports` of a dashboard and the same `clicks`. A dashboard is left out of `clicks` for whoever may not know where its click leads. Alerts and reports are those of the user, or all for an administrator. `public_links` is the number of links to the dashboard that work, or would if public links were turned on. It is 0 for viewers. `embedded` says the same about other sites that show it with signed tokens.
- `GET /api/dashboards/{id}/audience` says who will not see all of a dashboard. `connections` has each connection of its cards without which some active people are, with the ids of those `cards`, the `count` of the people and, only for administrators, the first 100 of them as `people`. `filters` has the ids of the filters whose list of values comes from that connection, which these people do not get; `cards` can then be empty. Connections that the editor may not use are left out, and it is empty for a private dashboard.
- `GET /api/first-steps` says how far a new installation is with showing a dashboard to a colleague. `seen` is whether someone else than its owner ever got a result on a dashboard in a team folder, see [ADR 60](adr/0060-when-the-first-steps-end.md). Plotgres stores only when that was, and not who it was or which dashboard. `others` is whether someone else has an active account. Until `seen`, `dashboard` is one to show, or null if none with a question is in a team folder, and `has_access` is whether someone else may see data on it.
- A dashboard has `ask` if the person has no access to one of its cards: the names of up to three administrators.
- `GET /api/library/search?q=…` has the `kind` and the `id` of what you may see and has all words of `q`, the best first, at most 1,000. A word can be the beginning of one. If nothing has them, it answers with what has them inside a word or with a typing error, see [ADR 45](adr/0045-searching-with-typing-errors.md). It looks at names, descriptions, tags, authors, owners, connections and, on connections where you have the level `sql`, at the SQL.
- `GET /api/questions` and `GET /api/dashboards` have the first 200, by their names. `more` says whether there are others, and `total` how many there are.
- `GET /api/library/items` has all of them, in pages of 100, or of `limit`, which is at most 200. `next_after` is the value of `after` for the next page, and has no other meaning. `items` are as in the lists, and only a question has a `visualization_type`. `order` is `name`, `folder`, which is the order of the tree, or `fit`: first the name that is `q`, then those that begin with it, and then those of which words begin with each word of `q`. These narrow it, and all of them have to fit: `kind` (`question` or `dashboard`), `folder`, with `inside=true` also what is in the folders inside, `author`, `connection`, `type`, `question_kind` (`sql` or `builder`), `tag`, which can be there several times, `own=true`, `favourite=true`, and `q`, which finds what the search does, also with a typing error, and what has each word anywhere in its name, description, tags, connection or folder. `item=question/…` or `item=dashboard/…`, up to 200 times, looks only at these, and then `q` corrects no typing error.
- `GET /api/library/facets` counts by what the items can be narrowed: `folders`, `tags`, `types`, `connections` and `authors`, each with `id`, `name` and `count`, and the `total`. `kind` is for one of the two kinds.
- These lists and `GET /api/folders` have an `ETag`. With it in `If-None-Match`, the answer is 304 if nothing changed.
- An item has at most 20 tags, of at most 50 characters. They are stored in lower case. `POST /api/tags/rename` takes `from` and `to`. If something has the tag `to` already, it answers 409 `tag_exists`, unless `merge` is true.

## Events

[ADR 48](adr/0048-events-on-charts.md) has the reasons.

- `GET /api/events` has the latest 1,000 `events` of people that you may see, and the latest 2,000 of programs. `more` says if people wrote others, and `more_from_programs` if programs sent others. An event has `id`, `name`, `description`, `folder_id`, which is `personal` for one that is private, `author`, and either `day`, such as `2026-03-12`, or `at`, a time in UTC. `outside` is whether a public link or another site can show it, and is always false for viewers. `updated_at` is when it was changed last. `questions` are those whose rows are events: `id`, `question`, `time_column`, `name_column`, `folder_id` and `author`. Those that you may not see are left out, and nothing says so. `archived_questions` are those whose events are missing because the question is in the archive, each with its `name`, which viewers do not get.
- With `?folder=…`, it has only what is drawn on questions and dashboards in this folder, or in `personal`. Of the questions, these are at most 10, and `more_questions` says if there are others.
- `POST` and `PUT` take `name`, `description`, `folder_id` and either `day` or `at`, with an offset. It is 422 `invalid_time` for anything else, 403 `not_owner` if you make private what somebody else wrote, and 409 `too_many_events` if you have 5,000.
- `POST /api/event-questions` takes `question_id`, `time_column`, `name_column` and `folder_id`. It is 422 `private_question` if the question is private and the folder is one of the team. `run` takes an empty object, and answers with at most 500 `events`, `more`, and `skipped`, which is how many rows have no name or no time. An event has `day`, `at`, or `local` for a column without a time zone, such as `2026-03-12T09:30:00`. It is 422 `missing_column` or `invalid_time_column` if the columns do not fit any more. An error of the query has its code.
- `GET /api/event-addresses` has the `addresses` to which programs send events: `id`, `name`, `folder_id`, or null if the folder was deleted, `owner`, `state`, which is `works`, `folder_deleted`, `person_inactive` or `role_too_low`, the number of `events`, `created_at`, `last_used_at` and `may_replace`. `POST` takes `name` and `folder_id`, and answers with the `address` and its `secret`, which is never there again. So does `POST /api/event-addresses/{id}/secret`, with an empty object. It is 422 `personal_folder` for a personal folder, and 409 `too_many_event_addresses` if you have 20. `DELETE` takes `?events=delete` to delete what it sent too. [ADR 56](adr/0056-events-from-programs.md) has the reasons.
- `POST /api/incoming-events` takes `name`, and optionally `description`, `day` or `at`, and `id`, and answers with 204. The secret is in the header `Authorization: Bearer`, or at the end of the address. It is 401 `invalid_secret` for whatever is wrong with it, 422 with the code of a field, 413 for more than 32 KB, and 429 `too_many_requests` or `too_many_events` with `Retry-After`. The author of such an event is the address, and `by_program` is true.
- `GET /api/folders/{id}/usage` has the `visitor_events` of all dashboards inside a folder: those that public links and other sites show, with `id`, `name` and `folder_id`. The usage of a dashboard has them too, for editors, and that of a question says with `gives_events` whether its rows are events. `POST /api/library/move/preview` takes the `items` of a move and has the `visitor_events` of all of them. A move after which one is not drawn any more takes it from visitors for good.
- Deleting a folder moves its events to the folder above, whatever `contents` says.

## Public links

[ADR 18](adr/0018-public-links.md) has the reasons.

- `GET /api/sharing` answers with `enabled` and `embed_origins`, the sites that may show links in a frame. `enabled_source` and `embed_origins_source` are `environment` or `app`. `PUT` takes one or both of the first two. It is 409 `set_by_environment` for what the environment decides, and 422 `invalid_embed_origins` for what is not the origin of a site, or has a host that a content security policy cannot name: an IPv6 address, or one with an underscore.
- `POST /api/dashboards/{id}/share-links` takes `card_id`, or null for the whole dashboard, and `expires_in_days`, or null for no end. With `"show_lists": true`, visitors get the [lists](#lists-of-values) of the filters. `events` are the [events](#events) that they see on charts, at most 200: a list of `{"id", "updated_at"}`, with the `updated_at` of the event as it was read. It is 409 `events_changed` if one of them was changed since, is not in a folder of the team, or is not drawn on the dashboard. A link has them as `events` too. It answers with `{"link", "token"}`. This is the only answer with the token. It is 403 `public_links_off` if there are none, 409 `private_dashboard` if the dashboard is in a personal folder, 422 `share_no_access` if the user cannot see all of it, and 422 `share_nothing` if no connection of the cards allows it. It is 422 `too_many_links` if the dashboard has 50 that did not end. The message says if other people made them.
- `GET /api/connections/{id}/public-tables` says which tables public links use, also those that show questions of another connection to the same database. `places` are the questions on dashboards with links that did not end: `dashboard` and `question`, or null if the user may not see it, the number of `links`, `paused`, which is whether nobody can open them now, and `doubt`, which is why the question can read more tables than those that name it: `function`, `statistics`, `failed`, `unavailable`, `too_many`, `parts`, `connection` or `stored`, or empty. `connection` means that nobody can tell whether another connection leads to the same database, because of an SSH tunnel. A place can also be the list of a filter. Then `list` has the name of the `filter`, or null, and `from`, which is `column` or `question`. `tables` have a `schema`, a `name` and the indexes of their `places`. If a place that is not paused has a doubt, any other table can be public too. `functions` are the names behind the doubt, for users with `sql`. [ADR 28](adr/0028-public-tables.md) has the reasons.
- `GET /api/dashboards/{id}/public-tables` says the same about a link that the user would make, and `GET /api/share-links/{id}/tables` about one that is there. Each of the `connections` has `tables`, `cards` with the indexes of their `tables` and the `doubt`, and `lists` with the same, the name of the `filter` and the `cards` on which it acts. For a link that would be made, they are what it shows with `show_lists`. `pasted` are the pasted lists of the team that the questions read, whose values reach visitors, and each of the `cards` and `lists` has the indexes of its own in `pasted`. A pasted list has no `name` without `explore`. A table has no `name` if the user may not know it: it needs `explore`, and `sql` for one that the schema does not list.
- `GET` of the same address as for a new link answers with `enabled`, `embed_origins`, `public`, which is whether some link works, `private`, which is whether there cannot be one, `embedded`, which is whether another site can show the dashboard now with signed tokens, `fixed_filters`, which visitors of a new link could not change, for a link to the card `card_id` or, with null, to the whole dashboard, and `with_lists` if that is so even when it shows the lists, `blocked_cards`, whose data they would never see because a filter that they could not change has no value, and `links`: those that the user can withdraw, which are their own, and all of them for an administrator and for an editor who owns the dashboard. `GET /api/share-links` has those of everybody, in pages of 50, like the history.
- `works` of a link is false if it is too old, if its maker may not share any more, or while its dashboard is not shown to anybody through it: `stopped` is then `private` or `archive`, and otherwise null.

The routes for visitors take the token in the header `Plotgres-Link`. They never look at the session.

- `GET /api/public/dashboard` answers with the name, texts, filters and cards. A card has a `key`, which only this link knows, and the names of its `filters`. Those that do not fit its question any more are in `outdated_filters` too: the card refuses their values. A filter with `"fixed": true` keeps its default, because it takes only the values of a list that the link does not show. A run with another value is 422 `filter_fixed`, whatever the value is.
- `GET /api/public/map` answers as `GET /api/map`: where the pictures below maps are, as `tiles_url` and `attribution`. Both are empty if there are none.
- `POST /api/public/cards/{key}/run` takes `version`, that of the dashboard, and `filters`. It answers with lines as in the [result stream](#result-stream), but with less in them: `{"stored_at"}` if the result was stored, `{"state": "waiting"}` or `{"state": "running"}`, `{"columns"}` without the time zone and with shorter titles for values inside JSON, the rows, and at the end `{"row_count", "truncated", "has_gaps", "limited", "unsorted", "first_row", "error"}`. If the visualization is not a table, `columns` and the rows have only the columns that it draws, and of a key figure only the first row. `first_row` is there if it has others and is not the latest one. Its `place` is `oldest`, or missing if it is only the first. The number of rows and the date are never sent. If the result does not have them, there are none, and the error is `card_failed`. `limited` is not there if the result certainly has only one row.
- Every reason for which a link or a card is not there is 404 `link_not_found`. The other errors are 409 `dashboard_changed`, 429 `busy`, 422 `card_slow`, 422 `card_empty` if there is no data yet, 422 `card_failed`, and those about the value of a filter. After the first line, they are in the last one.

## Other sites

[The guide](embedding.md) has the token, and [ADR 40](adr/0040-signed-embedding.md) the reasons.

- `GET /api/embedding` answers with `enabled`, `enabled_source`, `embed_origins`, the `keys` without their secrets, the `embeds` of all dashboards, and `needs_password` and `needs_code` for a new key. `PUT` takes `enabled`. It is 409 `set_by_environment` if the environment decides it.
- `last_used_at` of a key is exact to a minute, and null if it was never used. `readable` is false if the server does not have the encryption key for it.
- `POST /api/embedding/keys` takes a `name` and, as a [new token](#access-tokens) does, the `password` and the `code`. It answers with `{"key", "secret"}`. This is the only answer with the secret. It is 422 `too_many_keys` if there are 20.
- `PUT /api/dashboards/{id}/embed` also takes `events`, as a public link does. One that visitors see already needs only its `id`. Without `events`, they stay as they are, and an empty list shows none. `embed` has them as `events`.
- `GET /api/dashboards/{id}/embed` answers with `enabled`, `embed_origins`, `private`, the `filters` that can be chosen, and `embed`, or null. An embed has `id`, `saved_by`, with whose access it runs, `works`, its `filters` with `signed` and the `name` in the token, and `left_out`: the cards that visitors do not get, with the signed `filters` that do not act on them. That list is empty if the reason is another one. `filter_id` is null for a filter that was deleted, or that you cannot see: then `hidden` is true, and there is no name. `has_hidden` says that such filters do not act on a card. `removable` is whether you may stop it. `DELETE` is 403 `embed_of_others` for everybody but the person who saved it, the owner of the dashboard and administrators.
- `PUT` takes `signed` and `open`, the identifiers of filters, and makes the embed or changes it. It is 403 `embedding_off`, 409 `private_dashboard`, 422 `nothing_signed`, 422 `invalid_filter`, 422 `share_no_access` or `share_nothing` as for a public link, 422 `cards_not_filtered` with the names of the cards, and 422 `filter_name_taken` if the token already has the name of the filter for another signed one, which was called so before.

The routes for visitors take the token in the header `Plotgres-Embed`. They are those of [public links](#public-links) with `/api/embed` in place of `/api/public`, and answer the same, with these differences: 401 `embed_expired` asks for a new token, and `filters` can have only those that visitors can change. None of them is `fixed`: they take every value, also one that is not in their list. Every other reason is 404 `link_not_found`, and the server log says which.

## Access tokens

[ADR 23](adr/0023-public-api.md) has the reasons, and [the guide](public-api.md) the addresses that accept a token.

- `GET /api/api-settings` answers with `enabled`, `max_days`, `sign_in_days`, `mcp` and `application_hosts`, each with a `_source`, which is `environment` or `app`, `needs_password` and `needs_code` for a new service token, and `can_sign_in`, which is whether the public address of the server allows `application_hosts`. `PUT` takes one or more of the five. It is 409 `set_by_environment` for what the environment decides.
- `GET /api/account/tokens` has the user's `tokens`, and what a new one needs: `enabled`, `mcp`, `max_days`, `needs_password` and `needs_code`. `application_hosts` are the hosts whose applications can connect now. `POST` takes `name`, `scopes`, `expires_in_days` and, if `needs_password` is true, the `password`: otherwise 403 `wrong_password`. If `needs_code` is true, it takes a `code` of the [second factor](security.md#two-factor-authentication-2fa) too: otherwise 403 `second_factor_required`, `wrong_code`, `code_used` for one that was right but used before, or 429 `codes_stopped`. It is 409 `password_changed` if that changed meanwhile. It answers with `{"token", "secret"}`. This is the only answer with the secret. It is 403 `api_tokens_off` if there are none, and 409 `too_many_tokens` for a person with 50.
- `POST /api/tokens` makes a service token. It takes a `role`, which is `editor` or `viewer`, and `grants`, such as `[{"connection_id": "5b1e…", "access": "view"}]`. `GET /api/tokens` has the tokens of everybody, in pages of 50 like the history. Of a service token, `user` is null.
- Each token has `pauses_at`, when it stops until its person signs in again, or null if it never does, `paused`, and `has_groups`, which is whether that person has something from a group. [When people leave](public-api.md#when-people-leave) says why.
- `application` of a token is the host of the application for which its person signed in, and otherwise null. `stopped` is whether that host is not allowed any more.
- `DELETE` revokes a token. A token that expired stays in the lists for 30 days.

### Applications that sign in

[ADR 34](adr/0034-sign-in-for-applications.md) has the reasons. While no application can connect, the first two are 404, and the others 403.

- `GET /.well-known/oauth-protected-resource/api/mcp` and `GET /.well-known/oauth-authorization-server` describe the MCP server and how to get a token for it. A 401 of `/api/mcp` names the first one. If Plotgres is [below a path](reverse-proxy.md#below-a-path), these two do not begin with it, because the standards want it otherwise: they are `/.well-known/oauth-protected-resource/analytics/api/mcp` and `/.well-known/oauth-authorization-server/analytics`. They also answer below the path, as every other address.
- `POST /api/oauth/check` is for the page `/connect`. It takes the `query` of its address, and answers with the `name` and `host` of the application, `on_computer`, the `scopes` that it asks for and the user can have, `max_days`, `needs_password`, `needs_code`, `has_groups` as for a token, and `decline_url`, which leads back without anything allowed. If `problem` is not null, nobody can agree. If `paused` is true, the tokens of the user are paused, and they have to sign in again before they can agree. It is 422 `invalid_request`, `invalid_client` or `invalid_redirect_uri` if there is nobody to answer to, 403 `application_not_allowed` for a host that is not on the list, and 502 `client_unavailable` if the document of the application cannot be read.
- `POST /api/oauth/agree` takes the `query`, `scopes`, `expires_in_days` and, if needed, the `password` and the `code`. It answers with the `url` that leads back to the application, with a code. It has the errors of a new token too, and is 403 `sign_in_again` while the tokens of the user are paused, and 409 `too_many_waiting` if 10 agreements of the user wait for their applications. These do not count for the 50 tokens.
- `POST /api/oauth/token` is for the application, and takes a form as in OAuth 2.1, with the `grant_type` `authorization_code` or `refresh_token`. Its errors have the form of that standard: `{"error", "error_description"}`.

## Built questions

A question has the `kind` `sql`, with its `sql`, or `builder`, with a `definition` from which the server makes the SQL. The kind never changes. `internal/builder/definition.go` describes the definition and what it means:

```json
{
  "source": {"alias": "orders", "schema": "public", "table": "orders"},
  "columns": [{"alias": "orders", "column": "ordered_at", "time_bucket": "month"}, {"aggregate": "count"}],
  "filters": [{"alias": "orders", "column": "status", "operator": "in", "operands": ["paid", "shipped"]}],
  "sorts": [{"column": 0}]
}
```

- Its `parameters` are those of the question and not part of the definition. A filter names one in `parameter`. If it has no value, the filter is left out.
- The operator `in_period` is for dates and times. Its operand, or its parameter of the type `period`, is a [period](#parameters). `in` and `not_in` can take a parameter that is `multiple`.
- `json_lenient` in a column or a filter makes a value inside JSON empty if it does not fit its `json_type`. Without it, such a value fails the query.
- `formulas` has numbers that are made of others in the same row: `[{"name": "gross", "operands": [{"alias": "orders", "column": "total"}, {"operator": "times", "number": "1.19"}]}]`. The operators are `plus`, `minus`, `times` and `divide`, and the operands are worked out from the first to the last. An operand is a column, `{"formula": "..."}` for an earlier formula, or a `number` as a text. `empty_as_zero` takes 0 for a missing value. Columns and filters name a formula with `formula` in place of `alias` and `column`.
- With `match_any`, a row has to match one filter and not all. Filters with the same `group`, a number from 1, count as one, and are joined the other way.
- `source` can have a `question_id` in place of `schema` and `table`. That question is `builder` too, belongs to the same connection, and is read with its defaults. [ADR 32](adr/0032-calculations-and-questions-as-a-source.md) has the rules. If it is missing or hidden, the answer is 422 `invalid_definition` in both cases. A question that others see cannot read a private one: saving it, and moving or giving away either of them, answers 409 `reads_private`.
- `each_element` in a column makes a group for each value of a list. `fill_periods` in the definition adds the periods without rows between two that have some and are at most 1,000 periods apart, if all periods and groups together are at most a million. It does nothing unless exactly one column has a `time_bucket` and another one an `aggregate`.
- `cohort` asks who comes back, in place of `columns`, `sorts`, `row_limit` and `fill_periods`: `{"who": {"alias": "orders", "column": "customer_id"}, "time": {"alias": "orders", "column": "ordered_at"}, "period": "month", "periods": 12}`. `period` is `week` or `month`, and `periods` is from 2 to 60. The result has a row for each cohort and each period that has begun. Filters on the column of `time` only choose which cohorts are shown, and cannot be joined with others by "or". It takes no `behind`, and has no next steps. [ADR 51](adr/0051-cohorts.md) has the rules.
- `box` asks how the numbers of a field spread: `{"alias": "orders", "column": "total"}`, or `{"formula": "gross"}`. It is in place of calculations, `sorts`, `row_limit` and `fill_periods`, and `columns` has at most one, which forms the groups. The result has that column and those that a `boxplot` draws. It takes `behind`, and no `compare`.
- `histogram` asks how often the numbers of a field occur: `{"alias": "orders", "column": "total", "groups": 30}`. `groups` is about how many groups there are, from 2 to 200, and `width` how wide each one is. Only one of them can be there, and without both there are about 20. It is in place of `columns`, `sorts`, `row_limit` and `fill_periods`. The result has the columns that a visualization of the type `histogram` draws, and a last row without ends if some rows have no number. In `behind`, the columns 0 and 1 are `bin_from` and `bin_to`, and both are needed.
- The definition is compiled against what the role of the connection can read. A question that does not work is not saved: 422 `invalid_definition` says why. This is not checked again if a change keeps the connection, the definition and the parameters, such as a new name. One that stops working, because a table or a column is gone, can still be read and gets the same error when it runs. Only someone with `explore` is told the names.
- People with `view` get neither the definition nor the SQL.
- `run` and `export` under `/api/connections/{id}/builder` take `behind` for the rows of which a part of the result is made: `{"groups": [{"column": 0, "values": ["2026-07-01 00:00:00+00"]}, {"column": 1, "empty": true}]}`. `column` is a position in the columns of the definition, from 0, and has to be one that forms groups. `values` are at most 1,000, as the result has them, and `empty` is the group of NULL. Groups that are not named can have any value. The answer has every column of the tables. `run` sends at most 1,000 rows, and `export` as many as every export.

- `run` and `export` take `compare` in place of `behind`, for how a count or a sum changed between two periods: `{"part": {"groups": [...]}, "with": "2026-06-01", "measure": 1, "by": {"alias": "customers", "column": "country"}}`. `part` is as `behind`, with exactly one value for the only column that has a `time_bucket`. `with` is the start of the other period, `measure` the position of the column with the number, and `by` a column that forms groups. The answer has the columns `value`, `is_rest`, `now`, `before` and `groups`: a row for each of the eight values that changed most, and one with `is_rest` for all others, where `groups` is how many they are. `now` or `before` is null if the period has nothing. What does not add up is refused with 422 `invalid_definition`.
- `behind` and `part` can have `first_days`, from 1 to 366: then only so many days of each period count.

The routes under `/api/connections/{id}/builder` are for definitions that are not saved. The first two take `{"definition", "parameters"}`, and a `question_id` for changes of a saved question, which cannot read itself.

- `compile` answers with the `sql`, the names of the `columns` and `warnings`. If something is wrong, `sql` is null and `problems` has each `message` with its `part`, such as `filters[2].operands[0]`.
- `steps` also takes `behind`, a part of the result, and answers with `steps`: definitions that go on from it. Each has a `kind`. `finer` has the `time_bucket` that it uses, `split` the column in `split_by`, and `only` the `column` whose value it fixes, as a position in the columns from 0. All have a `definition` with ordinary filters. With `measure`, the position of the column that was pressed, or the first number without it, the answer has `compare` if the part can be compared with another period: the positions of the `period` and the `measure`, `with`, the start of the period before, `today` in the time zone of the connection, and the `columns` that can be `by`, each with a `field` and a `title`. The first `tried` of them probably have few values. `over_time` is a definition with the number for each period, if ordinary filters can say the same as the part.
- `choices` answers with suggested `joins` along foreign keys, and for foreign tables also by names and types, then with an empty `foreign_key`, `multiplying_joins`, the positions of present joins that can repeat rows, and with the operators, calculations and time periods for each type: `types` by the `type_oid` of a column, `json_types` for values inside JSON, and `rows` for calculations without a column. If the definition reads another question, `source` has its `name`, and its result as a `table` with `types`, as in the schema. The name of that table is the identifier of the question.
- `json-keys` takes `{"schema", "table", "column", "path"}` and answers with the `keys` that some of the rows have there, among those that the person may see. It looks at up to 1,000 rows, for at most five seconds, and stores nothing. `rows` is how many it saw. Each key has its `types`, the number of `rows` that have it, and `values`, how many are not null. `read_as` is the type that at least 95 of 100 values fit, or `text`, and `unfit` has for each other type how many values would be empty. The column must be `json` or `jsonb`.
- `run` and `export` take `{"definition", "parameters", "values"}` and answer as the routes for SQL do.

To continue in SQL, create a new question of the kind `sql` with the `sql` of `compile`. Make its parameters required, because SQL cannot leave out a filter.

## Parameters

SQL contains `{{name}}`. Strings, quoted identifiers, dollar quoting and comments are left alone, so write `now() - {{days}} * interval '1 day'`, not `interval '{{days}} days'`. A parameter cannot touch a word or a number, as in `orders_{{year}}`. `web/src/sql/parameterGrammar.ts` has the whole grammar. Each parameter is declared:

```json
{"name": "since", "label": "Since", "type": "date", "default_value": "2026-01-01", "required": true}
```

- Types: `text`, `integer`, `number`, `boolean` (`true` or `false`), `date` (`2026-01-31`), `timestamp` (`2026-01-31 09:30`, optionally with seconds and an offset), `uuid` and `period`. The type validates the value. PostgreSQL infers the type it uses from the SQL, so an ambiguous place needs a cast, such as `{{n}}::int`. It does so for each place separately. Only if it then refuses the query because two expressions with the same parameter are not equal, as in `SELECT` and `GROUP BY`, the name gets one type everywhere.
- Values are sent as text by name: `{"values": {"since": "2026-02-01"}}`. A parameter that is absent has its default. `null` is NULL, which a required parameter refuses.
- A `period` is used as `{{name.start}}` and `{{name.end}}`, and in no other way. Its value is one of `today`, `yesterday`, `this-week` and `last-week`, the same with `month`, `quarter` and `year`, `last-7-days` with any number up to 9999 and `days`, `weeks`, `months`, `quarters` or `years`, or two days such as `2026-01-01..2026-01-31`, of which one can be missing. `last-7-days` ends before today. `last-7-days-including-current` ends with it. PostgreSQL gets the first day and the one after the last, as dates without a time, or `-infinity` and `infinity`. The server works them out when it gets the request, in the time zone of the connection. For a saved question, the first line of the answer has them in `periods`: `{"name": {"start": "2026-12-16", "end": "2026-12-23"}}`.
- With `"multiple": true`, a parameter can have up to 1,000 values. Its default is then in `default_values`, a list of texts, and `default_value` is null. In `values`, send a list: `{"countries": ["IT", "DE"]}`. A text is a list of one, and an empty list is no value. PostgreSQL gets one array, for `country = ANY({{countries}})`. `IN ({{countries}})`, `IN ('FR', {{countries}})` and comparisons such as `= {{countries}}` are refused with 422 `invalid_parameters`, because PostgreSQL would silently find nothing. A `boolean` or a `period` has only one value.
- `choices` is the list from which people choose, for every type but `boolean` and `period`. See [lists of values](#lists-of-values).
- `[[ AND country = {{country}} ]]` is an optional part: it is left out while one of its parameters is NULL. It needs a parameter, and cannot be inside another one. `[[` right after `ARRAY`, or after `[` or a comma inside brackets, is an array, as in PostgreSQL. Anywhere else inside brackets it is a mistake. A mistake is 422 `invalid_placeholder`. The position of an error is that in the SQL as it was sent.
- The body of `/api/connections/{id}/run` is `{"sql", "parameters", "values"}`. For a saved question it is `{"values"}`, or `{}`. A card has [filters](#filters) instead. Both can have [`stored`](#stored-results).

- A value is sent to PostgreSQL once for each place that uses it, so there are limits, also when a question is saved:
  - 100 parameters and 1,000 places in the SQL, otherwise 422 `invalid_placeholder`;
  - 1,000,000 bytes for the values of all places together, otherwise 422 `parameter_values_too_large`;
  - 50,000 bytes for all default values together, otherwise 422 `invalid_parameters`.

<a id="pasted-lists"></a>

### Lookup tables

`{{list:name}}` in SQL is a [lookup table](daily-use.md#lookup-tables-csv), which is read like a table. [ADR 49](adr/0049-pasted-lists.md) says how. In a definition, a join has `"list": "name"` in place of `schema` and `table`, and a filter with `in` or `not_in` has `"list"` and `"list_column"` in place of `operands`. `.../builder/choices` has all `lists` that can be used, like tables.

`POST /api/lists/read` answers with what a text means, and stores nothing:

```json
{"text": "customer\tgoal\n1\t2,5", "is_file": false}
```

```json
{"separator": "tab", "header": true, "columns": [{"name": "customer", "type": "integer"}, {"name": "goal", "type": "number"}],
 "asks_numbers": true, "numbers": "comma", "asks_days": false, "days": "", "row_count": 1, "rows": [["1", "2.5"]], "problems": [], "problem_count": 0}
```

- `separator` (`tab`, `semicolon`, `comma` or `nothing`), `header`, `numbers` (`point` or `comma`), `days` (`day` or `month`) and `columns` with `name` and `type` say how to read it. What is left out is found out.
- `asks_numbers` and `asks_days` say whether it matters how these are written. If `numbers` or `days` is empty then, nobody knows. So it is with `separator`.
- `problems` has the first 20 values that do not fit, with `row`, `column`, `value` and `message`. Rows count from 1, with that of the names.

`POST /api/lists` takes the same with `connection_id`, `name` and `private`, and `PUT /api/lists/{id}` with the `version` that is replaced. Both refuse a text with problems. `GET /api/lists/{id}` has the first 100 `rows`, or `null` if the server does not have the key for them.

- `may_change` of a list says whether this person may replace, share and delete it. `.../usage` has the `questions` that use it, each with `gives_events` if its rows are events on charts, and the `dashboards` that people outside see, with `public_link` and `embedded`.
- `unknown_list`: there is no such list, or this person cannot see it. `ambiguous_list`: they have a private one with the name of one of the team.
- `list_key_missing`: this server does not have the encryption key of the list, for example while the key is replaced.
- `missing_list`: the team would get a question, for example by moving it, that reads a list which the team never had. If it is a private list of this person, the code is `reads_private`.
- `name_used`: a list of the team that was deleted had the name, and this person does not have the level `sql`. A private list can have it.
- `name_taken`, `invalid_list`, `list_unreadable` and `list_changed` are the other codes. The last one says that somebody replaced the list between two moments of a run.

### Lists of values

A parameter or a filter can have `choices`:

```json
{"from": "column", "schema": "public", "table": "places", "value_column": "city", "label_column": "", "only": true,
 "depends_on": [{"on": "country", "target": "country_code"}]}
```

- `from` is `values`, `column` or `question`. With `values`, `values` has up to 1,000 of `{"value", "label"}`, at most 100,000 bytes in all lists of a question or a dashboard. With `question`, there is a `question_id`, and `value_column` and `label_column` are optional: without them, the first two columns count. A filter with a column also has a `connection_id`. A parameter has the connection of its question.
- With `only`, a value that is not in the list is refused with 422 `value_not_listed`, except for the default. That of a filter counts too. The value is looked up in the whole table or answer, and compared as a text. If the answer of a question is longer than its connection allows, or if the list takes longer than that, a value that was not found is accepted, because nobody knows whether it is there. Somebody without access to where the list comes from gets 422 `choices_failed` for every value but the default.
- `depends_on` names other parameters, or filters by their names. `target` is the column of the same table that has their value, or the parameter of the question that gets it. One without a value narrows nothing. A circle is refused.
- Whoever saves a list from a column needs `explore` on its connection, and for one from a question they need to see that question. Otherwise the answer is 403, or 422 `invalid_choices`. This is not checked again for a list that stays as it is.
- Someone who may not know where a list comes from gets `{"from": "", "hidden": true}`, with `only`, `has_labels` and the names in `depends_on`. An editor who sends this back keeps the list.
- `POST /api/questions/{id}/parameters/{name}/choices` and `POST /api/dashboards/{id}/filters/{filter_id}/choices` search a list. They take `{"search", "selected", "refresh"}` and the values it depends on, in `values` or `filters`. They answer with at most 100 `choices`, first those that are exactly what was searched, and `more` if there are others. `selected` has those of the asked values that are in the list, with their labels, and `unchecked` those of which that is not known, because the list is too long. `refresh` does not use what this person read in the last two minutes. A list that took too long is not tried again for 30 seconds, also not with `refresh`.
- `POST /api/choices` does it for a list that is not saved: it takes `parameters`, all of them, and in `parameter` the name of one. It needs `explore` on the connection of a column.
- `POST /api/public/filters/{name}/choices` is for visitors, with `filters`, if the link has `show_lists`.
- The queries behind lists count within the limits of the connection. The history of administrators has them, and `GET /api/executions` leaves them out. They can fill at most a fifth of the history. If a list cannot be read, the answer is 422 `choices_failed`.

## Result stream

The `run` routes answer with `application/x-ndjson`: one JSON value in each line.

```
{"execution_id":"0f3c…","state":"waiting_for_own"}
{"execution_id":"0f3c…","state":"running"}
{"execution_id":"0f3c…","columns":[{"name":"id","type":"bigint"},{"name":"city","type":"text"}]}
["9007199254740993","Rome"]
["2",null]
{"row_count":2,"duration_ms":12.4,"truncated":false}
```

1. For a saved question or a card, the first line says what runs: `{"connection_id":"5b1e…","question_version":3}`. It can be newer than what the client loaded. It is sent before the query has its place, so it is also there if the query fails. SQL that is not saved does not have it. If the result was stored, there is also `stored`, see [stored results](#stored-results).
2. Only if the request has the header `Plotgres-Result-States: 1`: a line with `state` says what the query does now: `waiting_for_own`, `waiting_for_others` or `running`. It is sent at each change and every 15 seconds until the end, also between rows, so that no reverse proxy takes the connection for dead. A query can wait again after `running`, for example after the schema was read again.
3. The next line describes the columns, with types as PostgreSQL names them. Names can repeat. For a question of the builder, a column can also have a `title` for people, such as `Month of ordered at`, and the `period` to which its dates were cut. `newest_first` is there and true if the question certainly sorts by the column before anything else, downwards. `time_zone` is that of the connection, in which its days and months begin. A query that fails before it has a row does not have this line.
4. An array is a row. Each value is PostgreSQL's text, or `null`.
5. The last line is an object with `row_count`. If it is missing, the connection was lost and the result is incomplete.
   - `truncated` is true if rows are missing at the end. `truncation_reason` is then `row_limit`, `byte_limit` or `row_too_large`.
   - `has_gaps` is there and true if a built question should show periods without rows, and some are missing because there would be too many.
   - `limited` is there and true if there are as many rows as the question itself returns at most, by its row limit or a `LIMIT` at the end of its SQL. It is also true if that SQL has an `OFFSET`, or a limit whose number is not in it. More rows can exist then.
   - `single_row` is there and true beside `limited` if the SQL certainly returns only one row anyway, such as `SELECT count(*) FROM orders LIMIT 1`. Then nothing is missing.
   - `unsorted` is there and true if rows are missing or can be, as `truncated` or `limited` say, and the question certainly sorts by nothing. The database then decided which rows these are.
   - `error` is there if the query failed, also after some rows. It has a `code` and a `message`. For an error of PostgreSQL, the code is `sql_error`, and `sqlstate` is there too for whoever may see the SQL. The code `view_not_filled` means that the query reads a materialized view that was never refreshed. Its `message` says so only to people with the level `sql`. Without the access to change the question, the `message` is a general one, because those of PostgreSQL quote the query. If a foreign table was read and the other database failed, the code begins with `foreign_server_`, such as `foreign_server_unreachable`, and only administrators get its address. If the server log says more about it, there is a `request_id` to find it. With that access, there can also be `detail`, `hint` and `position`, which counts characters (Unicode code points, not UTF-16 units) of the SQL as it was written, from 1. Built questions have no `position`. Texts of PostgreSQL that are longer than 10,000 bytes are cut and end with `…`.

Problems that are known before the first line, such as a missing parameter, have an HTTP status and the usual error body instead. After it, the status is 200 whatever happens, and `error` in the last line has the same `code`. So look for `sign_in_required` there too.

A query needs a place, because the queries that run at once are [limited](adr/0005-query-execution.md) for each person, dashboard and connection. Until it has one, `state` says what it waits for if the client asked for these lines, and it is not in the history.

- With `waiting_for_own`, a limit is reached by the person's own queries alone, such as that of the dashboard. It waits up to 5 minutes, in the order of arrival.
- With `waiting_for_others`, it waits 10 seconds.
- After that, the error is `too_many_queries`. If the access ends while it waits, the error is `sign_in_required`, `forbidden` or `not_found`. Once it runs, the error is `query_canceled`.
- At most 50 requests of one person can wait in an instance. Those that wait for the same query, see below, count too. One more is refused at once, with 429 `too_many_queries`.
- To stop waiting, close the connection, or cancel the query as below.
- A built question may first need the schema of the database, and reading it takes a place too. Before the first line, nothing is sent meanwhile. If the schema is read again later, `state` stays `running`.
- An export says nothing while it waits. Its errors have an HTTP status: 429, 401, 403 or 404.

The header `Plotgres-Execution-Id` arrives with the first line, so a query that is slow or waits can be cancelled with `POST /api/executions/{id}/cancel`. Closing the connection cancels it too. Everyone can cancel their own queries, and administrators those of everyone. Any other query gets 404, as if it did not run. The answer is 204. If another instance runs the query, that one stops it about a second later, unless it ends by itself before. While it waits, only its own instance knows it, and the others answer 404.

If a person runs a saved question, or a card with it, while the same version of it with the same values still waits for its first row, it runs only once. Two people share a query only while it runs, and only if the connection does not tell the database who asks: see [ADR 61](adr/0061-queries-that-several-people-share.md). Each of them has an identifier of their own, which cancels it for nobody else. This is never so for two questions or two dashboards, for SQL that is not saved, or for an export. Each instance does it for the requests that it gets. If the session of one of these requests ends, only that request ends.

- Requests of the person who began the query, or took it over, get the same execution, with the same header, and cancelling it is for all of them. Each request that joins the query of somebody else has one of its own. Cancelling that ends only this request, and it keeps it if it has to run the query itself after all. Each request gets the `state` lines, and the rows once the query has ended. Closing one connection does not stop it for the other. If the access of the first one ends while the other still waits, the first one gets `query_canceled` once the query has ended.
- The rows are kept until the query ends, so a client that reads slowly does not hold up the other. If they need more than about 512 KB of memory, the second request runs the query again, by itself, and waits for a place of its own. The `execution_id` in its next lines can then be another one than in the header. The same can happen if two requests of one person joined the query of somebody else, and one of them takes it over. A client has 30 seconds to read what was kept.

The first row is sent at once, and later ones at most 50 milliseconds after they arrive. PostgreSQL itself holds back about 8 KB of rows until it has more or the query ends.

## Export

The `export` routes take the same bodies as `run`. With `"format": "xlsx"` they answer with a workbook of Excel, whose columns are those of the table. `columns` can have other settings for it, in the form of those in a [visualization](#visualizations). There, a failure after the first row only cuts the connection, and a workbook that was cut cannot be opened. [What Excel cannot keep](daily-use.md#export-as-excel) is on a sheet of its own.

Without a format, or with `csv`, they answer with a CSV file with a header row. NULL is an empty field and an empty text is `""`, as in PostgreSQL, except that a row whose only field is NULL is `""` too.

- `PLOTGRES_EXPORT_MAX_ROWS` and `PLOTGRES_EXPORT_MAX_MEGABYTES` bound an export, instead of the limits of the connection. An export that reaches them ends with a row that starts with `INCOMPLETE:`.
- A failure before the first row has an HTTP status. After it, the file gets a last row that starts with `INCOMPLETE: the export failed`, and the connection is cut, so that the download fails instead of looking complete. The row is for clients of HTTP/1.0, such as some reverse proxies, which cannot tell a cut connection from the end. It has one field more than the header, so it cannot be a row of the result. A client that stopped reading when the export ended does not get it. The history has the reason.
- A text that a spreadsheet would run as a formula gets a `'` in front.
- This protects only a spreadsheet that separates the fields at commas. In some countries they expect semicolons, and then the second half of `a;=1+1`, or a new line inside a text, can become a cell of its own and a formula. Fields with a semicolon or a tab are quoted, but this helps only in the first column. Their content is not changed, because lists and indented lines look the same. When you do not trust the data, import the file and choose the comma as the only separator instead of opening it.

## Stored results

A question with `"scheduled": true` runs on a [schedule](#schedule-of-a-question), and its last result with the default values is stored.

- With `{"stored": true}` in the body, `run` answers with the stored result, if there is one for these values. Otherwise the query runs. `export` does the same, except if the stored result was cut at a limit of the connection.
- Then the first line has `"stored": {"at": "2026-01-31T06:00:04Z", "old": false}`. `at` is when its query started. `old` is true if a newer one should be there by now, because the last run failed, is late or was paused. `problem` says why, for the owner of the schedule, administrators and those who may edit the question. No query runs, so there is no `execution_id` and there are no lines with `state`. The columns follow at once. `duration_ms` is that of the query at that time.
- The access is checked as for a query, also while the rows are sent. If it ends, the last line has the error `sign_in_required`, `not_found` or `forbidden`, and an export is cut.
- Without `stored`, the query runs. If it ends well and has the default values, its result replaces the stored one for everyone. One that was cancelled, or whose client left, does not.
- If the result is replaced while it is read, the last line has the error `stored_result_replaced`. Send the request again.

## History

Entries come newest first, at most 50 at a time, and fewer if they have more than 1 MB of SQL together. `next_before` is the value of `?before=` for the next page, and has no other meaning. What the user's current access does not allow is `null`: without `view` an entry has only its status, SQLSTATE, start and duration, and the SQL needs the level that its `kind` needs: `sql`, or `explore` if it was built. If the question is private to someone else now, its name and its SQL are `null` too.

`GET /api/executions` takes `connection_id`, and `q` to search. `q` has at most 200 characters. An entry is found if each word is somewhere in its SQL or in the name of its question, in upper or lower case. The first 20 different words count. What is `null` in an entry is not searched. One page of a search looks at 100,000 entries, so it can have few or none although `next_before` is there. A connection without `view` answers 404.

`run` and `export` on a connection, also those of the builder, take a `question_id`. If the user may see that question, and it asks exactly what was sent, apart from an `EXPLAIN` before it, the history names it. Otherwise the field changes nothing.

The run of a card takes `"refresh": true`, for a dashboard that refreshes by itself and not because somebody asked for it. The history has those apart, without their SQL, and keeps fewer of them.

`status` is `running`, `succeeded`, `failed`, `canceled`, `timed_out` or `interrupted`. The last one means that the instance running the query stopped without recording its end. This is noticed after two minutes.

`GET /api/executions/all` has the queries of everyone. It takes `user_id`, `connection_id` and `status`, and `order=slowest` for those that took longest, which leaves out the ones without a duration. `status=running&order=oldest` has all running queries at once, the oldest first. Their SQL is cut after 10,000 characters, and after 200 once the entries before have more than 1 MB of it together. `sql_cut` says so. An administrator sees the SQL of everyone, because their level is `sql` on every connection.

`public` is true if a visitor ran the query through a public link of the user, or in [another site](#other-sites): then `embedded` is true too. It has no `sql` then, but `question_version`, the version of the question whose SQL ran. `refreshed` is true if a dashboard ran it because it refreshes by itself. Then it has no `sql` either, but `question_version`. `scheduled` is true if a schedule of the user ran the query. `for_list` is true if the query read the values of a [list to choose from](#lists-of-values). `GET /api/executions` leaves all of these out.

`looked_as` has the `id` and the `name` of the person as whom an administrator saw Plotgres when they ran the query, and is null otherwise.

`token` has the `id` and the `name` of the access token that ran the query, and is null otherwise. `user` is null for a service token, which is nobody. `GET /api/executions` also has what the tokens of the user ran.

Old entries are deleted, see [Configuration](configuration.md#history-and-audit-log).

## Schedules

[ADR 11](adr/0011-scheduled-jobs.md) describes how they work.

### Schedule of a question

`PUT /api/questions/{id}/schedule` takes when the question runs, in the form of `schedule` below, and answers as `GET` does. It creates the schedule or changes it, and makes the user its owner. `DELETE` removes it with the stored result, and answers with 204, also if there is none.

```json
{
  "schedule": {"frequency": "daily", "time": "07:00", "time_zone": "Europe/Rome"},
  "owner": {"id": "5b1e…", "name": "Ada", "active": true},
  "next_run_at": "2026-02-01T06:00:00Z", "paused": null, "last_run": null,
  "result": {"at": "2026-01-31T06:00:04Z", "old": false, "row_count": 12},
  "refusal": null
}
```

- Without a schedule, everything is null. `refusal` says to those who could make one why there cannot be one.
- `interval_minutes` is at least 5 here.
- `error` in `last_run` is null for people who may not edit the question, unless they are the owner or an administrator.
- `PUT` is refused with 422 `schedule_identity` if the connection tells the database who runs a query, `stored_results_forbidden` if an administrator does not allow it there, and `schedule_needs_defaults` if a required parameter has no default. It is refused with 409 `too_many_schedules` if the user has as many as [allowed](configuration.md#stored-results).

### All schedules

`GET /api/schedules` has all of them, those that run next first:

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

- `frequency` is `interval` with `interval_minutes` from 1 to 1440, `daily`, `weekly` with `weekdays` from 1 for Monday to 7 for Sunday, or `monthly` with `month_day`. All but the first have a `time` and a `time_zone`, which is a name from `pg_timezone_names`. `UTC+2` is refused, because PostgreSQL reads it as two hours behind UTC.
- `paused` is null, or has `at`, `by` and a `reason` for people: the `owner` of an alert or a report or an `administrator` paused it, or `plotgres`, because it stopped five times in a row while the job ran, or it is `archive`, because what it is about is there, which ends only when somebody restores that. Otherwise the schedule stands still until an administrator gives it to another owner or sends `POST /api/schedules/{id}/resume`. If `plotgres` paused it, it also starts again when it is changed.
- `POST /api/schedules/{id}/pause` and `resume` answer with 204, also if nothing changes. A run in progress goes on. Pausing does not stop an editor from deleting the schedule and making a new one: `forbid_stored_results` of the [connection](#connections) does.
- `subject` is what the schedule is about. It is null for a kind that this version does not know.
- If the owner is not `active`, the schedule stands still, and `next_run_at` can be in the past.
- `last_run` is null before the first run, and once old runs are deleted. Its `error` is null while another attempt runs. Its `status` is `running`, `waiting` for another attempt, `succeeded`, `failed`, `canceled` because the owner was deactivated, or `replaced` because the next regular time came before it ended. `failures` counts the attempts that failed or were lost with their instance.
- `PUT /api/schedules/{id}/owner` takes `{"owner_id"}` and answers with 204. Someone who is not active is refused with 422 `invalid_owner`, also if they are the owner already.
- `GET /api/schedule-runs` has the runs, newest first and 50 at a time, with `next_before` as the history. It takes `schedule_id` and `status`.

## Alerts

[ADR 16](adr/0016-alerts.md) describes how they work. `POST /api/questions/{id}/alerts` makes one, and `PUT /api/alerts/{id}` replaces it:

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

- `kind` of the condition is `above` with `upper`, `below` with `lower`, `outside` with both, or `rows`, `no_rows` or `failure` without any other field. The first three compare the `column`: in the row with the latest date or time up to now of the column `latest_by`, or in the first row without that field. The numbers are texts, so that they stay exact.
- `first_row_meant` can be true for an alert without `latest_by`. Then the web app does not say any more that the first row is the oldest.
- `repeat` is `once`, `every_check` or `after_pause` with `pause_minutes` from 5 to 43200.
- `schedule` is that of [all schedules](#all-schedules). An interval has at least 5 minutes.
- `destinations` can be empty, and has at most 10. `channel` is `email`, `slack` with a `recipient` from `GET /api/slack/channels`, or `teams` or `webhook` with one from `GET /api/webhooks/names`.
- It is refused with 422 `alert_identity` if the connection tells the database who runs a query, `alert_question_private` if the question is private to someone else, which only an administrator can see, `alert_needs_defaults` if a required parameter has no default, `alert_value_forbidden` if `include` has the value and an administrator does not allow stored results there, and `recipient_not_allowed` or, for every channel but email, `channel_not_allowed` if no message may go to a recipient. It is refused with 409 `email_not_configured` without email, and `too_many_alerts` if the user has as many as [allowed](configuration.md#all-settings).

The answers have the same fields, and these:

```json
{
  "id": "7c1d…", "question": {"id": "9d2b…", "name": "Stock"}, "owner": {"id": "5b1e…", "name": "Ada", "active": true},
  "titles": {}, "oldest_by": null, "first_row_meant": false,
  "state": "triggered", "state_since": "2026-01-31T09:00:01Z",
  "muted_until": null, "paused": null, "next_run_at": "2026-01-31T10:00:00Z",
  "last_check": {"id": "0f3c…", "checked_at": "2026-01-31T09:00:01Z", "state": "triggered", "value": "12", "date": null, "problem": null, "notified": true, "dropped": 0}
}
```

- `state` is `normal`, `triggered` or `failed`, and null before the first check of this condition. A check can also be `cancelled`, because somebody ended its query. The alert then keeps its state. `problem` says why a check failed or was cancelled, or why the question failed. `dropped` is how many messages were not made, because the alerts of the owner had made 200 within a day.
- `date` is that of the row with the value, written for people, such as `Dec 2026`, or `Dec 2026 (not over yet)`. It is null if the row has none. For the first row it is there only by a column that can make the result a time series, or if the first row is the oldest one, see `oldest_by`. `titles` has what people read in place of the names of columns, for questions of the builder. `oldest_by` is a column by which the first row was the oldest at the last check, although the alert reads that row and a later one was there, or null. The result does not have to be a time series.
- `question` and every `value` are null for an owner who may not see the question any more. A `value` is also null without access to the connection that the check read, if the question was on another one then.
- `GET /api/questions/{id}/alerts` has the user's `alerts` on a question, or all of them for an administrator. `refusal` says why there cannot be one. `channels` has `email` if it is configured. The other channels are in `GET /api/slack/channels` and `GET /api/webhooks/names`. `may_include_value` is false if messages cannot have the value.
- `POST /api/questions/{id}/alerts/test` takes `{"condition"}`, runs the question as the user, and answers with `state`, `value`, `date`, `problem`, `oldest_by`, `series_by`, the names of the `columns`, and as `fields` the same columns with `name`, `type`, `title` and `period`. `series_by` is the column by which the result is a time series, or null. `oldest_by` is that of an alert that reads the first row, also if the condition names another row or none. It stores and sends nothing.
- `POST /api/alerts/{id}/mute` takes `{"until"}`, a time within the next year, or null to end it. `pause` and `resume` stop the checks and start them again. All three answer with 204. `resume` is 409 `paused_by_administrator` if an administrator did it.
- Administrators pause and start the alerts of others, and give them to someone else, with the routes of [all schedules](#all-schedules): the identifier is the same, and `kind` is `alert`. Someone else's alert is 403 for them in `PUT`, `mute`, `pause` and `resume`, and 404 for everybody else.
- `GET /api/alerts/{id}/checks` has the history, newest first and 50 at a time, with `next_before` as the history of queries. Each check also has `messages` with `channel`, `recipient`, `status` as in `GET /api/deliveries`, and for administrators the `error`. They are gone after 30 days.

## Reports

[ADR 21](adr/0021-scheduled-reports.md) describes how they work. `POST /api/dashboards/{id}/reports` makes one, and `PUT /api/reports/{id}` replaces it:

```json
{
  "name": "Sales of the week",
  "schedule": {"frequency": "weekly", "weekdays": [1], "time": "07:00", "time_zone": "Europe/Rome"},
  "filters": {"country": "IT"},
  "include_files": true,
  "destinations": [{"channel": "email", "recipient": "ada@example.com"}, {"channel": "slack", "recipient": "#sales"}]
}
```

- `filters` has values by the names of the [filters](#dashboards) of the dashboard. Those that are left out have their defaults. An unknown name is refused with 422 `unknown_filter`, and a missing value that a card needs with `filter_required`.
- `schedule` is that of [all schedules](#all-schedules). An interval has at least 60 minutes.
- `destinations` has 1 to 10, as those of [alerts](#alerts), with the same refusals. Without any, it is refused with 422 `recipients_required`.
- It is refused with 422 `report_refused` if no card can be included, or if the dashboard is private to someone else, which only administrators learn, and with 409 `too_many_reports` if the user has as many as [allowed](configuration.md#all-settings).

The answers have the same fields, and these:

```json
{
  "id": "7c1d…", "dashboard": {"id": "4a8e…", "name": "Sales"}, "owner": {"id": "5b1e…", "name": "Ada", "active": true},
  "paused": null, "next_run_at": "2026-02-02T06:00:00Z",
  "last_run": {"id": "0f3c…", "ran_at": "2026-01-26T06:00:02Z", "problem": null, "missing": 1, "missed": false, "dropped": 0}
}
```

- `problem` is why nothing was sent, `missing` how many cards could not be included, and `dropped` how many messages were not made, because the reports of the owner had made 200 within a day.
- `missed` is true if the next time came before the report was done. `ran_at` is then when it should have run, and `problem` says why, and how many times it stands for if there were several in a row.
- `lost_filters` is how many values the report has for filters that the user cannot see on the dashboard. Nothing is sent until the report is saved again. The lists of all reports have neither this nor `filters`.
- `dashboard` is null if the user may not see it any more, or if it is in the archive.
- `GET /api/dashboards/{id}/reports` has the user's `reports` of a dashboard, or all of them for an administrator. `refusal` says why there cannot be one. `channels` has `email` if it is configured, and `may_test` is whether the user can get a test.
- `POST /api/dashboards/{id}/reports/preview` takes the same body, runs the cards as the user, and answers with `title`, `html`, `text`, the `files` with their `name` and `bytes`, and `omitted` with the `title` and `reason` of each missing card. The pictures of charts are in `html`, as `data:` addresses. `POST .../test` sends the same as an email to the user, and answers with 204. Both ignore the recipients and store nothing. The answer can take minutes. Another request of the same user meanwhile gets 429 `too_many_previews`.
- `pause` and `resume` answer with 204, as those of alerts. Administrators use the routes of [all schedules](#all-schedules), where `kind` is `report`.
- `GET /api/reports/{id}/runs` has the history, newest first and 50 at a time, with `next_before` as the history of queries. Each run also has `omitted`, where a `title` is null if the user may not see the card, and `messages` as the checks of an alert.

## Audit events

`GET /api/audit-events` answers with `events`, newest first and 50 at a time, and `next_before` as the history does.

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

- `token` is the access token with which it was done, or null. With a service token, there is no `actor`.
- `actor` is null if nobody was signed in. `target` is null if it is the actor, and also for a renamed tag and after a failed sign-in with an unknown email. The email itself is not recorded.
- `connection` is the one that is involved if it is not the target, for example that of an exported question.
- `changes` names the fields. The values are there only for these, and are null for all others:
  - of people and access: `role`, `active`, `connect_by_email`, `access`, the `group` and its `provider`, `group_session_hours`, and `second_factor_required`
  - of a connection: `default_access`, `forbid_public_links`, `forbid_value_suggestions`, `allow_sql_help` and `allow_server_programs`
  - why somebody [stopped seeing as somebody else](#users): the `reason` is `ended`, `time`, `signed_out` or `access`
  - the `owner` of a schedule, a question or a dashboard, the `recipients` of an alert or a report, the `dashboard` of a new report, and a renamed `tag`
  - of sharing: `public_links` and `embed_origins`, the `share_link` with its `share_card`, `expires_at`, `share_lists` and `share_link_maker`, and the name of a `question` that changed on a public or embedded dashboard or that gives the list of a filter there
  - of dashboards in other sites: `signed_embedding`, the `embed` with its `signed_filters`, and the name and the identifier of a key, as `embed_key` and `embed_key_id`
  - what an access token may do, whose it is and its end, the settings for the API, the method and channels for Slack, the channel of a webhook, and the provider, address and model for the AI SQL assistant
  - of an import: the `product`, its `address`, and how many items it made or changed, as `questions_created`, `questions_updated`, `dashboards_created` and `dashboards_updated`. One that is zero is left out
- Names are as they were at that time, and what they belong to can be gone.
- `user_id` finds what a user did and what was done to them. `kind` is `sign_in`, `user`, `access`, `schedule`, `alert`, `report`, `connection`, `slack`, `webhook`, `sql_help`, `sharing`, `api`, `export`, `library` or `deletion`. `from` and `to` are times such as `2026-01-31T00:00:00Z`, and `to` itself is not included.
- `internal/audit/audit.go` lists the actions. A change that changes nothing has no event.
