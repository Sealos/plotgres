package files

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/groups"
	"github.com/Sealos/plotgres/internal/server"
)

// preparedConnection is a connection that was checked before the transaction.
type preparedConnection struct {
	*connections.Prepared
	err error
	// missing are the places without a secret.
	missing []string
}

// prepare checks the connections of the files, and reads their secrets.
func (s *Service) prepare(ctx context.Context, files *set) (map[string]preparedConnection, error) {
	all := map[string]preparedConnection{}
	for _, w := range files.of(Connection) {
		f := w.content.(*connectionFile) //nolint:forcetypeassert // The kind says it.
		var p preparedConnection
		found := map[string]*config.Secret{}
		places := f.secretsOf()
		for _, name := range sortedKeys(places) {
			if *places[name] == nil {
				continue
			}
			value, err := s.secrets.read(**places[name])
			if err != nil {
				p.missing = append(p.missing, (*places[name]).String())
				continue
			}
			found[name] = &value
		}
		p.Prepared, p.err = s.connections.Prepare(ctx, f.Name, f.Settings, connections.Secrets{
			Password: found["password"], ClientKey: found["client_key"], SSHKey: found["ssh_key"], SSHKeyPassphrase: found["ssh_key_passphrase"], IdentityKey: found["identity_key"],
		})
		if known := new(server.APIError); p.err != nil && !errors.As(p.err, &known) {
			return nil, p.err
		}
		if p.err == nil {
			f.Name, f.Settings = p.Name(), p.Settings()
		}
		all[f.ID] = p
	}
	return all, nil
}

func (a *applying) applyAdministration(ctx context.Context) error {
	people, err := a.applyPeople(ctx)
	if err != nil {
		return err
	}
	teams, err := groups.All(ctx, a.tx)
	if err != nil {
		return err
	}
	if err := a.applyGroups(ctx, people, teams); err != nil {
		return err
	}
	if err := a.applyConnections(ctx, people, teams); err != nil {
		return err
	}
	return a.sayOutside(ctx)
}

func (a *applying) applyPeople(ctx context.Context) (map[string]auth.Account, error) {
	people, err := auth.People(ctx, a.tx)
	if err != nil {
		return nil, err
	}
	for _, w := range a.files.of(User) {
		f := w.content.(*userFile) //nolint:forcetypeassert // The kind says it.
		now, exists := people[f.Email]
		c, err := a.begin(w, func(id string) (bool, error) { return exists && now.ID == id, nil }, func() (string, error) { return now.ID, nil })
		if err != nil {
			return nil, err
		}
		if c.Action != create {
			c.Notes = slices.DeleteFunc(c.Notes, func(string) bool { return c.Problem == "" && a.others[User][now.ID] == "" }) // The email says who it is.
			c.against(&userFile{User, now.Email, now.Name, now.Role}, f)
		}
		switch {
		case !exists && f.Role == server.RoleAdministrator:
			f.Role = server.RoleEditor
			c.note("Files make no administrators, so this person becomes an editor. Give them the role in Plotgres.")
		case !exists:
		case !now.Active:
			c.Action, c.Fields = stays, []string{}
			c.note("The account is deactivated, and stays so.")
		case len(c.Fields) > 0 && (now.Role == server.RoleAdministrator || f.Role == server.RoleAdministrator):
			c.Action, c.Fields = stays, []string{}
			c.note("Files neither make nor change administrators. Change this person in Plotgres.")
		case slices.Contains(c.Fields, "role") && now.FromGroup:
			c.Action, c.Fields = stays, []string{}
			c.note("A group at a provider decides about the role of this person.")
		case len(c.Fields) > 0:
			c.Action = update
		}
		if c.Action == update && slices.Contains(c.Fields, "role") {
			c.note("The role becomes %s instead of %s.", f.Role, now.Role)
		}
		err = a.try(ctx, c, func() error {
			id := now.ID
			switch c.Action {
			case create:
				added, err := a.service.auth.AddPerson(ctx, a.tx, auth.Account{Email: f.Email, Name: f.Name, Role: f.Role})
				if err != nil {
					return err
				}
				id = added
				c.note("The person cannot sign in with a password until an administrator invites them in Plotgres, or gives them a password link.")
				people[f.Email] = auth.Account{ID: id, Email: f.Email, Name: f.Name, Role: f.Role, Active: true}
			case update:
				if f.Role != now.Role {
					if err := a.touches(ctx, c, "", id); err != nil {
						return err
					}
					if f.Role == server.RoleViewer {
						c.Ends = append(c.Ends, lessAccess)
					}
				}
				if err := a.service.auth.ChangePerson(ctx, a.tx, id, f.Name, f.Role); err != nil {
					return err
				}
			case unchanged, stays, gone, toArchive:
			}
			return a.remember(ctx, w, id, nil)
		})
		if err != nil {
			return nil, err
		}
	}
	return people, nil
}

