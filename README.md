# fintrack-goals

The plans of the FinTrack platform: financial goals and monthly budgets by
category. Go, PostgreSQL and no state in memory.

## Run

```bash
make migrate   # starts a local PostgreSQL and applies the migrations
make run       # http://127.0.0.1:8082
```

`make` lists every target; `make ci` is what the pipeline runs.

## API

| Path | What it does |
|---|---|
| `/goals` | goals with progress, projection and totals; a `POST` with an `Idempotency-Key` creates once, and a `PUT` with `seen_saved_cents` never undoes a contribution made meanwhile |
| `/goals/{id}/contributions/{id}` | money put in a goal; the caller chooses the ID, so a repeated request counts once |
| `/budgets/{month}` | limit and spending of every category |
| `/goals/file` | goals and budgets as an Excel file |
| `/backup` | everything an owner has; `PUT` replaces it, `?dry_run=true` only checks |

What was spent comes from [`fintrack-ledger`](https://github.com/AF2B/fintrack-ledger),
found through `LEDGER_URL`.

## Rules

- Amounts are cents, and shares are basis points: 5000 is 50%.
- A goal is late only after the month of its deadline ends.
- Every request carries `X-Owner-ID`, set by the gateway. **Never expose this
  service**: whoever reaches it can act as any owner.
- An error follows RFC 9457: `code` is stable, `fields` names what is invalid.

## Versions

Tags are `v1`, `v2`, `v3`... The implementation before `v2` was written in OCaml
and lives on [GitLab](https://gitlab.com/andre.borbaaf2b/fintrack-goals).
