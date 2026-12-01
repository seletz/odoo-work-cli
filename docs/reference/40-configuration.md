---
title: Configuration
icon: lucide/settings
weight: 40
---
# Configuration

Configuration comes from TOML files and environment variables. How the
layers combine and why: [Config layering](../explanation/config-layering.md).

## Files

| Order | File |
| --- | --- |
| 1 | `$XDG_CONFIG_HOME/odoo-work-cli/config.toml`, default `~/.config/odoo-work-cli/config.toml` |
| 2 | every `.odoo-work-cli.toml` from the filesystem root down to the current directory |
| 3 | `[op_secrets]`, resolved through 1Password |
| 4 | environment variables (highest priority) |

`--config FILE` skips 1 and 2 and loads only that file, then 3 and 4.

| Command | Does |
| --- | --- |
| `odoo-work-cli config` | list the files found, in merge order |
| `odoo-work-cli config --merged` | print the merged config, secrets left out |
| `odoo-work-cli config install` | write a commented default config to the global path |

## Top-level keys

| Key | Meaning |
| --- | --- |
| `url` | Odoo server URL, e.g. `https://odoo.example.com` |
| `database` | database name |
| `username` | login, usually an e-mail address |
| `bundesland` | German federal state for public holidays in the TUI; default `Baden-Württemberg` |
| `op_timeout` | how long the 1Password call that resolves `[op_secrets]` may take, including the approval prompt; default `5s`, see below |

`op_timeout` is a Go duration such as `"20s"` or `"1m30s"`, more than 0 and at
most `5m`; any other value is a `config` error. It applies to the CLI and the
MCP server. The environment variable `ODOO_OP_TIMEOUT` overrides it; an
invalid value of the variable is ignored with a warning (on stderr and in
`doctor`). It is a top-level key, so write it above the first `[table]`:

```toml
op_timeout = "20s"
```

A `password` key outside `[op_secrets]` is rejected at load time. Secrets
come from `[op_secrets]` or environment variables only.

## `[op_secrets]` { #op_secrets }

Each value is an `op://` reference, resolved by the 1Password CLI at startup,
or a plain value used as is.

| Key | Meaning |
| --- | --- |
| `url`, `database`, `username` | as above |
| `api-key` | Odoo API key (XML-RPC) |
| `password` | Odoo login password (web session: `clock in` / `clock out`) |
| `totp_secret` | TOTP secret, base32 or `otpauth://` URL (only with 2FA) |

```toml
[op_secrets]
api-key     = "op://Employee/odoo/api-key"
password    = "op://Employee/odoo/password"
totp_secret = "op://Employee/odoo/totp_secret"
```

