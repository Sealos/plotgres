package library

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// maxItems is how many can be changed with one request.
const maxItems = 500

// maxCopies is how many questions can be copied with one request.
const maxCopies = 100

// Reference names an item.
type Reference struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
}

// selection is the identifiers of the items that somebody chose, by their kind.
type selection map[Kind][]string

func parseSelection(items []Reference) (selection, error) {
	if len(items) == 0 || len(items) > maxItems {
		return nil, server.Invalid("invalid_items", fmt.Sprintf("Choose from 1 to %d items.", maxItems))
	}
	chosen, seen := selection{}, map[Reference]bool{}
	for _, item := range items {
		if item.Kind != Question && item.Kind != Dashboard {
			return nil, server.Invalid("invalid_items", "The kind of an item must be question or dashboard.")
		}
		id, err := access.ParseID(item.ID)
		if err != nil {
			return nil, err
		}
		item.ID = id
		if !seen[item] {
			seen[item] = true
			chosen[item.Kind] = append(chosen[item.Kind], id)
		}
	}
	return chosen, nil
}

// item is a question or a dashboard as it was when it was locked.
type item struct {
	Reference
	name         string
	folder       string // or Personal
	owner        audit.Named
	connection   *audit.Named // nil for a dashboard
	questionKind string
	// along is whether nobody chose it: it is a private question on a private dashboard that was chosen.
	along bool
}

func (i item) target() *audit.Target {
	if i.Kind == Question {
		return audit.Question(i.ID, i.name)
	}
	return audit.Dashboard(i.ID, i.name)
}

// belongsTo reports whether a user may decide who sees the item.
func (i item) belongsTo(user server.User) bool {
	return i.owner.ID == user.ID || user.Role == server.RoleAdministrator
}

// lockForEditing makes other changes of these items wait, and checks that the user may change each of
// them: it answers like a change of a single one. Dashboards come first, as when one is saved. With
// withQuestions, the private questions on the private dashboards that the user may see are chosen too. The items
// are those in the archive, or those that are not.
func (s *Service) lockForEditing(ctx context.Context, tx pgx.Tx, chosen selection, withQuestions, archived bool) ([]item, error) {
	user := server.CurrentUser(ctx)
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.dashboards WHERE id = ANY ($1) ORDER BY id FOR UPDATE", chosen[Dashboard]); err != nil {
		return nil, fmt.Errorf("lock dashboards: %w", err)
	}
	var along []string
	if withQuestions {
		rows, _ := tx.Query(ctx, `
			SELECT DISTINCT q.id::text FROM plotgres.questions q
			JOIN plotgres.cards c ON c.question_id = q.id
			JOIN plotgres.dashboards d ON d.id = c.dashboard_id
			WHERE d.id = ANY ($1) AND q.archived_at IS NULL AND q.folder_id IS NULL AND d.folder_id IS NULL AND q.owner_id = d.owner_id AND (q.owner_id = $2 OR $3) AND q.id <> ALL ($4::uuid[])`,
			chosen[Dashboard], user.ID, user.Role == server.RoleAdministrator, append([]string{}, chosen[Question]...))
		var err error
		if along, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return nil, fmt.Errorf("find the private questions of dashboards: %w", err)
		}
		chosen[Question] = append(chosen[Question], along...)
	}
	// Also those on the dashboards, and those that they read, so that none of them becomes private at the same time.
	_, err := tx.Exec(ctx, `
		SELECT FROM plotgres.questions
		WHERE id = ANY ($1) OR id IN (SELECT question_id FROM plotgres.cards WHERE dashboard_id = ANY ($2))
			OR id IN (SELECT source_question_id FROM plotgres.builder_sources WHERE question_id = ANY ($1))
		ORDER BY id FOR UPDATE`, chosen[Question], chosen[Dashboard])
	if err != nil {
		return nil, fmt.Errorf("lock questions: %w", err)
	}
	levels, err := access.All(ctx, tx, user)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `
		SELECT 'dashboard', d.id::text, d.name, `+FolderOf("d")+`, u.id::text, u.name, '', '', ''
		FROM plotgres.dashboards d JOIN plotgres.users u ON u.id = `+OwnerOf("d")+` WHERE d.id = ANY ($1) AND (d.archived_at IS NOT NULL) = $3
		UNION ALL
		SELECT 'question', q.id::text, q.name, `+FolderOf("q")+`, u.id::text, u.name, q.kind, c.id::text, c.name
		FROM plotgres.questions q JOIN plotgres.users u ON u.id = `+OwnerOf("q")+` JOIN plotgres.connections c ON c.id = q.connection_id WHERE q.id = ANY ($2) AND (q.archived_at IS NOT NULL) = $3
		ORDER BY 3, 2`, chosen[Dashboard], chosen[Question], archived)
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (i item, err error) {
		var connection audit.Named
		err = row.Scan(&i.Kind, &i.ID, &i.name, &i.folder, &i.owner.ID, &i.owner.Name, &i.questionKind, &connection.ID, &connection.Name)
		if i.Kind == Question {
			i.connection, i.along = &connection, slices.Contains(along, i.ID)
		}
		return i, err
	})
	if err != nil {
		return nil, fmt.Errorf("find items: %w", err)
	}
	if len(items) != len(chosen[Dashboard])+len(chosen[Question]) {
		return nil, access.ErrNotFound
	}
	// What is hidden comes first, so that nobody learns of it from another refusal.
	var refused error
	for _, i := range items {
		if !MaySee(user, i.folder, i.owner.ID) {
			return nil, access.ErrNotFound
		}
		if i.connection == nil {
			continue
		}
		err := levels.Of(i.connection.ID).Check(s.editing(i.questionKind))
		if errors.Is(err, access.ErrNotFound) {
			return nil, err
		}
		refused = errors.Join(refused, err)
	}
	if refused != nil {
		return nil, access.ErrForbidden
	}
	return items, nil
}

