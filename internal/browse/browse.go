// Package browse gives people the questions and dashboards of the library page by page. It joins the package library,
// which knows what belongs into a list, with those that know the items.
package browse

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	usualPage = 100
	// maxNamed is how many items a request can name, for what a browser has open or opened last.
	maxNamed = 200
)

// Service answers the lists of the library.
type Service struct {
	db      *pgxpool.Pool
	logger  *slog.Logger
	library *library.Service
}

// New returns a Service.
func New(db *pgxpool.Pool, logger *slog.Logger, library *library.Service) *Service {
	return &Service{db, logger, library}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/library/items", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.items)},
		{Method: http.MethodGet, Path: "/api/library/facets", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.facets)},
	}
}

// page has questions and dashboards in one order. A question has a visualization_type.
type page struct {
	Items []any `json:"items"`
	// NextAfter is nil on the last page.
	NextAfter *string `json:"next_after"`
}

func (s *Service) items(w http.ResponseWriter, r *http.Request) {
	found, err := s.page(r)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteUnlessKnown(w, r, found)
}

func (s *Service) page(r *http.Request) (page, error) {
	filter, order, limit, err := parse(r)
	if err != nil {
		return page{}, err
	}
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	body := page{Items: []any{}}
	// In a snapshot, so that everything that was selected is also found, with the access of the same moment.
	err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
		levels, err := access.All(ctx, tx, user)
		if err != nil {
			return err
		}
		selected, next, err := s.library.Select(ctx, tx, user, levels, filter, order, r.URL.Query().Get("after"), limit)
		if err != nil {
			return err
		}
		if next != "" {
			body.NextAfter = &next
		}
		ids, found := map[library.Kind][]string{}, map[library.Reference]any{}
		for _, reference := range selected {
			ids[reference.Kind] = append(ids[reference.Kind], reference.ID)
		}
		if only := ids[library.Question]; len(only) > 0 {
			listed, err := questions.ListOnly(ctx, tx, user, levels, only)
			if err != nil {
				return err
			}
			for _, q := range listed {
				found[library.Reference{Kind: library.Question, ID: q.ID}] = q
			}
		}
		if only := ids[library.Dashboard]; len(only) > 0 {
			listed, err := dashboards.ListOnly(ctx, tx, user, only)
			if err != nil {
				return err
			}
			for _, d := range listed {
				found[library.Reference{Kind: library.Dashboard, ID: d.ID}] = d
			}
		}
		for _, reference := range selected {
			if item, ok := found[reference]; ok {
				body.Items = append(body.Items, item)
			}
		}
		return nil
	})
	return body, err
}

func parse(r *http.Request) (filter library.Filter, order library.Order, limit int, err error) {
	query := r.URL.Query()
	filter = library.Filter{
		Folder: query.Get("folder"), Inside: query.Get("inside") == "true",
		Author: query.Get("author"), Connection: query.Get("connection"), Type: query.Get("type"), Tags: query["tag"],
		Own: query.Get("own") == "true", Favourite: query.Get("favourite") == "true", Search: query.Get("q"),
	}
	if filter.Kind, err = kindIn(r); err != nil {
		return filter, "", 0, err
	}
	switch kind := questions.Kind(query.Get("question_kind")); kind {
	case "", questions.KindSQL, questions.KindBuilder:
		filter.QuestionKind = string(kind)
	default:
		return filter, "", 0, server.Invalid("invalid_question_kind", "The question_kind must be sql or builder.")
	}
	switch order = library.Order(query.Get("order")); order {
	case "":
		order = library.ByName
	case library.ByName, library.ByFolder, library.ByFit:
	default:
		return filter, "", 0, server.Invalid("invalid_order", "The order must be name, folder or fit.")
	}
	if named, ok := query["item"]; ok {
		if len(named) > maxNamed {
			return filter, "", 0, server.Invalid("invalid_item", "There can be at most 200 items.")
		}
		filter.Only = []library.Reference{}
		for _, name := range named {
			kind, id, _ := strings.Cut(name, "/")
			id, err := access.ParseID(id)
			if err != nil || library.Kind(kind) != library.Question && library.Kind(kind) != library.Dashboard {
				return filter, "", 0, server.Invalid("invalid_item", "An item must be question/ or dashboard/ with an identifier.")
			}
			filter.Only = append(filter.Only, library.Reference{Kind: library.Kind(kind), ID: id})
		}
	}
	limit = usualPage
	if given := query.Get("limit"); given != "" {
		if limit, err = strconv.Atoi(given); err != nil || limit < 1 || limit > library.FirstPage {
			return filter, "", 0, server.Invalid("invalid_limit", "The limit must be a whole number from 1 to 200.")
		}
	}
	return filter, order, limit, nil
}

func kindIn(r *http.Request) (library.Kind, error) {
	switch kind := library.Kind(r.URL.Query().Get("kind")); kind {
	case "", library.Question, library.Dashboard:
		return kind, nil
	default:
		return "", server.Invalid("invalid_kind", "The kind must be question or dashboard.")
	}
}

func (s *Service) facets(w http.ResponseWriter, r *http.Request) {
	kind, err := kindIn(r)
	var found library.Facets
	if err == nil {
		found, err = s.library.Facets(r.Context(), server.CurrentUser(r.Context()), kind)
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteUnlessKnown(w, r, found)
}
