// Package audit records what people did, for administrators. The other packages
// record their events in the transaction of the change, so there is never one
// without the other.
package audit

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/server"
)

// Action is what happened.
type Action string

// The values are stored in the metadata database. Each one also needs a kind below,
// and words in web/src/activity/audit.ts.
const (
	SignedIn     Action = "signed_in"
	SignInFailed Action = "sign_in_failed"
	SignedOut    Action = "signed_out"
	// SecondFactorAsked is for a right password that is not enough. It is a part of every sign-in with a
	// second factor. Without a sign-in after it, somebody has the password and nothing else.
	SecondFactorAsked Action = "second_factor_asked"
	SessionsEnded     Action = "sessions_ended"

	// AccountStarted is for someone who got an account by signing in through a provider.
	AccountStarted  Action = "account_started"
	IdentityAdded   Action = "identity_added"
	IdentityRemoved Action = "identity_removed"

	// These are about an administrator who sees Plotgres as somebody else.
	LookStarted Action = "look_started"
	LookEnded   Action = "look_ended"

	SetupCompleted      Action = "setup_completed"
	UserCreated         Action = "user_created"
	UserChanged         Action = "user_changed"
	PasswordChanged     Action = "password_changed"
	PasswordSet         Action = "password_set" // by an administrator
	PasswordLinkCreated Action = "password_link_created"
	PasswordEmailAsked  Action = "password_email_requested"
	InvitationAsked     Action = "invitation_requested" // an email that says how to sign in without a password
	PasswordForgotten   Action = "password_forgotten"   // someone asked for a link at the sign-in
	PasswordReset       Action = "password_reset"       // removed by an administrator
	PasswordChosen      Action = "password_chosen"      // with a link

	// These are about the second factor for a password. An administrator resets that of others.
	SecondFactorAdded     Action = "second_factor_added"
	SecondFactorRemoved   Action = "second_factor_removed"
	SecondFactorReset     Action = "second_factor_reset"
	RecoveryCodeUsed      Action = "recovery_code_used"
	SignInSettingsChanged Action = "sign_in_settings_changed"

	AccessGranted Action = "access_granted"
	AccessRemoved Action = "access_removed"

	// These are about groups at a sign-in provider. GroupJoined and GroupLeft are for a person who
	// gets or loses what a group gives.
	GroupMappingCreated  Action = "group_mapping_created"
	GroupMappingChanged  Action = "group_mapping_changed"
	GroupMappingDeleted  Action = "group_mapping_deleted"
	GroupSettingsChanged Action = "group_settings_changed"
	GroupJoined          Action = "group_joined"
	GroupLeft            Action = "group_left"
	GroupRoleChanged     Action = "group_role_changed"
	// GroupRoleKept is for a role that stays although no group gives it any more.
	GroupRoleKept Action = "group_role_kept"
	// GroupAccountEnded is for someone who had an account only because of a group.
	GroupAccountEnded    Action = "group_account_ended"
	GroupAccountReturned Action = "group_account_returned"

	// These are about groups that administrators make in Plotgres. The last two are about a person.
	PeopleGroupCreated       Action = "people_group_created"
	PeopleGroupRenamed       Action = "people_group_renamed"
	PeopleGroupDeleted       Action = "people_group_deleted"
	PeopleGroupAccessChanged Action = "people_group_access_changed"
	PeopleGroupMemberAdded   Action = "people_group_member_added"
	PeopleGroupMemberRemoved Action = "people_group_member_removed"

	ScheduleCreated    Action = "schedule_created"
	ScheduleChanged    Action = "schedule_changed"
	ScheduleDeleted    Action = "schedule_deleted"
	ScheduleReassigned Action = "schedule_reassigned"
	SchedulePaused     Action = "schedule_paused"
	ScheduleResumed    Action = "schedule_resumed"

	// The owner does these. What administrators do with the alerts of others are events of the
	// schedule, except for deleting them.
	AlertCreated Action = "alert_created"
	AlertChanged Action = "alert_changed"
	AlertDeleted Action = "alert_deleted"
	AlertMuted   Action = "alert_muted"
	AlertUnmuted Action = "alert_unmuted"
	AlertPaused  Action = "alert_paused"
	AlertResumed Action = "alert_resumed"

	// The same for reports. A test goes to the person who makes the report.
	ReportCreated Action = "report_created"
	ReportChanged Action = "report_changed"
	ReportDeleted Action = "report_deleted"
	ReportPaused  Action = "report_paused"
	ReportResumed Action = "report_resumed"
	ReportTested  Action = "report_tested"

	ConnectionCreated Action = "connection_created"
	ConnectionChanged Action = "connection_changed"
	ConnectionDeleted Action = "connection_deleted"

	SlackConnected    Action = "slack_connected"
	SlackChanged      Action = "slack_changed"
	SlackDisconnected Action = "slack_disconnected"

	SQLHelpConnected    Action = "sql_help_connected"
	SQLHelpChanged      Action = "sql_help_changed"
	SQLHelpDisconnected Action = "sql_help_disconnected"

	// These are about an address for Microsoft Teams or another program.
	WebhookCreated Action = "webhook_created"
	WebhookChanged Action = "webhook_changed"
	WebhookDeleted Action = "webhook_deleted"

	PublicLinksChanged Action = "public_links_changed" // whether there are any, and which sites may show them
	ShareLinkCreated   Action = "share_link_created"
	ShareLinkRevoked   Action = "share_link_revoked"
	// PublicDashboardChanged is for a dashboard that has a public link.
	PublicDashboardChanged Action = "public_dashboard_changed"
	// PublicEventChanged is for an event on charts that a public link or another site can show.
	PublicEventChanged Action = "public_event_changed"

	// These are about an address to which a program sends events.
	EventAddressCreated   Action = "event_address_created"
	EventAddressReplaced  Action = "event_address_replaced" // It has another secret.
	EventAddressWithdrawn Action = "event_address_withdrawn"

	EmbeddingChanged Action = "embedding_changed" // whether other sites can show dashboards with signed tokens
	EmbedKeyCreated  Action = "embed_key_created"
	EmbedKeyDeleted  Action = "embed_key_deleted"
	EmbedSaved       Action = "embed_saved"
	EmbedRemoved     Action = "embed_removed"
	// EmbeddedDashboardChanged is PublicDashboardChanged for a dashboard with an embed.
	EmbeddedDashboardChanged Action = "embedded_dashboard_changed"

	APISettingsChanged Action = "api_settings_changed" // whether there are tokens and the MCP server, and for how long
	TokenCreated       Action = "token_created"
	TokenRevoked       Action = "token_revoked"

	ResultExported Action = "result_exported"

	QuestionDeleted  Action = "question_deleted"
	DashboardDeleted Action = "dashboard_deleted"

	// The archive can be undone, and deleting cannot.
	QuestionArchived  Action = "question_archived"
	QuestionRestored  Action = "question_restored"
	DashboardArchived Action = "dashboard_archived"
	DashboardRestored Action = "dashboard_restored"

	// These are about a question or a dashboard.
	LibraryShared      Action = "library_shared"       // moved from a personal folder to one of the team
	LibraryMadePrivate Action = "library_made_private" // the other way
	LibraryTransferred Action = "library_transferred"

	// LibraryImported is for what came from another product. Its connections have events of their own.
	LibraryImported Action = "library_imported"
	// FilesApplied is for what came from files. Connections, groups and people have events of their own.
	FilesApplied Action = "files_applied"

	// These are about a list that somebody pasted. Nothing of its values is here.
	ListCreated  Action = "list_created"
	ListReplaced Action = "list_replaced"
	ListShared   Action = "list_shared"
	ListDeleted  Action = "list_deleted"

	FolderDeleted Action = "folder_deleted"
	TagRenamed    Action = "tag_renamed" // or became one with another
)

