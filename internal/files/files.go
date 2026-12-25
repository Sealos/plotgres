package files

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/versions"
)

// The addresses for the commands of the program. They are not a part of the public API, because the command and the server only
// pass on files.
const (
	ExportPath = "/api/files/export"
	ApplyPath  = "/api/files/apply"
)

// The parts of the files that a request can be about.
const (
	Library        = "library"
	Administration = "administration"
)

// MaxFiles is how many files one request can have. The limit for the size of all of them is that of every request, see MaxBytes.
const (
	MaxFiles = 5000
	MaxBytes = 20 << 20
	// tokensOfFile are the brackets, names and values of a File in JSON.
	tokensOfFile = 6
	// bodyTime is how long the files can take to arrive.
	bodyTime = time.Minute
)

// Service exports and applies files.
type Service struct {
	db          *pgxpool.Pool
	logger      *slog.Logger
	recheck     access.Recheck
	secrets     Secrets
	auth        *auth.Service
	connections *connections.Service
	questions   *questions.Service
	dashboards  *dashboards.Service
	library     *library.Service
	// working has room for one, because the files of a request can take much memory.
	working chan struct{}
}

// New returns a Service.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, secrets Secrets, a *auth.Service, c *connections.Service, q *questions.Service, d *dashboards.Service, l *library.Service) *Service {
	return &Service{db, logger, recheck, secrets, a, c, q, d, l, make(chan struct{}, 1)}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	reading := []server.Scope{server.ScopeReadLibrary, server.ScopeWriteFiles, server.ScopeReadAdministration, server.ScopeWriteAdministration}
	return []server.Route{
		{Method: http.MethodPost, Path: ExportPath, Access: server.Editor, Scopes: reading, OnlyReads: true, Handler: http.HandlerFunc(s.export)},
		{Method: http.MethodPost, Path: ApplyPath, Access: server.Editor, Scopes: reading, MaxTokenBody: MaxBytes, Handler: http.HandlerFunc(s.apply)},
		{Method: http.MethodGet, Path: "/api/files/managed/{kind}/{id}", Access: server.Editor, Handler: http.HandlerFunc(s.managed)},
	}
}

var (
	errPart    = server.Invalid("invalid_part", "The part has to be library or administration.")
	errMany    = server.Invalid("too_many_files", fmt.Sprintf("There can be at most %d files.", MaxFiles))
	errChanged = &server.APIError{Status: http.StatusConflict, Code: "files_changed",
		Message: "Something has changed since the dry run, in the files or in Plotgres. Nothing was applied. Run the command again, and look at what it would do now."}
	errNothing = errors.New("there are problems")
)

// aPart is one of the two parts of the files, with the scopes for it.
type aPart struct {
	name        string
	write, read server.Scope
	kinds       []Kind
}

var bothParts = []aPart{
	{Library, server.ScopeWriteFiles, server.ScopeReadLibrary, []Kind{Folder, Question, Dashboard, Event}},
	{Administration, server.ScopeWriteAdministration, server.ScopeReadAdministration, []Kind{User, Group, Connection}},
}

// partsOf returns the kinds that a request is about. has says which parts have files, and the token needs the scopes for these:
// nothing may be left out without a word. A part without files counts as soon as the token may read it, because all of its files
// can be gone. That does not depend on whether this is a dry run, or the report of the real one would be another one. What may
// not be written is refused where it would be, see applying.settleMissing.
func partsOf(ctx context.Context, part string, has func(name string) bool, writes bool) ([]Kind, error) {
	kinds, needed, writable := []Kind{}, []server.Scope{}, false
	for _, one := range bothParts {
		if part != "" && part != one.name {
			continue
		}
		needed = append(needed, one.write)
		canWrite := server.RequireScope(ctx, one.write)
		canRead := canWrite == nil || server.RequireScope(ctx, one.read) == nil
		if (part != "" || has(one.name)) && (!canRead || writes && canWrite != nil) {
			return nil, canWrite
		}
		if canRead {
			kinds = append(kinds, one.kinds...)
			writable = writable || canWrite == nil
		}
	}
	switch {
	case len(needed) == 0:
		return nil, errPart
	case len(kinds) == 0, writes && !writable:
		return nil, server.ErrScope(needed...)
	}
	return kinds, nil
}

