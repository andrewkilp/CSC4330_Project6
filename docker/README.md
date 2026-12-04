# Optional database
The template does not need Docker. Persistence tasks add migrations and a database adapter.
Start it later with `docker compose -f docker/compose.yml --profile database up -d`.
Local credentials are development-only; never expose this database publicly.

## Inspect the local schema (read-only)
Use this to see what the migrations in `db/migrations` created, without touching data. Every command runs `psql` inside the compose container with `default_transaction_read_only=on`, so any write is rejected. The queries read schema metadata only; never run `SELECT *` on call tables or paste row data, phone numbers or transcripts into issues or PRs.

Start the database and apply migrations first (see `docs/storage.md`):

```
docker compose -f docker/compose.yml --profile database up -d
goose -dir db/migrations postgres "postgres://switchboard:switchboard@127.0.0.1:5432/switchboard?sslmode=disable" up
```

Then, from the repository root (works in bash and PowerShell):

| Purpose | Command |
| --- | --- |
| Confirm the session is read-only | `docker compose -f docker/compose.yml --profile database exec -T -e PGOPTIONS=-cdefault_transaction_read_only=on postgres psql -U switchboard -d switchboard -c "SHOW default_transaction_read_only"` |
| List tables | `... -c "\dt"` |
| Columns, indexes, checks and foreign keys of one table | `... -c "\d calls"` |
| Column types of one table | `... -c "SELECT column_name, data_type, is_nullable FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'call_events' ORDER BY ordinal_position"` |
| Applied migration versions | `... -c "SELECT version_id, is_applied FROM goose_db_version ORDER BY id"` |

`...` stands for the full `docker compose ... psql -U switchboard -d switchboard` prefix in the first row.

Example output after migrations 00001-00003 (no call data involved):

```
 default_transaction_read_only
-------------------------------
 on

 Schema |         Name          | Type  |    Owner
--------+-----------------------+-------+-------------
 public | call_events           | table | switchboard
 public | call_goals            | table | switchboard
 public | call_idempotency_keys | table | switchboard
 public | call_instructions     | table | switchboard
 public | call_responses        | table | switchboard
 public | call_starts           | table | switchboard
 public | call_turns            | table | switchboard
 public | calls                 | table | switchboard
 public | goose_db_version      | table | switchboard
 public | session_owners        | table | switchboard
(10 rows)

  column_name     |        data_type         | is_nullable
------------------+--------------------------+-------------
 id               | uuid                     | NO
 call_id          | uuid                     | NO
 seq              | bigint                   | NO
 type             | text                     | NO
 occurred_at      | timestamp with time zone | NO
 context_revision | bigint                   | NO
 payload          | jsonb                    | NO
(7 rows)

 version_id | is_applied
------------+------------
          0 | t
          1 | t
          2 | t
          3 | t
(4 rows)
```

A write in the same session fails instead of changing the schema:

```
... -c "CREATE TABLE should_fail (id int)"
ERROR:  cannot execute CREATE TABLE in a read-only transaction
```

These commands are for the local development container only. Do not point them, or any copy of these credentials, at a shared or production database.
