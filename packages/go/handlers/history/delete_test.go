package history

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/auth"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

type apiError struct{ Code, Message, Field string }

// del sends DELETE /v1/calls/{id} with an optional body and returns the response and
// the session owner it was sent as.
func del(t *testing.T, store Store, id string, body io.Reader, signedIn bool) (*httptest.ResponseRecorder, apiError, string) {
	t.Helper()
	sessions := auth.NewSessions()
	token, owner := sessions.Create()
	mux := http.NewServeMux()
	if err := Register(mux, Config{Store: store, RequireOwner: sessions.RequireOwner}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("DELETE", "/v1/calls/"+id, body)
	if signedIn {
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var e struct{ Error apiError }
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return w, e.Error, owner
}

func TestDeleteEndedCallReturnsNoContent(t *testing.T) {
	id := repository.NewID()
	for _, body := range []io.Reader{nil, strings.NewReader("{}"), strings.NewReader(" { } ")} {
		store := &fakeStore{}
		w, _, owner := del(t, store, strings.ToUpper(id), body, true)
		if w.Code != 204 || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("delete: %d %q", w.Code, w.Body.String())
		}
		if len(store.deleted) != 1 || store.deleted[0] != owner+"/"+id {
			t.Fatalf("deleted %v, want the session owner's lower-case call ID", store.deleted)
		}
	}
}

func TestDeleteMapsStoreOutcomes(t *testing.T) {
	for _, c := range []struct {
		err          error
		status       int
		code, field  string
		leakedDetail string
	}{
		{repository.ErrNotFound, 404, "not_found", "", ""},      // missing, or another owner's
		{repository.ErrInvalid, 404, "not_found", "", ""},       // malformed after validation
		{repository.ErrConflict, 409, "conflict", "status", ""}, // still live, or a draft
		{repository.ErrUnavailable, 503, "provider_unavailable", "", ""},
		{errors.New("pq: connection refused"), 503, "provider_unavailable", "", "pq:"},
	} {
		w, e, _ := del(t, &fakeStore{deleteErr: c.err}, repository.NewID(), nil, true)
		if w.Code != c.status || e.Code != c.code || e.Field != c.field || e.Message == "" {
			t.Errorf("%v: %d %+v", c.err, w.Code, e)
		}
		if c.leakedDetail != "" && strings.Contains(w.Body.String(), c.leakedDetail) {
			t.Errorf("%v leaked into the response: %s", c.err, w.Body.String())
		}
	}
}

func TestDeleteRejectsBeforeTouchingStorage(t *testing.T) {
	id := repository.NewID()
	for _, c := range []struct {
		name, id, body string
		signedIn       bool
		status         int
		code, field    string
	}{
		{"signed out", id, "", false, 401, "unauthenticated", ""},
		{"not a call ID", "not-a-uuid", "", true, 404, "not_found", ""},
		{"unknown field", id, `{"owner_id":"x","force":true}`, true, 400, "invalid_argument", "force"},
		{"not an object", id, `[]`, true, 400, "invalid_argument", ""},
		{"trailing data", id, `{}{}`, true, 400, "invalid_argument", ""},
		{"too large", id, `{"a":"` + strings.Repeat("x", 17*1024) + `"}`, true, 400, "invalid_argument", ""},
	} {
		store := &fakeStore{}
		w, e, _ := del(t, store, c.id, strings.NewReader(c.body), c.signedIn)
		if w.Code != c.status || e.Code != c.code || e.Field != c.field || len(store.deleted) != 0 {
			t.Errorf("%s: %d %+v deleted=%v", c.name, w.Code, e, store.deleted)
		}
	}
	if w, _, _ := del(t, nil, id, nil, true); w.Code != 503 {
		t.Fatalf("no store: %d", w.Code)
	}
}
