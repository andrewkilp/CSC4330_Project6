package summary

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

type fixture struct {
	Events []struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	} `json:"events"`
}

// load replays a docs/fixtures scenario into its final call, turns and summary.
func load(t *testing.T, name string) (repository.Call, []repository.Turn, Summary) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "fixtures", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	var call repository.Call
	turns := map[string]repository.Turn{}
	var order []string
	var want Summary
	for _, e := range f.Events {
		switch e.Type {
		case "call.updated":
			if err := json.Unmarshal(e.Payload, &call); err != nil {
				t.Fatal(err)
			}
		case "turn.updated":
			var turn repository.Turn
			if err := json.Unmarshal(e.Payload, &turn); err != nil {
				t.Fatal(err)
			}
			if _, seen := turns[turn.ID]; !seen {
				order = append(order, turn.ID)
			}
			turns[turn.ID] = turn
		case "summary.ready":
			if err := json.Unmarshal(e.Payload, &want); err != nil {
				t.Fatal(err)
			}
		}
	}
	out := make([]repository.Turn, 0, len(order))
	for _, id := range order {
		out = append(out, turns[id])
	}
	return call, out, want
}

func TestConfirmedReservationCitesTheBusiness(t *testing.T) {
	call, turns, want := load(t, "restaurant-time-conflict")
	got, err := Generate(call, turns)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != "confirmed" || got.Outcome != want.Outcome {
		t.Fatalf("outcome %q, fixture %q", got.Outcome, want.Outcome)
	}
	if strings.Join(got.EvidenceTurnIDs, ",") != strings.Join(want.EvidenceTurnIDs, ",") {
		t.Fatalf("evidence %v, fixture %v", got.EvidenceTurnIDs, want.EvidenceTurnIDs)
	}
	d, w := got.ConfirmedDetails, want.ConfirmedDetails
	if d.ScheduledAt != w.ScheduledAt || d.ConfirmationReference != w.ConfirmationReference || d.Timezone != w.Timezone ||
		d.PartySize == nil || *d.PartySize != *w.PartySize || d.BusinessName != w.BusinessName {
		t.Fatalf("details %+v, fixture %+v", d, w)
	}
	if len(got.UnresolvedQuestions) != 1 || !strings.Contains(got.UnresolvedQuestions[0], "allergies") {
		t.Fatalf("unresolved %v", got.UnresolvedQuestions)
	}
	if !strings.Contains(strings.Join(got.NextSteps, " "), "BLB-2048") {
		t.Fatalf("next steps %v", got.NextSteps)
	}
	evidence := map[string]repository.Turn{}
	for _, turn := range turns {
		evidence[turn.ID] = turn
	}
	for _, id := range got.EvidenceTurnIDs {
		if e := evidence[id]; e.Speaker != "business" || !e.IsFinal {
			t.Fatalf("evidence %s is not a finalized business turn", id)
		}
	}
}

func TestIncompleteAppointmentInventsNothing(t *testing.T) {
	call, turns, want := load(t, "appointment-missing-detail")
	got, err := Generate(call, turns)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != "needs_follow_up" || got.Outcome != want.Outcome {
		t.Fatalf("outcome %q, fixture %q", got.Outcome, want.Outcome)
	}
	if strings.Join(got.EvidenceTurnIDs, ",") != strings.Join(want.EvidenceTurnIDs, ",") {
		t.Fatalf("evidence %v, fixture %v", got.EvidenceTurnIDs, want.EvidenceTurnIDs)
	}
	d := got.ConfirmedDetails
	if d.ScheduledAt != "" || d.ConfirmationReference != "" || d.PartySize != nil || d.Service != "Haircut" {
		t.Fatalf("invented details: %+v", d)
	}
	if len(got.UnresolvedQuestions) == 0 || len(got.NextSteps) == 0 {
		t.Fatalf("follow-up missing: %+v", got)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "scheduled_at") || strings.Contains(string(b), "confirmation_reference") {
		t.Fatalf("unknown fields must be absent: %s", b)
	}
}

func turn(id, speaker, text string, at int64) repository.Turn {
	end := at + 1000
	return repository.Turn{ID: id, CallID: "c", Speaker: speaker, Text: text, IsFinal: true, StartedAtMS: at, EndedAtMS: &end}
}

func call(status string) repository.Call {
	party := 2
	return repository.Call{ID: "c", Status: status, BusinessName: "Fictional Bistro", Goal: repository.Goal{Kind: "restaurant",
		PreferredAt: "2026-12-12T19:00:00-06:00", Timezone: "America/Chicago", PartySize: &party, ContactName: "Jordan Lee"}}
}

