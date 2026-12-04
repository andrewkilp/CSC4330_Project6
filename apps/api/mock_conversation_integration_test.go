package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/auth"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/conversation"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/conversation/summary"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers/control"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository/repositorytest"
)

// TestMockConversationJourney plays a full scripted call through Postgres: approvals,
// a private instruction, pause and resume, and the business hanging up.
func TestMockConversationJourney(t *testing.T) {
	db := repositorytest.Open(t)
	repo := db.Repo
	ctx := context.Background()
	sessions := auth.NewSessions()
	token, owner := sessions.Create()
	party := 4
	call, err := repo.Create(ctx, owner, repository.NewID(), repository.Draft{Mode: "mock", Destination: "+13125550142",
		BusinessName: "Marigold Kitchen", ApprovalMode: "always", ConsentAcknowledged: true,
		Goal: repository.Goal{Kind: "restaurant", PreferredAt: "2026-12-12T19:00:00-06:00", Timezone: "America/Chicago", PartySize: &party,
			Constraints: []string{"One guest has a peanut allergy"}, ContactName: "Jordan Lee"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Update(ctx, owner, call.ID, "test.dial", repository.NewID(), map[string]string{"to": "dialing"}, func(tx *repository.Tx) (any, error) {
		return map[string]bool{"ok": true}, tx.SetCall(0, "dialing", 0)
	}); err != nil {
		t.Fatal(err)
	}
	call.Status = "dialing"

	var mu sync.Mutex
	var published []repository.Event
	publish := func(evs ...repository.Event) { mu.Lock(); published = append(published, evs...); mu.Unlock() }
	ended := make(chan struct{}, 1)
	m := newMockConversations(repo, publish, func(context.Context, string) error { ended <- struct{}{}; return nil })
	m.pace = 0.02
	m.begin(owner, call)

	approvals := conversation.DurableApprovals{Store: repo, Publish: publish}
	mux := http.NewServeMux()
	registerInstructions(mux, repo, sessions.RequireOwner, publish)
	instructed, paused := false, false
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		s, err := repo.Snapshot(ctx, owner, call.ID)
		if err != nil {
			t.Fatal(err)
		}
		if s.Call.Status == "ended" {
			break
		}
		for _, r := range s.Responses {
			if r.Status != "suggested" {
				continue
			}
			switch {
			case strings.HasPrefix(r.Text, "Could you hold on") && !instructed:
				// Steer instead of approving the stalling reply.
				instructed = true
				body := fmt.Sprintf(`{"text":"8:45 is fine. Don't accept 6:15.","expected_revision":%d,"idempotency_key":%q}`, s.Call.ContextRevision, repository.NewID())
				req := httptest.NewRequest("POST", "/v1/calls/"+call.ID+"/instructions", strings.NewReader(body))
				req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, req)
				if w.Code != 201 || !strings.Contains(w.Body.String(), `"status":"applied"`) {
					t.Fatalf("instruction: %d %s", w.Code, w.Body.String())
				}
			case strings.Contains(r.Text, "works for us") && !paused:
				paused = true
				for _, action := range []string{"pause", "resume"} {
					if _, err := (control.Repository{Store: repo}).Control(ctx, owner, call.ID, repository.NewID(), action); err != nil {
						t.Fatal(err)
					}
				}
			default:
				_, err := approvals.Approve(ctx, owner, call.ID, conversation.Approval{ResponseID: r.ID, ContextRevision: uint64(s.Call.ContextRevision), IdempotencyKey: repository.NewID()})
				if err != nil && err != repository.ErrConflict {
					t.Fatalf("approve %q: %v", r.Text, err)
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the scripted business never hung up")
	}
	s, err := repo.Snapshot(ctx, owner, call.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s.Call.Status != "ended" || s.Call.ContextRevision != 1 || !instructed || !paused {
		t.Fatalf("call %s rev %d instructed=%v paused=%v", s.Call.Status, s.Call.ContextRevision, instructed, paused)
	}
	var spoken []string
	for _, turn := range s.Turns {
		if !turn.IsFinal {
			t.Errorf("unfinished turn %q", turn.Text)
		}
		if turn.Speaker == "assistant" {
			spoken = append(spoken, turn.Text)
		}
	}
	joined := strings.Join(spoken, " | ")
	for _, want := range []string{"calling on behalf of Jordan Lee", "8:45 PM works for us", "peanut allergy", "Thank you"} {
		if !strings.Contains(joined, want) {
			t.Errorf("assistant never said %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "Could you hold on") || strings.Contains(joined, "Don't accept") {
		t.Errorf("cancelled reply or private instruction was spoken: %s", joined)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(published) == 0 || published[len(published)-1].Seq != s.LastSeq {
		t.Errorf("events were not all published (last seq %d)", s.LastSeq)
	}
}

func TestMockReplyRestartsAfterPauseAndResume(t *testing.T) {
	db := repositorytest.Open(t)
	repo := db.Repo
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	owner := repository.NewID()
	party := 2
	call, err := repo.Create(ctx, owner, repository.NewID(), repository.Draft{
		Mode: "mock", Destination: "+13125550142", BusinessName: "Fictional Bistro",
		ApprovalMode: "always", ConsentAcknowledged: true,
		Goal: repository.Goal{Kind: "restaurant", PreferredAt: "2026-12-12T19:00:00-06:00",
			Timezone: "America/Chicago", PartySize: &party, ContactName: "Jordan Lee"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Update(ctx, owner, call.ID, "test.connect", repository.NewID(), map[string]string{"to": "connected"}, func(tx *repository.Tx) (any, error) {
		if err := tx.SetCall(0, "dialing", 0); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, tx.SetCall(0, "connected", 0)
	}); err != nil {
		t.Fatal(err)
	}

	controls := control.Repository{Store: repo}
	approvals := conversation.DurableApprovals{Store: repo}
	interrupted := map[string]bool{}
	var pausedDuringDraft, pausedDuringSpeech bool
	publish := func(events ...repository.Event) {
		for _, event := range events {
			if event.Type != "response.updated" {
				continue
			}
			var r repository.Response
			if err := json.Unmarshal(event.Payload, &r); err != nil {
				t.Fatal(err)
			}
			if interrupted[r.ID] {
				t.Fatalf("cancelled reply %s was updated to %s", r.ID, r.Status)
			}
			switch {
			case r.Status == "generating" && !pausedDuringDraft:
				pausedDuringDraft = true
			case r.Status == "speaking" && !pausedDuringSpeech:
				pausedDuringSpeech = true
			case r.Status == "suggested":
				_, err := approvals.Approve(ctx, owner, call.ID, conversation.Approval{
					ResponseID: r.ID, ContextRevision: uint64(r.ContextRevision), IdempotencyKey: repository.NewID(),
				})
				if err != nil {
					t.Fatal(err)
				}
				continue
			default:
				continue
			}
			// Commit both controls before the next generation or speech write.
			interrupted[r.ID] = true
			for _, action := range []string{"pause", "resume"} {
				if _, err := controls.Control(ctx, owner, call.ID, repository.NewID(), action); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	m := newMockConversations(repo, publish, nil)
	m.pace = 0
	driver := demoCall{m: m, owner: owner, call: call, started: time.Now()}
	if _, err := driver.suggest(ctx, "Thank you for checking!", false); err != nil {
		t.Fatal(err)
	}
	snapshot, err := repo.Snapshot(ctx, owner, call.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !pausedDuringDraft || !pausedDuringSpeech || len(interrupted) != 2 || len(snapshot.Responses) != 3 || len(snapshot.Turns) != 1 {
		t.Fatalf("expected two cancelled replies and one spoken reply, got %d interrupted IDs, %d responses, %d turns",
			len(interrupted), len(snapshot.Responses), len(snapshot.Turns))
	}
	for _, r := range snapshot.Responses {
		want := "spoken"
		if interrupted[r.ID] {
			want = "cancelled"
		}
		if r.Status != want {
			t.Errorf("response %s is %s, want %s", r.ID, r.Status, want)
		}
	}
	if turn := snapshot.Turns[0]; turn.Speaker != "assistant" || !turn.IsFinal || interrupted[turn.ResponseID] {
		t.Errorf("unexpected spoken turn: %+v", turn)
	}
}

// #49: simulated provider failures end the call visibly, keep what was said and never
// produce a booking.
func TestMockProviderFailures(t *testing.T) {
	db := repositorytest.Open(t)
	repo := db.Repo
	ctx := context.Background()
	for _, c := range []struct {
		destination, code string
		midCall           bool
	}{
		{"+13125550198", "call_busy", false},
		{"+13125550199", "call_no_answer", false},
		{"+13125550197", "media_disconnected", true},
	} {
		owner := repository.NewID()
		party := 2
		call, err := repo.Create(ctx, owner, repository.NewID(), repository.Draft{Mode: "mock", Destination: c.destination,
			BusinessName: "Fictional Bistro", ApprovalMode: "always", ConsentAcknowledged: true,
			Goal: repository.Goal{Kind: "restaurant", PreferredAt: "2026-12-12T19:00:00-06:00", Timezone: "America/Chicago", PartySize: &party, Constraints: []string{}, ContactName: "Jordan Lee"}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Update(ctx, owner, call.ID, "test.dial", repository.NewID(), map[string]string{"to": "dialing"}, func(tx *repository.Tx) (any, error) {
			return map[string]bool{"ok": true}, tx.SetCall(0, "dialing", 0)
		}); err != nil {
			t.Fatal(err)
		}
		call.Status = "dialing"
		ended := make(chan struct{}, 1)
		m := newMockConversations(repo, func(...repository.Event) {}, func(context.Context, string) error { ended <- struct{}{}; return nil })
		m.pace = 0.02
		m.begin(owner, call)
		approvals := conversation.DurableApprovals{Store: repo}
		var s repository.Snapshot
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if s, err = repo.Snapshot(ctx, owner, call.ID); err != nil {
				t.Fatal(err)
			}
			if s.Call.Status == "failed" {
				break
			}
			for _, r := range s.Responses {
				if r.Status == "suggested" {
					_, _ = approvals.Approve(ctx, owner, call.ID, conversation.Approval{ResponseID: r.ID, ContextRevision: uint64(s.Call.ContextRevision), IdempotencyKey: repository.NewID()})
				}
			}
		}
		if s.Call.Status != "failed" {
			t.Fatalf("%s: call is %s", c.code, s.Call.Status)
		}
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: live call was not ended", c.code)
		}
		events, err := repo.EventsAfter(ctx, owner, call.ID, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range events {
			var p struct{ Code, Provider string }
			if e.Type == "provider.error" && json.Unmarshal(e.Payload, &p) == nil {
				found = p.Code == c.code && p.Provider == "telephony"
			}
		}
		if !found {
			t.Fatalf("%s: no provider.error with that code", c.code)
		}
		if c.midCall != (len(s.Turns) >= 2) {
			t.Fatalf("%s: %d turns kept", c.code, len(s.Turns))
		}
		sum, err := summary.Generate(s.Call, s.Turns)
		if err != nil || sum.Outcome != "failed" || sum.ConfirmedDetails.ConfirmationReference != "" || sum.ConfirmedDetails.ScheduledAt != "" {
			t.Fatalf("%s: summary %+v %v", c.code, sum, err)
		}
	}
}