// together is a request about several items.
type together struct {
	Items []Reference `json:"items"`
	// WithQuestions includes the private questions on dashboards that are private too.
	WithQuestions bool `json:"with_questions"`
	// archived is whether they are in the archive.
	archived bool
}

// changeItems runs f for the items that somebody chose in a transaction. prepare is called before they are
// locked, unless it is nil. All of them change, or none.
func (s *Service) changeItems(r *http.Request, in together, prepare func(ctx context.Context, tx pgx.Tx) error,
	f func(ctx context.Context, tx pgx.Tx, items []item) error) error {
	return store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		// Again for each attempt, because more can be chosen.
		chosen, err := parseSelection(in.Items)
		if err != nil {
			return err
		}
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		if prepare != nil {
			if err := prepare(ctx, tx); err != nil {
				return err
			}
		}
		items, err := s.lockForEditing(ctx, tx, chosen, in.WithQuestions, in.archived)
		if err != nil {
			return err
		}
		return f(ctx, tx, items)
	})
}

func idsOf(items []item) selection {
	ids := selection{Question: {}, Dashboard: {}}
	for _, i := range items {
		ids[i.Kind] = append(ids[i.Kind], i.ID)
	}
	return ids
}

func record(ctx context.Context, tx pgx.Tx, action audit.Action, i item, changes ...audit.Change) error {
	return audit.Record(ctx, tx, audit.Event{Action: action, Actor: audit.CurrentUser(ctx), Target: i.target(), Connection: i.connection, Changes: changes})
}

// answer ends a request that changed items.
func (s *Service) answer(w http.ResponseWriter, r *http.Request, event string, err error) {
	if err != nil {
		s.fail(w, r, fmt.Errorf("%s: %w", event, err))
		return
	}
	s.info(r.Context(), event)
	w.WriteHeader(http.StatusNoContent)
}

