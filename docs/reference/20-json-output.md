---
title: JSON output
icon: lucide/braces
weight: 20
---
# JSON output

## Formats

Every command that reads or writes data accepts `--format table|json|jsonl`
and `--json` (= `--format json`). `--json` together with `--format table` is
a `validation` error. `fields`, `config`, `llm` and `tui` have no JSON
output.

| Format | Output |
| --- | --- |
| `table` | for humans; the default |
| `json` | one indented JSON value: an array for list commands, an object for writes |
| `jsonl` | one compact object per line |

## Conventions

- **Field names are stable** (`snake_case`). New fields may be added;
  existing fields are never renamed or removed.
- **IDs are numbers.** An unset optional relation or string (no task, no
  customer, no `status`) is `null`, never `0` or `""`.
- **Durations come twice:** fractional `hours` (Odoo's value) and whole
  `minutes` (rounded). Attendance uses `worked_hours` and `worked_minutes`;
  `clock status` adds `elapsed_minutes` for the running period.
- **Timestamps** (`check_in`, `check_out`) are RFC 3339 with the local UTC
  offset, e.g. `2026-04-08T08:30:00+02:00`. Dates are `YYYY-MM-DD`.
- **An empty result is `[]`**, never empty output, also in `jsonl`.
- **Errors** are one envelope on stdout; see [Errors](30-errors.md).

## Output per command

| Command | JSON output | Schema |
| --- | --- | --- |
| `projects` | array of projects | `project.schema.json` |
| `tasks [project-id]` | array of tasks | `task.schema.json` |
| `entries`, `timesheets` | array of entries | `entry.schema.json` |
| `day` | one day summary | `day.schema.json` |
| `day --since` (`--until`) or `--week` | array of day summaries, oldest first | `day.schema.json` |
| `day` with a range and `--totals` | `days` (that array) and their `total` | `day_totals.schema.json` |
| `entries add` / `update ID` | the created / updated entry | `entry.schema.json` |
| `entries delete ID` | the entry as it was before deletion | `entry.schema.json` |
| `entries add` / `update` with `--dry-run` | the entry that would be written, plus `dry_run` and `duplicates` | `entry_dry_run.schema.json` |
| `entries add --file` / `--entries` | array of the created entries, one per input line, in input order | `entry.schema.json` |
| `entries add --file` with `--dry-run` | `entries` (proposals with `line`; duplicates are entries or `{"line": N}`) `days` (batch, booked, attended and unbooked hours per day, and `already_booked`) and `warnings` | `entry_batch_dry_run.schema.json` |
| `entries import` (also with `--dry-run`) | one object, see [entry_import](#entry_import) | `entry_import.schema.json` |
| `whoami` | the current user | `user.schema.json` |
| `doctor` | the secrets report (never values) | `doctor.schema.json` |
| `clock status` | clock state with today's periods | `clock_status.schema.json` |
| `clock list` | array of attendance records, oldest first | `attendance.schema.json` |
| `clock in` / `clock out` | the created or closed record | `attendance.schema.json` |
| `clock add` | the created record | `attendance.schema.json` |
| `clock edit` | the record as it is now, plus `before` (`null` if created) | `attendance_edit.schema.json` |
| any command, on failure | the error envelope (with per-line `details` for a batch) | `error.schema.json` |

The schemas (JSON Schema draft 2020-12) are in
[`internal/output/schemas/`](https://github.com/seletz/odoo-work-cli/tree/develop/internal/output/schemas).
They are the contract; the test suite checks every command against them.

## Objects

### project

```console
$ odoo-work-cli projects --search portal --json
--8<-- "docs/assets/cli/projects-search-json.txt"
```

`extra_fields` holds the [configured extra fields](40-configuration.md#models)
by name.

### entry

```console
$ odoo-work-cli entries --date 2026-04-09 --json
--8<-- "docs/assets/cli/entries-date-json.txt"
```

### entry_import

| Field | Value |
| --- | --- |
| `dry_run` | `true`: nothing was written |
| `entries` | the created entries ([entry](#entry)), or the proposals of a batch dry run (`line`, duplicates are entries or `{"line": N}`), in report order |
| `days` | with `dry_run` the summary per day of a batch dry run; `[]` after a write |
| `warnings` | `[]`, or one `{"kind", "date", "line", "message"}` per warning, with `dry_run` and after a write: [`already_booked`](../how-to/25-book-a-day.md#already-booked) (`line` is `null`) or [`description_truncated`](40-configuration.md#mapping-description) |
| `skipped` | `[]`, or one `{"day", "category", "hours"}` per category and day that a [`[[mapping]]`](40-configuration.md#mapping) with `skip = true` does not book |
| `uncategorized` | `[]`, or a [warning](../how-to/25-book-a-day.md#uncategorized) per time of a project without a category rule in total-recall |

Each object of `uncategorized` has `day` (`null` when no day of the report
holds the project), `project`, `category`, `hours`, `text` and `line`: the
entry that books the time, counted from 1, or `null` when it is not booked.

### entry_dry_run

```console
$ odoo-work-cli entries add --project-id 1 --task-id 13 --date 2026-04-09 --hours 1:30 --description "Review fuzzy matching" --dry-run --json
--8<-- "docs/assets/cli/entries-add-dry-run-json.txt"
```

### attendance

```console
$ odoo-work-cli clock list --date 2026-04-08 --json
--8<-- "docs/assets/cli/clock-list-date-json.txt"
```

`running` is `true` and `check_out` `null` while the record is open.

### day

```console
$ odoo-work-cli day --date 2026-04-08 --json
--8<-- "docs/assets/cli/day-date-json.txt"
```

`periods` are [attendance](#attendance) objects and `entries` are
[entry](#entry) objects. In `day` the `worked_hours` of a running period
count until now, so the periods add up to `attended_hours` (`clock list` and
`clock status` report `0` for it). `unbooked_hours` is attended minus booked;
when more is booked than attended it is negative and `overbooked` is `true`.

With `--totals` the output is `{"days": [...], "total": {...}}`. `total` has
`attended_hours`, `booked_hours`, `unbooked_hours`, the matching `..._minutes`
and `overbooked` for all days together.

### doctor

```console
$ odoo-work-cli doctor --json
--8<-- "docs/assets/cli/doctor-json.txt"
```

The fake backend needs no secrets, so `secrets` is empty. With Odoo it has one
object per secret; see the fields below and the
[table form](../how-to/87-1password-prompts.md#check-before-you-start).

### Other objects

| Object | Fields |
| --- | --- |
| `task` | id, name, project_id, project, company, stage, active |
| `user` | id, name, login, email, company, employees (id, name, company, used, web_controller), warning |
| `clock_status` | clocked_in, current_id, check_in, elapsed_minutes, periods, total_hours, total_minutes |
| `attendance_edit` | the `attendance` fields plus `before` |
| `doctor` | backend, config_files, op (state, message, timeout, timeout_source, timeout_warning), secrets (name, env, needed_for, optional, source, resolved, problem, message), ready (api, web) |
