package access

// HasGroups is whether the user u, a row of plotgres.users, has something from groups of a sign-in provider.
const HasGroups = `EXISTS (SELECT FROM plotgres.user_identities i JOIN plotgres.identity_groups g ON g.identity_id = i.id WHERE i.user_id = u.id)`

// GroupsUntil is when the groups of the user u have to be confirmed again. It is null if they have
// nothing from groups, or if there is no limit. Sessions and tokens end or pause then.
const GroupsUntil = `(SELECT min(i.groups_read_at) + make_interval(hours => (SELECT group_session_hours FROM plotgres.instance_settings))
	FROM plotgres.user_identities i WHERE i.user_id = u.id AND EXISTS (SELECT FROM plotgres.identity_groups g WHERE g.identity_id = i.id))`
