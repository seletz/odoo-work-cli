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
{"date":"2026-04-07","project":"internal","task":"meetings","hours":1,"description":"Weekly sync"}
```

| Field | Required | Value |
| --- | --- | --- |
| `date` | no | `YYYY-MM-DD`; default today |
| `project_id` or `project` | yes | the project: its ID, see [Find projects and tasks](40-find-projects-and-tasks.md), or with `project` an ID, an [alias](../reference/40-configuration.md#aliases) or (a part of) its name |
| `task_id` or `task` | no | a task of that project, by ID, or with `task` by ID, alias or name |
| `hours` | yes | a number (`4.5`) or `"H:MM"` (`"2:30"`), greater than zero |
| `description` | yes | what was done |

Blank lines are skipped; any other field is an error.

`project` and `task` resolve like `entries add --project` and `--task`: a
number is an ID, then an alias, then the exact name, then a unique part of the
name, ignoring case; a task name is matched within the project of its line.
Give each one form: `project` and `project_id` in one line is an error. Use
names for lines you write by hand:

```json
{"date":"2026-04-07","project":"standup","hours":"0:15","description":"Daily"}
{"date":"2026-04-07","project":"portal","task":"code review","hours":2,"description":"Review the importer"}
```

The projects and tasks are listed once for the whole file. The dry run says
how each name was resolved (`, by alias`, `, by exact name`, `, by substring`;
with `--json` in `resolved_by`).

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

## Days that are already booked { #already-booked }

A dry run and a write warn about every day that already has entries, whatever
they say:

```text
Warning: 2026-04-07: already booked 8:00, this adds 1:30
```

Look at it even when no duplicate is listed: a duplicate needs the same
description, so a day imported a second time with other texts shows none. The
write warns before its first entry. With `--json` the dry run has
`days[].already_booked` and one entry in `warnings`
(`"kind": "already_booked"`); the write of `entries add --file` prints the
warning on standard error, because its output is the list of entries.

With `--if-unbooked`, a file is booked only if none of its days has entries:

```sh
odoo-work-cli entries add --file week.jsonl --if-unbooked
```

It is all or nothing, like the [checks of the lines](#when-a-line-is-wrong): if
any day has entries, **nothing** is written, not even the lines of the free
days. The command fails with a `validation` error:

```text
Error: --if-unbooked: 2026-04-07 already has entries (8:00 booked); nothing was written
```

Its `details` has one object per booked day, with the
[`date`](../reference/30-errors.md#batch-details), the first of its lines in
`line` and all of them in the message. With `--dry-run` the command fails the
same way. To book the free days, take the booked ones out of the file.
[Wrong lines](#when-a-line-is-wrong) are reported first. `entries import` takes
the same flag; its `--date` imports a single day.

## Book

```console
$ odoo-work-cli entries add --file day.jsonl
--8<-- "docs/assets/cli/entries-add-batch.txt"
```

`--file -` reads the lines from standard input; `--entries '…'` takes them
inline. A batch replaces `--project-id`, `--task-id`, `--project`, `--task`,
`--date`, `--hours` and `--description`; its lines name project and task
themselves.

## When a line is wrong

All invalid lines are reported at once, by line number, and nothing is
written. Every line that parses is also checked for its values and its
project and task, so one round shows every problem:

```console
$ odoo-work-cli entries add --file day.jsonl --json
--8<-- "docs/assets/cli/entries-add-batch-invalid.txt"
```

`details` has one object per line; see
[Errors](../reference/30-errors.md#batch-details). A name that matches no
project or task is `not_found` in its detail, a name that matches several is
`ambiguous`, with the matches in `candidates`; the error itself stays
`validation`. If Odoo cannot be reached,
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

## Import the day from total-recall { #import }

[total-recall](https://github.com/seletz/total-recall) estimates the working
time per day and category from your coding-agent sessions.
`entries import` turns that estimate into a batch.

### Map the categories

Say once where each category is booked, in a
[config file](../reference/40-configuration.md#mapping):

```toml
--8<-- "internal/docsgen/fixtures/mapping.toml"
```

`project` and `task` name the target by alias or name instead, resolved when
importing like the lines of a file:

```toml
[[mapping]]
category = "Category A"
project = "portal"
task = "code review"
```

### Preview and book

```sh
total-recall stats --worktime --since 2026-04-08 --until 2026-04-08 --json > worktime.json
odoo-work-cli entries import --worktime worktime.json --dry-run
odoo-work-cli entries import --worktime worktime.json
```

For a day with 8:00 of attendance and nothing booked yet, the dry run is
(on the [fake backend](70-test-without-odoo.md) add `--config` with the
mapping file):

```console
$ odoo-work-cli entries import --worktime worktime.json --dry-run
--8<-- "docs/assets/cli/import-dry-run.txt"
```

`--worktime -` reads the JSON from standard input. If the report covers
several days, all of them are imported; `--date 2026-04-10` takes one.

Each category of a day becomes one entry:

| Entry | From |
| --- | --- |
| date | the day |
| project, task | the `[[mapping]]` of the category; names and aliases are resolved, and one that matches no or several projects or tasks fails like a line of a file |
| description | the [template](#descriptions) of the mapping, else of `--description-template`, else the booking text of the category (`text`) |
| hours | the rounded time (`rounded_seconds`), as it is |

Categories without time are left out. If a category with time has no mapping,
nothing is written and the error lists **every** unmapped category; add the
mappings and run again. With only `Category A` mapped:

```console
$ odoo-work-cli entries import --worktime worktime.json --dry-run
--8<-- "docs/assets/cli/import-unmapped.txt"
```

### Descriptions { #descriptions }

The booking text of total-recall is raw: session titles and notes. A mapping
may shape it with a `description`, a fixed text or a
[template](../reference/40-configuration.md#mapping-description) with
`{text}`, `{category}`, `{projects}` and `{refs}`. Put text that only makes
sense with a value in square brackets: it is dropped when a placeholder inside
is empty. This one gives `Development (#31)`, or just `Development` on a day
without references:

```toml
[[mapping]]
category = "Category A"
project = "portal"
description = "Development[ ({refs})]"
```

For the mappings **without** a `description`, `--description-template` sets one
for a run. A mapping's own `description` wins; without either, the description
is the booking text (`{text}`):

```sh
odoo-work-cli entries import --worktime worktime.json --description-template "{category}: {text}" --dry-run
```

A description of more than 500 characters is cut, and the import warns. To
rewrite single descriptions, edit the [`--emit-batch`](#add-what-total-recall-cannot-see)
file.

### Patterns and skipped categories { #patterns }

Some categories change from day to day, for example a scratch workspace named
after the date. A `category` may be a pattern with `*` and `?`
([rules](../reference/40-configuration.md#mapping-glob)); a mapping with the
exact name still wins. To leave time out on purpose, give `skip = true`
instead of a project:

```toml
[[mapping]]
category = "~/Work/*/scratch-*"
skip = true
```

Nothing disappears silently: the import prints one line per skipped category
and day before the entries, and lists them in `skipped` with `--json` (with
`--emit-batch` on standard error):

```text
Skipped (skip = true): 2026-04-08  0:30  ~/Work/tmp/scratch-0408
```

If every category with time is skipped, there is nothing to book: the import
fails and names them.

From here the import is a batch like any other: the same checks, dry run with
possible duplicates, `--all-or-nothing` and JSON output as above. Line numbers
count the entries of the import. Importing a day twice books it twice, so read
the [already-booked](#already-booked) and duplicate warnings of the dry run, or
import with `--if-unbooked`. With `--json` the result is an
[object](../reference/20-json-output.md#entry_import) with `entries`, `days`,
`warnings`, `skipped` and `uncategorized`.

### Uncategorized time { #uncategorized }

A project without a `[worktime]` rule in total-recall is its own category,
named like the project; the report lists it under `uncategorized`. Its time is
mapped and booked like any other, but it may be something you did not mean to
book, or a rule that is missing. So every import warns, before anything is
written, as in the first line of the [dry run above](#preview-and-book).

`(NOT booked)` marks time that no line books, for example because it rounds to
zero or its category is [skipped](#patterns). The warning is no error. With `--json` it is in `uncategorized`, with
`--emit-batch` on standard error.

### Add what total-recall cannot see

Meetings and work without an agent leave no trace, so the estimate is a lower
bound. Print the batch instead of booking it, add lines, then book the file:

```sh
odoo-work-cli entries import --worktime worktime.json --emit-batch > day.jsonl
echo '{"date":"2026-04-08","project":"internal","task":"meetings","hours":"1:00","description":"Planning meeting"}' >> day.jsonl
odoo-work-cli entries add --file day.jsonl --dry-run
odoo-work-cli entries add --file day.jsonl
```

`--emit-batch` asks neither Odoo nor 1Password; a mapping by name stays a
name in the batch, and `entries add --file` resolves it. The whole flow with
its output, from the secrets check to the closed day, is in
[Close a day as an agent](27-close-a-day.md).

## Agents

For coding agents the MCP tool `entries_add_batch` does the same, with the
lines as the `entries` argument, and `entries_import` takes the path of the
worktime JSON as `worktime`; see [Connect an MCP client](85-mcp.md).
