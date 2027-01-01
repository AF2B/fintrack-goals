# fintrack-goals

The plans of the FinTrack platform: financial goals and monthly budgets by
category. Haskell, PostgreSQL and no state in memory.

[![Quality](https://github.com/AF2B/fintrack-goals/actions/workflows/quality.yml/badge.svg?branch=main)](https://github.com/AF2B/fintrack-goals/actions/workflows/quality.yml)
[![Tests](https://github.com/AF2B/fintrack-goals/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/AF2B/fintrack-goals/actions/workflows/test.yml)
[![Documentation](https://github.com/AF2B/fintrack-goals/actions/workflows/docs.yml/badge.svg?branch=main)](https://github.com/AF2B/fintrack-goals/actions/workflows/docs.yml)
[![Security](https://github.com/AF2B/fintrack-goals/actions/workflows/security.yml/badge.svg?branch=main)](https://github.com/AF2B/fintrack-goals/actions/workflows/security.yml)
[![Version](https://img.shields.io/github/v/tag/AF2B/fintrack-goals?label=version)](https://github.com/AF2B/fintrack-goals/tags)

- [Run](#run)
- [Architecture](#architecture)
- [API](#api)
- [Rules](#rules)
- [Development](#development)
- [Versions](#versions)

## Run

```bash
make run   # starts a local PostgreSQL, creates the tables and answers on http://127.0.0.1:8082
```

`make` lists every target.

| Setting | What it is | Default |
|---|---|---|
| `DATABASE_URL` | the PostgreSQL of this service | required |
| `LEDGER_URL` | where `fintrack-ledger` answers | `http://127.0.0.1:8081` |
| `LISTEN_ADDRESS` | where it answers | `:8082` |
| `ADMIN_ADDRESS` | where the metrics are | `127.0.0.1:9092` |
| `TIME_ZONE` | the zone that says which day is today | `America/Sao_Paulo` |
| `LOG_LEVEL` | `debug`, `info`, `warning` or `error` | `info` |

## Architecture

An arrow means "imports". The rules are in the middle, are pure, and know nothing about
HTTP, spreadsheets or the database.

```mermaid
flowchart TD
  main["FinTrack.Goals<br/>settings and start"] --> api["Api<br/>routes and answers"]
  api --> store["Store<br/>tables and transactions"]
  api --> spreadsheet["Spreadsheet<br/>files"]
  api --> ledger["Ledger<br/>client of fintrack-ledger"]
  api --> rules
  store --> rules
  spreadsheet --> rules
  ledger --> rules
  subgraph rules [Rules]
    goal["Goal"]
    budget["Budget"]
    backup["Backup"]
  end
  rules --> domain["fintrack-domain<br/>money and dates"]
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
| `/goals` | goals with progress, projection and totals, such as what the monthly amounts still ask for in this month; a `POST` with an `Idempotency-Key` creates once, and a `PUT` with `seen_saved_cents` never undoes a contribution made meanwhile |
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

## Development

It needs GHC 9.12.4 and cabal 3.16 ([ghcup](https://www.haskell.org/ghcup/)),
`fourmolu`, `hlint`, Docker and the library of PostgreSQL (`libpq-dev` on Ubuntu,
`postgresql-libs` on Arch).

Run `make` to list the targets. `make ci` runs what the pipelines run.

| Pipeline | What it does |
|---|---|
| [Quality](.github/workflows/quality.yml) | format and lint |
| [Tests](.github/workflows/test.yml) | build without warnings and every test, with a real PostgreSQL |
| [Documentation](.github/workflows/docs.yml) | reference of every public name, and links |
| [Security](.github/workflows/security.yml) | secrets in the history and known vulnerabilities |

They are written once, in [`fintrack`](https://github.com/AF2B/fintrack/tree/main/.github/workflows).
The same repository builds the image and the final program, which has every service inside.

## Versions

Tags are `v1`, `v2`, `v3`... The [changelog](CHANGELOG.md) says what each one
brought. The implementation before `v2` was written in OCaml and lives on
[GitLab](https://gitlab.com/andre.borbaaf2b/fintrack-goals); the one from `v2` to `v20`
was written in Go.