func TestAssistantCannotConfirm(t *testing.T) {
	got, err := Generate(call("ended"), []repository.Turn{
		turn("1", "business", "Fictional Bistro, how can I help?", 0),
		turn("2", "assistant", "You're booked for 2 at 7:00 PM, confirmation number is FB-1234.", 1000),
		turn("3", "business", "Hmm, let me check and call you back.", 2000),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome == "confirmed" || got.ConfirmedDetails.ConfirmationReference != "" || got.ConfirmedDetails.ScheduledAt != "" {
		t.Fatalf("assistant speech became a confirmation: %+v", got)
	}
}

func TestUncertainBookingDoesNotConfirm(t *testing.T) {
	for _, text := range []string{
		"Your booking is confirmed only after you pay a deposit.",
		"If you confirm the party size, you're booked for 7 PM.",
		"You're booked at 7 p.m. only if you pay a deposit.",
		"You're booked, provided that we receive the deposit.",
		"You're booked for 7 PM?",
		"Can you check whether your booking is confirmed?",
		"Can you check that your booking is confirmed",
		"You're booked, assuming we receive your deposit.",
		"I don't know whether your booking is confirmed.",
		"Your email address is confirmed.",
		"Nothing is confirmed yet.",
		"Your waitlist confirmation number is FB-1234.",
		"Your booking is confirmed once we receive the deposit. Your confirmation number is FB-1234.",
	} {
		t.Run(text, func(t *testing.T) {
			got, err := Generate(call("ended"), []repository.Turn{turn("1", "business", text, 0)})
			if err != nil {
				t.Fatal(err)
			}
			if got.Outcome != "needs_follow_up" || len(got.EvidenceTurnIDs) != 0 ||
				got.ConfirmedDetails.ScheduledAt != "" || got.ConfirmedDetails.ConfirmationReference != "" {
				t.Fatalf("uncertain statement became booking evidence: %+v", got)
			}
		})
	}
}

func TestConfirmationUsesTheBookedTime(t *testing.T) {
	got, err := Generate(call("ended"), []repository.Turn{
		turn("1", "business", "Could you make it at 6 PM? You're booked for 2 at 8 PM. Your confirmation number is FB-1234. Anything else?", 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != "confirmed" || got.ConfirmedDetails.ScheduledAt != "2026-12-12T20:00:00-06:00" ||
		got.ConfirmedDetails.ConfirmationReference != "FB-1234" || strings.Join(got.EvidenceTurnIDs, ",") != "1" {
		t.Fatalf("unexpected confirmation: %+v", got)
	}
}

func TestPartialTurnsAreIgnored(t *testing.T) {
	partial := turn("2", "business", "You're all set, confirmation number is FB-1234", 1000)
	partial.IsFinal, partial.EndedAtMS = false, nil
	got, _ := Generate(call("ended"), []repository.Turn{turn("1", "business", "Hello?", 0), partial})
	if got.Outcome == "confirmed" {
		t.Fatal("a partial transcript confirmed a booking")
	}
}

func TestUnavailableBeforeTheCallEnds(t *testing.T) {
	for _, status := range []string{"draft", "dialing", "connected", "paused"} {
		if _, err := Generate(call(status), nil); !errors.Is(err, ErrNotFinished) {
			t.Errorf("%s: %v", status, err)
		}
	}
}

func TestOtherOutcomes(t *testing.T) {
	declined, _ := Generate(call("ended"), []repository.Turn{turn("1", "business", "Sorry, we're fully booked all weekend.", 0)})
	if declined.Outcome != "declined" || len(declined.EvidenceTurnIDs) != 1 {
		t.Fatalf("declined: %+v", declined)
	}
	for status, outcome := range map[string]string{"failed": "failed", "cancelled": "cancelled"} {
		got, _ := Generate(call(status), nil)
		if got.Outcome != outcome || len(got.NextSteps) == 0 || got.EvidenceTurnIDs == nil || got.UnresolvedQuestions == nil {
			t.Fatalf("%s: %+v", status, got)
		}
	}
	// A refusal after a confirmation withdraws it.
	withdrawn, _ := Generate(call("ended"), []repository.Turn{
		turn("1", "business", "You're all set for 7 PM, confirmation number is FB-1234.", 0),
		turn("2", "business", "Oh wait, sorry, we can't seat you then after all.", 1000),
	})
	if withdrawn.Outcome == "confirmed" {
		t.Fatalf("withdrawn booking stayed confirmed: %+v", withdrawn)
	}
}

// The API's scripted mock business (apps/api/mock_conversation.go).
func TestDemoScriptConfirmation(t *testing.T) {
	got, _ := Generate(call("ended"), []repository.Turn{
		turn("1", "business", "Thank you for calling Fictional Bistro, this is Sam. How can I help you?", 0),
		turn("2", "assistant", "Hi, I'd like a table for 2 on Saturday at around 7 PM.", 1000),
		turn("3", "business", "Let me check. Saturday at 7 PM is fully booked, but I can do 6:15 PM or 8:45 PM.", 2000),
		turn("4", "assistant", "8:45 PM works for us.", 3000),
		turn("5", "business", "Done: a table for 2 on Saturday at 8:45 PM under Jordan Lee. Your confirmation number is FB-1060. Anything else?", 4000),
		turn("6", "assistant", "That's everything. Thank you!", 5000),
		turn("7", "business", "You're welcome. See you Saturday!", 6000),
	})
	if got.Outcome != "confirmed" || got.ConfirmedDetails.ScheduledAt != "2026-12-12T20:45:00-06:00" ||
		got.ConfirmedDetails.ConfirmationReference != "FB-1060" || *got.ConfirmedDetails.PartySize != 2 ||
		len(got.UnresolvedQuestions) != 0 || got.EvidenceTurnIDs[0] != "5" {
		t.Fatalf("%+v", got)
	}
}
