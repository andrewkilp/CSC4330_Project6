package repository

import (
	"errors"
	"testing"
	"time"
)

// Retention (#38) erases only terminal calls older than the cutoff, oldest first, in
// bounded batches, and takes every child row with them. Drafts and live calls stay.
func TestIntegrationExpireEndedErasesOnlyOldTerminalCalls(t *testing.T) {
	r, ctx := database(t)
	alice, bob := NewID(), NewID()
	finish := func(owner string, status string) Call {
		t.Helper()
		c := create(t, r, ctx, owner)
		update(t, r, ctx, owner, c.ID, func(tx *Tx) (any, error) {
			ended := int64(900)
			turn := Turn{ID: NewID(), CallID: c.ID, Speaker: "business", Text: "Fictional table for two at seven", IsFinal: true, EndedAtMS: &ended}
			if err := tx.PutTurn(turn); err != nil {
				return nil, err
			}
			if _, err := tx.AppendEvent("turn.updated", turn); err != nil {
				return nil, err
			}
			return map[string]any{}, tx.SetCall(c.ContextRevision, status, c.ContextRevision)
		})
		return c
	}
	// The draft and live call change first, so only the status filter protects them.
	draft := create(t, r, ctx, alice)
	live := finish(alice, "connected")
	oldest := finish(alice, "ended")
	failed := finish(alice, "failed")
	cancelled := finish(bob, "cancelled")

	var first, newest time.Time
	if err := r.pool.QueryRow(ctx, `SELECT min(updated_at), max(updated_at) FROM calls`).Scan(&first, &newest); err != nil {
		t.Fatal(err)
	}
	if n, err := r.ExpireEnded(ctx, first, 100); err != nil || n != 0 {
		t.Fatalf("nothing is older than the oldest change: n=%d err=%v", n, err)
	}
	after := newest.Add(time.Microsecond)
	if n, err := r.ExpireEnded(ctx, after, 1); err != nil || n != 1 {
		t.Fatalf("one batch of one: n=%d err=%v", n, err)
	}
	if _, err := r.GetCall(ctx, alice, oldest.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("oldest terminal call should go first: %v", err)
	}
	if _, err := r.GetCall(ctx, alice, failed.ID); err != nil {
		t.Fatalf("batch limit not honored: %v", err)
	}
	if n, err := r.ExpireEnded(ctx, after, 100); err != nil || n != 2 {
		t.Fatalf("remaining terminal calls: n=%d err=%v", n, err)
	}
	if n, err := r.ExpireEnded(ctx, after, 100); err != nil || n != 0 {
		t.Fatalf("second sweep: n=%d err=%v", n, err)
	}
	children := map[string]string{"call_goals": "call_id", "call_turns": "call_id", "call_events": "call_id", "call_idempotency_keys": "scope_call_id"}
	for _, c := range []Call{oldest, failed, cancelled} {
		for table, column := range children {
			var n int
			if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE `+column+`=$1`, c.ID).Scan(&n); err != nil || n != 0 {
				t.Fatalf("%s rows left for an expired call: %d err=%v", table, n, err)
			}
		}
	}
	if _, err := r.GetCall(ctx, alice, draft.ID); err != nil {
		t.Fatalf("draft expired: %v", err)
	}
	s, err := r.Snapshot(ctx, alice, live.ID)
	if err != nil || len(s.Turns) != 1 {
		t.Fatalf("live call lost text: turns=%d err=%v", len(s.Turns), err)
	}
	for _, bad := range []struct {
		cutoff time.Time
		limit  int
	}{{time.Time{}, 10}, {after, 0}, {after, 101}} {
		if _, err := r.ExpireEnded(ctx, bad.cutoff, bad.limit); !errors.Is(err, ErrInvalid) {
			t.Fatalf("ExpireEnded(%v, %d)=%v", bad.cutoff, bad.limit, err)
		}
	}
}
