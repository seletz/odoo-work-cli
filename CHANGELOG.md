All notable changes of odoo-work-cli are listed here, newest first. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

Every pull request with a user-visible change adds a line under `Unreleased`
and updates the pages it affects. `mise run release` turns `Unreleased` into
the section of the new version, and that section is the text of the GitHub
release. See [Releases and docs](explanation/50-releases-and-docs.md).

## [Unreleased]

## [0.11.0] - 2026-12-01

### Added

- **Warning for days that are already booked, and `--if-unbooked` (#136).**
  `entries add --file`/`--entries` and `entries import` warn, in a dry run and
  before a write, about every day that already has entries ("already booked
  10:30, this adds 9:30"), also when no description matches. The JSON of a dry
  run and of `entries import` has `warnings`, and `days[]` has
  `already_booked`; the write of `entries add --file` prints the warning on
  standard error. With `--if-unbooked` (MCP: `if_unbooked`) nothing is written
  when any day already has entries: the command, also with `--dry-run`, fails
  with a `validation` error naming those days with their booked hours; its
  `details` has one object per day, with the new field `date`.
- **Globs and `skip = true` in `[[mapping]]` (#137).** `category` may be a
  pattern with `*` (any characters, also `/`) and `?`; a mapping with the exact
  name wins, and a category that several patterns match is a `validation` error
  naming them. `skip = true` instead of a project deliberately does not book a
  category: `entries import` lists its time per day, and in `skipped` of the
  JSON.
- **Description templates for imported entries (#138).** A `[[mapping]]` may
  set `description` with `{text}`, `{category}`, `{projects}` and `{refs}`;
  `entries import --description-template` (MCP: `description_template`) sets
  one for the mappings without their own. The order is the mapping's
  `description`, then the flag, then `{text}`. Text in `[...]` is an optional
  section, dropped when a placeholder inside it is empty
  (`{projects}[ ({refs})]`); `[[` and `]]` are literal brackets. Unknown
  placeholders, sections without a placeholder and unbalanced brackets are
  errors. The result is trimmed; over 500 characters it is cut, with a
  `description_truncated` warning.

## [0.10.2] - 2026-12-01

### Added

- **1Password timeout in the config (#140).** The new top-level key
  `op_timeout` (e.g. `"20s"`, more than 0 and at most `5m`, checked when the
  config loads) sets how long the CLI and the MCP server wait for `op inject`.
  `ODOO_OP_TIMEOUT` still wins. The `secrets_locked` message names the
  timeout used and how to raise it, and `doctor` shows it with its source
  (`op.timeout`, `op.timeout_source`, `op.timeout_warning` in the JSON). An
  invalid `ODOO_OP_TIMEOUT`, also one above `5m`, is now ignored with a
  warning instead of silently.

## [0.10.1] - 2026-12-01

### Fixed

- **Attendance on the wrong employee for users with several companies
  (#134).** Since 0.9.2 attendance commands use the employee of the current
  company, so a user whose attendance is kept on the employee of another
  company saw no status, no records and could not clock out. The new
  `[attendance]` table pins the employee (`employee_id = N`, or
  `company = "NAME"`) for `clock status/list/in/out/add/edit`, `day`, the TUI
  and the MCP tools; a pin that is not one of the user's employees is a
  `config` error. With a pin on another employee than the one of the current
  company, `clock in`/`clock out` without `--at` write the record over XML-RPC
  at the current time (as `--at` does) instead of using Odoo's attendance
  button, and need no login password. Without a pin, `whoami` and
  `clock status` warn (stderr, or `warning` in the JSON) when another employee
  has more recent attendance and name the setting. `whoami` shows the last
  attendance of each employee (`last_attendance`) and marks the pinned one
  (`pinned`).

## [0.10.0] - 2026-12-01

### Added

- **Batch lines and `[[mapping]]` take names (#131).** A line of
  `entries add --file`/`--entries` (and the MCP tool `entries_add_batch`) may
  give `project` and `task` as a name, alias or ID instead of `project_id` and
  `task_id`, resolved like `entries add --project`/`--task`, once for the whole
  batch. A name that matches nothing is `not_found` in the line's detail, one
  that matches several `ambiguous` with `candidates`, reported in the same
  round as the other line errors. The dry run shows how each was resolved
  (`resolved_by`; `, by alias` etc. in the table), and so do the created
  entries. `[[mapping]]` of `entries import` (and `entries_import`) may name
  the target with `project`/`task` too, resolved when importing; an ambiguous
  mapping fails its lines. `--emit-batch` keeps the names.

- **Book a day in one go: `entries add --file FILE` (#120).** Books every
  entry of a JSON Lines file or JSON array (`--file -` reads stdin,
  `--entries JSON` takes it inline): one dry run, one write, one 1Password
  prompt. All lines are checked and resolved before the first write; invalid
  lines are reported together by line number in one round (parse errors,
  values, unknown projects and tasks), and the JSON error carries per-line
  `details`. `--dry-run` prints every proposal with its duplicates, in Odoo
  and among the lines of the file, and a summary per day: hours of the
  batch, already booked, attended, and unbooked after it (JSON:
  `entry_batch_dry_run.schema.json`). `--all-or-nothing` deletes the entries
  of the run again when a later write fails. New how-to "Book a day in one
  go".
- Fake backend test aid `ODOO_WORK_CLI_FAKE_FAIL_CREATE=N`: the N-th entry
  created in a run fails, to try partial writes and `--all-or-nothing`
  (#120).
- MCP tool `entries_add_batch` (destructive) with `entries`, `dry_run` and
  `all_or_nothing` (#120).
- **Import the working time of total-recall: `entries import --worktime
  FILE|-` (#122).** Reads the JSON of `total-recall stats --worktime --json`
  and books one entry per day and category, with project and task from the new
  `[[mapping]]` config tables, the category text as description and the
  rounded hours. `--date` takes one day. Unmapped categories are all listed in
  one `validation` error; categories without time are skipped. Checks, dry run
  with duplicates and `--all-or-nothing` are those of `entries add --file`.
  `--emit-batch` prints the batch as JSON Lines instead, to add meetings and
  book it with `entries add --file`.
  Time of projects that total-recall lists as `uncategorized` (no category
  rule) is reported as a warning before anything is written; with `--json`
  the result is an object with `dry_run`, `entries`, `days` and
  `uncategorized`.
- MCP tool `entries_import` (destructive) with `worktime`, `date`, `dry_run`
  and `all_or_nothing` (#122).
- Config: `[[mapping]]` (`category`, `project_id`, optional `task_id`),
  checked at load: duplicates, bad IDs and unknown keys (#122).
- The JSON error envelope may carry `details` (per input line of a batch);
  `error.schema.json` describes it (#120).
- **`odoo-work-cli doctor`: which secrets are resolvable (#124).** Reports for
  url, database, username, api-key, password and totp_secret whether each has
  a value and where it comes from (`env`, `op`, `config`, `none`), never the
  value, the 1Password state and whether the `api` group (every Odoo command)
  and the `web` group (`clock in`/`clock out` without `--at`) are ready. It
  makes no Odoo call and exits 0 with a locked 1Password; `--require api|web`
  fails with `secrets_locked` or `config` instead. Also an MCP read tool
  (`doctor`); over MCP a successful check keeps the secrets for later calls.
- **Every command declares the secrets it needs (#124).** The new SECRETS
  section of each reference and man page lists them; see "Secrets per
  command" in the configuration reference.
- `odoo-work-cli day [--date D | --since D [--until D] | --week YYYY-Www]`:
  attendance periods, timesheet entries grouped by project and task, and the
  totals attended, booked and unbooked (attended minus booked) of a day, or of
  every day of a range, as a table or with `--json`. A running period counts
  until now. A day with more booked than attended shows `Overbooked: H:MM`
  and has `overbooked: true`. With a range, `--totals` adds the total of all
  days (JSON `{days, total}`) and `--skip-empty` leaves out days without
  attendance and entries (#121).
- MCP read tool `day`, also served with `--read-only` (#121).
- **Book by name (#123).** `entries add` and `entries update` take
  `--project NAME|ID` and `--task NAME|ID`, and `tasks` takes
  `--project NAME|ID` (the same as its argument). A number is an ID;
  otherwise the text is the exact name, or a unique part of the name,
  ignoring case. A task is matched within its project. The MCP tools
  `entries_add`, `entries_update` and `tasks` have the matching `project`
  and `task` arguments. The written or proposed entry has `resolved_by`
  (`id`, `alias`, `exact` or `substring` for project and task), also noted in
  the `--dry-run` table.
- **Error kind `ambiguous` (#123).** A name that matches several projects or
  tasks fails without writing; `error.candidates` lists them (`id`, `name`,
  and `company`, `company_id` to tell same-named records apart).
- **Config aliases (#123).** An `[aliases]` table names booking targets
  (`standup = "3/31"`); aliases apply before names are matched, so an alias
  wins over an exact name. Using an alias whose project or task does not
  exist fails with `not_found`, naming the alias. The fake backend reads
  `[aliases]` from a `--config` file.

### Changed

- `entries add`: `--hours` and `--description` are required only without
  `--file`/`--entries`; a missing one is still a `validation` error, now
  without the usage text (#120).
- **Secrets are checked before anything connects (#124).** A command resolves
  only the secrets it needs and fails with `secrets_locked` (1Password locked)
  or `config` (not configured, naming the variable) before its first Odoo
  call. `entries`, `projects` and other reads no longer ask 1Password for the
  login password, so with the API key in the environment they never prompt.
  `clock in` and `clock out` without `--at` fail up front without a login
  password instead of after the XML-RPC login. The MCP server checks per tool
  call what its command needs.
- Plain (non-`op://`) values in `[op_secrets]` are used even when the `op`
  CLI is not installed.
- The argument of `tasks` also accepts a name or alias; text that matches no
  project is now `not_found` instead of a `validation` error (#123).
- `entries --project` and `--task`: a number now selects that ID, and an
  alias its IDs; other text still filters by name. Before, a number matched
  names containing it (#123).

## [0.9.2] - 2026-12-01

### Added

- `whoami` lists the user's employee records (ID, name, company), marks the
  one attendance commands use and the one Odoo's attendance button uses, and
  warns when there are several or the two differ; `--json` and the `whoami`
  MCP tool add `employees` and `warning` (#119).

### Fixed

- **Attendance uses the employee of the current company (#119).** Users with an
  employee record in several companies could read one employee while Odoo's
  attendance button acted on another: `clock out` showed a running record,
  clocked the other employee **in** and exited 0. All attendance commands now
  use `res.users.employee_id`, like the button. Check your attendance in Odoo
  for records created this way.
- **`clock in` and `clock out` never report success for a no-op (#119).** After
  the web-session toggle the state is read back. `clock out` fails with
  `conflict` when the record is still running (before, it printed that record
  and exited 0), `clock in` when no record is running. The same applies to the
  `clock_in` and `clock_out` MCP tools and the TUI.
- A missing web password now fails `clock in` and `clock out` before anything is
  read: `secrets_locked` when its `op://` reference could not be resolved
  because `op` is not on PATH, else `config` (#119).

## [0.9.1] - 2026-11-10

### Fixed

- **MCP: 1Password is asked at most once per server (#117).** The server keeps
  the resolved secrets once `op inject` succeeded, even when the Odoo login
  fails afterwards; before, the next tool call asked again. An `auth` error
  discards them, and the next call resolves once more (rotated key or
  password).

### Added

- `odoo-work-cli mcp --secrets eager|lazy` (env `ODOO_WORK_CLI_MCP_SECRETS`,
  default `lazy`): `eager` resolves the secrets at server start, so the prompt
  comes when the client starts, except with the fake backend, which never
  needs secrets (#117).
- How-to "1Password prompts": when prompts come, and three setups (eager MCP,
  `op run --env-file`, `ODOO_WORK_CLI_NO_OP`) (#117).

## [0.9.0] - 2026-11-10

### Added

- **MCP server (#102).** `odoo-work-cli mcp` serves the CLI as MCP tools on
  stdin/stdout: 14 tools, reads (`whoami`, `projects`, `tasks`, `entries`,
  `timesheets`, `clock_status`, `clock_list`) and writes (`entries_add`,
  `entries_update`, `entries_delete`, `clock_in`, `clock_out`, `clock_add`,
  `clock_edit`). Every tool runs one CLI command with `--json`, so validation,
  fields and error kinds are the CLI's. `--read-only` serves only the reads.
  `odoo-work-cli mcp print` prints the client configuration or the
  `claude mcp add` line.
- The documentation site shows the version it documents (a banner on the home
  page and on the release notes, set from the release tag) and has a "Release
  notes" page, this changelog (#112).
- CI fails a pull request that changes `cmd/` or non-test code in `internal/`
  without an entry in `CHANGELOG.md`, unless it carries the label
  `no-changelog` (#112).
- Documentation page "Releases and docs": the release chain, the version on
  the site and the changelog rule (#112).

### Changed

- `mise run release` refuses to release with an empty `Unreleased` section,
  turns it into the section of the new version and commits it before tagging.
  The release verification fails when the changelog has no section for the tag
  (#112).
- The GitHub release text is the changelog section of the version. The commit
  list below it no longer repeats every change (merge commits and branch
  commits repeated by their PR are left out) and includes `docs:` and `ci:`
  commits, grouped by type (#112).
- The TUI docs describe the 80-column layout and the 68-column minimum, and
  the troubleshooting page covers "terminal too narrow" (#112).
- The TUI screenshots in the docs look like the TUI in a real terminal: set in
  Fira Code with Ghostty's cell metrics and the Catppuccin Mocha palette
  instead of Go Mono with raw ANSI colours (#115).

## [0.8.5] - 2026-11-10

### Changed

- **TUI fits 80 columns (#107).** In narrow terminals the weekly grid squeezes
  the project/task column and shortens long names in the middle
  (`[EXA] …pha: Design`), so rows stay distinct. Below 68 columns the TUI shows
  a "terminal too narrow" notice instead of a broken grid.
- **Docs are part of the release (#110).** Every release runs tests, lint, the
  docs check and the strict docs build before GoReleaser, then deploys the
  docs site from the tag. Tests and lint also run in CI on every pull request.

## [0.8.4] - 2026-11-10

### Added

- **Man pages (#103).** `man odoo-work-cli` and one page per command (for
  example `man odoo-work-cli-entries-add`), installed by the Homebrew cask.
  Each page has NAME, SYNOPSIS, DESCRIPTION, OPTIONS, OUTPUT (JSON fields),
  ENVIRONMENT, FILES, EXIT STATUS with error kinds, EXAMPLES and SEE ALSO. The
  same reference is on the site. `--help` texts are more complete too.

### Changed

- **Legible screenshots on the docs site (#101).** TUI screenshots are PNGs
  with an embedded font, so they look the same in every browser.

### Fixed

- **TUI: overlays stay within the terminal (#105).** The search overlay no
  longer extends past a 120-column terminal; long content is truncated.

## [0.8.3] - 2026-11-10

### Added

- **Documentation site** at <https://seletz.github.io/odoo-work-cli/>:
  tutorials, how-to guides, a full command reference and explanations, for the
  CLI, the TUI and agent use (JSON output, error kinds, `llm --skill`, use as
  an MCP tool). The TUI screenshots and CLI output samples are generated from
  the fake backend, and CI fails when they are out of date (#99).

### Changed

- The readme is short and points to the site.

### Fixed

- **TUI:** detail, edit and help overlays no longer leave escape-sequence
  garbage to the right of the box, and they are centred by visible width.

## [0.8.2] - 2026-11-10

### Fixed

- **Expired web sessions recover on their own (#73).** After a few days Odoo
  expires the web session used for clock in/out. The CLI now logs in again once
  when Odoo reports an expired session or redirects to the login page. Only if
  that fails does it report an `auth` error.
- **The TUI shows clock errors.** A failed clock in/out in the TUI shows the
  error instead of failing silently.

## [0.8.1] - 2026-11-09

### Fixed

- An unknown project, task or other record ID gives one clean message, such as
  `project 67 does not exist`, instead of Odoo's raw "Record does not exist or
  has been deleted" text (#95). The message is the same with and without
  `--dry-run`, and in table and JSON output. The error kind is unchanged.
- The readme and `llm --skill` say to run `brew update` before
  `brew upgrade odoo-work-cli`, because the upgrade alone does not see a new
  release (#96).

## [0.8.0] - 2026-11-09

### Added

- **Several attendance records per day (#85).** `clock add --in --out [--date]`
  creates an additional record and never overwrites. If the new span overlaps
  an existing record, including a running one or one from the night before, it
  fails with `conflict` and changes nothing. Records that only touch (12:00
  out, 12:00 in) are fine.
- **Find projects and tasks without listing everything (#86).**
  `projects --search TEXT` matches the project name or customer, and
  `tasks [project-id] --search TEXT` matches the task name. Odoo does the
  case-insensitive matching, combined with the configured filters.
- **`--dry-run` for `entries add` and `entries update` (#87).** It validates
  the input, resolves project and task, and prints the entry that would be
  written, without writing it. With `--json` the output also lists possible
  duplicates on the same day.
- **Test without 1Password and without Odoo (#88).** Credentials already set
  through environment variables are no longer requested from 1Password, and
  `ODOO_WORK_CLI_NO_OP=1` ignores `[op_secrets]` entirely.
  `ODOO_WORK_CLI_BACKEND=fake` (or `--backend fake`) runs every command against
  an offline fake with made-up data. It keeps its state in a file, so
  workflows such as list → add → list can be tested end to end.

## [0.7.1] - 2026-11-09

### Fixed

- Invalid input is reported before 1Password is asked (#84). Configuration and
  secrets load only when a command needs Odoo, after it has checked its flags
  and arguments. A wrong call such as `clock list --date … --week …`, a
  malformed date or ID, or a future `--at` time gives `kind: validation`
  immediately, instead of `secrets_locked` and a 5-second wait while
  1Password is locked.

## [0.7.0] - 2026-11-09

### Added

- **Scripts and agents (#75, #74).** Every reading command takes `--json` or
  `--format table|json|jsonl`. Output has stable snake_case fields, numeric
  IDs and durations in hours and minutes, and an empty result is `[]`. Errors
  become a single `{"error":{"kind":…,"message":…}}` object on stdout with
  exit code 1, using stable kinds (`auth`, `access_denied`, `not_found`,
  `validation`, `conflict`, `network`, `config`, `secrets_locked`, `internal`).
  Write commands return the object they created or changed.
  `odoo-work-cli llm --skill` prints a guide written for agents.
- **Safer attendance backfill (#76).** `clock list --date D` or
  `--week YYYY-Www` shows the existing records first. `clock edit` prints the
  old and the new values instead of overwriting silently.
  `clock edit --create-only` refuses to touch a day that already has a record
  and fails with `conflict`.
- **TUI attendance (#78).** The weekly view shows check-in, check-out and
  attendance per day, with the difference to the booked hours. Past workdays
  without attendance are flagged.

### Changed

- A locked 1Password fails within about 5 s with `secrets_locked` instead of
  hanging for a minute (#77). `ODOO_OP_TIMEOUT` changes the timeout.