// person returns somebody who has an account that works.
func person(people map[string]auth.Account, email string) (string, error) {
	p, ok := people[email]
	if !ok {
		return "", wrongf("nobody here has the email %.200s. Add a file for them, or make the account in Plotgres", email)
	}
	return p.ID, nil
}

func (a *applying) applyGroups(ctx context.Context, people map[string]auth.Account, teams []groups.Whole) error {
	here := map[string]groups.Whole{}
	for _, g := range teams {
		here[g.ID] = g
	}
	for _, w := range a.files.of(Group) {
		f := w.content.(*groupFile) //nolint:forcetypeassert // The kind says it.
		c, err := a.begin(w, func(id string) (bool, error) { _, ok := here[id]; return ok, nil }, func() (string, error) {
			for _, g := range teams {
				if strings.EqualFold(g.Name, f.Name) {
					return g.ID, nil
				}
			}
			return "", nil
		})
		if err != nil {
			return err
		}
		now := here[c.local]
		if f.Members != nil {
			// Whoever has a deactivated account keeps their place. It counts as a member if the file names them.
			for _, email := range now.Inactive {
				if slices.Contains(*f.Members, email) {
					now.Members = append(slices.Clone(now.Members), email)
				}
			}
			slices.Sort(now.Members)
		}
		if c.local != "" {
			current := a.groupOf(now)
			if f.Members == nil {
				current.Members = nil
			}
			if c.against(current, f); len(c.Fields) > 0 {
				c.Action = update
			}
		}
		err = a.try(ctx, c, func() error {
			id, err := groups.Put(ctx, a.tx, c.local, f.Name)
			if err != nil {
				return err
			}
			if f.Members != nil {
				added, removed := []string{}, []string{}
				for _, email := range *f.Members {
					userID, err := person(people, email)
					if err != nil {
						return err
					}
					if !slices.Contains(now.Members, email) {
						added = append(added, userID)
						c.note("%s joins the group.", email)
					}
				}
				for _, email := range now.Members {
					if !slices.Contains(*f.Members, email) {
						removed = append(removed, people[email].ID)
						c.note("%s leaves the group, and loses what it gives.", email)
					}
				}
				if len(removed) > 0 {
					c.Ends = append(c.Ends, lessAccess)
				}
				if len(added)+len(removed) > 0 {
					if err := a.touches(ctx, c, "", append(slices.Clone(added), removed...)...); err != nil {
						return err
					}
				}
				if err := groups.ChangeMembers(ctx, a.tx, id, added, removed); err != nil {
					return err
				}
			}
			return a.remember(ctx, w, id, nil)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *applying) applyConnections(ctx context.Context, people map[string]auth.Account, teams []groups.Whole) error {
	all, err := connections.All(ctx, a.tx)
	if err != nil {
		return err
	}
	places, err := readPlaces(ctx, a.tx)
	if err != nil {
		return err
	}
	a.noteSharedNames(all)
	here := map[string]connections.Whole{}
	for _, one := range all {
		here[one.ID] = one
	}
	for _, w := range a.files.of(Connection) {
		f := w.content.(*connectionFile) //nolint:forcetypeassert // The kind says it.
		prepared := a.prepared[f.ID]
		c, err := a.begin(w, func(id string) (bool, error) { _, ok := here[id]; return ok, nil }, func() (string, error) {
			for _, one := range all {
				is, wants := one.Settings, f.Settings
				// The same place, as in the import from other products.
				if one.Name == f.Name && is.Host == wants.Host && is.Port == wants.Port && is.Database == wants.Database && is.Username == wants.Username && is.SSHHost == wants.SSHHost {
					return one.ID, nil
				}
			}
			return "", nil
		})
		if err != nil {
			return err
		}
		now := here[c.local]
		if f.People != nil && c.local != "" {
			now.Grants = maps.Clone(now.Grants)
			for email, level := range now.Inactive { // As for the members of a group.
				if _, isNamed := (*f.People)[email]; isNamed {
					now.Grants[email] = level
				}
			}
		}
		if c.local != "" {
			current := a.connectionOf(now, places[c.local], teams)
			for name, place := range f.secretsOf() {
				if *place == nil {
					*current.secretsOf()[name] = nil // It stays as it is.
				}
			}
			if f.Groups == nil {
				current.Groups = nil
			}
			if f.People == nil {
				current.People = nil
			}
			c.against(current, f)
		}
		err = a.try(ctx, c, func() error {
			if prepared.err != nil {
				return prepared.err
			}
			if len(prepared.missing) > 0 && c.local == "" {
				return wrongf("the server has no secret in %s. Set it there, and restart Plotgres if it is a variable", strings.Join(prepared.missing, " and "))
			}
			for _, place := range prepared.missing {
				c.note("The server has no secret in %s. The stored one stays.", place)
			}
			if c.local != "" && slices.ContainsFunc(c.Fields, func(name string) bool { return slices.Contains(decidesAccess, name) }) {
				if err := a.touches(ctx, c, c.local); err != nil {
					return err
				}
			}
			id, changed, err := a.service.connections.Put(ctx, a.tx, c.local, prepared.Prepared)
			if err != nil {
				return err
			}
			if err := a.giveAccess(ctx, c, id, f, now, people, teams); err != nil {
				return err
			}
			for _, name := range changed {
				if !slices.Contains(c.Fields, name) && f.secretsOf()[name] != nil {
					c.Fields = append(c.Fields, name)
					c.note("The secret %s is another one than the stored one.", name)
				}
			}
			if err := a.rememberSecrets(ctx, id, f); err != nil {
				return err
			}
			if c.local != "" {
				if err := a.endRuns(ctx, c, now.Settings, f.Settings); err != nil {
					return err
				}
			}
			if c.Action != create && len(c.Fields) > 0 {
				c.Action = update
				a.changedConnections = append(a.changedConnections, id)
			}
			return a.remember(ctx, w, id, nil)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// decidesAccess are the fields of a connection that decide who sees its data.
var decidesAccess = []string{"default_access", "expose_user_identity", "forbid_public_links", "groups", "people"}

// lessAccess is what the web app says where somebody can lose access.
const lessAccess = "Whoever has less access after this loses it at once, and what they run with it stops."

// isLess compares two levels.
func isLess(level, before access.Level) bool { return level != before && !level.Allows(before) }

// touches notes that a change can matter to people outside, before it is done: through a connection, or through people who may
// have made links. The first such change looks at what they see until then.
func (a *applying) touches(ctx context.Context, c *change, connectionID string, people ...string) (err error) {
	if a.visitors == nil {
		if a.visitors, err = dashboards.FindVisitors(ctx, a.tx); err != nil {
			return err
		}
	}
	a.touching = append(a.touching, touching{c, a.visitors.About(connectionID, people)})
	return nil
}

// touching is a change with the dashboards that it can matter to.
type touching struct {
	*change
	dashboards []string
}

// sayOutside says what is different for people outside once connections, groups and people are done. Only what is so in the end
// counts: somebody can lose access through a group and get it back by themselves. So all changes that can be why have it.
func (a *applying) sayOutside(ctx context.Context) error {
	if a.visitors == nil {
		return nil
	}
	found, err := a.visitors.Compare(ctx, a.tx)
	if err != nil {
		return err
	}
	for _, c := range a.touching {
		for _, id := range c.dashboards {
			c.Ends, c.Outside = append(c.Ends, found[id].Ends...), append(c.Outside, found[id].Outside...)
		}
	}
	return nil
}

// endRuns says what cannot run by itself any more with the new settings of a connection. An administrator may know of all of it.
func (a *applying) endRuns(ctx context.Context, c *change, before, after connections.Settings) error {
	if isLess(after.DefaultAccess, before.DefaultAccess) && !slices.Contains(c.Ends, lessAccess) {
		c.Ends = append(c.Ends, lessAccess)
	}
	keepsNothing := func(s connections.Settings) bool { return s.ExposeUserIdentity || s.ForbidStoredResults }
	stopsResults, stopsAlerts := keepsNothing(after) && !keepsNothing(before), after.ExposeUserIdentity && !before.ExposeUserIdentity
	if !stopsResults && !stopsAlerts {
		return nil
	}
	const runs = " JOIN plotgres.users u ON u.id = s.owner_id WHERE s.paused_at IS NULL AND s.suspended_at IS NULL AND u.active AND "
	var schedules, alerts, reports int
	err := a.tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM plotgres.question_schedules o JOIN plotgres.questions q ON q.id = o.question_id JOIN plotgres.schedules s ON s.id = o.schedule_id`+runs+`q.connection_id = $1),
			(SELECT count(*) FROM plotgres.alerts o JOIN plotgres.questions q ON q.id = o.question_id JOIN plotgres.schedules s ON s.id = o.schedule_id`+runs+`q.connection_id = $1),
			(SELECT count(*) FROM plotgres.reports o JOIN plotgres.schedules s ON s.id = o.schedule_id`+runs+`EXISTS (SELECT FROM plotgres.cards k JOIN plotgres.questions q ON q.id = k.question_id
				WHERE k.dashboard_id = o.dashboard_id AND q.connection_id = $1))`, c.local).Scan(&schedules, &alerts, &reports)
	if err != nil {
		return fmt.Errorf("find what runs on a connection: %w", err)
	}
	if stopsResults && schedules > 0 {
		c.Ends = append(c.Ends, fmt.Sprintf("Questions on this connection cannot be scheduled after this. Schedules that stop: %d.", schedules))
	}
	if stopsAlerts && alerts > 0 {
		c.Ends = append(c.Ends, fmt.Sprintf("Questions on this connection cannot have alerts after this. Alerts that stop: %d.", alerts))
	}
	if stopsResults && reports > 0 {
		c.Ends = append(c.Ends, fmt.Sprintf("Reports leave out the cards of this connection after this. Reports with such cards: %d.", reports))
	}
	return nil
}

func (a *applying) rememberSecrets(ctx context.Context, id string, f *connectionFile) error {
	places := f.secretsOf()
	for _, name := range sortedKeys(places) {
		place := *places[name]
		if place == nil {
			continue
		}
		where, value := "env", place.Env
		if place.File != "" {
			where, value = "file", place.File
		}
		_, err := a.tx.Exec(ctx, `INSERT INTO plotgres.connection_secret_places (connection_id, secret, place, name) VALUES ($1, $2, $3, $4)
			ON CONFLICT (connection_id, secret) DO UPDATE SET place = excluded.place, name = excluded.name`, id, name, where, value)
		if err != nil {
			return fmt.Errorf("remember the place of a secret: %w", err)
		}
	}
	return nil
}

// giveAccess makes the levels of groups and people those of the file, and names each one that changes.
func (a *applying) giveAccess(ctx context.Context, c *change, id string, f *connectionFile, now connections.Whole, people map[string]auth.Account, teams []groups.Whole) error {
	loses := false
	defer func() {
		if loses {
			c.Ends = append(c.Ends, lessAccess)
		}
	}()
	if f.Groups != nil {
		before, names := map[string]access.Level{}, map[string]string{}
		for _, g := range teams {
			names[g.ID] = g.Name
			if level, ok := g.Access[id]; ok {
				before[g.ID] = level
			}
		}
		wants := map[string]access.Level{}
		for _, ref := range sortedKeys(*f.Groups) {
			groupID, err := a.group(ref, names)
			if err != nil {
				return err
			}
			wants[groupID] = (*f.Groups)[ref]
			if names[groupID] == "" {
				names[groupID] = a.files.items[Group][ref].title() // It is a new one.
			}
		}
		// By name: a new group has another identifier in each run, and the report has to be the same.
		byName := func(x, y string) int { return cmp.Or(strings.Compare(names[x], names[y]), strings.Compare(x, y)) }
		if err := eachDifference(before, wants, byName, func(groupID string, level *access.Level) error {
			c.note("The group %s %s.", names[groupID], says(before, groupID, level))
			old, had := before[groupID]
			loses = loses || had && (level == nil || isLess(*level, old))
			return groups.Give(ctx, a.tx, groupID, id, level)
		}); err != nil {
			return err
		}
	}
	if f.People == nil {
		return nil
	}
	return eachDifference(now.Grants, *f.People, strings.Compare, func(email string, level *access.Level) error {
		userID, err := person(people, email)
		if err != nil {
			return err
		}
		c.note("%s %s.", email, says(now.Grants, email, level))
		// Without a level of their own, they have the usual one. That of groups can still be more.
		old, had := now.Grants[email]
		if !had {
			old = now.Settings.DefaultAccess
		}
		next := f.DefaultAccess
		if level != nil {
			next = *level
		}
		loses = loses || c.local != "" && isLess(next, old)
		return connections.Grant(ctx, a.tx, id, userID, level)
	})
}

func says(before map[string]access.Level, who string, level *access.Level) string {
	old, had := before[who]
	switch {
	case level == nil:
		return fmt.Sprintf("loses the access level %s", old)
	case had:
		return fmt.Sprintf("gets the access level %s instead of %s", *level, old)
	}
	return fmt.Sprintf("gets the access level %s", *level)
}

// eachDifference calls change for each level that is another one or gone, in an order.
func eachDifference(before, after map[string]access.Level, order func(x, y string) int, change func(who string, level *access.Level) error) error {
	who := append(sortedKeys(before), sortedKeys(after)...)
	slices.SortFunc(who, order)
	for _, one := range slices.Compact(who) {
		old, had := before[one]
		level, has := after[one]
		var err error
		switch {
		case !has:
			err = change(one, nil)
		case !had || old != level:
			err = change(one, &level)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *applying) group(ref string, names map[string]string) (string, error) {
	if w := a.files.items[Group][ref]; w != nil {
		if id, ok := a.here[Group][ref]; ok && a.changes[w].Problem == "" {
			return id, nil
		}
		return "", wrongf("it needs the group %s, which could not be saved", ref)
	}
	if k := a.known[Group][ref]; k.id != nil {
		return *k.id, nil
	}
	if id, err := access.ParseID(ref); err == nil && names[id] != "" {
		return id, nil
	}
	return "", wrongf("there is no group %s in the files or here", ref)
}
