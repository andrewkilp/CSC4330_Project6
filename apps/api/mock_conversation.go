package main

// Mock conversation driver (demo placeholder).
//
// Mock-mode calls have no telephone network behind them, so after a mock start this
// driver plays a scripted, fictional business through the same durable path the real
// pipeline will use: business turns, streamed suggestions that wait for the owner's
// approval, assistant turns recorded only after "speaking" finishes, private
// instructions that change the next suggestion, and pause/resume/end from the call
// controls. Every write goes through repository.Update and is published to the event
// hub, so the app sees exactly the events a real call would produce.
//
// It stands in for the real STT -> loop -> TTS wiring (#25, #28, #34) until that is
// mounted in the API. It never runs for real-mode calls and never contacts a provider.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers/calls"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers/control"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

type conversationStore interface {
	Snapshot(ctx context.Context, owner, callID string) (repository.Snapshot, error)
	updateStore
}

type mockConversations struct {
	store   conversationStore
	publish func(...repository.Event)
	end     func(ctx context.Context, callID string) error
	// pace scales every scripted delay; 1 is natural speaking speed.
	pace    float64
	mu      sync.Mutex
	running map[string]bool
}

func newMockConversations(store conversationStore, publish func(...repository.Event), end func(context.Context, string) error) *mockConversations {
	return &mockConversations{store: store, publish: publish, end: end, pace: 1, running: map[string]bool{}}
}

// mockStarter starts the scripted conversation after a mock call is placed.
type mockStarter struct {
	inner calls.CallStarter
	mock  *mockConversations
}

func (s mockStarter) Start(ctx context.Context, owner, id, key string) (repository.Call, error) {
	call, err := s.inner.Start(ctx, owner, id, key)
	if err == nil && call.Mode == "mock" && call.Status == "dialing" {
		s.mock.begin(owner, call)
	}
	return call, err
}

func (m *mockConversations) begin(owner string, call repository.Call) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running[call.ID] {
		return
	}
	m.running[call.ID] = true
	go func() {
		defer func() {
			m.mu.Lock()
			delete(m.running, call.ID)
			m.mu.Unlock()
		}()
		d := &demoCall{m: m, owner: owner, call: call, started: time.Now(), seen: map[string]bool{}}
		_ = d.run(context.Background())
	}()
}

var (
	errCallOver             = errors.New("call is over")
	errMockReplyInterrupted = errors.New("mock reply was interrupted")
)

type demoCall struct {
	m       *mockConversations
	owner   string
	call    repository.Call
	started time.Time
	seen    map[string]bool // applied instructions already acted on
}

func (d *demoCall) sleep(ctx context.Context, dur time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Duration(float64(dur) * d.m.pace)):
		return nil
	}
}

func (d *demoCall) ms() int64 { return time.Since(d.started).Milliseconds() }

// write runs fn in one locked transaction and publishes what it appended.
func (d *demoCall) write(ctx context.Context, action string, fn func(*repository.Tx) ([]repository.Event, error)) error {
	var evs []repository.Event
	var callbackErr error
	_, err := d.m.store.Update(ctx, d.owner, d.call.ID, action, repository.NewID(), map[string]string{"demo": action}, func(t *repository.Tx) (any, error) {
		if terminal(t.Call().Status) {
			callbackErr = errCallOver
			return nil, callbackErr
		}
		evs, callbackErr = fn(t)
		return map[string]bool{"ok": true}, callbackErr
	})
	// Update rolls back and normalizes callback errors. Preserve the driver's
	// own signals so it can stop the script or regenerate the reply.
	if callbackErr == errCallOver || callbackErr == errMockReplyInterrupted {
		return callbackErr
	}
	if err == nil && len(evs) > 0 {
		d.m.publish(evs...)
	}
	return err
}

func terminal(status string) bool {
	return status == "ended" || status == "failed" || status == "cancelled"
}

func (d *demoCall) snapshot(ctx context.Context) (repository.Snapshot, error) {
	s, err := d.m.store.Snapshot(ctx, d.owner, d.call.ID)
	if err == nil && terminal(s.Call.Status) {
		return s, errCallOver
	}
	return s, err
}

func (d *demoCall) setStatus(ctx context.Context, from, to string) error {
	return d.write(ctx, "demo.status", func(t *repository.Tx) ([]repository.Event, error) {
		c := t.Call()
		if c.Status != from {
			return nil, nil
		}
		if err := t.SetCall(c.ContextRevision, to, c.ContextRevision); err != nil {
			return nil, err
		}
		e, err := t.AppendEvent("call.updated", t.Call())
		return []repository.Event{e}, err
	})
}

