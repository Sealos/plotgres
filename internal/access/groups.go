package access

// HasGroups is whether the user u, a row of plotgres.users, has something from groups of a sign-in provider.
// Groups that were made in Plotgres do not count here and below: no sign-in has to confirm them.
const HasGroups = `EXISTS (SELECT FROM plotgres.user_identities i JOIN plotgres.identity_groups g ON g.identity_id = i.id WHERE i.user_id = u.id)`

// GroupsConfirmedAt is when a provider last confirmed what the user u has from groups, or null if that is nothing.
const GroupsConfirmedAt = `(SELECT min(i.groups_read_at) FROM plotgres.user_identities i
	WHERE i.user_id = u.id AND EXISTS (SELECT FROM plotgres.identity_groups g WHERE g.identity_id = i.id))`

// groupTime is how long that lasts, or null if there is no limit.
const groupTime = `make_interval(hours => (SELECT group_session_hours FROM plotgres.instance_settings))`

// GroupsUntil is when the groups of the user u have to be confirmed again. It is null if they have
// nothing from groups, or if there is no limit. Their sessions end then, and their tokens pause.
const GroupsUntil = "(" + GroupsConfirmedAt + " + " + groupTime + ")"