// kinds group the actions, to filter by them.
var kinds = map[string][]Action{
	"sign_in": {SignedIn, SignInFailed, SecondFactorAsked, SignedOut, SessionsEnded, RecoveryCodeUsed, SignInSettingsChanged},
	"user": {SetupCompleted, UserCreated, UserChanged, PasswordChanged, PasswordSet, PasswordLinkCreated, PasswordEmailAsked, InvitationAsked, PasswordForgotten, PasswordReset, PasswordChosen,
		SecondFactorAdded, SecondFactorRemoved, SecondFactorReset, RecoveryCodeUsed, SignInSettingsChanged,
		AccountStarted, IdentityAdded, IdentityRemoved, GroupRoleChanged, GroupRoleKept, GroupAccountEnded, GroupAccountReturned},
	"access": {AccessGranted, AccessRemoved, GroupMappingCreated, GroupMappingChanged, GroupMappingDeleted, GroupSettingsChanged, GroupJoined, GroupLeft,
		GroupRoleChanged, GroupRoleKept, GroupAccountEnded, GroupAccountReturned,
		PeopleGroupCreated, PeopleGroupRenamed, PeopleGroupDeleted, PeopleGroupAccessChanged, PeopleGroupMemberAdded, PeopleGroupMemberRemoved},
	"look":       {LookStarted, LookEnded},
	"schedule":   {ScheduleCreated, ScheduleChanged, ScheduleDeleted, ScheduleReassigned, SchedulePaused, ScheduleResumed},
	"alert":      {AlertCreated, AlertChanged, AlertDeleted, AlertMuted, AlertUnmuted, AlertPaused, AlertResumed},
	"report":     {ReportCreated, ReportChanged, ReportDeleted, ReportPaused, ReportResumed, ReportTested},
	"connection": {ConnectionCreated, ConnectionChanged, ConnectionDeleted},
	"slack":      {SlackConnected, SlackChanged, SlackDisconnected},
	"sql_help":   {SQLHelpConnected, SQLHelpChanged, SQLHelpDisconnected},
	"webhook":    {WebhookCreated, WebhookChanged, WebhookDeleted},
	"sharing": {PublicLinksChanged, ShareLinkCreated, ShareLinkRevoked, PublicDashboardChanged, PublicEventChanged,
		EmbeddingChanged, EmbedKeyCreated, EmbedKeyDeleted, EmbedSaved, EmbedRemoved, EmbeddedDashboardChanged},
	"api":      {APISettingsChanged, TokenCreated, TokenRevoked, EventAddressCreated, EventAddressReplaced, EventAddressWithdrawn},
	"export":   {ResultExported},
	"deletion": {ConnectionDeleted, QuestionArchived, DashboardArchived, QuestionDeleted, DashboardDeleted, ScheduleDeleted, AlertDeleted, ReportDeleted, FolderDeleted, ListDeleted},
	"list":     {ListCreated, ListReplaced, ListShared, ListDeleted},
	"library":  {QuestionArchived, QuestionRestored, DashboardArchived, DashboardRestored, LibraryShared, LibraryMadePrivate, LibraryTransferred, LibraryImported, FilesApplied, FolderDeleted, TagRenamed},
}