// business speaks one line: a partial transcript, then the final turn.
func (d *demoCall) business(ctx context.Context, text string) error {
	id, start := repository.NewID(), d.ms()
	words := strings.Fields(text)
	cut := len(words) / 2
	if cut < 1 {
		cut = len(words)
	}
	partial := strings.Join(words[:cut], " ")
	if err := d.write(ctx, "demo.turn", func(t *repository.Tx) ([]repository.Event, error) {
		v := repository.Turn{ID: id, CallID: d.call.ID, Speaker: "business", Text: partial, StartedAtMS: start}
		if err := t.PutTurn(v); err != nil {
			return nil, err
		}
		e, err := t.AppendEvent("turn.updated", v)
		return []repository.Event{e}, err
	}); err != nil {
		return err
	}
	if err := d.sleep(ctx, time.Duration(len(text))*35*time.Millisecond+400*time.Millisecond); err != nil {
		return err
	}
	return d.write(ctx, "demo.turn", func(t *repository.Tx) ([]repository.Event, error) {
		end := d.ms()
		v := repository.Turn{ID: id, CallID: d.call.ID, Speaker: "business", Text: text, IsFinal: true, StartedAtMS: start, EndedAtMS: &end}
		if err := t.PutTurn(v); err != nil {
			return nil, err
		}
		e, err := t.AppendEvent("turn.updated", v)
		return []repository.Event{e}, err
	})
}

// suggest proposes a reply and waits until the owner approves it, then plays it and
// records the assistant turn with the text that was actually approved. It regenerates
// after pause/resume. When an instruction is applied while it waits and onInstruction
// is set, it returns instructed=true so the script can change course.
func (d *demoCall) suggest(ctx context.Context, text string, onInstruction bool) (instructed bool, err error) {
	for {
		s, err := d.snapshot(ctx)
		if err != nil {
			return false, err
		}
		if onInstruction && d.newInstruction(s) {
			return true, nil
		}
		if s.Call.Status != "connected" {
			if err := d.sleep(ctx, 250*time.Millisecond); err != nil {
				return false, err
			}
			continue
		}
		response := repository.Response{
			ID: repository.NewID(), CallID: d.call.ID, ContextRevision: s.Call.ContextRevision,
			NeedsApproval: true,
		}
		if err := d.generateReply(ctx, response, text); err != nil {
			if errors.Is(err, errMockReplyInterrupted) {
				continue
			}
			return false, err
		}
		approved, err := d.awaitApproval(ctx, response.ID)
		if err != nil {
			return false, err
		}
		if approved == nil {
			continue // cancelled by pause or an instruction: draft again
		}
		err = d.speak(ctx, *approved)
		if errors.Is(err, errMockReplyInterrupted) {
			continue
		}
		return false, err
	}
}

func (d *demoCall) generateReply(ctx context.Context, response repository.Response, text string) error {
	put := func(status, body string, first bool) error {
		return d.write(ctx, "demo.response", func(t *repository.Tx) ([]repository.Event, error) {
			call := t.Call()
			if call.Status != "connected" || call.ContextRevision != response.ContextRevision {
				return nil, errMockReplyInterrupted
			}
			if !first {
				// Pause can cancel this reply and resume without changing the
				// call revision. Verify the reply under the same lock as the write.
				current, err := t.Response(response.ID)
				if err != nil {
					return nil, err
				}
				if current.Status != "generating" || current.ContextRevision != response.ContextRevision {
					return nil, errMockReplyInterrupted
				}
			}
			response.Status, response.Text = status, body
			if err := t.PutResponse(response); err != nil {
				return nil, err
			}
			event, err := t.AppendEvent("response.updated", response)
			return []repository.Event{event}, err
		})
	}
	if err := put("generating", "", true); err != nil {
		return err
	}
	words := strings.Fields(text)
	for i := 1; i <= 3; i++ {
		if err := d.sleep(ctx, 250*time.Millisecond); err != nil {
			return err
		}
		if err := put("generating", strings.Join(words[:min(len(words), len(words)*i/4+1)], " "), false); err != nil {
			return err
		}
	}
	return put("suggested", text, false)
}

func (d *demoCall) newInstruction(s repository.Snapshot) bool {
	found := false
	for _, in := range s.Instructions {
		if in.Status == "applied" && !d.seen[in.ID] {
			d.seen[in.ID] = true
			found = true
		}
	}
	return found
}

// awaitApproval polls until the response is approved (returned) or cancelled (nil).
func (d *demoCall) awaitApproval(ctx context.Context, id string) (*repository.Response, error) {
	for {
		if err := d.sleep(ctx, 200*time.Millisecond); err != nil {
			return nil, err
		}
		s, err := d.snapshot(ctx)
		if errors.Is(err, errCallOver) {
			return nil, err
		}
		if err != nil {
			continue
		}
		for _, r := range s.Responses {
			if r.ID != id {
				continue
			}
			switch r.Status {
			case "approved":
				return &r, nil
			case "cancelled", "failed":
				return nil, nil
			}
		}
	}
}

