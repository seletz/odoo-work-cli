---
title: Close a day as an agent
icon: lucide/calendar-check
---
# Close a day as an agent

How a coding agent books a whole day: check the secrets, import the working
time that [total-recall](https://github.com/seletz/total-recall) estimates,
add what it cannot see, preview, book and check. The user approves once, before
the only write. Each step builds on
[Book a day in one go](25-book-a-day.md); you can follow the same steps by
hand.

In this example Wednesday, 8 April 2026 has 8:00 of attendance and nothing
booked. The outputs come from the [fake backend](70-test-without-odoo.md),
which reads `[[mapping]]` only from a file given with `--config`. With your own
Odoo the mappings come from your config files, so no `--config` is needed. Only
the `doctor` output in step 1 shows a real setup (the fake needs no secrets):
server settings in a config file, the API key in `ODOO_PASSWORD`, no login
password.

## Before you start: map the categories

Each total-recall category needs a
[`[[mapping]]`](../reference/40-configuration.md#mapping) to a project and,
optionally, a task. The ones of this example:

```toml title="mapping.toml"
--8<-- "internal/docsgen/fixtures/mapping.toml"
```

## 1. Check the secrets

```console
$ odoo-work-cli doctor --require api
--8<-- "docs/assets/cli/doctor-require-api.txt"
```

Everything below needs only the `api` group, so the missing web password does
not matter here. If the command fails with `secrets_locked`, the agent stops
and asks the user to unlock 1Password; on `config` something is not set up.
Neither is worth a retry. See [1Password prompts](87-1password-prompts.md).

## 2. Look at the day

```console
$ odoo-work-cli day --date 2026-04-08
--8<-- "docs/assets/cli/close-day-before.txt"
```

*Unbooked* is what the day still needs. Entries that are already listed must
not be booked a second time. The dry run of step 5 warns again when the day has
entries.

## 3. Turn the working time into a batch

Save the estimate of the day, then print it as a batch.

```sh
total-recall stats --worktime --since 2026-04-08 --until 2026-04-08 --json > worktime.json
odoo-work-cli entries import --worktime worktime.json --emit-batch > day.jsonl
```

`--emit-batch` writes nothing and asks neither Odoo nor 1Password. The batch is
standard output, so it lands in `day.jsonl`:

```json title="day.jsonl"
--8<-- "docs/assets/cli/close-day-emit-batch.txt"
```

Warnings go to standard error. This one says that `scratch-repo` has no
category rule in total-recall; the agent shows it to the user, who may not want
to book that time:

```text
--8<-- "docs/assets/cli/close-day-emit-batch-warning.txt"
```

If a category has no mapping, the command fails and names every unmapped one;
see [Import the day](25-book-a-day.md#import). Time of a mapping with
[`skip = true`](25-book-a-day.md#patterns) is not in the batch and is listed on
standard error (`Skipped (skip = true): …`), which the agent shows too. The
descriptions come from the booking texts or from the
[description templates](25-book-a-day.md#descriptions) of the mappings.

## 4. Add what total-recall cannot see

Meetings and work without an agent leave no trace. The agent asks the user what
is missing and appends one line per entry. Batch lines name the project and
task by name or alias (`project`, `task`), or by ID (`project_id`, `task_id`,
[find them](40-find-projects-and-tasks.md)); the dry run says how each name
was resolved:

```sh
cat >> day.jsonl <<'EOF'
--8<-- "internal/docsgen/fixtures/meeting.jsonl"
EOF
```

## 5. Preview and ask

```console
$ odoo-work-cli entries add --file day.jsonl --dry-run
--8<-- "docs/assets/cli/close-day-dry-run.txt"
```

Check for a warning that the day is
[already booked](25-book-a-day.md#already-booked) ("already booked 10:30, this
adds 9:30"): it shows a day booked before even when no description matches.
Then check the possible duplicates, if any are listed, and the last line: the batch,
what is already booked, the attendance and what stays unbooked after the batch.
Here the day comes out exactly. A negative last number means more booked than
attended. The agent shows this output to the user and waits for approval.

## 6. Book

```console
$ odoo-work-cli entries add --file day.jsonl
--8<-- "docs/assets/cli/close-day-book.txt"
```

When the day was empty in step 2, add `--if-unbooked`: if entries have appeared
since, nothing of that day is written. Add `--all-or-nothing` to have the entries of this run deleted again if a later
write fails. Do not run the command a second time without looking at the day:
it would book everything twice.

## 7. Check the day

```console
$ odoo-work-cli day --date 2026-04-08
--8<-- "docs/assets/cli/close-day-day.txt"
```

*Unbooked* is `0:00`: the day is closed.

## With JSON and over MCP

An agent adds `--json` to every command and branches on the
[error kind](../reference/30-errors.md); `--emit-batch` is the exception, its
output is JSON Lines already and it takes no `--json`.

Over [MCP](85-mcp.md) the tools are `doctor`, `day`, `entries_import` and
`entries_add_batch`. There is no tool for `--emit-batch`: call
`entries_import` with `dry_run` to get the proposals, and after approval either
import the file as it is and book the missing entries with
`entries_add_batch`, or send all lines in one `entries_add_batch` call. The
second way needs one write, so it is the one that can be all or nothing. Both
tools take `if_unbooked` and return the `warnings`; `entries_import` also
returns `skipped`.
