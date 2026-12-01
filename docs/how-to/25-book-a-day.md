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

## Import the day from total-recall { #import }

[total-recall](https://github.com/seletz/total-recall) estimates the working
time per day and category from your coding-agent sessions.
`entries import` turns that estimate into a batch.

### Map the categories

Say once where each category is booked, in a
[config file](../reference/40-configuration.md#mapping):

```toml
[[mapping]]
category = "Category A"
project_id = 1
task_id = 13

[[mapping]]
category = "Category B"
project_id = 2
```

### Preview and book

```sh
total-recall stats --worktime --since 2026-04-10 --until 2026-04-10 --json > worktime.json
odoo-work-cli entries import --worktime worktime.json --dry-run
odoo-work-cli entries import --worktime worktime.json
```

`--worktime -` reads the JSON from standard input. If the report covers
several days, all of them are imported; `--date 2026-04-10` takes one.

Each category of a day becomes one entry:

| Entry | From |
| --- | --- |
| date | the day |
| project, task | the `[[mapping]]` of the category |
| description | the booking text of the category (`text`) |
| hours | the rounded time (`rounded_seconds`), as it is |

Categories without time are skipped. If a category with time has no mapping,
nothing is written and the error lists **every** unmapped category; add the
mappings and run again. The category name must match exactly.

From here the import is a batch like any other: the same checks, dry run with
possible duplicates, `--all-or-nothing` and JSON output as above. Line numbers
count the entries of the import. Importing a day twice books it twice, so read
the duplicate warnings of the dry run. With `--json` the result is an
[object](../reference/20-json-output.md#entry_import) with `entries` and
`uncategorized`.

### Uncategorized time { #uncategorized }

A project without a `[worktime]` rule in total-recall is its own category,
named like the project; the report lists it under `uncategorized`. Its time is
mapped and booked like any other, but it may be something you did not mean to
book, or a rule that is missing. So every import warns, before anything is
written:

```text
Warning: uncategorized in total-recall (no [worktime] rule): 2026-04-10  1:30  scratch-repo  "scratch-repo: Try the parser" (booked by line 3)
```

`(NOT booked)` marks time that no line books, for example because it rounds to
zero. The warning is no error. With `--json` it is in `uncategorized`, with
`--emit-batch` on standard error.

### Add what total-recall cannot see

Meetings and work without an agent leave no trace, so the estimate is a lower
bound. Print the batch instead of booking it, add lines, then book the file:

```sh
odoo-work-cli entries import --worktime worktime.json --emit-batch > day.jsonl
echo '{"date":"2026-04-10","project_id":1,"hours":"0:30","description":"Planning meeting"}' >> day.jsonl
odoo-work-cli entries add --file day.jsonl --dry-run
odoo-work-cli entries add --file day.jsonl
```

`--emit-batch` asks neither Odoo nor 1Password.

## Agents

For coding agents the MCP tool `entries_add_batch` does the same, with the
lines as the `entries` argument, and `entries_import` takes the path of the
worktime JSON as `worktime`; see [Connect an MCP client](85-mcp.md).
