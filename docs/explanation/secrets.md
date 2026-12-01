---
title: Secrets
icon: lucide/key-round
weight: 20
---
# Secrets

`odoo-work-cli` needs up to three credentials. Which ones depends on the
commands you use, because the commands talk to Odoo in two different ways
([Two transports](transports.md)).

| Credential | `[op_secrets]` key | Environment variable | Needed for |
| --- | --- | --- | --- |
| **API key** | `api-key` | `ODOO_PASSWORD` | everything that reads or writes models: `projects`, `tasks`, `entries` (all subcommands), `timesheets`, `day`, `whoami`, `fields`, `clock status`, `clock list`, `clock in/out --at`, `clock edit`, `clock add`, the TUI |
| **Login password** | `password` | `ODOO_WEB_PASSWORD` | `clock in` / `clock out` without `--at` (and ++c++ in the TUI) |
| **TOTP secret** | `totp_secret` | `ODOO_TOTP_SECRET` | the 2FA step of that login, only if 2FA is enabled |

If you never clock in or out from the terminal, the API key is all you need.

Mind the names: `ODOO_PASSWORD` holds the **API key**, `ODOO_WEB_PASSWORD`
the actual password. The names are historical.

## Where secrets come from

From the environment or from 1Password, never from the config files.

**Environment variables** are the simplest way and have the highest
priority. They suit CI, containers and agents.

**1Password**: put `op://` references into `[op_secrets]`:

```toml
[op_secrets]
api-key     = "op://Employee/odoo/api-key"
password    = "op://Employee/odoo/password"
totp_secret = "op://Employee/odoo/totp_secret"
```

At startup, if the `op` CLI is installed, the CLI resolves the references in
one `op inject` call (a shell-out, no library). It asks only for the fields
the command needs (see [Secrets per command](../reference/40-configuration.md#secrets-per-command))
and that no environment variable sets: `entries` never asks for the login
password, and with the API key in the environment it does not call `op` at
all. Values without `op://` are used as they are, also without the `op` CLI.

## Checked before anything connects

Each command declares what it needs: `api` (the API key and the server
coordinates) or, for `clock in` and `clock out` without `--at`, also `web`
(the login password, and the TOTP secret with 2FA). After resolving, the
command checks that each of them has a value, before its first Odoo call.
A reference 1Password cannot deliver (locked, or no `op` CLI on PATH) is
`secrets_locked`, a secret configured nowhere is `config`, naming the
environment variable. So a command either has what it
needs or fails up front; it never gets halfway, for example to a web login
without a password.

`odoo-work-cli doctor` shows the state of every secret without connecting
and without printing a value. An agent can call `doctor --require web` once
before a series of bookings and ask you to unlock 1Password then, instead of
failing in the middle.

## Why calls in a row can differ

Every CLI call is its own process and makes its own `op inject` call, with
its own 5 second budget. While the 1Password unlock or approval prompt is
open, the calls that run out of time fail with `secrets_locked`; once you
unlock, the next ones succeed. A loop over four days can therefore report
`secrets_locked` for the first two and data for the last two. That is not
one command needing more than another: they all need the same `api` group.
The MCP server avoids it: it resolves once and keeps the secrets.

## Why it fails fast when 1Password is locked

A locked 1Password makes `op inject` wait about 60 seconds for an unlock
prompt. For a command line tool, and even more for an agent, that looks like
a hang. The CLI bounds the call to 5 seconds and fails with the error kind
`secrets_locked`: unlock and retry. Approving a prompt can take longer than
that, so the limit can be raised with `op_timeout` in the config or
`ODOO_OP_TIMEOUT`. Other `op` failures,
such as a wrong reference, stay `config` errors.

`ODOO_WORK_CLI_NO_OP=1` ignores `[op_secrets]` completely, for example on a
machine without 1Password.

## Why a TOTP secret

With 2FA, Odoo's login asks for a six-digit code after the password. A
command line tool cannot ask you every time you clock in, and an agent
cannot at all. With the TOTP secret, the CLI computes the code itself, like
your authenticator app. Treat the secret like the password: anyone with both
can log in as you.
