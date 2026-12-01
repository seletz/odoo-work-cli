---
title: Find projects and tasks
icon: lucide/search
---
# Find projects and tasks

How to find the projects and tasks you book on, and how to name them without
looking up their IDs.

## Search projects

`--search` keeps projects whose name or customer contains the text, ignoring
case. Odoo does the matching, so this is fast also on large databases:

```sh
odoo-work-cli projects --search portal
odoo-work-cli projects --search "example harbor"
odoo-work-cli projects                    # all projects
```

```console
$ odoo-work-cli projects
--8<-- "docs/assets/cli/projects.txt"
```

## List the tasks of a project

```sh
odoo-work-cli tasks 1
odoo-work-cli tasks --project beta        # the same, by name
odoo-work-cli tasks 1 --search review     # task name contains "review"
odoo-work-cli tasks --search review       # in all projects
```

```console
$ odoo-work-cli tasks 1
--8<-- "docs/assets/cli/tasks.txt"
```

No match prints a message, or `[]` with `--json`.

## Use names instead of IDs { #names }

`entries add`, `entries update` and `tasks` take a project (and the first two
a task) as `NAME|ID`:

```sh
odoo-work-cli entries add --project alpha --task implementation \
  --hours 1:30 --description "Review fuzzy matching" --dry-run
```

The text is read in this order:

1. A **number** is an ID.
2. An **[alias](#aliases)** from your configuration. It **wins over a name**:
   with an alias `meetings`, `--project meetings` means the alias target, even
   if a project is named exactly "Meetings". Use its ID to reach that one.
3. A **name**, ignoring case: the project or task named exactly so, else the
   one whose name contains the text. The customer is not matched. A task is
   matched within the project, so a task name needs a project (`entries
   update` uses the project of the entry when you give none).

If nothing matches, the command fails with `not_found`. If several match, it
fails with `ambiguous` and lists them; nothing is written:

```console
$ odoo-work-cli entries add --project demo --hours 1 --description x --json
{
  "error": {
    "kind": "ambiguous",
    "message": "project \"demo\" is ambiguous: 2 matches: 1 Demo Project Alpha (Example Co fake), 2 Demo Project Beta (Example Co fake)",
    "candidates": [
      { "id": 1, "name": "Demo Project Alpha", "company": "Example Co fake", "company_id": 1 },
      { "id": 2, "name": "Demo Project Beta", "company": "Example Co fake", "company_id": 1 }
    ]
  }
}
```

The company tells records with the same name apart.

Names are matched against what `projects` and `tasks` list, so
[configured filters](#filters) apply. IDs and aliases reach any project.
### See how a name was resolved { #resolved-by }

Use `--dry-run` to see which project and task a name resolved to. The table
notes how: `Demo Project Alpha (1), by substring`. With `--json` the result
of `entries add` and `entries update`, dry run or not (and so of the MCP
tools `entries_add` and `entries_update`), has `resolved_by`:

```json
"resolved_by": { "project": "alias", "task": "substring" }
```

| Value | The ID comes from |
| --- | --- |
| `id` | a number, `--project-id` or `--task-id` |
| `alias` | an alias (also the task of a project alias, and the project of a task alias used alone) |
| `exact` | a name equal to your text, ignoring case |
| `substring` | the only name that contains your text |

`null` means you did not refer to that one, for example the project when
`update --task NAME` uses the entry's project. Without any project or task
flag there is no `resolved_by`.

In scripts
that must keep booking on the same target, use IDs or aliases: a new project
can make a name ambiguous.

`--project-id` and `--task-id` still work; use one form per project and task.

## Define aliases { #aliases }

Give the targets you book often a short name in your configuration:

```toml
[aliases]
alpha       = "1"      # a project
standup     = "3/31"   # a project and one of its tasks
```

```sh
odoo-work-cli entries add --project standup --hours 0:15 --description "Daily"
odoo-work-cli tasks --project alpha
```

An alias with a task sets both when used as `--project`; `--task` or
`--task-id` replaces its task. `--task standup` works too and brings the
project with it.

The target of an alias must exist (filters do not matter). Else the command
fails with `not_found` and names the alias:
`alias "standup" -> project 999 does not exist`. Archived records count as
missing. The `entries` list filters do not check this; they only select by ID.

To try aliases without Odoo, give the
[fake backend](70-test-without-odoo.md) a config file with `--config`.

Details: [`[aliases]`](../reference/40-configuration.md#aliases).

## Narrow down what you see by default { #filters }

Configured filters apply to every `projects` and `tasks` call, for example
only the projects of your company. See
[`[models.*]` in the configuration](../reference/40-configuration.md#models).
`--search` is combined with them (AND).

## In the TUI

Press ++slash++ in the grid; see the [TUI tour](../tutorials/30-tui-tour.md#add-a-row-with-search).
