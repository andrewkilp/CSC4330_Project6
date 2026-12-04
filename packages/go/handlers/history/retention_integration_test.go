package history

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/auth"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository/repositorytest"
)

// lockedBuffer collects log output written from the sweep goroutine.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

const spoken = "Fictional table for two at seven by the window"

// finish creates a call for owner with one final transcript turn and its event, then
// moves it to status.
func finish(t *testing.T, repo *repository.Repository, owner, status string) repository.Call {
	t.Helper()
	ctx := context.Background()
	c, err := repo.Create(ctx, owner, repository.NewID(), draft("Alice Bistro"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Update(ctx, owner, c.ID, "test", repository.NewID(), map[string]any{}, func(tx *repository.Tx) (any, error) {
		ended := int64(1200)
		turn := repository.Turn{ID: repository.NewID(), CallID: c.ID, Speaker: "business", Text: spoken, IsFinal: true, EndedAtMS: &ended}
		if err := tx.PutTurn(turn); err != nil {
			return nil, err
		}
		if _, err := tx.AppendEvent("turn.updated", turn); err != nil {
			return nil, err
		}
		return map[string]any{}, tx.SetCall(c.ContextRevision, status, c.ContextRevision)
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func turns(t *testing.T, repo *repository.Repository, owner, id string) int {
	t.Helper()
	s, err := repo.Snapshot(context.Background(), owner, id)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	return len(s.Turns)
}

// The #38 journey against Postgres: deletion through the HTTP route is owner-scoped
// and refuses live calls, retention follows a fake clock, and neither path logs
// transcript text.
func TestDeletionAndRetentionAgainstPostgres(t *testing.T) {
	db := repositorytest.Open(t)
	ctx := context.Background()
	logs := &lockedBuffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	sessions := auth.NewSessions()
	aliceToken, alice := sessions.Create()
	bobToken, bob := sessions.Create()
	mux := http.NewServeMux()
	if err := Register(mux, Config{Store: db.Repo, RequireOwner: sessions.RequireOwner}); err != nil {
		t.Fatal(err)
	}
	remove := func(token, id string) int {
		r := httptest.NewRequest("DELETE", "/v1/calls/"+id, strings.NewReader("{}"))
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), spoken) {
			t.Fatal("a delete response exposed transcript text")
		}
		return w.Code
	}

	aliceEnded := finish(t, db.Repo, alice, "ended")
	aliceLive := finish(t, db.Repo, alice, "connected")
	bobEnded := finish(t, db.Repo, bob, "ended")

	// Explicit deletion.
	if code := remove(bobToken, aliceEnded.ID); code != 404 {
		t.Fatalf("another owner's delete: %d, want 404", code)
	}
	if code := remove(aliceToken, aliceLive.ID); code != 409 {
		t.Fatalf("live call delete: %d, want 409", code)
	}
	if n := turns(t, db.Repo, alice, aliceLive.ID); n != 1 {
		t.Fatalf("refused delete still removed %d turns", 1-n)
	}
	if code := remove(aliceToken, aliceEnded.ID); code != 204 {
		t.Fatalf("own ended call delete: %d, want 204", code)
	}
	if _, err := db.Repo.GetCall(ctx, alice, aliceEnded.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("deleted call still readable: %v", err)
	}
	if code := remove(aliceToken, aliceEnded.ID); code != 404 {
		t.Fatalf("second delete: %d, want 404", code)
	}
	if n := turns(t, db.Repo, bob, bobEnded.ID); n != 1 {
		t.Fatal("deleting Alice's call touched Bob's transcript")
	}

	// Retention on a fake clock.
	now := time.Now()
	retention := &Retention{Store: db.Repo, Keep: 24 * time.Hour, Now: func() time.Time { return now }}
	if n, err := retention.Sweep(ctx); err != nil || n != 0 {
		t.Fatalf("fresh text expired: n=%d err=%v", n, err)
	}
	now = now.Add(25 * time.Hour)
	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { retention.Run(run, time.Hour); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := db.Repo.GetCall(ctx, bob, bobEnded.ID); errors.Is(err, repository.ErrNotFound) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("retention never expired Bob's ended call")
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	<-done
	if n := turns(t, db.Repo, alice, aliceLive.ID); n != 1 {
		t.Fatal("retention touched a live call")
	}
	page, _, err := db.Repo.ListCalls(ctx, alice, nil, 100)
	if err != nil || len(page) != 1 || page[0].ID != aliceLive.ID {
		t.Fatalf("Alice's history after retention: %d calls err=%v", len(page), err)
	}

	out := logs.String()
	if !strings.Contains(out, "expired ended calls") {
		t.Fatalf("the sweep should log a count: %q", out)
	}
	for _, private := range []string{spoken, "Alice Bistro", "Jordan Lee", "+13125550142"} {
		if strings.Contains(out, private) {
			t.Fatalf("logs contain private call data %q", private)
		}
	}
}
