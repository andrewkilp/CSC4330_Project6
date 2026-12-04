// Package summary builds the evidence-backed post-call summary (#39, H2).
//
// It reads only finalized business turns. Nothing the assistant said, suggested or
// was instructed to say can confirm a booking: a confirmed outcome needs a business
// turn that confirms it, and that turn is cited in evidence_turn_ids. Details the
// business did not state are left absent rather than filled from the goal, except
// the goal's own time zone and requested service, which describe the request.
//
// Generation is deterministic text analysis, so the same transcript always gives the
// same summary and tests need no model. It is only defined for a terminal call.
package summary

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/repository"
)

// ErrNotFinished is returned for a call that has not reached a terminal state.
var ErrNotFinished = errors.New("summary is available only after the call ends")

type ConfirmedDetails struct {
	BusinessName          string `json:"business_name"`
	ScheduledAt           string `json:"scheduled_at,omitempty"`
	Timezone              string `json:"timezone,omitempty"`
	PartySize             *int   `json:"party_size,omitempty"`
	Service               string `json:"service,omitempty"`
	ConfirmationReference string `json:"confirmation_reference,omitempty"`
}

type Summary struct {
	CallID              string           `json:"call_id"`
	Outcome             string           `json:"outcome"`
	ConfirmedDetails    ConfirmedDetails `json:"confirmed_details"`
	EvidenceTurnIDs     []string         `json:"evidence_turn_ids"`
	UnresolvedQuestions []string         `json:"unresolved_questions"`
	NextSteps           []string         `json:"next_steps"`
}

func Terminal(status string) bool {
	return status == "ended" || status == "failed" || status == "cancelled"
}

var (
	confirmCue = regexp.MustCompile(`(?i)\b(?:you['’]re|you are) (?:all set|set for|booked|confirmed)\b|` +
		`\b(?:your|the) (?:booking|reservation|appointment) (?:is|has been) confirmed\b|` +
		`\b(?:i|we)(?: have|['’]ve)? booked (?:you|it|a table|the appointment)\b|` +
		`^done[:,]\s*(?:a|your|the)\s+(?:table|reservation|appointment|booking)\b`)
	// Keep periods within text such as "p.m." and retain question marks.
	statements       = regexp.MustCompile(`[^.!?]+(?:\.[[:alnum:]][^.!?]*)*[.!?]*`)
	uncertainBooking = regexp.MustCompile(`(?i)\b(?:if|whether|unless|until|after|once|when|assuming|provided that|as long as|as soon as|subject to|contingent on|upon|pending|` +
		`not|never|might|may|could|would|should|wait\s?list|to (?:book|reserve|confirm)|(?:is|are|was|were|has|have|can|do|does|did|won)['’]t)\b`)
	questionLead = regexp.MustCompile(`(?i)^(?:is|are|was|were|has|have|do|does|did|can|could|will|would|should)\b`)
	// A dotted time can end a fragment while a lower-case condition continues it.
	conditionAfterTime = regexp.MustCompile(`^\s*(?:(?:only )?(?:if|after|once|when)|unless|until|assuming|provided that|subject to|contingent on|upon)\b`)
	declineCue         = regexp.MustCompile(`(?i)\b(can'?t|cannot|can not|unable to|won'?t be able|no availability|not available|fully booked|we'?re closed|don'?t take)\b`)
	callBack           = regexp.MustCompile(`(?i)\bcall (us |me )?back\b|\bcallback\b`)
	// A reference needs a digit, so words such as "is" or "Saturday" never match.
	reference = regexp.MustCompile(`(?i:confirmation|reference|booking)(?i: number| code)?(?i: is|:)?\s+([A-Z0-9][A-Z0-9-]{2,40})`)
	timeOfDay = regexp.MustCompile(`(?i)\b(?:at|for)\s+(\d{1,2})(?::(\d{2}))?\s*(a\.?m\.?|p\.?m\.?)?|\b(\d{1,2}):(\d{2})\s*(a\.?m\.?|p\.?m\.?)?`)
	partyOf   = regexp.MustCompile(`(?i)\b(?:for|party of|table for)\s+(\d{1,2}|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve)\b`)
	weekday   = regexp.MustCompile(`(?i)\b(sunday|monday|tuesday|wednesday|thursday|friday|saturday)\b`)
	sentence  = regexp.MustCompile(`[^.?!]*\?`)
	smallTalk = regexp.MustCompile(`(?i)\b(how (can|may) i help|what can i do for you|anything else|is there anything else|how are you)\b`)
	deferral  = regexp.MustCompile(`(?i)\b(don'?t (have|know)|not sure|will (let you know|call back|get back)|prefer not|can'?t share|later|not right now)\b`)
)

