// Package importing brings questions and dashboards from other products to Plotgres. ADR 41 has the reasons.
//
// A reader for each product asks its API and makes a neutral description, see found. The rest does not know the product: it
// compares that with what is here and makes a plan, which is shown or carried out.
package importing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/versions"
)

// Service imports from other products.
type Service struct {
	db          *pgxpool.Pool
	logger      *slog.Logger
	recheck     access.Recheck
	dial        dialFunc
	connections *connections.Service
	questions   *questions.Service
	dashboards  *dashboards.Service
	// reading has room for one, because the answers of another product can take much memory.
	reading chan struct{}
}

// New returns a Service. dial applies the rules for outbound connections.
func New(db *pgxpool.Pool, logger *slog.Logger, recheck access.Recheck, dial dialFunc, c *connections.Service, q *questions.Service, d *dashboards.Service) *Service {
	return &Service{db, logger, recheck, dial, c, q, d, make(chan struct{}, 1)}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/imports/sources", Access: server.Administrator, Handler: http.HandlerFunc(s.listSources)},
		{Method: http.MethodPost, Path: "/api/imports/preview", Access: server.Administrator, Handler: s.answer(s.preview)},
		{Method: http.MethodPost, Path: "/api/imports", Access: server.Administrator, Handler: s.answer(s.run)},
	}
}

// input is a request for a dry run or an import.
type input struct {
	Product Product `json:"product"`
	Address string  `json:"address"`
	// Key is used for this request, and never stored.
	Key string `json:"key"`
	choices
	// Plan is the fingerprint of the dry run that the person saw. A dry run ignores it.
	Plan string `json:"plan"`
}

var (
	errKey     = server.Invalid("invalid_key", "Enter the key of an administrator of the other product.")
	errProduct = server.Invalid("invalid_product", "Choose Metabase or Redash.")
	errBusy    = &server.APIError{Status: http.StatusConflict, Code: "import_busy", Message: "Another import is in progress. Try again when it is done."}
	errChanged = &server.APIError{Status: http.StatusConflict, Code: "import_changed",
		Message: "Something has changed since you looked, there or in Plotgres. Look again at what the import would do."}
)

// source is an installation from which something was imported.
type sourceBody struct {
	ID             string    `json:"id"`
	Product        Product   `json:"product"`
	Address        string    `json:"address"`
	LastImportedAt time.Time `json:"last_imported_at"`
}

func (s *Service) listSources(w http.ResponseWriter, r *http.Request) {
	rows, _ := s.db.Query(r.Context(), "SELECT id::text, product, address, last_imported_at FROM plotgres.import_sources WHERE product IN ('metabase', 'redash') ORDER BY last_imported_at DESC, id")
	sources, err := pgx.CollectRows(rows, pgx.RowToStructByPos[sourceBody])
	if err != nil {
		server.WriteFailure(w, r, s.logger, fmt.Errorf("list the sources of imports: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Sources []sourceBody `json:"sources"`
	}{append([]sourceBody{}, sources...)})
}

// answer reads a request and everything in the other product, and answers with what f makes of it.
func (s *Service) answer(f func(r *http.Request, in input, found *found) (*plan, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in input
		if !server.ReadJSON(w, r, &in) {
			return
		}
		p, err := func() (*plan, error) {
			found, err := s.read(r, &in)
			if err != nil {
				return nil, err
			}
			return f(r, in, found)
		}()
		if err != nil {
			server.WriteFailure(w, r, s.logger, fmt.Errorf("import: %w", err))
			return
		}
		server.WriteJSON(w, http.StatusOK, p.Report)
	})
}

// asAdministrator runs f in a transaction, unless the person lost the role or the session after the request was accepted.
func (s *Service) asAdministrator(r *http.Request, f func(ctx context.Context, tx pgx.Tx) error) error {
	return store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		if err := access.RequireAdministrator(ctx, tx, server.CurrentUser(ctx)); err != nil {
			return err
		}
		return f(ctx, tx)
	})
}

// read asks the other product. Nothing there is opened before the person was checked again.
func (s *Service) read(r *http.Request, in *input) (*found, error) {
	if in.Product != Metabase && in.Product != Redash {
		return nil, errProduct
	}
	address, place, err := parseAddress(in.Address)
	if err != nil {
		return nil, err
	}
	in.Address = address
	if in.FolderID == "" {
		in.FolderID = library.Personal // Nothing is shared by accident.
	}
	in.Key = strings.TrimSpace(in.Key)
	if in.Key == "" || len(in.Key) > 1000 || strings.ContainsFunc(in.Key, func(c rune) bool { return c <= ' ' || c > '~' }) {
		return nil, errKey
	}
	if err := s.asAdministrator(r, func(context.Context, pgx.Tx) error { return nil }); err != nil {
		return nil, err
	}
	select {
	case s.reading <- struct{}{}:
		defer func() { <-s.reading }()
	default:
		return nil, errBusy
	}
	if err := s.connections.AllowPlace(r.Context(), place); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
	defer cancel()
	from := newSource(in.Product, address, config.NewSecret([]byte(in.Key)), s.dial)
	defer from.close()
	f, err := from.readAll(ctx)
	if err != nil {
		return nil, err
	}
	if f.Instance == "" {
		f.Instance = address
	}
	return f, s.checkConnections(r.Context(), f)
}