func errNotOwner(i item) error {
	return &server.APIError{Status: http.StatusForbidden, Code: "not_owner",
		Message: fmt.Sprintf("Only the owner of %s or an administrator can do this.", i.name)}
}

// move puts items into a folder of the team, which shares them, or into the personal folder of the user.
func (s *Service) move(w http.ResponseWriter, r *http.Request) {
	var in struct {
		together
		FolderID string `json:"folder_id"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	_, err := s.moveItems(r, in.together, in.FolderID)
	s.answer(w, r, "items moved", err)
}

// moveItems returns what it moved, also what came along.
func (s *Service) moveItems(r *http.Request, in together, chosenFolder string) (moved []item, err error) {
	// An administrator who takes the dashboard of someone else gets it with its questions, as with a transfer.
	in.WithQuestions = in.WithQuestions || chosenFolder == Personal
	var folderID *string
	err = s.changeItems(r, in, func(ctx context.Context, tx pgx.Tx) (err error) {
		if chosenFolder == "" { // Without a choice, nothing is shared by accident.
			return server.Invalid("unknown_folder", "Choose a folder.")
		}
		if chosenFolder == Personal && server.CurrentUser(ctx).IsService() {
			return server.ErrPersonRequired("A personal folder")
		}
		// First the folders, in the order of whoever deletes one.
		if err := KeepFolders(ctx, tx); err != nil {
			return err
		}
		folderID, err = Place(ctx, tx, chosenFolder)
		return err
	}, func(ctx context.Context, tx pgx.Tx, items []item) error {
		user := server.CurrentUser(ctx)
		if folderID == nil { // An administrator can take what belongs to others.
			var err error
			if items, err = s.leaveNeeded(ctx, tx, items, user); err != nil {
				return err
			}
		}
		moved = items
		shared, hidden := selection{}, selection{}
		for _, i := range items {
			var err error
			switch {
			case folderID != nil && i.folder == Personal:
				shared[i.Kind] = append(shared[i.Kind], i.ID)
				err = record(ctx, tx, audit.LibraryShared, i)
			case folderID != nil:
			case !i.belongsTo(user):
				return errNotOwner(i)
			case i.owner.ID != user.ID: // An administrator takes it.
				err = record(ctx, tx, audit.LibraryTransferred, i, audit.Changed("owner", i.owner.Name, user.Name))
			}
			if err == nil && folderID == nil && i.folder != Personal {
				hidden[i.Kind] = append(hidden[i.Kind], i.ID)
				err = record(ctx, tx, audit.LibraryMadePrivate, i)
			}
			if err != nil {
				return err
			}
		}
		ids := idsOf(items)
		for kind := range ids {
			table, _ := kind.table()
			_, err := tx.Exec(ctx, `UPDATE `+table+` i SET folder_id = $2, owner_id = CASE WHEN $2::uuid IS NULL THEN $3 ELSE owner_id END
				WHERE id = ANY ($1)`, ids[kind], folderID, user.ID)
			if err != nil {
				return fmt.Errorf("move items: %w", err)
			}
			if folderID != nil { // What somebody shared and takes back later is not shared by the next import.
				_, err := tx.Exec(ctx, "UPDATE plotgres.imported_items SET was_private = false WHERE "+string(kind)+"_id = ANY ($1)", ids[kind])
				if err != nil {
					return fmt.Errorf("remember that imported items were shared: %w", err)
				}
			}
		}
		if err := EndChoices(ctx, tx, ids[Dashboard]); err != nil {
			return err
		}
		// Public links begin to work again, and so do the alerts of others and lists on public dashboards.
		for _, kind := range []Kind{Dashboard, Question} {
			if err := KeepInside(ctx, tx, kind, shared[kind]...); err != nil {
				return err
			}
		}
		if err := checkPrivacy(ctx, tx, user, ids); err != nil {
			return err
		}
		if err := CheckReaders(ctx, tx, user, ids[Question]...); err != nil {
			return err
		}
		return keepForOthers(ctx, tx, hidden)
	})
	return moved, err
}

// checkPrivacy refuses a change after which a dashboard of the team would have a private question. A question in
// the archive does not count until it comes back. A dashboard there does, because nobody could remove its card.
func checkPrivacy(ctx context.Context, tx pgx.Tx, user server.User, changed selection) error {
	var (
		questionID, question, owner, dashboard string
		archived                               bool
		found                                  bool
	)
	rows, _ := tx.Query(ctx, `
		SELECT q.id::text, q.name, q.owner_id::text, d.name, d.archived_at IS NOT NULL
		FROM plotgres.cards c JOIN plotgres.questions q ON q.id = c.question_id JOIN plotgres.dashboards d ON d.id = c.dashboard_id
		WHERE q.archived_at IS NULL AND q.folder_id IS NULL AND d.folder_id IS NOT NULL AND (q.id = ANY ($1) OR d.id = ANY ($2))
		ORDER BY q.owner_id = $3, lower(q.name), lower(d.name) LIMIT 1`, changed[Question], changed[Dashboard], user.ID)
	_, err := pgx.ForEachRow(rows, []any{&questionID, &question, &owner, &dashboard, &archived}, func() error { found = true; return nil })
	switch {
	case err != nil:
		return fmt.Errorf("look for private questions on shared dashboards: %w", err)
	case !found:
		return nil
	case slices.Contains(changed[Question], questionID) && archived:
		return &server.APIError{Status: http.StatusConflict, Code: "on_shared_dashboard",
			Message: fmt.Sprintf("%s is on the shared dashboard %s, which is in the archive. Restore the dashboard and remove the question, or delete the dashboard permanently.", question, dashboard)}
	case slices.Contains(changed[Question], questionID):
		return &server.APIError{Status: http.StatusConflict, Code: "on_shared_dashboard",
			Message: fmt.Sprintf("%s is on the shared dashboard %s. Remove it there before you make it private.", question, dashboard)}
	case !MaySee(user, Personal, owner):
		return &server.APIError{Status: http.StatusConflict, Code: "private_to_others",
			Message: fmt.Sprintf("%s has a question that is private to someone else. Remove its card before you share the dashboard.", dashboard)}
	}
	return &server.APIError{Status: http.StatusConflict, Code: "private_question",
		Message: fmt.Sprintf("%s has the private question %s. Share its private questions too, or remove them.", dashboard, question)}
}

// transfer gives items to another owner. What is private moves to the personal folder of that person.
func (s *Service) transfer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		together
		OwnerID string `json:"owner_id"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var next server.User
	err := s.changeItems(r, in.together, func(ctx context.Context, tx pgx.Tx) error {
		id, err := access.ParseID(in.OwnerID)
		if err != nil {
			return errInvalidOwner
		}
		err = tx.QueryRow(ctx, "SELECT id::text, name, role FROM plotgres.users WHERE id = $1 AND active AND role <> 'viewer' FOR SHARE", id).Scan(&next.ID, &next.Name, &next.Role)
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidOwner
		}
		return err
	}, func(ctx context.Context, tx pgx.Tx, items []item) error {
		levels, err := access.All(ctx, tx, next)
		if err != nil {
			return err
		}
		for _, i := range items {
			if !i.belongsTo(server.CurrentUser(ctx)) {
				return errNotOwner(i)
			}
			if i.connection != nil && !levels.Of(i.connection.ID).Allows(access.View) {
				return server.Invalid("owner_without_access", fmt.Sprintf("%s has no access to the connection of %s.", next.Name, i.name))
			}
		}
		if items, err = s.leaveNeeded(ctx, tx, items, next); err != nil {
			return err
		}
		for _, i := range items {
			if i.owner.ID == next.ID {
				continue
			}
			if err := record(ctx, tx, audit.LibraryTransferred, i, audit.Changed("owner", i.owner.Name, next.Name)); err != nil {
				return err
			}
		}
		for kind, ids := range idsOf(items) {
			table, _ := kind.table()
			if _, err := tx.Exec(ctx, "UPDATE "+table+" SET owner_id = $2 WHERE id = ANY ($1)", ids, next.ID); err != nil {
				return fmt.Errorf("change the owner of items: %w", err)
			}
		}
		return CheckReaders(ctx, tx, server.CurrentUser(ctx), idsOf(items)[Question]...)
	})
	s.answer(w, r, "items transferred", err)
}

