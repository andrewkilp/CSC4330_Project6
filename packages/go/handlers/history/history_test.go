package history

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/auth"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

type fakeStore struct {
	calls     []repository.Call // newest first
	seen      []*repository.HistoryCursor
	err       error
	deleted   []string // owner/call pairs passed to DeleteCall
	deleteErr error
}

func (f *fakeStore) DeleteCall(_ context.Context, owner, callID string) error {
	f.deleted = append(f.deleted, owner+"/"+callID)
	return f.deleteErr
}

func (f *fakeStore) ListCalls(_ context.Context, _ string, after *repository.HistoryCursor, limit int) ([]repository.Call, bool, error) {
	f.seen = append(f.seen, after)
	if f.err != nil {
		return nil, false, f.err
	}
	start := 0
	if after != nil {
		for i, c := range f.calls {
			if c.ID == after.ID {
				start = i + 1
			}
		}
	}
	end := min(start+limit, len(f.calls))
	return f.calls[start:end], end < len(f.calls), nil
}

func serve(t *testing.T, store Store, query string, signedIn bool) (*httptest.ResponseRecorder, Page) {
	t.Helper()
	sessions := auth.NewSessions()
	token, _ := sessions.Create()
	mux := http.NewServeMux()
	if err := Register(mux, Config{Store: store, RequireOwner: sessions.RequireOwner}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/v1/calls"+query, nil)
	if signedIn {
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var page Page
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	return w, page
}

func calls(n int) []repository.Call {
	out := make([]repository.Call, n)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for i := range out {
		out[i] = repository.Call{ID: repository.NewID(), CreatedAt: base.Add(-time.Duration(i) * time.Minute), Status: "draft"}
	}
	return out
}

func TestPagesUntilTheLastCall(t *testing.T) {
	store := &fakeStore{calls: calls(5)}
	var got []string
	query := "?limit=2"
	for pages := 0; ; pages++ {
		w, page := serve(t, store, query, true)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d", w.Code)
		}
		for _, c := range page.Calls {
			got = append(got, c.ID)
		}
		if page.NextCursor == nil {
			break
		}
		if len(*page.NextCursor) > maxCursor || pages > 5 {
			t.Fatal("cursor too long or paging never ended")
		}
		query = "?limit=2&cursor=" + *page.NextCursor
	}
	if len(got) != 5 {
		t.Fatalf("got %d calls, want 5", len(got))
	}
	for i, c := range store.calls {
		if got[i] != c.ID {
			t.Fatalf("call %d out of order", i)
		}
	}
}

func TestEmptyHistoryAndDefaults(t *testing.T) {
	store := &fakeStore{}
	w, page := serve(t, store, "", true)
	if w.Code != 200 || page.Calls == nil || len(page.Calls) != 0 || page.NextCursor != nil {
		t.Fatalf("empty history: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"calls":[]`) || !strings.Contains(w.Body.String(), `"next_cursor":null`) {
		t.Fatalf("body %s", w.Body.String())
	}
}

func TestRejectsBadQueries(t *testing.T) {
	for _, c := range []struct{ query, field string }{
		{"?limit=0", "limit"},
		{"?limit=101", "limit"},
		{"?limit=abc", "limit"},
		{"?cursor=not-base64!", "cursor"},
		{"?cursor=" + strings.Repeat("a", 201), "cursor"},
		{"?cursor=e30", "cursor"}, // {}
		{"?owner_id=x", "owner_id"},
	} {
		store := &fakeStore{}
		w, _ := serve(t, store, c.query, true)
		var body struct{ Error struct{ Code, Field string } }
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if w.Code != 400 || body.Error.Code != "invalid_argument" || body.Error.Field != c.field || len(store.seen) != 0 {
			t.Errorf("%s: %d %+v", c.query, w.Code, body.Error)
		}
	}
}

func TestRequiresSessionAndReportsStorageFailure(t *testing.T) {
	if w, _ := serve(t, &fakeStore{}, "", false); w.Code != 401 {
		t.Fatalf("signed out: %d", w.Code)
	}
	w, _ := serve(t, &fakeStore{err: errors.New("db down")}, "", true)
	if w.Code != 503 || strings.Contains(w.Body.String(), "db down") {
		t.Fatalf("storage failure: %d %s", w.Code, w.Body.String())
	}
	if w, _ := serve(t, nil, "", true); w.Code != 503 {
		t.Fatalf("no store: %d", w.Code)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := repository.Call{ID: repository.NewID(), CreatedAt: time.Date(2026, 12, 4, 17, 23, 8, 910925000, time.UTC)}
	got, ok := decodeCursor(EncodeCursor(c))
	if !ok || got.ID != c.ID || !got.CreatedAt.Equal(c.CreatedAt) {
		t.Fatalf("round trip: %+v %v", got, ok)
	}
}
