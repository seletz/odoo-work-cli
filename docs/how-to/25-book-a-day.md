---
title: Book a day in one go
icon: lucide/list-checks
---
# Book a day in one go

Several entries, one review, one write: put the entries of a day into a file
and pass it to `entries add --file`. Every line is checked before anything is
written, so a typo never leaves a half-booked day. Secrets (1Password) are
resolved once for the whole file, not once per entry.

## Write the file

One JSON object per line (JSON Lines), or a JSON array of the same objects:

```json title="day.jsonl"
{"date":"2026-04-07","project_id":1,"task_id":13,"hours":"0:30","description":"Review fuzzy matching"}
{"date":"2026-04-07","project_id":3,"task_id":31,"hours":1,"description":"Weekly sync"}
```

| Field | Required | Value |
| --- | --- | --- |
| `date` | no | `YYYY-MM-DD`; default today |
| `project_id` | yes | the project, see [Find projects and tasks](40-find-projects-and-tasks.md) |
| `task_id` | no | a task of that project |
| `hours` | yes | a number (`4.5`) or `"H:MM"` (`"2:30"`), greater than zero |
| `description` | yes | what was done |

Blank lines are skipped; any other field is an error.

## Preview

```console
$ odoo-work-cli entries add --file day.jsonl --dry-run
--8<-- "docs/assets/cli/entries-add-batch-dry-run.txt"
```

Project and task of every line are resolved, and entries of the same day with
the same project, task and description are listed as possible duplicates, as
for a [single dry run](50-dry-run.md). Two lines of the file that book the
same are flagged too ("possible duplicate of line N"). Nothing is written.

The table at the end sums each day: the hours of the file, the hours already
booked in Odoo, the attended hours (the attendance records that start that
day; a running one counts until now) and what stays unbooked after the file.
A negative last column means the day would be booked beyond the attendance.
Here line 2 repeats the weekly sync that is already booked, and the day would
end up one hour over the attendance: drop line 2 and the day is booked
exactly (0:00 left unbooked).

## Book

```console
$ odoo-work-cli entries add --file day.jsonl
--8<-- "docs/assets/cli/entries-add-batch.txt"
```

`--file -` reads the lines from standard input; `--entries '…'` takes them
inline. A batch replaces `--project-id`, `--task-id`, `--project`, `--task`,
`--date`, `--hours` and `--description`; its lines name projects and tasks by
ID.

## When a line is wrong

All invalid lines are reported at once, by line number, and nothing is
written. Every line that parses is also checked for its values and its
project and task, so one round shows every problem:

```console
$ odoo-work-cli entries add --file day.jsonl --json
--8<-- "docs/assets/cli/entries-add-batch-invalid.txt"
```

`details` has one object per line; see
[Errors](../reference/30-errors.md#batch-details). If Odoo cannot be reached,
the lines with wrong values are still reported, with a note that projects
and tasks were not checked.

## When a write fails midway

Odoo can still reject an entry after the checks passed (a validated
timesheet, a lost connection). Then the run stops: the entries already
created are kept, and the error names them in `details` (`entry_id`) and in
the message. With `--all-or-nothing` they are deleted again, so the day is
either fully booked or not at all:

```sh
odoo-work-cli entries add --file day.jsonl --all-or-nothing
```

## As JSON

With `--json` and `--dry-run` the output is one object: `entries`, the
proposals with their `line`, and `days`, the summary per day. A duplicate is
an existing `entry`, or `{"line": N}` for another line of the file:

```console
$ odoo-work-cli entries add --file day.jsonl --dry-run --json
--8<-- "docs/assets/cli/entries-add-batch-dry-run-json.txt"
```

Without `--dry-run` it is a list of the created `entry` objects, one per
input line, in input order. Schemas: `entry_batch_dry_run.schema.json` and
`entry.schema.json`; see [JSON output](../reference/20-json-output.md).

## Try a failed write

The [fake backend](70-test-without-odoo.md) can fail on purpose:
`ODOO_WORK_CLI_FAKE_FAIL_CREATE=N` makes the N-th entry created in a run
fail, so `--all-or-nothing` can be tried without Odoo:

```sh
export ODOO_WORK_CLI_BACKEND=fake
ODOO_WORK_CLI_FAKE_FAIL_CREATE=3 odoo-work-cli entries add --file day.jsonl --all-or-nothing
```

For coding agents the MCP tool `entries_add_batch` does the same, with the
lines as the `entries` argument; see [Connect an MCP client](85-mcp.md).