func (d *demoCall) speak(ctx context.Context, r repository.Response) error {
	start := d.ms()
	set := func(from, status string) error {
		return d.write(ctx, "demo.speech", func(t *repository.Tx) ([]repository.Event, error) {
			cur, err := t.Response(r.ID)
			if err != nil {
				return nil, err
			}
			if cur.Status != from {
				return nil, errMockReplyInterrupted
			}
			cur.Status = status
			if err := t.PutResponse(cur); err != nil {
				return nil, err
			}
			e, err := t.AppendEvent("response.updated", cur)
			evs := []repository.Event{e}
			if err != nil || status != "spoken" {
				return evs, err
			}
			end := d.ms()
			turn := repository.Turn{ID: repository.NewID(), CallID: d.call.ID, Speaker: "assistant", Text: cur.Text, IsFinal: true, StartedAtMS: start, EndedAtMS: &end, ResponseID: cur.ID}
			if err := t.PutTurn(turn); err != nil {
				return nil, err
			}
			e, err = t.AppendEvent("turn.updated", turn)
			return append(evs, e), err
		})
	}
	if err := set("approved", "speaking"); err != nil {
		return err
	}
	dur := time.Duration(len(r.Text)) * 30 * time.Millisecond
	if dur > 3500*time.Millisecond {
		dur = 3500 * time.Millisecond
	}
	if err := d.sleep(ctx, dur+600*time.Millisecond); err != nil {
		return err
	}
	return set("speaking", "spoken")
}

func (d *demoCall) hangUp(ctx context.Context) error {
	err := d.write(ctx, "demo.end", func(t *repository.Tx) ([]repository.Event, error) {
		_, evs, err := control.Apply(t, "end")
		return evs, err
	})
	if err == nil && d.m.end != nil {
		_ = d.m.end(ctx, d.call.ID)
	}
	return err
}

// script holds the fictional business's lines, filled in from the call's goal.
type script struct {
	greeting, opener, offer, hold, holdAck, accept, confirm, extra, extraAck, thanks, goodbye string
}

func scriptFor(c repository.Call) script {
	g := c.Goal
	name := g.ContactName
	when, err := time.Parse(time.RFC3339, g.PreferredAt)
	if err != nil {
		when = time.Now().Add(48 * time.Hour)
	}
	if loc, err := time.LoadLocation(g.Timezone); err == nil {
		when = when.In(loc)
	}
	day := when.Format("Monday")
	clock := func(t time.Time) string {
		if t.Minute() == 0 {
			return t.Format("3 PM")
		}
		return t.Format("3:04 PM")
	}
	earlier, later := clock(when.Add(-45*time.Minute)), clock(when.Add(105*time.Minute))
	ref := fmt.Sprintf("%s-%04d", initials(c.BusinessName), 1000+int(when.Unix()/60)%9000)
	s := script{
		hold:    "Could you hold on one moment while I check which time works best?",
		holdAck: "Of course, take your time.",
		thanks:  "That's everything. Thank you so much for your help!",
	}
	if g.Kind == "appointment" {
		svc := strings.ToLower(g.Service)
		s.greeting = fmt.Sprintf("Good morning, %s. How can I help you today?", c.BusinessName)
		s.opener = fmt.Sprintf("Hi, I'm an AI assistant calling on behalf of %s. I'd like to book a %s on %s at around %s.", name, svc, day, clock(when))
		s.offer = fmt.Sprintf("Let me look. %s at %s is taken, but I have %s or %s that day.", day, clock(when), earlier, later)
		s.accept = fmt.Sprintf("%s works. Please book the %s under %s.", later, svc, name)
		s.confirm = fmt.Sprintf("You're all set: %s, %s at %s, under %s. Your reference is %s. Anything else?", g.Service, day, later, name, ref)
		s.goodbye = fmt.Sprintf("You're welcome. We'll see %s on %s!", name, day)
	} else {
		party := 2
		if g.PartySize != nil {
			party = *g.PartySize
		}
		s.greeting = fmt.Sprintf("Thank you for calling %s, this is Sam. How can I help you?", c.BusinessName)
		s.opener = fmt.Sprintf("Hi, I'm an AI assistant calling on behalf of %s. I'd like to book a table for %d on %s at around %s.", name, party, day, clock(when))
		s.offer = fmt.Sprintf("Let me check. %s at %s is fully booked, but I can do %s or %s.", day, clock(when), earlier, later)
		s.accept = fmt.Sprintf("%s works for us. Please book the table for %d under %s.", later, party, name)
		s.confirm = fmt.Sprintf("Done: a table for %d on %s at %s under %s. Your confirmation number is %s. Anything else?", party, day, later, name, ref)
		s.goodbye = fmt.Sprintf("You're welcome. See you %s!", day)
	}
	if len(g.Constraints) > 0 {
		s.extra = fmt.Sprintf("Yes, one more thing: %s. Could you add a note for that?", lowerFirst(strings.TrimRight(g.Constraints[0], ".")))
		s.extraAck = "Absolutely, I've added that note to the booking."
	}
	return s
}