// checkConnections looks whether the connections could be created as they are. It asks the metadata database, so it comes
// before any transaction: that must not need a second connection.
func (s *Service) checkConnections(ctx context.Context, f *found) error {
	for _, c := range f.Connections {
		c.draft = connections.Draft{Name: cut(oneLine(c.Name), 100), Host: c.Host, Port: c.Port, Database: c.Database, Username: c.Username, TLSMode: pgdial.TLSMode(c.TLSMode), TimeZone: c.TimeZone}
		if slices.Contains([]string{"monday", "saturday", "sunday"}, c.FirstWeekday) {
			c.draft.FirstWeekday = c.FirstWeekday
		}
		problem := new(server.APIError)
		err := s.connections.CheckDraft(ctx, c.draft)
		if errors.As(err, &problem) && problem.Code == "invalid_time_zone" {
			c.draft.TimeZone = ""
			c.Notes = append(c.Notes, note{"PostgreSQL does not know its time zone, so it is UTC here.", "Choose the time zone in the connection."})
			err = s.connections.CheckDraft(ctx, c.draft)
		}
		switch {
		case err == nil:
		case errors.As(err, &problem):
			c.problem = problem.Message
		default:
			return err
		}
	}
	return nil
}

func readFrom(ctx context.Context, product Product, ask asker) (*found, error) {
	read := readMetabase
	if product == Redash {
		read = readRedash
	}
	f, err := read(ctx, ask)
	if err != nil {
		return nil, err
	}
	f.workOutBoxes()
	return f, nil
}

// isTested is whether the tests of Plotgres ran with a version like this one. Others often work too.
func isTested(product Product, version string) bool {
	major, err := strconv.Atoi(strings.SplitN(strings.TrimPrefix(version, "0."), ".", 2)[0])
	if err != nil {
		return false
	}
	if product == Redash {
		return slices.Contains([]int{10, 25, 26}, major)
	}
	return major >= 58 && major <= 66
}

var errOtherSource = &server.APIError{Status: http.StatusConflict, Code: "other_installation",
	Message: "This is another installation than the one that you chose. Choose the right one, or another one."}

// findSource returns the identifier of the source that a request is about, or nothing for a new one. An earlier source with
// a new address must not be one that is known to be another installation: their questions have the same numbers.
func findSource(ctx context.Context, tx pgx.Tx, in input, instance string) (string, error) {
	rows, _ := tx.Query(ctx, "SELECT id::text, instance, address FROM plotgres.import_sources WHERE product = $1", in.Product)
	type source struct{ ID, Instance, Address string }
	sources, err := pgx.CollectRows(rows, pgx.RowToStructByPos[source])
	if err != nil {
		return "", fmt.Errorf("find the source of an import: %w", err)
	}
	found := ""
	for _, s := range sources {
		if s.Instance == instance {
			found = s.ID
		}
	}
	if in.SameAs == "" || found != "" && strings.EqualFold(in.SameAs, found) {
		return found, nil
	}
	i := slices.IndexFunc(sources, func(s source) bool { return strings.EqualFold(s.ID, in.SameAs) })
	switch {
	case i < 0:
		return "", access.ErrNotFound
	case found != "", instance != in.Address && sources[i].Instance != sources[i].Address: // Both have names of their own.
		return "", errOtherSource
	}
	return sources[i].ID, nil
}

func (s *Service) preview(r *http.Request, in input, f *found) (p *plan, err error) {
	err = s.asAdministrator(r, func(ctx context.Context, tx pgx.Tx) error {
		sourceID, err := findSource(ctx, tx, in, f.Instance)
		if err != nil {
			return err
		}
		if p, err = decide(ctx, tx, f, in.Address, sourceID, in.choices); err != nil {
			return err
		}
		if err := s.tryOut(ctx, tx, p, sourceID); err != nil {
			return err
		}
		p.seal()
		return versions.ErrPreview // Nothing of it stays.
	})
	if errors.Is(err, versions.ErrPreview) {
		err = nil
	}
	return p, err
}

func (s *Service) run(r *http.Request, in input, f *found) (p *plan, err error) {
	err = s.asAdministrator(r, func(ctx context.Context, tx pgx.Tx) error {
		sourceID, err := findSource(ctx, tx, in, f.Instance)
		if err != nil {
			return err
		}
		if sourceID == "" {
			// If somebody else imports the same for the first time, this waits for them.
			err = tx.QueryRow(ctx, `INSERT INTO plotgres.import_sources (product, instance, address) VALUES ($1, $2, $3)
				ON CONFLICT (product, instance) DO UPDATE SET address = excluded.address RETURNING id::text`, in.Product, f.Instance, in.Address).Scan(&sourceID)
		} else {
			_, err = tx.Exec(ctx, "UPDATE plotgres.import_sources SET instance = $2, address = $3, last_imported_at = now() WHERE id = $1", sourceID, f.Instance, in.Address)
		}
		if err != nil {
			return fmt.Errorf("remember the source of an import: %w", err)
		}
		if p, err = decide(ctx, tx, f, in.Address, sourceID, in.choices); err != nil {
			return err
		}
		if seen, _, _ := strings.Cut(in.Plan, "."); p.Plan != seen {
			return errChanged // Before all of the work.
		}
		if err := s.carryOut(ctx, tx, p, sourceID, nil); err != nil {
			return err
		}
		// Somebody can have made a public link since the person looked, for example.
		if p.seal(); p.Plan != in.Plan {
			return errChanged
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, "import finished", append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("product", string(in.Product)))...)
	return p, nil
}
