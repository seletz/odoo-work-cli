---
title: Connect an MCP client
icon: lucide/plug
---
# Connect an MCP client

How to give an agent host that speaks the
[Model Context Protocol](https://modelcontextprotocol.io/) (Claude Code, an
IDE, a desktop app) the timesheet and attendance commands as MCP tools.

`odoo-work-cli mcp` is an MCP server on standard input and output. The client
starts it as a child process; there is no port and no daemon. Every tool is one
command of the CLI, run with `--json`, so the fields and error kinds are the
ones you already know. The full list is in the
[MCP tool reference](../reference/60-mcp-tools.md).

## Register the server

=== "Claude Code"

    ```bash
    claude mcp add --scope user odoo-work-cli -- odoo-work-cli mcp
    ```

    `odoo-work-cli mcp print --command` prints exactly this line. Check it
    with `claude mcp list`; the server shows as connected.

=== "Project `.mcp.json`"

    ```bash
    odoo-work-cli mcp print
    ```

    prints the `mcpServers` block to merge into the project's `.mcp.json` (or
    another client's MCP settings):

    ```json
    {
      "mcpServers": {
        "odoo-work-cli": {
          "type": "stdio",
          "command": "odoo-work-cli",
          "args": ["mcp"]
        }
      }
    }
    ```

If the client does not search `PATH`, use an absolute path:
`odoo-work-cli mcp print --binary "$(command -v odoo-work-cli)"`.

The server reads the same configuration as the CLI (config files, environment,
1Password). Global flags go before `mcp` and apply to every tool call, for
example `odoo-work-cli --config ~/work.toml mcp`.

## Read only

```bash
claude mcp add --scope user odoo-work-cli -- odoo-work-cli mcp --read-only
```

`--read-only` serves only the read tools (`whoami`, `doctor`, `projects`,
`tasks`, `entries`, `timesheets`, `clock_status`, `clock_list`, `day`). The
write tools are
not listed and cannot be called. `mcp print --read-only` adds the flag to the
printed configuration.

## What the agent sees

- **Annotations.** Read tools carry `readOnlyHint`. `entries_add_batch`,
  `entries_import`, `entries_update`, `entries_delete` and `clock_edit` carry
  `destructiveHint`: they can overwrite or remove data. Clients use these to decide what needs a confirmation; let the
  read tools run freely and confirm every write.
- **Names.** `entries_add`, `entries_update` and `tasks` take `project` (the
  first two also `task`) as a name, [alias](40-find-projects-and-tasks.md#aliases)
  or ID; several matches fail with `ambiguous` and the candidates.
- **Dry runs.** `entries_add` and `entries_update` take `dry_run: true`: the
  entry is resolved and checked, duplicates are listed, nothing is written.
  The server instructions tell the agent to propose with a dry run first.
- **A whole day.** `entries_add_batch` books several entries in one call:
  `entries` is an array of `{date, project_id, task_id, hours, description}`,
  where `project` and `task` (a name, alias or ID) may replace `project_id`
  and `task_id`, with `dry_run` and `all_or_nothing` as in
  [Book a day in one go](25-book-a-day.md). It is annotated as destructive,
  because `all_or_nothing` deletes entries again.
- **Import.** `entries_import` books the working time of
  [total-recall](25-book-a-day.md#import): `worktime` is the path of a file
  with its JSON (the server cannot read it from standard input), with `date`,
  `dry_run` and `all_or_nothing`. It is annotated as destructive too. The
  whole flow is in [Close a day as an agent](27-close-a-day.md).
- **Errors.** A failed call is a normal tool result with `isError: true` and
  the [error envelope](../reference/30-errors.md):
  `{"error":{"kind":"not_found","message":"timesheet entry 424242 not found"}}`.
  Bad arguments are `validation` and name the argument, not a flag.
- **Pages.** A result over 32 KiB comes in pages; the second content item
  says which page and gives the `cursor` for the next.

## 1Password and startup

The server starts without loading the configuration or secrets. They load on
the first tool call that needs them, as in the CLI, all of them in one
1Password call. Each tool call then checks the secrets its command needs
([Secrets per command](../reference/40-configuration.md#secrets-per-command))
before it connects. If 1Password is locked, a call that needs a locked secret
returns `secrets_locked` and the server keeps running: unlock 1Password and
the next such call asks again. Calls whose secrets are available meanwhile
(say, the API key from the environment) work.

The `doctor` tool reports every secret's state without connecting. Calling it
at the start of a session is the one 1Password prompt; its result is kept.

Once 1Password has answered, the resolved secrets are kept for the life of the
server, even when the Odoo login then fails (network, timeout): 1Password is
asked at most once per server process. Only an `auth` error (a rotated API key
or password) discards them; the next call resolves again, once.

To have the prompt when the client starts instead of in the middle of a task,
resolve eagerly:

```bash
claude mcp add --scope user odoo-work-cli -- odoo-work-cli mcp --secrets eager
```

`--secrets eager` (or `ODOO_WORK_CLI_MCP_SECRETS=eager`) resolves the secrets
before the first request. If that fails the server still starts, and calls
report `secrets_locked` as before. For a setup without any prompt during work,
see [1Password prompts](87-1password-prompts.md).

## Try it without Odoo

Register the server against the offline fake backend:

```bash
claude mcp add odoo-work-cli-fake -- odoo-work-cli --backend fake mcp
```

Every tool then works with made-up data; see
[Test without Odoo](70-test-without-odoo.md#the-fake-backend).

To watch the protocol by hand:

```bash
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"projects","arguments":{"search":"alpha"}}}' \
  | odoo-work-cli --backend fake mcp
```

## Agents with a shell tool

Coding agents that can run commands need no MCP server: give them the guide
from `llm --skill` and let them call the CLI. See
[Use it from a coding agent](80-agents.md). Both ways use the same commands
and the same JSON; the MCP server is for hosts that only call tools, or when
you want the client's per-tool permissions and the `--read-only` switch.
