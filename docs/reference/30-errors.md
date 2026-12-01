---
title: Errors and exit codes
icon: lucide/triangle-alert
weight: 30
---
# Errors and exit codes

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | success |
| `1` | any error: usage, validation, Odoo, network, configuration |

## The error envelope

With `--json` or `--format json|jsonl`, a failure prints exactly one JSON
object on **stdout**, nothing on stderr, and exits with `1`:

```console
$ odoo-work-cli entries delete 999 --json
--8<-- "docs/assets/cli/error-not-found.txt"
$ odoo-work-cli entries add --project-id 1 --hours abc --description x --json
--8<-- "docs/assets/cli/error-validation.txt"
```

`kind` is stable and meant for branching. `message` is for humans and may
change. Schema: `error.schema.json`.

An `ambiguous` error also has `candidates`, the records the name matched, as
`id`, `name` and, for a record that belongs to a company, `company` and
`company_id` (the first 25; the message says how many there are). Projects
of different companies often share a name:

```console
$ odoo-work-cli entries add --project or --date 2026-04-09 --hours 1 --description "Review ranking" --dry-run --json
--8<-- "docs/assets/cli/entries-add-ambiguous.txt"
```

Without JSON output, the error goes to stderr as `Error: …`; usage errors add
the command's usage.

### Batch details

A batch (`entries add --file` / `--entries`, `entries import`, the MCP tools
`entries_add_batch` and `entries_import`) adds `details` to the envelope: one
object per input line concerned, with `line` (1-based line, or array
element), `message`, and `kind` when the line failed (and `date` for a finding
about a whole day, see below). Other errors have no
`details`.

- Invalid lines: the envelope is `validation`, with one detail per invalid
  line; nothing was written. A detail's `kind` is `validation`, or for a
  project or task name `not_found` (no match) or `ambiguous` (several
  matches, listed in the detail's `candidates` as above).

    ```json
    --8<-- "docs/assets/cli/entries-add-batch-invalid.txt"
    ```

- `--if-unbooked` (`if_unbooked`) and a day that has entries: the envelope is
  `validation` and nothing was written. There is one detail per booked day,
  oldest first, with `date`, `kind` `validation`, a `message` naming the booked
  hours and the day's lines, and in `line` the first of them.

- A write that failed midway: the envelope has the kind of that write (e.g.
  `network`). The lines written before it have a detail with `entry_id` and
  the message `created` (kept) or `created and deleted again`
  (`--all-or-nothing`); the failed line has its `kind` and message.

## Kinds

| Kind | Meaning | What to do |
| --- | --- | --- |
| `auth` | Authentication failed: wrong API key or login password, TOTP rejected | Fix the credentials; do not retry |
| `access_denied` | Authenticated, but Odoo's access rules forbid it (e.g. `clock edit` without Attendance Officer rights) | Ask an administrator; see [Permissions](../how-to/30-clock-in-out.md#permissions) |
| `not_found` | The record does not exist or is not visible (entry, attendance record, employee) | Look the ID up again |
| `ambiguous` | A project or task name matches several records; `candidates` lists them | Pick one and pass its ID (or a longer name); ask the user when unsure |
| `validation` | Invalid input: unknown flag, bad argument, malformed date, time or hours, a time in the future, an unknown project, a value Odoo rejects | Fix the input; the message says what |
| `conflict` | Contradicts the current state: `clock in` while clocked in, `clock out` while not, `clock edit --create-only` on a day with a record, `clock add` overlapping a record | Re-read the state (`clock list`, `clock status`) and decide |
| `network` | Odoo cannot be reached: DNS, connection refused, timeout, TLS | Retry once, then check the URL and network |
| `config` | The local configuration is missing or invalid (no config file, no URL, a secret the command needs not set anywhere; reported before any Odoo call) | Fix the config; see [Configuration](40-configuration.md) |
| `secrets_locked` | 1Password is locked or unreachable, so `op://` references the command needs could not be resolved (after the 1Password timeout, default 5 s; `op_timeout`, `ODOO_OP_TIMEOUT`; the message names it); reported before any Odoo call | Unlock 1Password, or raise the timeout if the approval needs longer; `odoo-work-cli doctor` shows which secrets are missing |
| `internal` | Anything else: an unexpected Odoo response or a bug | [Report it](https://github.com/seletz/odoo-work-cli/issues) |
