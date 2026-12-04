package summary

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/auth"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

const callID = "00000000-0000-4000-8000-000000000010"

type fakeStore struct {
	snap repository.Snapshot
	err  error
}

func (f fakeStore) Snapshot(_ context.Context, _, id string) (repository.Snapshot, error) {
	if f.err != nil {
		return repository.Snapshot{}, f.err
	}
	if id != callID {
		return repository.Snapshot{}, repository.ErrNotFound
	}
	return f.snap, nil
}

func serve(t *testing.T, store Store, id string) (int, map[string]any) {
	t.Helper()
	sessions := auth.NewSessions()
	token, _ := sessions.Create()
	mux := http.NewServeMux()
	if err := Register(mux, Config{Store: store, RequireOwner: sessions.RequireOwner}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/v1/calls/"+id+"/summary", nil)
	r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return w.Code, body
}

func snapshot(status string) repository.Snapshot {
	party := 4
	end := int64(2000)
	return repository.Snapshot{
		Call: repository.Call{ID: callID, Status: status, BusinessName: "Fictional Bistro", Goal: repository.Goal{Kind: "restaurant",
			PreferredAt: "2026-12-12T19:00:00-06:00", Timezone: "America/Chicago", PartySize: &party, ContactName: "Jordan Lee"}},
		Turns: []repository.Turn{{ID: "00000000-0000-4000-8000-0000000000aa", CallID: callID, Speaker: "business", IsFinal: true, StartedAtMS: 1000, EndedAtMS: &end,
			Text: "You're all set: a table for 4 on Saturday at 8:45 PM. Your confirmation number is FB-2048."}},
	}
}

func TestSummaryAfterTheCallEnds(t *testing.T) {
	code, body := serve(t, fakeStore{snap: snapshot("ended")}, callID)
	if code != 200 || body["outcome"] != "confirmed" || body["call_id"] != callID {
		t.Fatalf("%d %v", code, body)
	}
	details := body["confirmed_details"].(map[string]any)
	if details["confirmation_reference"] != "FB-2048" || details["scheduled_at"] != "2026-12-12T20:45:00-06:00" {
		t.Fatalf("details %v", details)
	}
}

func TestSummaryUnavailableWhileLive(t *testing.T) {
	for _, status := range []string{"draft", "dialing", "connected", "paused"} {
		code, body := serve(t, fakeStore{snap: snapshot(status)}, callID)
		e, _ := body["error"].(map[string]any)
		if code != 409 || e["code"] != "conflict" || e["field"] != "status" {
			t.Errorf("%s: %d %v", status, code, body)
		}
	}
}

func TestSummaryErrors(t *testing.T) {
	if code, _ := serve(t, fakeStore{snap: snapshot("ended")}, "00000000-0000-4000-8000-000000000099"); code != 404 {
		t.Fatalf("other owner's call: %d", code)
	}
	if code, _ := serve(t, fakeStore{}, "not-a-uuid"); code != 404 {
		t.Fatalf("bad id: %d", code)
	}
	code, body := serve(t, fakeStore{err: errors.New("pool closed")}, callID)
	if code != 503 || strings.Contains(body["error"].(map[string]any)["message"].(string), "pool") {
		t.Fatalf("storage failure: %d %v", code, body)
	}
	if code, _ := serve(t, nil, callID); code != 503 {
		t.Fatalf("no store: %d", code)
	}
}
