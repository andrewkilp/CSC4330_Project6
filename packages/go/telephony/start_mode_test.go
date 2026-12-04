package telephony

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/providers"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

// countingTelephony records dials and never succeeds silently.
type countingTelephony struct{ starts atomic.Int32 }

func (c *countingTelephony) Start(context.Context, providers.Dial) (string, error) {
	c.starts.Add(1)
	return "CA" + "00000000000000000000000000000000", nil
}
func (c *countingTelephony) End(context.Context, string) error { return nil }
func (c *countingTelephony) Media(context.Context, string, func(providers.MediaEvent) error) (providers.MediaStream, error) {
	return nil, providers.ErrInvalid
}

type modeStore struct {
	mode      string
	ambiguous atomic.Int32
	confirmed atomic.Int32
}

func (s *modeStore) ReserveCallStart(_ context.Context, owner, id, _ string, _ repository.StartPolicy, intent repository.StartIntent) (repository.StartAttempt, error) {
	return repository.StartAttempt{Call: repository.Call{ID: id, OwnerID: owner, Mode: s.mode, Destination: "+13125550142", Status: "dialing"}, AttemptID: intent.AttemptID, Fresh: true}, nil
}
func (s *modeStore) ConfirmCallStart(_ context.Context, owner, id, _, _ string) (repository.Call, error) {
	s.confirmed.Add(1)
	return repository.Call{ID: id, OwnerID: owner, Mode: s.mode, Status: "dialing"}, nil
}
func (s *modeStore) MarkCallStartAmbiguous(context.Context, string, string, string) error {
	s.ambiguous.Add(1)
	return nil
}

// #49: a real call never falls back to the mock provider. Without a real provider it
// fails visibly (503) and is recorded as ambiguous; the mock adapter is never dialed.
func TestRealCallNeverSwitchesToMock(t *testing.T) {
	mock := &countingTelephony{}
	store := &modeStore{mode: "real"}
	s, err := NewStartService(store, nil, mock, StartConfig{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Start(context.Background(), repository.NewID(), repository.NewID(), repository.NewID())
	if !errors.Is(err, repository.ErrUnavailable) {
		t.Fatalf("real start without a real provider: %v", err)
	}
	if mock.starts.Load() != 0 || store.confirmed.Load() != 0 || store.ambiguous.Load() != 1 {
		t.Fatalf("mock dials=%d confirmed=%d ambiguous=%d", mock.starts.Load(), store.confirmed.Load(), store.ambiguous.Load())
	}
}

// And a mock call only ever reaches the mock provider.
func TestMockCallUsesOnlyTheMockProvider(t *testing.T) {
	mock, real := &countingTelephony{}, &countingTelephony{}
	s := &StartService{store: &modeStore{mode: "mock"}, real: real, mock: mock, base: "https://demo.example"}
	if _, err := s.Start(context.Background(), repository.NewID(), repository.NewID(), repository.NewID()); err != nil {
		t.Fatal(err)
	}
	if mock.starts.Load() != 1 || real.starts.Load() != 0 {
		t.Fatalf("mock=%d real=%d", mock.starts.Load(), real.starts.Load())
	}
}