Which credential is needed when: [Secrets per command](#secrets-per-command)
and [Secrets](../explanation/secrets.md).

## Secrets per command { #secrets-per-command }

Every command declares the secrets it needs (the SECRETS section of its
[reference page](commands/index.md)). Only those are resolved, and the command
checks them before any Odoo call: an `op://` reference that 1Password cannot
deliver (locked, or no `op` CLI on PATH) is `secrets_locked`, a secret that is
configured nowhere is `config`. Nothing reaches Odoo half-configured.

| Group | Secrets (`[op_secrets]` key / env var) |
| --- | --- |
| `api` | `url` / `ODOO_URL`, `database` / `ODOO_DATABASE`, `username` / `ODOO_USERNAME`, `api-key` / `ODOO_PASSWORD` |
| `web` | `password` / `ODOO_WEB_PASSWORD`; `totp_secret` / `ODOO_TOTP_SECRET` for accounts with 2FA (optional: missing is not an error) |

| Command | Needs |
| --- | --- |
| `projects`, `tasks`, `entries`, `entries add`, `entries update`, `entries delete`, `entries import`, `timesheets`, `day`, `fields`, `whoami` | `api` |
| `clock status`, `clock list`, `clock add`, `clock edit` | `api` |
| `clock in`, `clock out` | `api`, `web`; with an [`[attendance]`](#attendance) pin `web` is resolved when configured but required only when the pinned record is the one of your current company (see below) |
| `clock in --at`, `clock out --at` | `api` (XML-RPC write, no web session) |
| `tui` | `api`; `web` is resolved when configured but not required (only the clock toggle uses it) |
| `mcp` | `api` and `web`, resolved once per server; each tool call checks what its command needs |
| `doctor` | none: it reports every secret, see below |
| `entries import --emit-batch` | none (offline) |
| `config`, `llm`, `completion`, `mcp print` | none (offline) |

The declaration is static, but whether `clock in`/`clock out` use the web
session depends on the pin: Odoo tells which record is the one of your current
company only after the CLI connected. So with a pin the web secrets are
resolved if configured and not checked up front. When the pinned record is the
web session's after all, the command fails before it changes anything, with
`secrets_locked` or `config` as without a pin; otherwise it writes over
XML-RPC and never needs them.

`odoo-work-cli doctor` shows, per secret, whether it has a value and where it
comes from (`env`, `op`, `config`, `none`), never the value, plus
`ready.api` and `ready.web`, and the effective 1Password timeout with its
source (`env`, `config`, `default`). `doctor --require api|web` fails with
`secrets_locked` or `config` instead, for scripts and agents.

## `[aliases]` { #aliases }

Short names for booking targets, used wherever a command takes a project or
task as `NAME|ID` ([how to](../how-to/40-find-projects-and-tasks.md#aliases)).

```toml
[aliases]
go4         = "69"       # "PROJECT": a project ID
infomeeting = "69/928"   # "PROJECT/TASK": a task of a project
```

- An alias is looked up ignoring case, after IDs and **before names**, so it
  wins over a project or task named exactly like it. It is a whole word:
  `go` does not match the alias `go4`.
- The project and task of an alias must exist; using a dead alias is a
  `not_found` error that names it.
- The target holds IDs only. A project alone may also be a bare number
  (`go4 = 69`).
- A name must not be a number, empty, or begin or end with a space; two names
  must differ by more than case. An invalid table is a `config` error.
- Across config files the tables are merged; a child file's alias of the same
  name replaces the parent's.
- The [fake backend](../how-to/70-test-without-odoo.md) reads `[aliases]`
  and [`[[mapping]]`](#mapping) from a file given with `--config`, and no other
  config.

## `[attendance]` { #attendance }

Pins the employee record that attendance commands use (`clock status`,
`clock list`, `clock in`, `clock out`, `clock add`, `clock edit`, `day`, the
TUI and the MCP tools). Odoo has one employee record per company a user is
employed in; without a pin the CLI uses the one of your current company,
which is the one Odoo's attendance button acts on.

| Key | Meaning |
| --- | --- |
| `employee_id` | ID of the employee record, as `whoami` lists it |
| `company` | name of a company (ignoring case): the record of that company |

```toml
[attendance]
employee_id = 216
```

- Set one key, not both; a positive ID or a non-blank company. Anything else
  is a `config` error at load time.
- The pinned record must be one of yours. If it is not, or `company` matches
  several, attendance commands fail with `config` and list your records;
  `whoami` still runs and shows the problem as its warning.
- If the pinned record is not the one of your current company, `clock in`
  and `clock out` without `--at` do not use Odoo's attendance button (it
  would act on the other record): they write the record over XML-RPC at the
  current time, like `--at`, which needs the attendance officer right
  ([permissions](../how-to/30-clock-in-out.md#permissions)) but no login
  password. See [Secrets per command](#secrets-per-command).
- Across config files the closer file's table replaces the other one as a
  whole.

[How to: users with several employee records](../how-to/30-clock-in-out.md#users-with-several-employee-records).

## `[hours]` { #hours }

Limits for the colours of day and week totals in the TUI.

| Key | Default | Meaning |
| --- | --- | --- |
| `daily_low` | `6.0` | below: yellow |
| `daily_high` | `9.0` | above: red |
| `weekly_low` | `35.0` | below: yellow |
| `weekly_high` | `40.0` | above: red |

## `[company_colors]` { #company_colors }

Company name → colour of the row prefix in the TUI. A colour is an ANSI 256
colour number as a string (`"5"`) or a hex value (`"#ff8800"`). Companies not
listed use the default colour.

## `[keys]` { #keys }

Action → key or list of keys. See [TUI keys and views](50-tui-keys.md).

## `[[mapping]]` { #mapping }

Where [`entries import`](../how-to/25-book-a-day.md#import) books the working
time of a total-recall category: one table per category.

| Key | Required | Meaning |
| --- | --- | --- |
| `category` | yes | the category name as in the worktime JSON (case-sensitive), or a [glob](#mapping-glob) |
| `project_id` or `project` | yes, unless `skip` | the Odoo project ID, greater than zero; or `project`, an ID, an [alias](#aliases) or (a part of) the project name |
| `task_id` or `task` | no | a task ID of that project; or `task`, an ID, an alias or (a part of) the task name |
| `description` | no | a [template](#mapping-description) of the booking text; without it `--description-template`, else `{text}` |
| `skip` | no | `true`: do not book the category; leave out the five keys above |

```toml
[[mapping]]
category = "Category A"
project_id = 131
task_id = 982

[[mapping]]
category = "Category B"
project_id = 7
description = "{category}[ ({refs})]: {text}"

[[mapping]]
category = "Category C"
project = "standup"           # an alias, or a name

[[mapping]]
category = "~/Work/*/scratch-*"   # a glob
skip = true                       # not booked
```

### Description templates { #mapping-description }

The booking text of an imported entry comes from the first of these:

1. the `description` of its mapping;
2. `entries import --description-template` (MCP: `description_template`);
3. `{text}`, the booking text of the worktime.

So the flag fills in for the mappings without a `description`; it does not
replace one.

A template is fixed text, placeholders, or both:

| Placeholder | Value, for the category on that day |
| --- | --- |
| `{text}` | the booking text of the worktime |
| `{category}` | the category name (for a glob mapping the name, not the pattern) |
| `{projects}` | the names of its total-recall projects, comma-separated |
| `{refs}` | its references, for example issue numbers, comma-separated |

Text in square brackets is an **optional section**. It is dropped, brackets and
all, when any placeholder inside it has no value; otherwise it stays, without
the brackets. Write `[[` and `]]` for a literal `[` and `]`, also inside a
section; pairs are read from the left, and sections cannot be nested.

| Template | With refs `#31` | Without refs |
| --- | --- | --- |
| `{category}[: {refs}]` | `Category A: #31` | `Category A` |
| `{projects}[ ({refs})]` | `project-one (#31)` | `project-one` |
| `{category} ({refs})` | `Category A (#31)` | `Category A ()` |
| `[[{category}]] done` | `[Category A] done` | `[Category A] done` |

Outside a section a placeholder without a value is just empty. Space at the
start and end of the result is removed. An unknown placeholder, a single `{` or
`}`, a section without a placeholder, unbalanced or nested brackets and a blank
template are errors (`config` in a file, `validation` for the flag). A
description of more than 500 characters is cut to 500, ending in `…`, and the
import warns (`description_truncated`).

### Globs and `skip` { #mapping-glob }

A `category` with `*` or `?` is a pattern that has to match the whole category
name:

- `*` is any run of characters, also none, and it also crosses `/`;
- `?` is exactly one character;
- everything else stands for itself: there are no `[...]` sets, no escapes and
  `~` is not expanded.

A mapping with exactly the name of a category wins over every pattern. If
several patterns match a category and no mapping names it exactly, the import
fails with a `validation` error that names the patterns.

With `skip = true` the time of the matching categories is deliberately not
booked. The import lists it, per day and category, in its output and in
`skipped` of the JSON.

Each file is checked when it is loaded, by every command: a missing
`category`, no project, a non-positive `project_id`, a negative `task_id`,
`project` with `project_id` or `task` with `task_id`, a blank `project` or
`task`, `skip = true` with a project or task, a category (or pattern) mapped twice in one file and an unknown key (e.g. `taks`)
are `config` errors. Across files the mappings add up; the mapping of a later
file replaces the one of the same category. Whether project and task exist is
checked by the import, against Odoo; `project` and `task` are resolved there
with the [aliases](#aliases), and a name that matches no or several projects or
tasks fails that line (`not_found`, `ambiguous`).

`entries import` reads the mappings from the config files without secrets and
before it connects. With `--backend fake` it reads them only from a file given
with `--config`, as for `[aliases]`.

## `[models.<name>]` { #models }

Per-model settings for `project`, `task` and `timesheet`.

`filters` restrict every query of that model. They accumulate across config
files (AND); a child file's filter on the same field replaces the parent's.

```toml
[models.project]
filters = [
  { field = "company_id.name", op = "=", value = "Example Consulting" },
]

[models.task]
filters = [
  { field = "stage_id.name", op = "=", value = "In Progress" },
]
```

`op` is an Odoo domain operator: `=`, `!=`, `ilike`, `>`, `<`, `>=`, `<=`, …

`extra_fields` fetch additional Odoo fields; they show up as columns and in
`extra_fields` of the JSON output. Currently used for projects:

```toml
[models.project]
extra_fields = [
  { name = "product_owner", field = "x_studio_productowner", type = "many2one" },
]
```

`type` is the Odoo field type: `many2one`, `char`, `boolean`, `integer`,
`float`.

The TUI grid ignores `[models.timesheet]` filters and always shows all of
your own bookings, because entries on another company's project carry that
company's `company_id`. The `entries` and `timesheets` commands apply them.

## Environment variables

| Variable | Meaning |
| --- | --- |
| `ODOO_URL` | server URL |
| `ODOO_DATABASE` | database name |
| `ODOO_USERNAME` | login |
| `ODOO_PASSWORD` | the **API key** (XML-RPC) |
| `ODOO_WEB_PASSWORD` | the login password (web session) |
| `ODOO_TOTP_SECRET` | TOTP secret, base32 or `otpauth://` URL |
| `ODOO_WORK_CLI_NO_OP` | `1`: ignore `[op_secrets]`, never call `op` |
| `ODOO_OP_TIMEOUT` | timeout of the 1Password call, a Go duration of at most `5m`; overrides `op_timeout`; default `5s` |
| `ODOO_WORK_CLI_BACKEND` | `odoo` (default) or `fake`; `--backend` overrides it |
| `ODOO_WORK_CLI_FAKE_STATE` | state file of the fake backend |
| `ODOO_WORK_CLI_FAKE_FAIL_CREATE` | test aid of the fake backend: the N-th timesheet entry created in one run fails |
| `XDG_CONFIG_HOME` | base directory of the global config file |

## Example

`odoo-work-cli config install` writes this file:

```toml
--8<-- "internal/config/default_config.toml"
```