// previewTransfer answers with what happens to the private questions on private dashboards when these are given
// away: some go along, and the new owner gets copies of the others.
func (s *Service) previewTransfer(w http.ResponseWriter, r *http.Request) {
	var in together
	if !server.ReadJSON(w, r, &in) {
		return
	}
	in.WithQuestions = true
	var answer struct {
		Moved  []named `json:"moved"`
		Copied []named `json:"copied"`
		staying
	}
	err := s.changeItems(r, in, nil, func(ctx context.Context, tx pgx.Tx, items []item) error {
		for _, i := range items {
			if !i.belongsTo(server.CurrentUser(ctx)) {
				return errNotOwner(i)
			}
		}
		needed, err := neededByOwners(ctx, tx, items)
		answer.Moved, answer.Copied = []named{}, []named{}
		for _, i := range items {
			switch {
			case needed[i.ID]:
				answer.Copied = append(answer.Copied, named{i.ID, i.name})
			case i.along:
				answer.Moved = append(answer.Moved, named{i.ID, i.name})
			}
		}
		if err == nil {
			answer.staying, err = findStaying(ctx, tx, server.CurrentUser(ctx), items, needed)
		}
		return err
	})
	if err != nil {
		s.fail(w, r, fmt.Errorf("preview a transfer: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

// staying is what does not get the new owner. It ends when the person who made it cannot see the item any more.
type staying struct {
	// Reports and Alerts are those of the user, or all for an administrator.
	Reports []named `json:"reports"`
	Alerts  []named `json:"alerts"`
	// PublicLinks is how many links the dashboards have, whoever made them.
	PublicLinks int `json:"public_links"`
	// Embeds is how many of the dashboards other sites show with signed tokens.
	Embeds int `json:"embeds"`
}

// findStaying looks for what depends on items that get another owner. The questions that are copied do not.
func findStaying(ctx context.Context, tx pgx.Tx, user server.User, items []item, copied map[string]bool) (found staying, err error) {
	ids := idsOf(slices.DeleteFunc(slices.Clone(items), func(i item) bool { return copied[i.ID] }))
	for _, kind := range []struct {
		into          *[]named
		table, column string
		ids           []string
	}{{&found.Reports, "plotgres.reports", "dashboard_id", ids[Dashboard]}, {&found.Alerts, "plotgres.alerts", "question_id", ids[Question]}} {
		rows, _ := tx.Query(ctx, `
			SELECT i.schedule_id::text, i.name FROM `+kind.table+` i JOIN plotgres.schedules s ON s.id = i.schedule_id
			WHERE i.`+kind.column+` = ANY ($1) AND (s.owner_id = $2 OR $3) ORDER BY lower(i.name), i.schedule_id`,
			kind.ids, user.ID, user.Role == server.RoleAdministrator)
		if *kind.into, err = pgx.CollectRows(rows, pgx.RowToStructByPos[named]); err != nil {
			return found, fmt.Errorf("find what stays with its maker: %w", err)
		}
	}
	err = tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM plotgres.share_links WHERE dashboard_id = ANY ($1) AND (expires_at IS NULL OR expires_at > now())),
			(SELECT count(*) FROM plotgres.embeds WHERE dashboard_id = ANY ($1))`, ids[Dashboard]).Scan(&found.PublicLinks, &found.Embeds)
	if err != nil {
		return found, fmt.Errorf("count the public links of dashboards: %w", err)
	}
	return found, nil
}

// neededByOwners returns those of the questions that only came along which their owner still needs: for a private
// dashboard or a question that reads it and is not among the items, also one in the archive, for a schedule or for an alert.
func neededByOwners(ctx context.Context, tx pgx.Tx, items []item) (map[string]bool, error) {
	along := []string{}
	for _, i := range items {
		if i.along {
			along = append(along, i.ID)
		}
	}
	rows, _ := tx.Query(ctx, `
		SELECT q.id::text FROM plotgres.questions q WHERE q.id = ANY ($1) AND (
			EXISTS (SELECT FROM plotgres.cards c JOIN plotgres.dashboards d ON d.id = c.dashboard_id
				WHERE c.question_id = q.id AND d.folder_id IS NULL AND d.owner_id = q.owner_id AND d.id <> ALL ($2))
			OR EXISTS (SELECT FROM plotgres.question_schedules t JOIN plotgres.schedules s ON s.id = t.schedule_id
				WHERE t.question_id = q.id AND s.owner_id = q.owner_id)
			OR EXISTS (SELECT FROM plotgres.alerts a JOIN plotgres.schedules s ON s.id = a.schedule_id
				WHERE a.question_id = q.id AND s.owner_id = q.owner_id)
			OR EXISTS (SELECT FROM plotgres.builder_sources b JOIN plotgres.questions r ON r.id = b.question_id
				WHERE b.source_question_id = q.id AND r.folder_id IS NULL AND r.owner_id = q.owner_id AND r.id <> ALL ($3)))`, along, idsOf(items)[Dashboard], idsOf(items)[Question])
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find what needs private questions: %w", err)
	}
	needed := make(map[string]bool, len(ids))
	for _, id := range ids {
		needed[id] = true
	}
	return needed, nil
}

// leaveNeeded returns the items that get a new owner. Questions that their owner still needs are not among them:
// the new owner gets copies, and the dashboards use these.
func (s *Service) leaveNeeded(ctx context.Context, tx pgx.Tx, items []item, next server.User) ([]item, error) {
	needed, err := neededByOwners(ctx, tx, items)
	if err != nil {
		return nil, err
	}
	dashboards, given, copied, changed := idsOf(items)[Dashboard], []item{}, 0, map[string]bool{}
	for _, i := range items {
		if !needed[i.ID] || i.owner.ID == next.ID {
			given = append(given, i)
			continue
		}
		if copied++; copied > maxCopies {
			return nil, &server.APIError{Status: http.StatusConflict, Code: "too_many_copies",
				Message: fmt.Sprintf("%s and more than %d other private questions are needed by something else of their owner, so they would have to be copied. Choose fewer dashboards.", i.name, maxCopies-1)}
		}
		id, err := s.content.CopyQuestion(ctx, tx, i.ID, next.ID)
		if err != nil {
			return nil, err
		}
		if err := s.useCopy(ctx, tx, i.ID, id, dashboards, changed); err != nil {
			return nil, fmt.Errorf("use the copy of a question: %w", err)
		}
		if err := CheckReaders(ctx, tx, server.CurrentUser(ctx), id); err != nil {
			return nil, err
		}
		i.ID = id
		if err := record(ctx, tx, audit.LibraryTransferred, i, audit.Changed("owner", i.owner.Name, next.Name)); err != nil {
			return nil, err
		}
	}
	return given, nil
}

// useCopy puts the copy of a question in its place on dashboards. Each gets one other version, however many questions are
// copied, so that an editor who has the dashboard open does not put the old question back. changed has those that did.
func (s *Service) useCopy(ctx context.Context, tx pgx.Tx, questionID, copyID string, dashboards []string, changed map[string]bool) error {
	rows, _ := tx.Query(ctx, "SELECT DISTINCT dashboard_id::text FROM plotgres.cards WHERE question_id = $1 AND dashboard_id = ANY ($2) ORDER BY 1", questionID, dashboards)
	shownOn, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range shownOn {
		if changed[id] {
			continue
		}
		changed[id] = true
		if err := s.content.DashboardChanging(ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE plotgres.dashboards SET version = version + 1, updated_at = now(), updated_by = $2, updated_with_token = false, restored_from = NULL WHERE id = $1", id, server.CurrentUser(ctx).ID)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "UPDATE plotgres.cards SET question_id = $2 WHERE question_id = $1 AND dashboard_id = ANY ($3)", questionID, copyID, dashboards)
	return err
}

var errInvalidOwner = server.Invalid("invalid_owner", "Choose an active person who is an editor or an administrator.")

type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// listOwners answers with the names of everyone who can own something.
func (s *Service) listOwners(w http.ResponseWriter, r *http.Request) {
	rows, _ := s.db.Query(r.Context(), "SELECT id::text, name FROM plotgres.users WHERE active AND role <> 'viewer' ORDER BY lower(name), id")
	owners, err := pgx.CollectRows(rows, pgx.RowToStructByPos[named])
	if err != nil {
		s.fail(w, r, fmt.Errorf("list owners: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Owners []named `json:"owners"`
	}{owners})
}

// summary is an item in a list of the library itself.
type summary struct {
	Kind  Kind   `json:"kind"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Owner named  `json:"owner"`
	// Connection is nil for a dashboard.
	Connection *named    `json:"connection"`
	UpdatedAt  time.Time `json:"updated_at"`
	// ArchivedAt and ArchivedBy are there for what is in the archive.
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
	ArchivedBy *named     `json:"archived_by,omitempty"`

	folder       string
	questionKind string
}

// summaries returns the items for which a condition is true, whose alias is i.
func summaries(ctx context.Context, db access.DB, condition string, args ...any) ([]summary, error) {
	rows, _ := db.Query(ctx, `
		SELECT i.item, i.id::text, i.name, u.id::text, u.name, c.id::text, c.name, i.updated_at, i.archived_at, a.id::text, a.name, `+FolderOf("i")+`, i.kind
		FROM (
			SELECT 'question' AS item, id, name, folder_id, owner_id, created_by, connection_id, updated_at, archived_at, archived_by, kind FROM plotgres.questions
			UNION ALL
			SELECT 'dashboard', id, name, folder_id, owner_id, created_by, NULL, updated_at, archived_at, archived_by, '' FROM plotgres.dashboards) i
		JOIN plotgres.users u ON u.id = `+OwnerOf("i")+`
		LEFT JOIN plotgres.connections c ON c.id = i.connection_id
		LEFT JOIN plotgres.users a ON a.id = i.archived_by
		WHERE `+condition+` ORDER BY i.archived_at DESC, lower(i.name), i.id`, args...)
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (i summary, err error) {
		var connectionID, connection, archiverID, archiver *string
		err = row.Scan(&i.Kind, &i.ID, &i.Name, &i.Owner.ID, &i.Owner.Name, &connectionID, &connection, &i.UpdatedAt, &i.ArchivedAt, &archiverID, &archiver, &i.folder, &i.questionKind)
		if connectionID != nil {
			i.Connection = &named{*connectionID, *connection}
		}
		if archiverID != nil {
			i.ArchivedBy = &named{*archiverID, *archiver}
		}
		return i, err
	})
	if err != nil {
		return nil, fmt.Errorf("list items: %w", err)
	}
	return items, nil
}

func (s *Service) writeItems(w http.ResponseWriter, r *http.Request, items []summary, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Items []summary `json:"items"`
	}{items})
}

// listPrivate shows administrators what is in the personal folders of others, to take it over when someone leaves.
func (s *Service) listPrivate(w http.ResponseWriter, r *http.Request) {
	items, err := summaries(r.Context(), s.db, "i.archived_at IS NULL AND i.folder_id IS NULL AND i.owner_id <> $1", server.CurrentUser(r.Context()).ID)
	s.writeItems(w, r, items, err)
}
