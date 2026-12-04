package history

import (
	"context"
	"testing"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository/repositorytest"
)

func draft(name string) repository.Draft {
	party := 2
	return repository.Draft{Mode: "mock", Destination: "+13125550142", BusinessName: name, ApprovalMode: "always", ConsentAcknowledged: true,
		Goal: repository.Goal{Kind: "restaurant", PreferredAt: "2026-12-12T19:00:00-06:00", Timezone: "America/Chicago", PartySize: &party, Constraints: []string{}, ContactName: "Jordan Lee"}}
}

// Two owners: each sees only their own calls, newest first, and paging stays stable
// while new calls are created between pages.
func TestTwoOwnersIsolationAndStablePaging(t *testing.T) {
	db := repositorytest.Open(t)
	ctx := context.Background()
	alice, bob := repository.NewID(), repository.NewID()
	var aliceIDs []string
	for i := 0; i < 5; i++ {
		c, err := db.Repo.Create(ctx, alice, repository.NewID(), draft("Alice Bistro"))
		if err != nil {
			t.Fatal(err)
		}
		aliceIDs = append([]string{c.ID}, aliceIDs...) // newest first
		if _, err := db.Repo.Create(ctx, bob, repository.NewID(), draft("Bob Diner")); err != nil {
			t.Fatal(err)
		}
	}
	first, more, err := db.Repo.ListCalls(ctx, alice, nil, 2)
	if err != nil || !more || len(first) != 2 {
		t.Fatalf("first page: %d more=%v err=%v", len(first), more, err)
	}
	// A call created after the first page must not shift later pages.
	if _, err := db.Repo.Create(ctx, alice, repository.NewID(), draft("Alice Bistro")); err != nil {
		t.Fatal(err)
	}
	got := []repository.Call{}
	got = append(got, first...)
	after := &repository.HistoryCursor{CreatedAt: first[1].CreatedAt, ID: first[1].ID}
	for {
		page, more, err := db.Repo.ListCalls(ctx, alice, after, 2)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, page...)
		if !more {
			break
		}
		last := page[len(page)-1]
		// Through the handler's opaque cursor, as the app would page.
		c, ok := decodeCursor(EncodeCursor(last))
		if !ok {
			t.Fatal("cursor did not round-trip")
		}
		after = c
	}
	if len(got) != len(aliceIDs) {
		t.Fatalf("alice saw %d calls, want %d", len(got), len(aliceIDs))
	}
	for i, c := range got {
		if c.ID != aliceIDs[i] || c.OwnerID != alice || c.BusinessName != "Alice Bistro" || c.Goal.ContactName == "" {
			t.Fatalf("call %d: %+v", i, c)
		}
	}
	bobs, more, err := db.Repo.ListCalls(ctx, bob, nil, 100)
	if err != nil || more || len(bobs) != 5 {
		t.Fatalf("bob: %d more=%v err=%v", len(bobs), more, err)
	}
	for _, c := range bobs {
		if c.OwnerID != bob {
			t.Fatal("owner isolation broken")
		}
	}
	// Bob paging with a cursor taken from Alice's calls still sees only his own.
	cross, _, err := db.Repo.ListCalls(ctx, bob, &repository.HistoryCursor{CreatedAt: got[0].CreatedAt, ID: got[0].ID}, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cross {
		if c.OwnerID != bob {
			t.Fatal("a foreign cursor exposed another owner's call")
		}
	}
	if empty, more, err := db.Repo.ListCalls(ctx, repository.NewID(), nil, 20); err != nil || more || len(empty) != 0 {
		t.Fatalf("new owner: %d %v %v", len(empty), more, err)
	}
}