var numbers = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12}

// Generate summarizes a terminal call from its turns. Turns may be in any order.
func Generate(call repository.Call, turns []repository.Turn) (Summary, error) {
	if !Terminal(call.Status) {
		return Summary{}, ErrNotFinished
	}
	final := make([]repository.Turn, 0, len(turns))
	for _, t := range turns {
		if t.IsFinal && t.CallID == call.ID {
			final = append(final, t)
		}
	}
	sortTurns(final)

	s := Summary{
		CallID:              call.ID,
		ConfirmedDetails:    ConfirmedDetails{BusinessName: call.BusinessName, Timezone: call.Goal.Timezone, Service: call.Goal.Service},
		EvidenceTurnIDs:     []string{},
		UnresolvedQuestions: []string{},
		NextSteps:           []string{},
	}
	var confirm, decline *repository.Turn
	var confirmedText string
	for i := range final {
		t := &final[i]
		if t.Speaker != "business" {
			continue
		}
		if evidence := bookingEvidence(t.Text); evidence != "" {
			confirm, confirmedText = t, evidence
		}
		if declineCue.MatchString(t.Text) {
			decline = t
		}
	}
	// A refusal after the confirmation withdraws it.
	if confirm != nil && decline != nil && decline.StartedAtMS > confirm.StartedAtMS {
		confirm = nil
	}

	switch {
	case call.Status == "failed":
		s.Outcome = "failed"
	case call.Status == "cancelled":
		s.Outcome = "cancelled"
	case confirm != nil:
		s.Outcome = "confirmed"
	case decline != nil && !callBack.MatchString(decline.Text) && !offersAlternative(decline.Text):
		s.Outcome = "declined"
	default:
		s.Outcome = "needs_follow_up"
	}

	switch {
	case confirm != nil && s.Outcome == "confirmed":
		s.EvidenceTurnIDs = append(s.EvidenceTurnIDs, confirm.ID)
		details(&s.ConfirmedDetails, call, confirmedText)
	case decline != nil:
		s.EvidenceTurnIDs = append(s.EvidenceTurnIDs, decline.ID)
	}

	s.UnresolvedQuestions = unresolved(final)
	s.NextSteps = nextSteps(s, call)
	return s, nil
}

var alternative = regexp.MustCompile(`(?i)\b(i|we) can (do|offer)\b|\bhow about\b|\bwould .* work\b|\binstead\b`)

func offersAlternative(text string) bool { return alternative.MatchString(text) }

// bookingEvidence keeps affirmative booking statements and any accompanying
// references. A reference alone may identify a waitlist or a provisional hold.
func bookingEvidence(text string) string {
	parts := statements.FindAllString(text, -1)
	var confirmed, references []string
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if strings.Contains(part, "?") || questionLead.MatchString(part) || uncertainBooking.MatchString(part) {
			continue
		}
		lower := strings.ToLower(part)
		if i+1 < len(parts) && (strings.HasSuffix(lower, "a.m.") || strings.HasSuffix(lower, "p.m.")) &&
			conditionAfterTime.MatchString(parts[i+1]) {
			continue
		}
		if confirmCue.MatchString(part) {
			confirmed = append(confirmed, part)
		} else if reference.MatchString(part) {
			references = append(references, part)
		}
	}
	if len(confirmed) == 0 {
		return ""
	}
	return strings.Join(append(confirmed, references...), " ")
}

// details fills only what the confirming business statements say.
func details(d *ConfirmedDetails, call repository.Call, text string) {
	if m := reference.FindStringSubmatch(text); m != nil && strings.ContainsAny(m[1], "0123456789") {
		d.ConfirmationReference = strings.TrimRight(m[1], "-")
	}
	if call.Goal.Kind == "restaurant" {
		if m := partyOf.FindStringSubmatch(text); m != nil {
			n, err := strconv.Atoi(m[1])
			if err != nil {
				n = numbers[strings.ToLower(m[1])]
			}
			if n >= 1 && n <= 20 {
				d.PartySize = &n
			}
		}
	}
	if at, ok := scheduled(call.Goal, text); ok {
		d.ScheduledAt = at
	}
}

