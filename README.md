# Switchboard · CSC 4330 Project 6

A base template for an AI phone concierge: restaurant reservations and appointment scheduling, with a live transcript, suggested replies and private instructions during a call.

![Switchboard design direction](docs/design/switchboard-mockup.png)

**Current behavior:** responsive Expo goal entry/review, explicit call-draft saving, paged call history on the home screen (`GET /v1/calls`), an evidence-backed post-call summary at `/calls/{id}/summary` (`GET /v1/calls/{id}/summary`), and a labelled design preview at `/calls/preview`. The Go API provides health, local sessions and private call create/read endpoints backed by optional PostgreSQL. Creating or opening a draft never dials; a saved draft has an explicit **Start mock call** button that plays a scripted, fictional conversation (see [Demo walkthrough](#demo-walkthrough-mock-call)). [Call-service setup and evidence](packages/go/handlers/calls/README.md) describes database migrations, same-site browser configuration and tests; live conversation features remain separate issues.

The API also mounts an authenticated, explicitly gated [call-start endpoint](packages/go/telephony/README.md), with mock mode by default and a durable fence against duplicate dials. Real starts require explicit server opt-in, credentials, consent and an allowlisted destination. The media bridge and full live conversation remain separate work.

[Signed Twilio voice/status callbacks](packages/go/handlers/webhooks/README.md)
share the same call repository. `TWILIO_WEBHOOKS_ENABLED` is a strict optional
true/false setting that defaults to `ENABLE_REAL_CALLS`. Set it explicitly to
`true` to keep authenticated status updates for existing calls while disabling
new outbound starts. Callback-only mode needs `TWILIO_ACCOUNT_SID`,
`TWILIO_AUTH_TOKEN` and canonical HTTPS `PUBLIC_BASE_URL`; it constructs no outbound
REST client and needs no source number or destination allowlist. Invalid enabled
configuration fails startup, and enabling new real starts with callbacks explicitly
disabled is rejected. The runtime media bridge remains disabled until #21 exists:
verified voice callbacks currently return safe Hangup TwiML, never a claimed live
audio connection.

## Start

Install [proto](https://moonrepo.dev/docs/proto/install), then:

```sh
proto install
pnpm install --frozen-lockfile
moon run mobile:web
```

In a second terminal: `moon run api:dev`. The API listens on port 8080; `GET /health` returns `{"status":"ok","mode":"template"}`. The preview works without the API. Settings includes an optional readiness check.

For native development use `moon run mobile:dev`, or `moon run mobile:android` / `moon run mobile:ios` with the appropriate Android SDK / Xcode installed. For a phone or Android emulator set `EXPO_PUBLIC_API_URL` as documented in `.env.example`. Expo loads the app's local environment; the Go baseline reads shell environment variables directly. Do not copy server secrets into the mobile app.

If local setup fails, see [Mock-only troubleshooting](#mock-only-troubleshooting).

### Demo walkthrough (mock call)

A mock call plays a scripted, fictional business through the same durable events a real call will use. It never dials a phone or calls a paid provider. The scripted business stands in for the live speech pipeline (#25, #28, #34) until that is mounted. The demo needs the database, so the API can store calls and stream updates:

```sh
docker compose -f docker/compose.yml --profile database up -d postgres
export DATABASE_URL='postgres://switchboard:switchboard@localhost:5432/switchboard?sslmode=disable'
go run github.com/pressly/goose/v3/cmd/goose@v3.24.1 -dir db/migrations postgres "$DATABASE_URL" up
APP_ORIGIN=http://localhost:8081 moon run api:dev     # terminal 1
moon run mobile:web                                   # terminal 2, opens http://localhost:8081
```

In PowerShell, set the variables with `$env:DATABASE_URL = '...'` and `$env:APP_ORIGIN = 'http://localhost:8081'`.

1. **New call**: choose Restaurant reservation, use a fictional number such as `+13125550142`, a party size, a date and time, a time zone such as `America/Chicago`, an optional constraint (for example "One guest has a peanut allergy") and a booking name. Tick the simulation box and select **Review goal**.
2. **Save call draft**, then **Start mock call**. The live call screen opens. The business answers after about three seconds.
3. Each suggested reply waits under **Suggested reply** until you select **Approve reply**. You can edit it first. The assistant's turn appears in the transcript only after it has been spoken.
4. When the business offers two times, the assistant suggests asking them to hold. Instead, type a private instruction such as "8:45 is fine. Don't accept 6:15." and select **Send instruction**. The waiting suggestion is withdrawn and a new one follows your instruction. Instructions are never read aloud.
5. **Pause AI** stops suggestions while the line stays open. **Resume AI** brings the suggestion back.
6. Approve the remaining replies: the booking, any constraint, and the thank-you. The business says goodbye and hangs up, and the call shows **Ended**. **End call** ends it early at any time.

Appointments work the same way with a service, for example "Teeth cleaning", instead of a party size.

When the call ends, **View call summary** shows what the business confirmed and the transcript turn that proves it.

To see how the app handles a failed call, use one of these fictional numbers instead: `+13125550198` (busy), `+13125550199` (no answer) or `+13125550197` (the line drops after the business answers). The call ends as **Failed** with a plain explanation and a way to plan a new call. The [release checklist](docs/release-checklist.md) lists the evidence for each journey and the known limitations.

### Mock-only troubleshooting

Use these checks with the default mock configuration. The walkthrough needs no provider credentials or phone calls.

- **API startup reports that port 8080 is in use.** Check the listener with `Get-NetTCPConnection -LocalPort 8080 -State Listen` in PowerShell, or `lsof -nP -iTCP:8080 -sTCP:LISTEN` on macOS or Linux. If it is already Switchboard, reuse it. Otherwise free the port or set the API's shell `PORT` to a free port and point Expo at that same port.
- **Settings → Check API connection says “Server unavailable” while the API is running.** Run `curl -fsS http://localhost:8080/health` (use `curl.exe` in PowerShell). Expect `{"status":"ok","mode":"template"}` with the default setup. If that works, check the app's `EXPO_PUBLIC_API_URL` and request `/health` at that address from the browser or device running the preview. The URL should be the API base, with no `/health` suffix. Use `localhost` on the development computer, `10.0.2.2` on the Android emulator, or the development computer's LAN address on a physical device. Restart Expo after changing the value.
- **The scripted preview opens while the API is stopped.** With the API stopped, launch `moon run mobile:web`, open Calls, and look for the **Design preview** label and scripted transcript. Then open Settings and select **Check API connection**. “Server unavailable” is expected. Start the API separately if you need to use server-backed features.

## Check

```sh
moon run :build :lint :typecheck :test
```

CI uses the same command and a frozen pnpm lockfile. The baseline needs no Docker and no API keys. The optional database lives in docker/compose.yml. Real calling comes later and requires separate provider accounts and usage billing.

## Work from an issue

Read [AGENTS.md](AGENTS.md), [contracts](docs/contracts.md), [architecture and provider research](docs/architecture.md), [design](docs/design.md), and your issue. Use one branch and PR per issue. Keep the assigned scope and include real verification output. Claude Code and Codex share the same instructions.

The [development plan](docs/development-plan.md) assigns 50 tasks to five people, two tasks per person per stage. `scripts/issues.json` is the reproducible source; the publication report records actual GitHub issue numbers and assignees.

## Layout

The Project 5 structure is retained with its food-specific code and dependencies removed:

```text
apps/         Expo mobile/web preview and Go API
packages/     Shared Go handlers and TypeScript API client
db/           Future migrations
docker/       Optional local Postgres
proto/        Contract boundary and migration note
docs/         Mockup, contracts, research and development plan
scripts/      Issue manifest and publication report
.moon/        Shared tasks and project graph
.github/      CI, issue and PR templates
```

The source reference is [csc4330_project5](https://github.com/bengutow1/csc4330_project5). Project 6 preserves its organization and issue-writing style; it does not copy its history, secrets, product data or unrelated dependencies.