// Named is something at the time of the event.
type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Target is what something was done to.
type Target struct {
	Kind string `json:"kind"`
	Named
}

// User is a target.
func User(id, name string) *Target { return &Target{"user", Named{id, name}} }

// Connection is a target.
func Connection(id, name string) *Target { return &Target{"connection", Named{id, name}} }

// Question is a target.
func Question(id, name string) *Target { return &Target{"question", Named{id, name}} }

// Dashboard is a target.
func Dashboard(id, name string) *Target { return &Target{"dashboard", Named{id, name}} }

// Group is a target: a group at a sign-in provider that gives something, or one that was made in Plotgres.
func Group(id, name string) *Target { return &Target{"group", Named{id, name}} }

// List is a target.
func List(id, name string) *Target { return &Target{"list", Named{id, name}} }

// Folder is a target.
func Folder(id, name string) *Target { return &Target{"folder", Named{id, name}} }

// ChartEvent is a target: something that happened, and that charts show.
func ChartEvent(id, name string) *Target { return &Target{"event", Named{id, name}} }

// EventAddress is a target: where a program sends events.
func EventAddress(id, name string) *Target { return &Target{"event_address", Named{id, name}} }

// Schedule is a target.
func Schedule(id, name string) *Target { return &Target{"schedule", Named{id, name}} }

// Alert is a target. It has the identifier of its schedule.
func Alert(id, name string) *Target { return &Target{"alert", Named{id, name}} }

// Report is a target. It has the identifier of its schedule.
func Report(id, name string) *Target { return &Target{"report", Named{id, name}} }