// scheduled reads the time (and weekday, if named) the business confirmed, on or
// after the requested date, in the business's time zone. Without a stated time the
// field stays absent.
func scheduled(g repository.Goal, text string) (string, bool) {
	loc, err := time.LoadLocation(g.Timezone)
	if err != nil {
		return "", false
	}
	want, err := time.Parse(time.RFC3339, g.PreferredAt)
	if err != nil {
		return "", false
	}
	want = want.In(loc)
	for _, m := range timeOfDay.FindAllStringSubmatch(text, -1) {
		h, min, mer := m[1], m[2], m[3]
		if h == "" {
			h, min, mer = m[4], m[5], m[6]
		}
		hour, _ := strconv.Atoi(h)
		minute := 0
		if min != "" {
			minute, _ = strconv.Atoi(min)
		}
		if hour < 1 || hour > 12 || minute > 59 {
			continue // "for 4" or a reference number, not a time
		}
		if min == "" && mer == "" {
			continue // "at 4" alone is too ambiguous to record
		}
		switch strings.ToLower(strings.ReplaceAll(mer, ".", "")) {
		case "pm":
			hour = hour%12 + 12
		case "am":
			hour %= 12
		default: // no meridiem: the reading closest to the requested time
			if d1, d2 := abs(hour%12-want.Hour()), abs(hour%12+12-want.Hour()); d2 < d1 {
				hour = hour%12 + 12
			} else {
				hour %= 12
			}
		}
		day := want
		if w := weekday.FindString(text); w != "" {
			for i := 0; i < 7 && !strings.EqualFold(day.Weekday().String(), w); i++ {
				day = day.AddDate(0, 0, 1)
			}
		}
		at := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
		return at.Format(time.RFC3339), true
	}
	return "", false
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// unresolved lists business questions the assistant did not answer: the call ended
// first, or the assistant deferred.
func unresolved(final []repository.Turn) []string {
	out := []string{}
	for i, t := range final {
		if t.Speaker != "business" {
			continue
		}
		var reply *repository.Turn
		for j := i + 1; j < len(final); j++ {
			if final[j].Speaker == "assistant" {
				reply = &final[j]
				break
			}
			if final[j].Speaker == "business" {
				break
			}
		}
		if reply != nil && !deferral.MatchString(reply.Text) {
			continue
		}
		for _, q := range sentence.FindAllString(t.Text, -1) {
			q = strings.TrimSpace(q)
			if q == "" || smallTalk.MatchString(q) || len(out) >= 100 {
				continue
			}
			out = append(out, clip(q))
		}
	}
	return out
}

func nextSteps(s Summary, call repository.Call) []string {
	name, business := call.Goal.ContactName, call.BusinessName
	var steps []string
	switch s.Outcome {
	case "confirmed":
		if s.ConfirmedDetails.ConfirmationReference != "" {
			steps = append(steps, fmt.Sprintf("Keep confirmation %s for %s.", s.ConfirmedDetails.ConfirmationReference, business))
		}
		if s.ConfirmedDetails.ScheduledAt != "" {
			if at, err := time.Parse(time.RFC3339, s.ConfirmedDetails.ScheduledAt); err == nil {
				steps = append(steps, fmt.Sprintf("%s is booked for %s.", name, at.Format("Monday, Jan 2 at 3:04 PM")))
			}
		}
	case "needs_follow_up":
		steps = append(steps, fmt.Sprintf("Follow up with %s to finish the booking; nothing was confirmed on this call.", business))
	case "declined":
		steps = append(steps, fmt.Sprintf("%s could not book this request. Try another time or another place.", business))
	case "failed":
		steps = append(steps, "The call did not complete. Start a new call to try again.")
	case "cancelled":
		steps = append(steps, "The call was cancelled before anything was booked. Start a new call when you are ready.")
	}
	for _, q := range s.UnresolvedQuestions {
		if len(steps) >= 100 {
			break
		}
		steps = append(steps, clip("Answer the business's question: "+q))
	}
	return steps
}

func clip(s string) string {
	if utf8.RuneCountInString(s) <= 1000 {
		return s
	}
	return string([]rune(s)[:999]) + "…"
}

func sortTurns(ts []repository.Turn) {
	for i := 1; i < len(ts); i++ {
		for j := i; j > 0 && (ts[j].StartedAtMS < ts[j-1].StartedAtMS || (ts[j].StartedAtMS == ts[j-1].StartedAtMS && ts[j].ID < ts[j-1].ID)); j-- {
			ts[j], ts[j-1] = ts[j-1], ts[j]
		}
	}
}