// lowerFirst lowercases the first letter unless the first word looks like an acronym.
func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 || (len(r) > 1 && unicode.IsUpper(r[1])) {
		return s
	}
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

func initials(name string) string {
	out := ""
	for _, w := range strings.Fields(name) {
		r := []rune(strings.ToUpper(w))
		if r[0] >= 'A' && r[0] <= 'Z' {
			out += string(r[0])
		}
		if len(out) == 3 {
			break
		}
	}
	if out == "" {
		out = "SB"
	}
	return out
}

// Reserved fictional numbers that simulate provider failures (#49), so failure
// messaging can be checked without a phone network:
//
//	+1NXX5550197  the line drops after the opening exchange (media_disconnected)
//	+1NXX5550198  busy (call_busy)
//	+1NXX5550199  no answer (call_no_answer)
func simulatedFailure(destination string) (code string, midCall bool) {
	switch {
	case strings.HasSuffix(destination, "5550197"):
		return "media_disconnected", true
	case strings.HasSuffix(destination, "5550198"):
		return "call_busy", false
	case strings.HasSuffix(destination, "5550199"):
		return "call_no_answer", false
	}
	return "", false
}

type failureRecorder interface {
	RecordProviderFailure(ctx context.Context, callID string, f repository.ProviderFailure) ([]repository.Event, error)
}

// fail records a telephony failure the way the Twilio callback and media paths do
// (#36): a user-safe provider.error and the call moved to failed, then the live call
// is ended.
func (d *demoCall) fail(ctx context.Context, code string) error {
	rec, ok := d.m.store.(failureRecorder)
	if !ok {
		return d.hangUp(ctx)
	}
	evs, err := rec.RecordProviderFailure(ctx, d.call.ID, repository.ProviderFailure{Provider: "telephony", Code: code, Retryable: true, FailCall: true})
	if err != nil {
		return err
	}
	d.m.publish(evs...)
	if d.m.end != nil {
		_ = d.m.end(ctx, d.call.ID)
	}
	return errCallOver
}

func (d *demoCall) run(ctx context.Context) error {
	s := scriptFor(d.call)
	if code, midCall := simulatedFailure(d.call.Destination); code != "" && !midCall {
		if err := d.sleep(ctx, 2500*time.Millisecond); err != nil {
			return err
		}
		return d.fail(ctx, code)
	}
	steps := []func() error{
		func() error { return d.sleep(ctx, 2200*time.Millisecond) },
		func() error { return d.setStatus(ctx, "dialing", "connected") },
		func() error { return d.sleep(ctx, 900*time.Millisecond) },
		func() error { return d.business(ctx, s.greeting) },
		func() error { _, err := d.suggest(ctx, s.opener, false); return err },
		func() error {
			if code, midCall := simulatedFailure(d.call.Destination); midCall {
				if err := d.sleep(ctx, 1500*time.Millisecond); err != nil {
					return err
				}
				return d.fail(ctx, code)
			}
			return nil
		},
		func() error { return d.business(ctx, s.offer) },
		func() error {
			// The assistant does not know which slot the owner prefers. It suggests
			// asking the business to hold; a private instruction replaces that.
			instructed, err := d.suggest(ctx, s.hold, true)
			if err != nil {
				return err
			}
			if !instructed {
				if err := d.business(ctx, s.holdAck); err != nil {
					return err
				}
			}
			_, err = d.suggest(ctx, s.accept, false)
			return err
		},
		func() error { return d.business(ctx, s.confirm) },
		func() error {
			if s.extra == "" {
				return nil
			}
			if _, err := d.suggest(ctx, s.extra, false); err != nil {
				return err
			}
			return d.business(ctx, s.extraAck)
		},
		func() error { _, err := d.suggest(ctx, s.thanks, false); return err },
		func() error { return d.business(ctx, s.goodbye) },
		func() error { return d.sleep(ctx, 2500*time.Millisecond) },
		func() error { return d.hangUp(ctx) },
	}
	for _, step := range steps {
		for attempt := 0; ; attempt++ {
			err := step()
			if err == nil {
				break
			}
			if errors.Is(err, errCallOver) || ctx.Err() != nil || attempt >= 3 {
				return err
			}
			if s, serr := d.m.store.Snapshot(ctx, d.owner, d.call.ID); serr == nil && terminal(s.Call.Status) {
				return errCallOver
			}
			_ = d.sleep(ctx, 300*time.Millisecond)
		}
	}
	return nil
}
