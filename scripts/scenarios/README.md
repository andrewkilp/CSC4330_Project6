# Mock scenarios (#5)

`generate.sh` rebuilds the fixtures in `docs/fixtures` from `packages/go/mock`. It runs offline and never places a call.

| Command | Result |
| --- | --- |
| `scripts/scenarios/generate.sh` | Rewrite every scenario fixture with the default seed (4330) |
| `scripts/scenarios/generate.sh --check` | Exit 1 and name each stale fixture instead of writing |
| `scripts/scenarios/generate.sh --seed=7` | Write a variant with different IDs and timing; do not commit non-default seeds |

On Windows without bash, run the same command directly: `go run ./packages/go/mock/cmd/scenarios -out docs/fixtures [-check] [-seed N]`.

`moon run mock:test` also fails if a committed fixture differs from the generator.

## Scenarios

| Name | Use |
| --- | --- |
| `restaurant-time-conflict` | Default demo: the requested time is full |
| `appointment-missing-detail` | The salon needs a callback number the goal lacks |
| `restaurant-outdoor-seating` | Opt-in (#99): the patio is closed and the venue offers an indoor table at the same time |

Select a scenario explicitly for an offline mock run (stops before approval and speech, never dials):

```
go run ./apps/api -mock-scenario restaurant-outdoor-seating
```

Adding a scenario does not change the default demo, which the API still starts with `restaurant-time-conflict`.
