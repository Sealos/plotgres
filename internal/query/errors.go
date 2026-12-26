package query

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/pgdial"
)

var (
	// ErrCanceled means that the execution was cancelled on request, or because
	// the caller's context ended.
	ErrCanceled = errors.New("the query was cancelled")
	// ErrCanceledOwn is an ErrCanceled by whoever ran it, see CancelOwn.
	ErrCanceledOwn = fmt.Errorf("%w by its principal", ErrCanceled)
	// ErrTimedOut means that the execution reached its statement timeout. A
	// *SQLError can match it too.
	ErrTimedOut = errors.New("the query took longer than the connection allows")
	// ErrCopy means that the statement is COPY, whose output is not a result. It was not
	// sent to the server.
	ErrCopy = errors.New("COPY is not supported; use a SELECT statement")
	// ErrClosed means that the manager is shutting down.
	ErrClosed = errors.New("the server is shutting down")
	// ErrNoIdentity means that the connection exposes the user's identity to
	// row-level security, but the request has none.
	ErrNoIdentity = errors.New("this connection can only be used by a signed-in user")
	// ErrTimeZone means that the data server does not know the time zone of the
	// connection.
	ErrTimeZone = errors.New("the data server does not know this time zone; choose one from its pg_timezone_names view")
)

// maxErrorText is the most bytes of each text of an error that are kept. An error
// can quote a value of many megabytes.
const maxErrorText = 10_000

// errDeadline ends an execution whose server did not enforce the timeout.
var errDeadline = errors.New("client-side deadline")

// SQLError is an error that PostgreSQL reported about the statement.
type SQLError struct {
	SQLState string
	Message  string
	Detail   string
	Hint     string
	// Position counts characters of the SQL from 1. It is 0 if unknown.
	Position int
	// BeforeStart is true if PostgreSQL refused the statement without running any
	// of it, so there was no result either.
	BeforeStart bool
	// Foreign is there if another database failed, which a foreign table leads to. Detail
	// can then have its address and the user there, which only administrators may know.
	Foreign ForeignFailure

	// NotFilled is true if the statement reads a materialized view that was never
	// refreshed. The SQLSTATE of that has other meanings too.
	NotFilled bool
	// InPlaces is true if PostGIS failed in a statement with places that were converted, see Request.ConvertPlaces.
	// The conversion can be the reason, or the statement itself.
	InPlaces bool

	timedOut bool
}

func (e *SQLError) Error() string { return fmt.Sprintf("%s (SQLSTATE %s)", e.Message, e.SQLState) }

// Is makes an error caused by the statement timeout match ErrTimedOut.
func (e *SQLError) Is(target error) bool { return target == ErrTimedOut && e.timedOut }

// BusyError means that no slot became free in time.
type BusyError struct{ Limit Limit }

func (e *BusyError) Error() string {
	switch e.Limit {
	case LimitConnection:
		return "this connection is running as many queries as it allows; try again shortly"
	case LimitPrincipalConnection:
		return "you are running as many queries on this connection as one person may; try again shortly"
	case LimitPrincipal:
		return "you are running too many queries at once; try again shortly"
	case LimitDashboard:
		return "you are running as many queries of this dashboard as one person may; try again shortly"
	case LimitBackground:
		return "too much background work is running already; try again shortly"
	case LimitVisitors:
		return "too many people are looking at public links; try again shortly"
	case LimitWaiting:
		return "too many of your queries are waiting already; try again shortly"
	case LimitTotal:
	}
	return "Plotgres is running too many queries at once; try again shortly"
}

// ConsumerError means that the consumer did not accept the result.
type ConsumerError struct{ err error }

func (e *ConsumerError) Error() string { return "deliver the result: " + e.err.Error() }

// Unwrap returns the error of the consumer.
func (e *ConsumerError) Unwrap() error { return e.err }

// shorten cuts a long text between two characters.
func shorten(text string) string {
	if len(text) <= maxErrorText {
		return text
	}
	end := maxErrorText
	for end > maxErrorText-utf8.UTFMax && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + "…" // A copy, so the whole text can be freed.
}

const (
	queryCanceled          = "57014"
	notInPrerequisiteState = "55000"
)

// classify turns any failure of an execution into one of the errors above or a
// *pgdial.Error. ctx is the context of the execution.
func classify(ctx context.Context, err error) error {
	// A failure to connect can contain an error of the server too, but it is not
	// about the statement.
	var known *pgdial.Error
	connecting := errors.As(err, &known)
	var server *pgconn.PgError
	isServer := !connecting && errors.As(err, &server) && !pgdial.Fatal(server)
	if isServer && server.Code != queryCanceled {
		return &SQLError{
			SQLState: server.Code,
			Message:  shorten(server.Message),
			Detail:   shorten(server.Detail),
			Hint:     shorten(server.Hint),
			Position: int(server.Position),
			Foreign:  foreignFailure(server),
			// The name of the function in PostgreSQL, because the message is translated.
			NotFilled: server.Code == notInPrerequisiteState && server.Routine == "ExecOpenScanRelation",
		}
	}
	if ctx.Err() != nil {
		switch cause := context.Cause(ctx); {
		case errors.Is(cause, errDeadline), errors.Is(cause, context.DeadlineExceeded):
			return ErrTimedOut
		case errors.Is(cause, ErrClosed):
			return ErrClosed
		case errors.Is(cause, ErrCanceledOwn):
			return ErrCanceledOwn
		default:
			return ErrCanceled
		}
	}
	if isServer {
		foreign := foreignFailure(server)
		return &SQLError{SQLState: server.Code, Message: shorten(server.Message), Detail: shorten(server.Detail), Hint: shorten(server.Hint),
			Foreign: foreign, timedOut: foreign == ForeignTimedOut}
	}
	if connecting {
		return known
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return pgdial.NewError(pgdial.TimedOut, err)
	}
	return pgdial.NewError(pgdial.Lost, err)
}
