// Package summary serves GET /v1/calls/{id}/summary (#39): the evidence-backed
// post-call summary, owner-gated and available only once the call is terminal.
package summary

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/auth"
	gen "github.com/andrewkilp/CSC4330_Project6/packages/go/conversation/summary"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

// Store reads one consistent call snapshot. *repository.Repository implements it.
type Store interface {
	Snapshot(ctx context.Context, owner, callID string) (repository.Snapshot, error)
}

type Config struct {
	Store        Store
	RequireOwner func(http.Handler) http.Handler
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func Register(mux *http.ServeMux, cfg Config) error {
	if cfg.RequireOwner == nil {
		return errors.New("call summaries require session middleware")
	}
	mux.Handle("GET /v1/calls/{id}/summary", cfg.RequireOwner(http.HandlerFunc(cfg.get)))
	return nil
}

func writeError(w http.ResponseWriter, status int, code, message, field string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	body := map[string]string{"code": code, "message": message}
	if field != "" {
		body["field"] = field
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"error": body})
}

func (cfg Config) get(w http.ResponseWriter, r *http.Request) {
	owner, ok := auth.OwnerID(r.Context())
	if !ok {
		writeError(w, 401, "unauthenticated", "A valid session is required.", "")
		return
	}
	id := strings.ToLower(r.PathValue("id"))
	if !uuidPattern.MatchString(id) {
		writeError(w, 404, "not_found", "Call not found.", "")
		return
	}
	if cfg.Store == nil {
		writeError(w, 503, "provider_unavailable", "Call storage is unavailable.", "")
		return
	}
	snap, err := cfg.Store.Snapshot(r.Context(), owner, id)
	switch {
	case err == nil:
	case errors.Is(err, repository.ErrNotFound), errors.Is(err, repository.ErrInvalid):
		writeError(w, 404, "not_found", "Call not found.", "")
		return
	default:
		writeError(w, 503, "provider_unavailable", "The summary could not be loaded. Try again.", "")
		return
	}
	s, err := gen.Generate(snap.Call, snap.Turns)
	if errors.Is(err, gen.ErrNotFinished) {
		writeError(w, 409, "conflict", "The summary is available after the call ends.", "status")
		return
	}
	if err != nil {
		writeError(w, 500, "internal", "The summary could not be prepared.", "")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(s)
}
