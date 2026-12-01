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
{"date":"2026-04-10","project_id":1,"task_id":13,"hours":"2:00","description":"Review fuzzy matching"}
{"date":"2026-04-10","project_id":2,"task_id":22,"hours":"0:45","description":"Answer support mail"}
{"date":"2026-04-10","project_id":1,"hours":4.5,"description":"Release preparation"}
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
for a [single dry run](50-dry-run.md). Nothing is written.

## Book

```console
$ odoo-work-cli entries add --file day.jsonl
--8<-- "docs/assets/cli/entries-add-batch.txt"
```

`--file -` reads the lines from standard input; `--entries '…'` takes them
inline. A batch replaces `--project-id`, `--task-id`, `--date`, `--hours` and
`--description`.

## When a line is wrong

All invalid lines are reported at once, by line number, and nothing is
written:

```console
$ odoo-work-cli entries add --file day.jsonl --json
--8<-- "docs/assets/cli/entries-add-batch-invalid.txt"
```

The format of the lines (dates, hours, missing fields) is checked before
the connection to Odoo; unknown projects and tasks are checked next, also
before the first write. `details` has one object per line; see
[Errors](../reference/30-errors.md#batch-details).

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

With `--json` the output is a list with one object per input line, in input
order: the `entry_dry_run` proposals with `--dry-run`, the created `entry`
objects otherwise. See [JSON output](../reference/20-json-output.md).

For coding agents the MCP tool `entries_add_batch` does the same, with the
lines as the `entries` argument; see [Connect an MCP client](85-mcp.md).
