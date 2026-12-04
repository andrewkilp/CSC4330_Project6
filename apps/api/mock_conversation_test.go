package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/auth"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

func TestScriptFollowsTheGoal(t *testing.T) {
	party := 4
	restaurant := repository.Call{BusinessName: "Marigold Kitchen", Goal: repository.Goal{
		Kind: "restaurant", PreferredAt: "2026-12-12T19:00:00-06:00", Timezone: "America/Chicago",
		PartySize: &party, ContactName: "Jordan Lee", Constraints: []string{"One guest has a peanut allergy."},
	}}
	s := scriptFor(restaurant)
	for _, want := range []struct{ got, sub string }{
		{s.greeting, "Marigold Kitchen"},
		{s.opener, "AI assistant calling on behalf of Jordan Lee"},
		{s.opener, "table for 4 on Saturday at around 7 PM"},
		{s.offer, "6:15 PM or 8:45 PM"},
		{s.accept, "8:45 PM works"},
		{s.confirm, "MK-"},
		{s.extra, "one more thing: one guest has a peanut allergy. Could"},
	} {
		if !strings.Contains(want.got, want.sub) {
			t.Errorf("%q does not contain %q", want.got, want.sub)
		}
	}

	appointment := repository.Call{BusinessName: "Oak Street Dental", Goal: repository.Goal{
		Kind: "appointment", PreferredAt: "2026-12-14T10:30:00-06:00", Timezone: "America/Chicago",
		Service: "Teeth cleaning", ContactName: "Riley Chen",
	}}
	s = scriptFor(appointment)
	if !strings.Contains(s.opener, "teeth cleaning on Monday at around 10:30 AM") || s.extra != "" {
		t.Errorf("unexpected appointment script: %+v", s)
	}
}

func TestLowerFirstKeepsAcronyms(t *testing.T) {
	for in, want := range map[string]string{"Window seat": "window seat", "ADA access": "ADA access", "": ""} {
		if got := lowerFirst(in); got != want {
			t.Errorf("lowerFirst(%q) = %q, want %q", in, got, want)
		}
	}
}

type startFunc func(context.Context, string, string, string) (repository.Call, error)

func (f startFunc) Start(ctx context.Context, owner, id, key string) (repository.Call, error) {
	return f(ctx, owner, id, key)
}

func TestMockStarterOnlyDrivesMockCalls(t *testing.T) {
	m := newMockConversations(nil, func(...repository.Event) {}, nil)
	m.pace = 1000 // never reaches the store during the test
	for _, c := range []repository.Call{{ID: "real-call", Mode: "real", Status: "dialing"}, {ID: "draft", Mode: "mock", Status: "draft"}} {
		starter := mockStarter{inner: startFunc(func(context.Context, string, string, string) (repository.Call, error) { return c, nil }), mock: m}
		if _, err := starter.Start(context.Background(), "owner", c.ID, "key"); err != nil {
			t.Fatal(err)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.running) != 0 {
		t.Fatalf("driver started for a non-mock or non-dialing call: %v", m.running)
	}
}

type refuseStore struct{ t *testing.T }

func (s refuseStore) Update(context.Context, string, string, string, string, any, func(*repository.Tx) (any, error)) (json.RawMessage, error) {
	s.t.Fatal("invalid instruction reached the store")
	return nil, nil
}

func TestInstructionValidation(t *testing.T) {
	mux := http.NewServeMux()
	sessions := auth.NewSessions()
	token, _ := sessions.Create()
	registerInstructions(mux, refuseStore{t}, sessions.RequireOwner, func(...repository.Event) {})
	call := "/v1/calls/00000000-0000-4000-8000-000000000010/instructions"
	key := `"idempotency_key":"00000000-0000-4000-8000-000000000077"`
	for _, c := range []struct{ path, body, field string }{
		{call, `{"text":"","expected_revision":0,` + key + `}`, "text"},
		{call, `{"text":"` + strings.Repeat("a", 1001) + `","expected_revision":0,` + key + `}`, "text"},
		{call, `{"text":"8:45 is fine","expected_revision":-1,` + key + `}`, "expected_revision"},
		{call, `{"text":"8:45 is fine",` + key + `}`, "expected_revision"},
		{call, `{"text":"8:45 is fine","expected_revision":0,"idempotency_key":"nope"}`, "idempotency_key"},
		{call, `{"text":"8:45 is fine","expected_revision":0,` + key + `,"extra":1}`, ""},
		{"/v1/calls/not-a-uuid/instructions", `{}`, "id"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		mux.ServeHTTP(w, r)
		var out struct {
			Error struct{ Code, Field string }
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != 400 || out.Error.Code != "invalid_argument" || out.Error.Field != c.field {
			t.Errorf("%s: got %d %+v", c.body, w.Code, out.Error)
		}
	}
}
