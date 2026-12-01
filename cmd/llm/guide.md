---
name: odoo-work-cli
description: Read and write Odoo 17 timesheets (project/task bookings) and attendance (clock in/out) with the odoo-work-cli CLI. Use when the user asks to book hours, backfill or check working time, or look up Odoo projects and tasks.
---

# odoo-work-cli

`odoo-work-cli` manages Odoo timesheet entries and attendance records. This guide is printed by `odoo-work-cli llm --skill`; it matches the installed binary.

## Ground rules

- **Always pass `--json`** and parse stdout only. Table output is for humans.
- Exit code is `0` on success and `1` on any error. With `--json` (or `--format json|jsonl`) an error is printed on **stdout** as `{"error":{"kind":"…","message":"…"}}`, and nothing goes to stderr. Branch on `kind`, not on the message.
- Look IDs up, never guess them (projects and tasks may also be [named](#names-instead-of-ids)): project and task IDs via `projects` / `tasks`, entry IDs via `entries`, attendance IDs via `clock list`.
- Check state before you write (`clock list`, `entries --date`), and show the user what you are about to change when it overwrites something.
- Never retry a failing write in a loop. Read the error kind (see below) and decide.
- Do not use the `tui` command: it is interactive.

## Commands

Global flags on every command: `--config FILE` (config file path, skips discovery; almost nobody needs it) and `--backend odoo|fake` (see [Testing without Odoo](#testing-without-odoo)).

Dates are `YYYY-MM-DD`, weeks are ISO weeks `YYYY-Www` (`2026-W38`). Hours are decimal (`2.5`) or `H:MM` (`2:30`). Times are entered in the **local** timezone.

### Reading

- `odoo-work-cli whoami --json`: the current user.
- `odoo-work-cli projects [--search TEXT] --json`: projects with their IDs. `--search` is a case-insensitive substring match on the project name or the customer, done by Odoo. Prefer it over fetching all projects and filtering yourself. No match gives `[]`. Example: `odoo-work-cli projects --search 2026-0042 --json`.
- `odoo-work-cli tasks [PROJECT] [--search TEXT] --json`: tasks, optionally of one project, given as argument or `--project` (ID or name). `--search` is a case-insensitive substring match on the task name, combined with the project ID. Examples: `odoo-work-cli tasks 42 --json`, `odoo-work-cli tasks 42 --search review --json`.
- `odoo-work-cli timesheets [--week YYYY-Www] --json`: weekly summary (default: current week).
- `odoo-work-cli entries [--week YYYY-Www | --date D] [--project NAME] [--task NAME] [--status S] --json`: individual timesheet entries. `--date` overrides `--week`. `--project` and `--task` are case-insensitive substrings (a number is an ID, an alias stands for its IDs); `--status` is the validation status (`draft`, `validated`, …). Example: `odoo-work-cli entries --date 2026-09-14 --json`.
- `odoo-work-cli fields MODEL`: field metadata of an Odoo model (debugging only), e.g. `odoo-work-cli fields project.project`.

- `odoo-work-cli day [--date D | --since D [--until D] | --week YYYY-Www] [--totals] [--skip-empty] --json`: one day (default today) in one call: `periods` (attendance records; `worked_hours` of a running one counts until now), `groups` (timesheet entries by project and task, each with a subtotal and its `entries`), `attended_hours`, `booked_hours`, `unbooked_hours` (attended minus booked), each also as `..._minutes`, and `overbooked` (`true` when more is booked than attended, `unbooked_hours` is then negative). Without a range the result is one object; with `--since` (`--until` defaults to today, at most 366 days) or `--week` (Monday to Sunday) it is an array with one object per day. With a range, `--skip-empty` leaves out days without periods and entries, and `--totals` changes the result to `{"days":[…],"total":{…}}` (schema `day_totals`): `total` has the same hours, minutes and `overbooked` over all days; it is net, so check the days too. Prefer `day` over `clock list` plus `entries --date` to check a day before and after booking. A record belongs to the day of its check-in; today also holds a running record of an earlier day. `attended_hours` is counted like `clock status` (`worked_hours`, which excludes lunch, plus the running time). Configured timesheet filters apply, as for `entries`. Example: `odoo-work-cli day --week 2026-W38 --skip-empty --totals --json`.

### Timesheet entries

- `odoo-work-cli entries add --project P [--task T] --hours H --description "…" [--date D] --json`: create an entry. `--project` (or `--project-id N`; `--task-id N` for the task), `--hours` and `--description` are required; `--date` defaults to today. Example: `odoo-work-cli entries add --project-id 42 --task-id 10 --date 2026-09-14 --hours 2:30 --description "Code review" --json`. Add `--dry-run` to show the proposal without writing it (see below).
- `odoo-work-cli entries add --file FILE [--dry-run] [--all-or-nothing] --json`: book several entries in one call, e.g. a whole day. `FILE` is JSON Lines (one object per line) or a JSON array; `-` reads stdin, and `--entries JSON` takes the same text inline. Each object: `date` (`YYYY-MM-DD`, default today), `project_id` or `project`, `task_id` or `task` (optional), `hours` (number or `"H:MM"`), `description`; other fields are a `validation` error. `project` and `task` take a name, alias or ID like `entries add --project`/`--task` (one form per field and line; a task name is matched within the line's project), resolved once for the whole batch. Every line goes through every check (parse, values, project and task) before anything is written; all invalid lines come in one `validation` error whose `details` list `{"line":N,"kind":"…","message":"…"}` per line (kind `validation`, or `not_found` / `ambiguous` with `candidates` for a name), and nothing is written. `--dry-run --json` prints one object: `entries` (the `entry_dry_run` proposals plus `line` and `resolved_by`; `duplicates` holds existing entries and `{"line":N}` for another line of the batch with the same day, project, task and description) and `days` (per day `hours` of the batch, `booked_hours` already in Odoo, `attended_hours`, `unbooked_hours` = attended − booked − batch; each also as `…minutes`). Without `--dry-run` the created entries, one per line in order. If a write fails midway, the error has that write's kind and `details` with the `entry_id` of every line already created; `--all-or-nothing` deletes those again. `--file`/`--entries` cannot be combined with `--project-id`, `--task-id`, `--project`, `--task`, `--date`, `--hours` or `--description`.
- `odoo-work-cli entries import --worktime FILE [--date D] [--dry-run] [--all-or-nothing] [--if-unbooked] [--description-template T] --json`: book the working time estimated by total-recall. `FILE` is the output of `total-recall stats --worktime --json` (`-` reads stdin); `--date` takes one day of it, otherwise every day is imported. One entry per day and category with time: project and task from the `[[mapping]]` of the configuration (`project_id`/`task_id`, or `project`/`task` by name or alias, resolved like batch lines; `--emit-batch` keeps the names), as description the first of: the mapping's `description`, `--description-template T` (so only for mappings without their own), else the category's `text` (templates take the placeholders `{text}`, `{category}`, `{projects}`, `{refs}`; text in `[...]` is dropped when a placeholder inside it is empty, e.g. `{category}[: {refs}]`; `[[`/`]]` are literal brackets; other braces, sections without a placeholder and unbalanced or nested brackets are errors; a result over 500 characters is cut, with a `description_truncated` entry in `warnings` naming the `line`), `rounded_seconds` as hours; categories with 0 time are left out. A mapping's `category` is the exact name or a glob (`*` any characters, also `/`; `?` one character); the exact name wins, and a category that several globs match is a `validation` error naming them. A mapping with `skip = true` (no project) deliberately does not book its categories: they are in `skipped` (`day`, `category`, `hours`; `[]` if none; with `--emit-batch` on standard error), which you show to the user. Categories without a mapping give one `validation` error naming all of them and nothing is written: ask the user which project they belong to, never guess. With `--json` the result is one object `{"dry_run":…, "entries":[…], "days":[…], "uncategorized":[…], "skipped":[…], "warnings":[…]}`: `entries` and `days` as in `entries add --file` (proposals and day summary with `--dry-run`; otherwise the created entries and `days` `[]`). `uncategorized` is a warning, not an error: time of projects without a category rule in total-recall (`day`, `project`, `category`, `hours`, `text`, `line` = the entry that books it, counted from 1, or `null` = not booked). Show it to the user before writing. Everything else (checks, duplicates, `--all-or-nothing`, errors) is as for `entries add --file`; line numbers are the lines of the produced batch. The estimate lacks meetings: `odoo-work-cli entries import --worktime FILE --emit-batch > day.jsonl` prints that batch as JSON Lines (no connection to Odoo, no `--json`, `--dry-run` or `--all-or-nothing`); append the missing lines and book with `entries add --file day.jsonl`. Importing a day twice books it twice: check the `duplicates` of the dry run.
- **Already booked days** (`entries add --file`/`--entries` and `entries import`): a batch dry run and a write warn per day that already has entries ("2026-09-14: already booked 10:30, this adds 9:30"). With `--json`, a dry run has `days[].already_booked` and `warnings` (`{"kind":"already_booked","date":…,"line":null,"message":…}`, `[]` if none); `entries import` has `warnings` after a write too, while the write of `entries add --file` (a list of entries) prints them on standard error. Different descriptions give no `duplicates`, so look at the warnings: they are what shows a day imported twice. `--if-unbooked` is all or nothing: if any day of the batch has entries, **nothing is written** (not even the free days) and the command fails with `validation` naming those days with their booked hours; `details` has one object per booked day: `date`, `line` (its first line) and a message listing its lines. With `--dry-run` it fails exactly the same way. To book the free days, leave the booked ones out of the batch (`entries import --date D` takes one day) after asking the user. Invalid lines are reported first.
- `odoo-work-cli entries update ID [--hours H] [--description "…"] [--date D] [--project P | --project-id N] [--task T | --task-id N] --json`: change an entry; only the flags you set are sent. Example: `odoo-work-cli entries update 100 --hours 1:15 --json`. `--dry-run` shows the merged result without writing.
- `--dry-run` (on `entries add` and `entries update`): runs the full validation, resolves project and task (an unknown ID gives the same error kind as the real call), and checks that the task belongs to the project (`validation` otherwise) and prints the entry that would be written; **nothing is written**. With `--json` it is the `entry` object plus `"dry_run": true` and `duplicates` (entries of the same day with the same project, task and description; `[]` if none); `id` is `null` for `add`. `employee`, `status` and `company` are only known after Odoo stored the entry and may be `null`.
- `odoo-work-cli entries delete ID --json`: delete an entry. Prints the entry as it was before deletion. A wrong ID gives `not_found` before anything is written.

### Names instead of IDs

`--project` and `--task` of `entries add` and `entries update`, and `--project` (or the argument) of `tasks`, take an ID or a name. A number is an ID. Else a configured alias applies, which therefore wins over a project or task named exactly like it (an alias whose target does not exist is `not_found` and named) (the user's `[aliases]` table, e.g. a short name for a project and task; see `config --merged`). Else the text is matched against the names, ignoring case: the one record named exactly so, else the one whose name contains it. Tasks are matched within the project (for `update` without `--project`: the entry's project). Nothing is written when this fails:

- no match: `not_found`;
- several: `ambiguous`; the error has `candidates` (`id`, `name`, and `company`, `company_id` when the record has one). Ask the user which one is meant and pass its ID.

The result of `entries add` and `update` (and of the dry run) has `resolved_by`: `{"project": …, "task": …}` with `id`, `alias`, `exact` or `substring`, or `null` for one you did not refer to. Check `substring` matches against what the user asked for.

A name may match a different record later (a new project appears), so confirm the resolved `project` and `task` of the `--dry-run` output with the user.

### Attendance

- `odoo-work-cli clock status --json`: is the user clocked in, and today's periods.
- `odoo-work-cli clock in [--at TIME] --json`: start an attendance period now. `--at` backdates it (`HH:MM` today, or `YYYY-MM-DD HH:MM`); `--at` needs Attendance Officer rights.
- `odoo-work-cli clock out [--at TIME] --json`: end the running period; same `--at` rules. Example: `odoo-work-cli clock out --at "2026-09-14 17:15" --json`.
- `odoo-work-cli clock list [--date D | --week YYYY-Www] --json`: the records of a day (default today) or week, oldest first, each with ID, check-in, check-out and `worked_hours`. A record belongs to the day of its **check-in**. `--date` and `--week` together is a `validation` error. No records gives `[]`.
- `odoo-work-cli clock edit [--in TIME] [--out TIME] [--date D] [--id N] [--create-only] --json`: change or create a day's record. Needs at least one of `--in`/`--out`. Rules:
  - exactly one record on the day: it is **updated**;
  - no record: it is **created**, but only if both `--in` and `--out` are given;
  - several records: fails with `validation`; repeat with `--id N`;
  - `--create-only`: never overwrites. If the day already has a record the command changes nothing and fails with `conflict` (the message names the existing record). Requires both `--in` and `--out`; cannot be combined with `--id`.
  - `TIME` is `HH:MM` (on `--date`, default today) or `YYYY-MM-DD HH:MM`. Future times are rejected. Check-out must be after check-in.
  - Example: `odoo-work-cli clock edit --date 2026-09-14 --in 08:00 --out 16:30 --create-only --json`.

### Attendance: several records per day (`clock add`)

- `odoo-work-cli clock add --in TIME --out TIME [--date D] --json`: **always creates a new record**, also on a day that already has records (a day with a break is two records). Needs both `--in` and `--out`; `TIME` rules as for `clock edit`. Accepts `--format`/`--json`; returns the created record (`attendance` fields).
  - If the new span overlaps an existing record it fails with `conflict`, changes nothing, and the message names the overlapping record (ID and times). Checked: the day's records, a record from the day before that runs past midnight, and a running record (no check-out).
  - Touching edges are fine: `--out 12:00` on one record and `--in 12:00` on the next do not overlap.
  - Needs Attendance Officer rights, like `clock edit` (`access_denied` otherwise).
  - Example: `odoo-work-cli clock add --date 2026-09-14 --in 13:00 --out 17:30 --json`.

Which attendance write to use:

| Goal | Command |
| --- | --- |
| Add a record, keep what is there (day with a break, a missing half day) | `clock add` |
| Fill a day that must be empty; never touch an existing day | `clock edit --create-only` |
| Correct the times of an existing record | `clock edit` (with `--id N` when the day has several) |

### Setup and meta

- `odoo-work-cli config [--merged]`: show discovered config files, or the merged config (secrets omitted). `odoo-work-cli config install` writes a default config file. Do not edit config on your own; ask the user.
- `odoo-work-cli doctor [--require api|web] --json`: which secrets are resolvable and from where (`env`, `op`, `config`, `none`), never their values, without connecting to Odoo. `ready.api` covers every Odoo command, `ready.web` also `clock in|out` without `--at`. With a locked 1Password `op.state` is `locked` and the exit code is still 0; `--require web` instead fails with `secrets_locked` or `config`. Run it **before** a series of writes and, if a group you need is not ready, ask the user to unlock 1Password once.
- `odoo-work-cli llm --skill`: print this guide. Needs no config or connection.
- `odoo-work-cli tui [--week YYYY-Www]`: interactive terminal UI. Not for agents.
- `odoo-work-cli completion`: shell completion scripts (not useful for agents).
- `odoo-work-cli --version`: print the installed version. To update a Homebrew install run `brew update && brew upgrade odoo-work-cli`; `brew upgrade` alone does not see a new release until `brew update` has refreshed the tap. Check the version afterwards with `odoo-work-cli --version`. Ask the user before updating.

## Output formats

Commands that list or write data (`projects`, `tasks`, `timesheets`, `entries` and its subcommands, `whoami`, `doctor`, `day`, `clock in|out|status|list|edit`) accept `--format table|json|jsonl` and `--json` (same as `--format json`). `--json` together with `--format table` is a `validation` error. `fields`, `config`, `llm` and `tui` have no JSON output.

- `json`: one JSON value. List commands print a top-level array, write commands the written object.
- `jsonl`: one object per line.
- **An empty result is `[]`** in both `json` and `jsonl`, never empty output.
- Names are snake_case. Fields may be added but are never renamed or removed. IDs are numbers; an unset optional value is `null`, never `0` or `""`. Durations come as `hours` and rounded `minutes`. Times are RFC 3339 with the local offset.
- `clock edit --json` returns the record as it is **now**, plus `before`: the record as it was, or `null` if the edit created it. Use `before` to tell the user what you overwrote.

Fields per object (`?` = may be absent):

{{SCHEMAS}}

## Errors

Envelope: `{"error":{"kind":"<kind>","message":"<text>"}}`, exit code 1; a batch (`entries add --file`) adds `details`, one object per line concerned. Kinds:

{{ERROR_KINDS}}

## Workflows

### Check what is booked

```sh
odoo-work-cli day --week 2026-W38 --totals --json
```

A day with `attended_minutes` 0 on a workday may be forgotten attendance; a positive `unbooked_minutes` is time still to book; `overbooked: true` is a double booking or missing attendance. Show the user, do not fix it on your own.

### Backfill attendance for a day

1. `odoo-work-cli clock list --date 2026-09-14 --json`. `[]` means nothing is recorded.
2. `odoo-work-cli clock edit --create-only --date 2026-09-14 --in 08:00 --out 16:30 --json`.
3. On `conflict` the day already has a record: nothing was changed. Show the user the existing record (`clock list` output) and ask whether to keep it. Only if they say to replace it, run `clock edit --id N --in … --out …` (this overwrites; report `before`).

Always use `--create-only` when backfilling; do several days one by one and stop on the first unexpected error.

### Day with a break

1. `odoo-work-cli clock list --date 2026-09-14 --json` to see what is there.
2. `odoo-work-cli clock add --date 2026-09-14 --in 08:00 --out 12:00 --json`.
3. `odoo-work-cli clock add --date 2026-09-14 --in 13:00 --out 17:30 --json`.
4. `odoo-work-cli clock list --date 2026-09-14 --json` shows both records.

On `conflict` nothing was written: show the user the record named in the message and ask. Do not "fix" an overlap with `clock edit` unless the user says which record is wrong. If the day already has one record (e.g. 08:00–12:00), only step 3 is needed.

### Book timesheet entries

If the user named the project and task (or uses an alias), skip steps 1 and 2 and pass `--project` and `--task` in step 4.

1. Find the project: `odoo-work-cli projects --search TEXT --json` (TEXT is part of the project name or customer, e.g. an order number), pick the `id`. Do not fetch all projects.
2. Find the task: `odoo-work-cli tasks PROJECT_ID --json`, or narrow it with `--search TEXT`, pick the `id` (optional).
3. Check the day: `odoo-work-cli day --date 2026-09-14 --json` shows what is already booked (`groups`, to avoid duplicates) and `unbooked_hours`.
4. Show a proposal: `odoo-work-cli entries add --project-id 42 --task-id 10 --date 2026-09-14 --hours 2:30 --description "…" --dry-run --json`. Nothing is written. Show the user the project, task, hours and description, and any `duplicates`, and wait for their approval.
5. Book: run the same command without `--dry-run`.
   For several entries (a whole day), write them to a JSONL file and use `entries add --file day.jsonl --dry-run --json`, then the same without `--dry-run` (add `--all-or-nothing` to avoid a half-booked day): one review, one write.
6. Verify with `odoo-work-cli day --date 2026-09-14 --json`: `unbooked_hours` is what the user expects.
7. Fix a mistake with `entries update ID …` (preview it with `--dry-run`), remove with `entries delete ID`.

Ask the user when the project or task is ambiguous; do not pick one.

## MCP server

If your host connects to MCP servers, you can use the same commands as MCP tools instead of shell calls.

- `odoo-work-cli mcp`: an MCP server on stdin/stdout, started by the MCP client. Each tool is one command, run with `--json`: same fields, same error kinds. Read tools: `whoami`, `doctor`, `projects`, `tasks`, `entries`, `timesheets`, `clock_status`, `clock_list`, `day`. Write tools: `entries_add`, `entries_add_batch` (`entries` is the array of line objects of `entries add --file`), `entries_import`, `entries_update`, `entries_delete`, `clock_in`, `clock_out`, `clock_add`, `clock_edit`. Arguments are named like the flags with `_` for `-` (`project_id`, `dry_run`, `create_only`); IDs are integers (`project` and `task` also take names), `hours` is a number or `"H:MM"`.
- `--read-only` serves only the read tools.
- A failed call is a tool result with `isError: true` and the error envelope above, never a protocol error. Results over 32 KiB come in pages (`cursor`).
- Config and secrets load on the first tool call; a locked 1Password gives `secrets_locked` for that call, and the next call tries again. Once resolved, the secrets are kept for the life of the server; an `auth` error discards them and the next call resolves again. Calling `doctor` first is that one 1Password prompt: when 1Password answers, its result is kept for the following calls.
- `--secrets eager` (env `ODOO_WORK_CLI_MCP_SECRETS`) resolves them at server start instead; the default is `lazy`.
- `odoo-work-cli mcp print [--binary PATH] [--command] [--read-only]`: print the client configuration (`mcpServers` JSON, or with `--command` the `claude mcp add` line). Writes nothing.

## Testing without Odoo

Use this to try commands or rehearse a workflow. Never use it for the user's real bookings.

- **Fake backend:** `ODOO_WORK_CLI_BACKEND=fake` (or `--backend fake`) runs every command against an offline fake: no network, no config discovery, no 1Password (only the `[aliases]` and `[[mapping]]` of a `--config FILE` are read). Its projects, tasks, entries and attendance records are **made up** and have nothing to do with the user's Odoo. Writes persist in a state file (`ODOO_WORK_CLI_FAKE_STATE`, default `$TMPDIR/odoo-work-cli-fake-state.json`), so list → add → list works across calls. Delete the file to reset to the seed data. Error kinds match the real backend (`not_found`, `conflict`, `validation`). Differences: `worked_hours` has no lunch deduction, configured filters are ignored, no access rights.
- **Real Odoo without 1Password:** when the env vars `ODOO_URL`, `ODOO_DATABASE`, `ODOO_USERNAME`, `ODOO_PASSWORD` (and, for plain `clock in|out`, `ODOO_WEB_PASSWORD`, `ODOO_TOTP_SECRET`) are set, 1Password is not asked for them. `ODOO_WORK_CLI_NO_OP=1` ignores `[op_secrets]` completely; a missing field is then a `config` error that names the env var.

## Pitfalls

- **`clock edit` changes an existing record** instead of adding a new one when the day already has exactly one. To add without risk of overwriting, use `--create-only`.
- **A check-out after midnight** (a shift that ends the next day) only works with the full format on `--out`: `--in "2026-09-14 22:00" --out "2026-09-15 01:30"`. A bare `HH:MM` means the same day as `--date`, and check-out must be after check-in. `clock list` shows such a record on its check-in day.
- **Attendance writes need rights.** `clock edit` and `clock in|out --at` write `hr.attendance` directly and require the Attendance Officer access right **and** the user set as their own attendance manager (`attendance_manager_id` on the employee). Without it you get `access_denied`. This is an Odoo admin task: tell the user, do not try to work around it. Plain `clock in`/`clock out` (no `--at`) work for everyone.
- **Locked 1Password**: secrets come from 1Password. When it is locked or the approval is not given in time, the CLI fails after about 5 s (`op_timeout = "30s"` in the config or `ODOO_OP_TIMEOUT`, which wins, change that; the message names the timeout used and `doctor` shows it in `op.timeout` and `op.timeout_source`) with `secrets_locked`, before any Odoo call. Every CLI call is its own process and asks 1Password anew, so in a loop some calls can fail while the unlock prompt is open and later ones succeed. Stop and ask the user to unlock it; check with `doctor --require web|api`. Do not retry in a loop. Each command resolves only the secrets it needs: reads need the API key group, `clock in|out` without `--at` also the login password (and the TOTP secret with 2FA). If the credentials are in env vars, `ODOO_WORK_CLI_NO_OP=1` skips 1Password.
- `worked_hours` excludes the lunch break of the working calendar, so it can be shorter than check-out minus check-in.
- Future times are rejected; plain `clock in` records "now".
- The CLI talks to whatever Odoo instance the config points to; writes are real bookings. Confirm with the user before bulk changes.