// inTx runs f as the person of a token, who must administer Plotgres if this is about connections, groups or people. partsOf has
// checked whether the scopes are enough.
func (s *Service) inTx(r *http.Request, parts []Kind, f func(ctx context.Context, tx pgx.Tx) error) error {
	return store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		user := server.CurrentUser(ctx)
		if user.IsService() {
			return server.ErrPersonRequired("What is in files")
		}
		if isPart(parts, Connection) {
			scope := server.ScopeWriteAdministration
			if !user.Token.Has(scope) {
				scope = server.ScopeReadAdministration
			}
			if err := access.RequireAdministratorFor(ctx, tx, user, scope); err != nil {
				return err
			}
		}
		return f(ctx, tx)
	})
}

func (s *Service) export(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source     string `json:"source"`
		Repository string `json:"repository"`
		Part       string `json:"part"`
		// OnlyManaged leaves out what these files did not bring.
		OnlyManaged bool `json:"only_managed"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var found exported
	err := func() error {
		if !validSource.MatchString(in.Source) {
			return server.Invalid("invalid_source", "The source has to be a word of small letters, digits, hyphens, points and underscores, such as analytics.")
		}
		if err := checkRepository(in.Repository); err != nil {
			return server.Invalid("invalid_repository", sentence(err))
		}
		parts, err := partsOf(r.Context(), in.Part, func(string) bool { return false }, false)
		if err != nil {
			return err
		}
		err = s.inTx(r, parts, func(ctx context.Context, tx pgx.Tx) error {
			// It takes several statements to read an item, so nobody changes one meanwhile that is half read.
			state, err := readState(ctx, tx, server.CurrentUser(ctx), in.Source)
			if err != nil {
				return err
			}
			found, err = export(ctx, state, source{Source: in.Source, Repository: in.Repository}, parts, in.OnlyManaged)
			if in.Part == "" && !isPart(parts, Question) {
				found.LeftOut = append(found.LeftOut, "Questions, dashboards, folders and events, because the token has no scope for them.")
			}
			if in.Part == "" && !isPart(parts, Connection) && err == nil {
				var administers bool
				if err := tx.QueryRow(ctx, "SELECT role = 'administrator' FROM plotgres.users WHERE id = $1", state.user.ID).Scan(&administers); err != nil {
					return fmt.Errorf("find the role of a person: %w", err)
				}
				if administers {
					found.LeftOut = append(found.LeftOut, "Connections, groups and people, because the token has no scope for them.")
				}
			}
			return err
		})
		return err
	}()
	if err != nil {
		server.WriteFailure(w, r, s.logger, fmt.Errorf("export files: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, found)
}

func (s *Service) apply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Files []File `json:"files"`
		Part  string `json:"part"`
		// Plan is the fingerprint of the dry run that the person saw. Without one, this is a dry run.
		Plan string `json:"plan"`
		options
	}
	// Whoever waits has sent nothing yet that takes memory.
	select {
	case s.working <- struct{}{}:
		defer func() { <-s.working }()
	case <-r.Context().Done():
		return
	}
	// A body that never ends would keep all others waiting. Test recorders do not support deadlines.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(bodyTime))
	if !server.ReadLargeJSON(w, r, tokensOfFile*MaxFiles+1000, &in) {
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	report, err := func() (*Report, error) {
		if len(in.Files) > MaxFiles {
			return nil, errMany
		}
		files, problems := parseAll(in.Files)
		parts, err := partsOf(r.Context(), in.Part, files.has, in.Plan != "")
		if err != nil {
			return nil, err
		}
		if len(problems) > 0 {
			return &Report{Source: files.source.Source, Changes: []*change{}, Problems: problems}, nil
		}
		return s.work(r, files, in.Files, parts, in.options, in.Plan)
	}()
	if err != nil {
		if refused := new(server.APIError); errors.As(err, &refused) && refused.Code == server.ErrScope().Code {
			server.ChallengeScope(w, server.ScopeWriteFiles, server.ScopeWriteAdministration)
		}
		server.WriteFailure(w, r, s.logger, fmt.Errorf("apply files: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, report)
}

// work does a run. plan is empty for a dry run.
func (s *Service) work(r *http.Request, files *set, given []File, parts []Kind, chosen options, plan string) (*Report, error) {
	prepared := map[string]preparedConnection{}
	if isPart(parts, Connection) {
		// Nobody else learns whether the server has a secret at some place.
		err := s.inTx(r, parts, func(context.Context, pgx.Tx) error { return nil })
		if err == nil {
			prepared, err = s.prepare(r.Context(), files)
		}
		if err != nil {
			return nil, err
		}
	}
	var a *applying
	err := s.inTx(r, parts, func(ctx context.Context, tx pgx.Tx) error {
		// One run after the other. The second one then sees what the first one did.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres files', 0))"); err != nil {
			return fmt.Errorf("wait for other files: %w", err)
		}
		repository := cmp.Or(files.source.Repository, files.source.Source)
		_, err := tx.Exec(ctx, `INSERT INTO plotgres.import_sources (product, instance, address) VALUES ($1, $2, $3)
			ON CONFLICT (product, instance) DO UPDATE SET last_imported_at = now()`, product, files.source.Source, repository)
		if err != nil {
			return fmt.Errorf("remember the source of files: %w", err)
		}
		state, err := readState(ctx, tx, server.CurrentUser(ctx), files.source.Source)
		if err != nil {
			return err
		}
		// People follow this address from everything that the source manages. So whoever changes it has to be allowed to write all of
		// that. Otherwise it waits for a run that may.
		if !slices.ContainsFunc(kinds, func(kind Kind) bool { return state.manages(kind) && requireWriting(ctx, kind) != nil }) {
			if _, err := tx.Exec(ctx, "UPDATE plotgres.import_sources SET address = $2 WHERE id = $1", state.sourceID, repository); err != nil {
				return fmt.Errorf("remember the address of files: %w", err)
			}
		}
		// A deadlock can make this run again, so everything begins anew.
		again, _ := parseAll(given)
		for _, w := range again.of(Connection) {
			if p := prepared[w.key()]; p.Prepared != nil {
				f := w.content.(*connectionFile) //nolint:forcetypeassert // The kind says it.
				f.Name, f.Settings = p.Name(), p.Settings()
			}
		}
		a = &applying{state: state, service: s, writes: plan != "", files: again, parts: parts, options: chosen, prepared: prepared,
			report:  &Report{Source: files.source.Source, Changes: []*change{}, Problems: []problem{}},
			changes: map[*wanted]*change{}, here: map[Kind]map[string]string{}, taken: map[string]*wanted{}, written: map[string]bool{}}
		for _, kind := range kinds {
			a.here[kind] = map[string]string{}
		}
		if err := a.run(ctx); err != nil {
			return err
		}
		a.seal(given)
		switch {
		case plan == "":
			return versions.ErrPreview // Nothing of it stays.
		case a.report.Plan != plan:
			return errChanged
		case a.report.blocked():
			return errNothing
		}
		a.report.Applied = true
		return nil
	})
	if errors.Is(err, versions.ErrPreview) || errors.Is(err, errNothing) {
		return a.report, nil
	}
	if err != nil {
		return nil, err
	}
	s.connections.Forget(a.changedConnections...)
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, "files applied", append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("source", files.source.Source))...)
	return a.report, nil
}

// managed says from which files an item comes, for whoever may change it. Everybody else, and an item without files, gets
// nothing: the one looks like the other.
func (s *Service) managed(w http.ResponseWriter, r *http.Request) {
	type place struct {
		Source string `json:"source"`
		// Repository is empty if the files do not say it.
		Repository string `json:"repository"`
		Path       string `json:"path"`
	}
	var answer struct {
		Managed *place `json:"managed"`
	}
	ctx, kind := r.Context(), Kind(r.PathValue("kind"))
	id, err := access.PathID(r, "id")
	if err == nil && !slices.Contains(kinds, kind) {
		err = access.ErrNotFound
	}
	if err == nil {
		err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
			user := server.CurrentUser(ctx)
			if kind.administers() && user.Role != server.RoleAdministrator {
				return access.ErrNotFound
			}
			if kind == Question || kind == Dashboard || kind == Event {
				at, err := (&state{tx: tx, user: user}).look(ctx, kind, id)
				if err != nil {
					return err
				}
				switch at {
				case absent, archived:
					return access.ErrNotFound
				case closed: // Only somebody who can change it needs to know.
					return access.View.Check(access.SQL)
				case there, personal, sent:
				}
			}
			rows, _ := tx.Query(ctx, `SELECT s.instance, CASE WHEN s.address <> s.instance THEN s.address ELSE '' END, coalesce(i.path, '')
				FROM plotgres.imported_items i JOIN plotgres.import_sources s ON s.id = i.source_id
				WHERE s.product = $1 AND i.present AND i.`+column(kind)+` = $2`, product, id)
			found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[place])
			if err != nil {
				return fmt.Errorf("find the file of an item: %w", err)
			}
			if len(found) > 0 {
				answer.Managed = &found[0]
			}
			return nil
		})
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}
