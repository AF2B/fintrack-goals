# fintrack-goals

The plans of the FinTrack platform: financial goals and monthly budgets by
category. Go, PostgreSQL and no state in memory.

[![CI](https://github.com/AF2B/fintrack-goals/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/AF2B/fintrack-goals/actions/workflows/ci.yml)
[![Version](https://img.shields.io/github/v/tag/AF2B/fintrack-goals?label=version)](https://github.com/AF2B/fintrack-goals/tags)

- [Run](#run)
- [Architecture](#architecture)
- [API](#api)
- [Rules](#rules)
- [Versions](#versions)

## Run

```bash
make migrate   # starts a local PostgreSQL and applies the migrations
make run       # http://127.0.0.1:8082
```

`make` lists every target; `make ci` is what the pipeline runs.

## Architecture

An arrow means "imports". The rules are in the middle and know nothing about HTTP,
Excel or the database. The packages of support (`httpserver`, `logging` and
`telemetry`) are left out.

```mermaid
flowchart TD
  cmd["cmd<br/>settings and start"] --> httpapi["httpapi<br/>routes and answers"]
  cmd --> postgres["postgres<br/>tables and transactions"]
  cmd --> ledger["ledger<br/>client of fintrack-ledger"]
  httpapi --> planning["planning<br/>rules of goals and budgets"]
  httpapi --> sheet["sheet<br/>spreadsheets"]
  httpapi --> ledger
  sheet --> planning
  postgres --> planning
  ledger --> planning
  planning --> domain["fintrack-domain<br/>money and dates"]
```

How a goal gets its status:

```mermaid
flowchart TD
  goal([Goal]) --> full{{"Is the target reached?"}}
  full -->|yes| completed([Completed])
  full -->|no| deadline{{"Does it have a deadline?"}}
  deadline -->|no| progress([In progress])
  deadline -->|yes| past{{"Is its month over?"}}
  past -->|yes| overdue([Overdue])
  past -->|no| pace{{"Does the monthly amount<br/>arrive in time?"}}
  pace -->|no| risk([At risk])
  pace -->|yes| near{{"3 months or less left?"}}
  near -->|yes| attention([Needs attention])
  near -->|no| progress
```

A contribution never passes the target, and a repeated one counts once:

```mermaid
flowchart TD
  request([Contribution with its own ID]) --> repeated{{"Is the ID already there?"}}
  repeated -->|yes| nothing([Nothing changes])
  repeated -->|no| missing{{"Is anything missing?"}}
  missing -->|no| done(["409 goal_completed"])
  missing -->|yes| save(["Saves the amount,<br/>or only what is missing"])
```

## API

| Path | What it does |
|---|---|
| `/goals` | goals with progress, projection and totals; a `POST` with an `Idempotency-Key` creates once, and a `PUT` with `seen_saved_cents` never undoes a contribution made meanwhile |
| `/goals/{id}/contributions/{id}` | money put in a goal; the caller chooses the ID, so a repeated request counts once. A `DELETE` takes the money back, never below zero, and `GET /goals/{id}/contributions` lists them, the latest first |
| `/budgets/{month}` | limit and spending of every category; one that is only for income appears if it has a limit. The `summary` adds up the limits, what went to them and what went to categories without one |
| `GET /budgets/{month}/usual` | average spending of each category in the 3 months before, without the months that have none |
| `POST /budgets/{month}/copy` | gives the month the limits of the last month that has any, and changes none that it already has |
| `/goals/file` | goals and budgets: `GET` writes an Excel file, and `POST` reads a spreadsheet of any format, with the columns found by their names |
| `/backup` | everything an owner has; `PUT` replaces it, `?dry_run=true` only checks |

What was spent comes from [`fintrack-ledger`](https://github.com/AF2B/fintrack-ledger),
found through `LEDGER_URL`.

## Rules

- Amounts are cents, and shares are basis points: 5000 is 50%.
- A goal is late only after the month of its deadline ends.
- The month of the deadline takes a last payment: a monthly amount that covers what is left is in time.
- Every request carries `X-Owner-ID`, set by the gateway. **Never expose this
  service**: whoever reaches it can act as any owner.
- An error follows RFC 9457: `code` is stable, `fields` names what is invalid.

## Versions

Tags are `v1`, `v2`, `v3`... The implementation before `v2` was written in OCaml
and lives on [GitLab](https://gitlab.com/andre.borbaaf2b/fintrack-goals).
