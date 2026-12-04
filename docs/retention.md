# Retention and deletion

This page describes how long Switchboard keeps call text, how an owner deletes a call, and how sessions expire (#38). It describes what the starter does, not a legal or compliance guarantee. Cloud recording and transcript sharing are not part of this project.

## What is stored

With `DATABASE_URL` set, PostgreSQL stores each call's text: the goal snapshots (business name, contact name and phone, constraints), transcript turns, suggested and approved responses, private instructions, durable events and idempotency records. Without a database the API stores no calls at all. Deleting returns `provider_unavailable` (503), and no retention sweep runs.

Raw audio is never stored. The media bridge (`packages/go/telephony/media`) streams caller audio to speech-to-text and plays synthesized speech back without writing either to disk or to the database. The Twilio dial request (`packages/go/telephony/twilio.go`) sends `Record=false`. No migration has an audio column or table.

## Deleting a call

`DELETE /v1/calls/{id}` erases one of the session owner's calls with everything it owns. The body is empty or `{}`.

| Situation | Response |
| --- | --- |
| The call is `ended`, `failed` or `cancelled` | 204, the call and all of its text and events are gone |
| The call is a draft, `dialing`, `connected` or `paused` | 409 `conflict`, `field: "status"`; nothing is deleted |
| The ID is malformed, unknown, already deleted or belongs to another owner | 404 `not_found` |
| No valid session | 401 `unauthenticated` |
| The body has a field | 400 `invalid_argument` naming the field |
| No database, or the database fails | 503 `provider_unavailable` |

The repository locks the owner-scoped call, checks the terminal status and deletes it in one transaction. The schema cascades remove the goals, turns, responses, instructions, events, idempotency records and start intent (see the deletion order in [storage.md](storage.md)). A live call can never lose its transcript to a delete.

## Time-based retention

`TRANSCRIPT_RETENTION_HOURS` sets how long an ended call is kept. It is a whole number of hours from 1 to 720 (30 days). Unset or empty means 168 (7 days). Any other value fails API startup, so a typo can never mean "keep forever."

When the API has a database, it sweeps once at startup and then every 15 minutes. Each sweep erases every `ended`, `failed` or `cancelled` call whose last change (`calls.updated_at`) is older than the retention period. It uses the same cascade as an explicit delete. Drafts and live calls are never expired. A sweep erases at most 20 batches of 50 calls, oldest first. Rows that another transaction holds are skipped and picked up by the next sweep.

Expiry removes the whole call rather than blanking its text. That way there is no half-erased state for the app to show: an expired call simply leaves the owner's history.

The cutoff comes from the API's clock (`history.Retention.Now`) and is compared with the database's timestamps. Keep the two clocks in sync. Any skew moves expiry earlier or later by that amount.

## Sessions

Sessions live in API memory (`packages/go/auth`). Each lasts 24 hours and its cookie carries the same max-age. Restarting the API ends every session. Signing out (`DELETE /v1/session`) revokes the session but does not delete calls. A new session gets a new owner identity, so an owner cannot reach calls from an expired session. Those calls stay in the database only until retention erases them.

## Logs

Neither deletion nor retention logs call content. The sweep logs only `expired ended calls` with a count, or `call retention sweep incomplete` with no details. Errors returned to clients are fixed, user-safe messages.

## Known limits

- An abandoned draft is neither deletable nor expired, so its goal text (including the contact name) stays until the call is ended or cancelled.
- Owner rows in `session_owners` are not removed.
- PostgreSQL may keep deleted rows in its storage until vacuum runs, and in any backups or WAL archives of the database.

## Verification

Start the disposable test database and point the tests at it:

```sh
docker compose -f docker/compose.yml --profile repository-test up -d --wait repository-test-db
docker compose -f docker/compose.yml port repository-test-db 5432   # use the printed port below
export SWITCHBOARD_REPOSITORY_TEST_DATABASE_URL="postgres://switchboard_test:test-only-local@127.0.0.1:<port>/switchboard_repository_test?sslmode=disable"
```

| What is proved | Test |
| --- | --- |
| Only old terminal calls expire, oldest first in bounded batches, with every child row; drafts and live calls stay | `TestIntegrationExpireEndedErasesOnlyOldTerminalCalls` in `packages/go/repository` |
| On a fake clock, deletion through the route is owner-scoped and refuses a live call, one owner's delete leaves another's transcript alone, retention expires text only after the period, and no transcript, business name, contact name or phone reaches the logs | `TestDeletionAndRetentionAgainstPostgres` in `packages/go/handlers/history` |
| Route responses, body validation and error mapping without a database | `delete_test.go` in `packages/go/handlers/history` |
| Sweep cutoff, batching, bounds and configuration | `retention_test.go` in `packages/go/handlers/history` |
| `TRANSCRIPT_RETENTION_HOURS` parsing and fail-closed startup | `retention_routes_test.go` in `apps/api` |

CI skips the PostgreSQL tests, so a PR that changes this behavior includes their local output.
