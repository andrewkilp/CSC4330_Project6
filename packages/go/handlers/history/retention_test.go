package history

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeExpirer struct {
	cutoffs []time.Time
	limits  []int
	results []int // erased per call; the last value repeats
	err     error
}

func (f *fakeExpirer) ExpireEnded(_ context.Context, cutoff time.Time, limit int) (int, error) {
	f.cutoffs, f.limits = append(f.cutoffs, cutoff), append(f.limits, limit)
	i := min(len(f.cutoffs), len(f.results)) - 1
	if i < 0 {
		return 0, f.err
	}
	return f.results[i], f.err
}

func TestRetentionCutoffComesFromTheClock(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	store := &fakeExpirer{results: []int{3}}
	n, err := (&Retention{Store: store, Keep: 24 * time.Hour, Now: func() time.Time { return now }}).Sweep(context.Background())
	if err != nil || n != 3 {
		t.Fatalf("sweep: n=%d err=%v", n, err)
	}
	if len(store.cutoffs) != 1 || !store.cutoffs[0].Equal(now.Add(-24*time.Hour)) || store.limits[0] != defaultBatch {
		t.Fatalf("cutoffs %v limits %v", store.cutoffs, store.limits)
	}
}

func TestRetentionDrainsFullBatchesButStaysBounded(t *testing.T) {
	store := &fakeExpirer{results: []int{2, 2, 1}}
	n, err := (&Retention{Store: store, Keep: time.Hour, Batch: 2}).Sweep(context.Background())
	if err != nil || n != 5 || len(store.cutoffs) != 3 {
		t.Fatalf("drain: n=%d calls=%d err=%v", n, len(store.cutoffs), err)
	}
	for _, c := range store.cutoffs[1:] {
		if !c.Equal(store.cutoffs[0]) {
			t.Fatal("one sweep must use one cutoff")
		}
	}
	// A store that always fills the batch is still cut off after maxBatches.
	full := &fakeExpirer{results: []int{2}}
	if n, err := (&Retention{Store: full, Keep: time.Hour, Batch: 2}).Sweep(context.Background()); err != nil || n != 2*maxBatches || len(full.cutoffs) != maxBatches {
		t.Fatalf("bounded: n=%d calls=%d err=%v", n, len(full.cutoffs), err)
	}
}

func TestRetentionReportsStoreErrors(t *testing.T) {
	store := &fakeExpirer{results: []int{1}, err: errors.New("db down")}
	if n, err := (&Retention{Store: store, Keep: time.Hour}).Sweep(context.Background()); err == nil || n != 1 || len(store.cutoffs) != 1 {
		t.Fatalf("error: n=%d calls=%d err=%v", n, len(store.cutoffs), err)
	}
}

func TestRetentionRejectsInvalidConfiguration(t *testing.T) {
	for _, r := range []Retention{
		{Keep: time.Hour},
		{Store: &fakeExpirer{}, Keep: 0},
		{Store: &fakeExpirer{}, Keep: time.Hour - time.Second},
		{Store: &fakeExpirer{}, Keep: MaxKeep + time.Second},
	} {
		if _, err := r.Sweep(context.Background()); !errors.Is(err, ErrRetention) {
			t.Errorf("%+v: %v", r, err)
		}
	}
}

func TestRetentionRunStopsWithItsContext(t *testing.T) {
	store := &fakeExpirer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		(&Retention{Store: store, Keep: time.Hour}).Run(ctx, time.Hour)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	if len(store.cutoffs) != 1 {
		t.Fatalf("Run should sweep once on start, swept %d times", len(store.cutoffs))
	}
}
