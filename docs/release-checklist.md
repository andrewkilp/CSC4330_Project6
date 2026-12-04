# Release checklist (#49)

This is the acceptance record for the course release. Each item links the test, command or screenshot that proves it. Items that need a database run locally with `SWITCHBOARD_REPOSITORY_TEST_DATABASE_URL` set. CI skips them (see [Limitations](#limitations)).

Run everything that CI runs:

```sh
moon run :build :lint :typecheck :test
```

## Both journeys

| Check | Evidence |
| --- | --- |
| Restaurant and appointment scenarios run end to end on the mock provider stack, and every event transcript passes contract validation | `go test -run TestJourneys ./integration/` in `packages/go/conversation` |
| The app's mock call stores turns, approvals, instructions and the ended status in Postgres | `go test -race -run TestMockConversationJourney .` in `apps/api` (database) |
| Restaurant reservation confirmed in the browser, with the evidence turn highlighted | [390](design/summary/summary-confirmed-390.png), [1440](design/summary/summary-confirmed-1440.png) |
| Appointment confirmed in the browser: Teeth cleaning, Mon Dec 14 at 12:15 PM, `OSD-3430` | [390](design/summary/summary-appointment-confirmed-390.png), [1440](design/summary/summary-appointment-confirmed-1440.png) |

## Unknown-question steering

When the business offers two times, the suggested reply asks them to hold. The user types a private instruction instead.

| Check | Evidence |
| --- | --- |
| An instruction withdraws the waiting suggestion and fences late speech | `go test -run 'Instruction' .` in `packages/go/conversation` (`approval_test.go`, `loop_test.go`, `state_test.go`) |
| Instruction validation on the API route | `go test -run TestInstructionValidation .` in `apps/api` |
| Browser run | Both screenshots above were taken after an instruction at the hold step. The instruction is never shown in the transcript or the summary. |

## Partial provider failure

The mock starter simulates failures for three fictional numbers: `+1NXX5550197` (the line drops after the business answers), `+1NXX5550198` (busy) and `+1NXX5550199` (no answer).

| Check | Evidence |
| --- | --- |
| Busy, no answer and a mid-call drop each end as `failed` with a `provider.error`. Turns are kept only for the mid-call drop. The summary is `failed` with no time or reference. | `go test -race -run TestMockProviderFailures .` in `apps/api` (database) |
| Signed callback fault fixtures: duplicates, out-of-order and unknown statuses | `go test -run TestFaultInjectionFixtures ./webhooks/` in `packages/go/handlers` |
| Failed speech streams never produce a suggestion | `go test -run TestFailedStreamsNeverSuggest .` in `packages/go/conversation` |
| Each provider code maps to a plain message and a recovery action, and an unknown code is never shown to the user | `node --test test/recovery.test.mjs` in `apps/mobile` |
| Busy line: "The line was busy" with **Plan a new call** | [390](design/failures/failure-busy-390.png), [1440](design/failures/failure-busy-1440.png) |
| Dropped line: the transcript so far stays visible | [390](design/failures/failure-dropped-390.png), [1440](design/failures/failure-dropped-1440.png) |

Start errors are mapped too. A stale call (`conflict`) offers **Open the call**. An unavailable provider (`provider_unavailable`) says the call will not be retried and offers **Check your calls**. Rate limits offer **Try again**.

## No-confirmation outcome

| Check | Evidence |
| --- | --- |
| Incomplete appointment fixture: `needs_follow_up`, the refusal is cited, no time or reference is invented | `go test -run Incomplete ./summary/` in `packages/go/conversation` |
| Assistant speech never confirms a booking, and a later refusal withdraws an earlier confirmation | `go test ./summary/` in `packages/go/conversation` |
| Appointment ended before confirmation | [390](design/summary/summary-follow-up-390.png), [1440](design/summary/summary-follow-up-1440.png) |

## No hidden switch from real to mock

| Check | Evidence |
| --- | --- |
| A real call with no real provider fails as unavailable, is marked ambiguous and never dials the mock provider | `go test -run TestRealCallNeverSwitchesToMock .` in `packages/go/telephony` |
| A mock call uses only the mock provider | `go test -run TestMockCallUsesOnlyTheMockProvider .` in `packages/go/telephony` |
| Mock calls are labelled as mock in the history, on the live screen and in the summary | [history](design/history/history-list-1440.png), [summary](design/summary/summary-confirmed-1440.png) |

## Limitations

- **The mock business is scripted.** It stands in for the live speech pipeline (#25, #28, #34), which is not mounted in the app yet. It answers with fixed lines and recognises only simple instructions.
- **No real phone call has been verified.** Real starts are implemented behind explicit opt-in, credentials, consent and an allowlist. No real call was placed for this release, and the media bridge (#21) is not running.
- **The summary is computed when it is read.** It is not stored, and there is no `summary.ready` event. It uses fixed text rules, so a business that confirms in unusual wording comes back as `needs_follow_up` rather than a false confirmation.
- **Database tests are skipped in CI.** The repository, history, mock-journey and failure tests need Postgres and were run locally against Postgres 16.
- **Failure simulation is mock-only.** The three test numbers only affect mock calls. They are fictional 555 numbers.