// Webhook is a target: an address that gets messages.
func Webhook(id, name string) *Target { return &Target{"webhook", Named{id, name}} }

// Token is a target.
func Token(id, name string) *Target { return &Target{"token", Named{id, name}} }

// Change is a field that has a new value. The values are nil unless they decide what
// someone may do, or where data goes. Never give those of a secret, or of what could contain one.
type Change struct {
	Field string  `json:"field"`
	Old   *string `json:"old"`
	New   *string `json:"new"`
}

// Changed is a change whose values are worth recording.
func Changed(field, before, after string) Change { return Change{field, &before, &after} }

// Event is what is recorded, together with the time and the address of the client.
type Event struct {
	Action Action
	// Actor is nil if nobody was signed in.
	Actor *Named
	// Target is nil if it is the actor.
	Target *Target
	// Connection is the one that is involved, if it is not the target.
	Connection *Named
	Changes    []Change
}

// CurrentUser is the actor of an event on a route that is not public. It is nil for a service token,
// which is no person. Record adds the token.
func CurrentUser(ctx context.Context) *Named {
	user := server.CurrentUser(ctx)
	if user.IsService() {
		return nil
	}
	return &Named{user.ID, user.Name}
}

// KnownUser is CurrentUser for what also happens where nobody is signed in. It is nil then.
func KnownUser(ctx context.Context) *Named {
	if !server.HasUser(ctx) {
		return nil
	}
	return CurrentUser(ctx)
}

// Record stores an event. ctx is the one of the request, which also has the token if it came with one.
func Record(ctx context.Context, tx pgx.Tx, e Event) error {
	target := e.Target
	if target == nil {
		target = &Target{}
	}
	fields, before, after := make([]string, len(e.Changes)), make([]*string, len(e.Changes)), make([]*string, len(e.Changes))
	for i, change := range e.Changes {
		fields[i], before[i], after[i] = change.Field, change.Old, change.New
	}
	actorID, actorName := e.Actor.columns()
	targetID, targetName := target.columns()
	connectionID, connectionName := e.Connection.columns()
	var token *Named
	if used := server.CurrentToken(ctx); used != nil {
		token = &Named{used.ID, used.Name}
	}
	tokenID, tokenName := token.columns()
	_, err := tx.Exec(ctx, `
		WITH event AS (
			INSERT INTO plotgres.audit_events (action, actor_id, actor_name, target_kind, target_id, target_name,
				connection_id, connection_name, ip_address, token_id, token_name)
			VALUES ($1, $2, $3, nullif($4, ''), $5, $6, $7, $8, $9, $13, $14)
			RETURNING id)
		INSERT INTO plotgres.audit_event_changes (event_id, position, field, old_value, new_value)
		SELECT event.id, c.position, c.field, c.old_value, c.new_value
		FROM event, unnest($10::text[], $11::text[], $12::text[]) WITH ORDINALITY AS c (field, old_value, new_value, position)`,
		e.Action, actorID, actorName, target.Kind, targetID, targetName, connectionID, connectionName, address(ctx),
		fields, before, after, tokenID, tokenName)
	if err != nil {
		return fmt.Errorf("record the event %s: %w", e.Action, err)
	}
	return nil
}

func (n *Named) columns() (id, name *string) {
	if n == nil || n.ID == "" {
		return nil, nil
	}
	return &n.ID, &n.Name
}

// address returns nil if the address of the client is unknown.
func address(ctx context.Context) *netip.Addr {
	parsed, err := netip.ParseAddr(server.ClientIP(ctx))
	if err != nil {
		return nil
	}
	// PostgreSQL has no place for the zone of a link-local address.
	parsed = parsed.WithZone("")
	return &parsed
}

// maxFailedSignIns bounds what strangers can write. It is a limit of its own, so that
// nobody can push other events out by failing to sign in.
const maxFailedSignIns = 100_000

// Retention returns how long events are kept.
func Retention(days int) []retention.Rule {
	return []retention.Rule{
		{Name: "audit events", Table: "plotgres.audit_events", Time: "occurred_at", Days: days},
		{Name: "failed sign-ins", Table: "plotgres.audit_events", Time: "occurred_at",
			Where: "action = '" + string(SignInFailed) + "'", Rows: maxFailedSignIns},
	}
}
