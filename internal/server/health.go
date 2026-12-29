package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

const (
	healthPath    = "/healthz"
	healthPattern = "GET " + healthPath
	readyPath     = "/readyz"
	readyPattern  = "GET " + readyPath

	readinessTimeout = 2 * time.Second
)

type statusBody struct {
	Status string `json:"status"`
}

func health(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, statusBody{"ok"})
}

func ready(check func(context.Context) error, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()
		if err := check(ctx); err != nil {
			logger.WarnContext(ctx, "not ready", "request_id", RequestID(ctx), "error", err)
			WriteError(w, r, http.StatusServiceUnavailable, "database_unavailable", "The metadata database cannot be reached.")
			return
		}
		WriteJSON(w, http.StatusOK, statusBody{"ready"})
	}
}
