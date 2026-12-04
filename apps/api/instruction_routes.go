package main

// POST /v1/calls/{id}/instructions: a minimal private-instruction route (placeholder
// for #28). One locked transaction records the instruction as pending at the call's
// current revision, cancels any suggestion that has not been approved, increments the
// context revision and marks the instruction applied at the new revision. The
// instruction is never spoken; it only changes what the assistant suggests next.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/auth"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

var instructionUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type instructionRequest struct {
	Text             string `json:"text"`
	ExpectedRevision *int64 `json:"expected_revision"`
	IdempotencyKey   string `json:"idempotency_key"`
}

func registerInstructions(mux *http.ServeMux, store updateStore, requireOwner func(http.Handler) http.Handler, publish func(...repository.Event)) {
	mux.Handle("POST /v1/calls/{id}/instructions", requireOwner(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fail := func(status int, code, message, field string) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(status)
			body := map[string]string{"code": code, "message": message}
			if field != "" {
				body["field"] = field
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"error": body})
		}
		owner, ok := auth.OwnerID(r.Context())
		if !ok {
			fail(401, "unauthenticated", "A valid session is required.", "")
			return
		}
		callID := r.PathValue("id")
		if !instructionUUID.MatchString(callID) {
			fail(400, "invalid_argument", "Call id must be a UUID.", "id")
			return
		}
		var req instructionRequest
		dec := json.NewDecoder(io.LimitReader(r.Body, 16*1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil {
			fail(400, "invalid_argument", "Expected {text, expected_revision, idempotency_key}.", "")
			return
		}
		units := len(utf16.Encode([]rune(req.Text)))
		switch {
		case strings.TrimSpace(req.Text) == "" || units > 1000:
			fail(400, "invalid_argument", "Instructions must be 1 to 1000 characters.", "text")
			return
		case req.ExpectedRevision == nil || *req.ExpectedRevision < 0:
			fail(400, "invalid_argument", "expected_revision is required.", "expected_revision")
			return
		case !instructionUUID.MatchString(strings.ToLower(req.IdempotencyKey)):
			fail(400, "invalid_argument", "idempotency_key must be a UUID.", "idempotency_key")
			return
		}
		var events []repository.Event
		var stale, badState bool
		raw, err := store.Update(r.Context(), owner, callID, "instruction", strings.ToLower(req.IdempotencyKey), req, func(t *repository.Tx) (any, error) {
			call := t.Call()
			if call.Status != "connected" && call.Status != "paused" {
				badState = true
				return nil, repository.ErrConflict
			}
			if call.ContextRevision != *req.ExpectedRevision {
				stale = true
				return nil, repository.ErrConflict
			}
			in := repository.Instruction{ID: repository.NewID(), CallID: callID, Text: req.Text, ContextRevision: call.ContextRevision, Status: "pending"}
			if err := t.PutInstruction(in); err != nil {
				return nil, err
			}
			e, err := t.AppendEvent("instruction.updated", in)
			if err != nil {
				return nil, err
			}
			events = append(events, e)
			responses, err := t.Responses()
			if err != nil {
				return nil, err
			}
			for _, resp := range responses {
				if resp.Status != "generating" && resp.Status != "suggested" {
					continue
				}
				resp.Status = "cancelled"
				if err := t.PutResponse(resp); err != nil {
					return nil, err
				}
				if e, err = t.AppendEvent("response.updated", resp); err != nil {
					return nil, err
				}
				events = append(events, e)
			}
			if err := t.SetCall(call.ContextRevision, call.Status, call.ContextRevision+1); err != nil {
				return nil, err
			}
			in.ContextRevision, in.Status = call.ContextRevision+1, "applied"
			if err := t.PutInstruction(in); err != nil {
				return nil, err
			}
			if e, err = t.AppendEvent("instruction.updated", in); err != nil {
				return nil, err
			}
			events = append(events, e)
			// Snapshot readers take created_at from the stored row.
			stored, err := t.Instruction(in.ID)
			if err != nil {
				return nil, err
			}
			stored.CreatedAt = stored.CreatedAt.UTC()
			return stored, nil
		})
		switch {
		case err == nil:
		case stale:
			fail(409, "conflict", "The call changed since this instruction was written. Review the latest suggestion and send it again.", "expected_revision")
			return
		case badState:
			fail(409, "conflict", "Instructions can only be sent while the call is connected or paused.", "status")
			return
		case errors.Is(err, repository.ErrNotFound):
			fail(404, "not_found", "Call not found.", "")
			return
		case errors.Is(err, repository.ErrConflict):
			fail(409, "conflict", "This idempotency key was already used for a different request.", "idempotency_key")
			return
		default:
			fail(503, "provider_unavailable", "The instruction could not be saved. Try again.", "")
			return
		}
		if len(events) > 0 {
			publish(events...)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(201)
		_, _ = w.Write(raw)
	})))
}
