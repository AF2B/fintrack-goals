# Changelog

What each version brought. The newest one comes first.

## v25 (2027-01-02)

- The service starts on its own: in v24, the client of the ledger was missing from the configuration

## v24 (2027-01-01)

- The service is written in Clojure, over the Borba framework, with the same routes, the same formats of file and the same tables: it opens the database that v23 left
- A route, a setting and a step of the tables are data, in one file

## v23 (2027-01-01)

- `GET /goals` tells in its `summary` what the monthly amounts still ask for in this month

## v22 (2026-12-31)

- A file above the limit is always answered with its reason: before, the connection could break and the person saw a network error
- A restart of the database is not noticed by who uses the application: before, the first requests after it failed
- A program that cannot start tells the reason in one line, such as the setting that is missing

## v21 (2026-12-31)

- The service is written in Haskell, with the same routes, the same formats of file and the same tables: it opens the database that v20 left
- A repeated request to create a goal is answered even after the deadline of the goal has passed
- Settings only come from the environment: the YAML file of `--config` is gone
- Four pipelines check the format, the tests, the documentation and the security

## v20 (2026-12-26)

- Refuse a contribution without an identifier

## v19 (2026-12-26)

- Accept the first month in the usual spending

## v18 (2026-12-26)

- Tell the usual spending of each category

## v17 (2026-12-26)

- Add up the budgets of a month

## v16 (2026-12-26)

- List the contributions of a goal and take one back

## v15 (2026-12-26)

- Keep a goal in time when the payment of this month completes it

## v14 (2026-12-26)

- Show 100% only for a complete goal and restore large backups

## v13 (2026-12-25)

- The total of a spreadsheet is not a goal

## v12 (2026-12-25)

- Completed goals ask for no more money

## v11 (2026-12-25)

- Import goals from .ods files

## v10 (2026-12-25)

- Copy the limits of the last month that has any

## v9 (2026-12-25)

- Import goals and budgets from any spreadsheet

## v8 (2026-12-25)

- Accept back the file that was exported

## v7 (2026-12-25)

- Goals sent twice are created once, and edits keep contributions

## v6 (2026-12-25)

- Goals files that keep every goal and date

## v5 (2026-12-25)

- Save and restore goals and budgets

## v4 (2026-12-25)

- Export and import goals and budgets as Excel files

## v3 (2026-12-25)

- Compare monthly budgets with what was spent

## v2 (2026-12-25)

- Plan and follow financial goals

## v1 (2026-09-27)

- The implementation in OCaml, which lives on GitLab
