// Package history serves GET /v1/calls (#33): the session owner's calls, newest first,
// in pages of 1..100 (default 20) with an opaque, bounded cursor. It also serves
// DELETE /v1/calls/{id} and the time-based text Retention sweep (#38); see
// docs/retention.md.
//
// The cursor is the keyset position (created_at, id) of the last call on the previous
// page, so paging is stable while new calls are created. It carries no owner identity:
// a cursor from another session only selects a position within the caller's own calls.
package history

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/auth"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

// Store lists and erases one owner's calls. *repository.Repository implements it.
type Store interface {
	ListCalls(ctx context.Context, owner string, after *repository.HistoryCursor, limit int) ([]repository.Call, bool, error)
	DeleteCall(ctx context.Context, owner, callID string) error
}

type Config struct {
	Store        Store
	RequireOwner func(http.Handler) http.Handler
}

// Page is the response body.
type Page struct {
	Calls      []repository.Call `json:"calls"`
	NextCursor *string           `json:"next_cursor"`
}

const (
	defaultLimit = 20
	maxLimit     = 100
	maxCursor    = 200
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func Register(mux *http.ServeMux, cfg Config) error {
	if cfg.RequireOwner == nil {
		return errors.New("call history requires session middleware")
	}
	mux.Handle("GET /v1/calls", cfg.RequireOwner(http.HandlerFunc(cfg.list)))
	mux.Handle("DELETE /v1/calls/{id}", cfg.RequireOwner(http.HandlerFunc(cfg.remove)))
	return nil
}

type cursorBody struct {
	CreatedAt string `json:"t"`
	ID        string `json:"i"`
}

// EncodeCursor returns the opaque cursor for the position after c.
func EncodeCursor(c repository.Call) string {
	b, _ := json.Marshal(cursorBody{CreatedAt: c.CreatedAt.UTC().Format(time.RFC3339Nano), ID: c.ID})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (*repository.HistoryCursor, bool) {
	if len(s) > maxCursor {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, false
	}
	var body cursorBody
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || !uuidPattern.MatchString(body.ID) {
		return nil, false
	}
	at, err := time.Parse(time.RFC3339Nano, body.CreatedAt)
	if err != nil {
		return nil, false
	}
	return &repository.HistoryCursor{CreatedAt: at, ID: body.ID}, true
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

func (cfg Config) list(w http.ResponseWriter, r *http.Request) {
	owner, ok := auth.OwnerID(r.Context())
	if !ok {
		writeError(w, 401, "unauthenticated", "A valid session is required.", "")
		return
	}
	q := r.URL.Query()
	for key := range q {
		if key != "cursor" && key != "limit" {
			writeError(w, 400, "invalid_argument", "Only cursor and limit are accepted.", key)
			return
		}
	}
	limit := defaultLimit
	if values, ok := q["limit"]; ok {
		n, err := strconv.Atoi(values[0])
		if len(values) != 1 || err != nil || n < 1 || n > maxLimit {
			writeError(w, 400, "invalid_argument", "limit must be a whole number from 1 to 100.", "limit")
			return
		}
		limit = n
	}
	var after *repository.HistoryCursor
	if values, ok := q["cursor"]; ok {
		c, valid := decodeCursor(values[0])
		if len(values) != 1 || !valid {
			writeError(w, 400, "invalid_argument", "This page link is no longer valid. Reload your calls.", "cursor")
			return
		}
		after = c
	}
	if cfg.Store == nil {
		writeError(w, 503, "provider_unavailable", "Call storage is unavailable.", "")
		return
	}
	calls, more, err := cfg.Store.ListCalls(r.Context(), owner, after, limit)
	switch {
	case err == nil:
	case errors.Is(err, repository.ErrInvalid):
		writeError(w, 400, "invalid_argument", "This page link is no longer valid. Reload your calls.", "cursor")
		return
	default:
		writeError(w, 503, "provider_unavailable", "Your calls could not be loaded. Try again.", "")
		return
	}
	page := Page{Calls: calls}
	if page.Calls == nil {
		page.Calls = []repository.Call{}
	}
	if more && len(calls) > 0 {
		next := EncodeCursor(calls[len(calls)-1])
		page.NextCursor = &next
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(page)
}

// remove erases one of the owner's ended calls with all of its text and events. A
// call that belongs to someone else looks the same as a missing one, and a call that
// has not ended is a conflict, so no live call ever loses its transcript.
func (cfg Config) remove(w http.ResponseWriter, r *http.Request) {
	owner, ok := auth.OwnerID(r.Context())
	if !ok {
		writeError(w, 401, "unauthenticated", "A valid session is required.", "")
		return
	}
	if field, ok := emptyBody(w, r); !ok {
		writeError(w, 400, "invalid_argument", "Expected an empty JSON object.", field)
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
	switch err := cfg.Store.DeleteCall(r.Context(), owner, id); {
	case err == nil:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, repository.ErrNotFound), errors.Is(err, repository.ErrInvalid):
		writeError(w, 404, "not_found", "Call not found.", "")
	case errors.Is(err, repository.ErrConflict):
		writeError(w, 409, "conflict", "End the call before deleting it.", "status")
	default:
		writeError(w, 503, "provider_unavailable", "This call could not be deleted. Try again.", "")
	}
}

// emptyBody accepts no body or exactly {} of at most 16 KiB. For any other object it
// names the first unexpected field.
func emptyBody(w http.ResponseWriter, r *http.Request) (field string, ok bool) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
	var body map[string]json.RawMessage
	err := dec.Decode(&body)
	if err == io.EOF {
		return "", true
	}
	if err != nil || body == nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		return "", false
	}
	if len(body) > 0 {
		return slices.Sorted(maps.Keys(body))[0], false
	}
	return "", true
}
