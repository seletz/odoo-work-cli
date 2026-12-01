---
title: Book time
icon: lucide/notebook-pen
---
# Book time

How to add, change and delete timesheet entries on the command line. In the
TUI the same works with ++a++, ++e++ and ++d++ in the detail view; see the
[TUI tour](../tutorials/30-tui-tour.md).

## Add an entry

```sh
odoo-work-cli entries add --project lighthouse --task review --hours 2:30 \
  --description "Code review"
odoo-work-cli entries add --project-id 42 --task-id 10 --hours 2:30 \
  --description "Code review"
```

- A project (`--project` or `--project-id`), `--hours` and `--description`
  are required.
- The task (`--task` or `--task-id`) is optional. It must belong to the
  project.
- `--project` and `--task` take a part of the name, an
  [alias](40-find-projects-and-tasks.md#aliases) or an ID; see
  [names instead of IDs](40-find-projects-and-tasks.md#names).
- `--date YYYY-MM-DD` books on another day; the default is today.
- Hours are `H:MM` (`2:30`) or decimal (`2.5`).

Don't know the IDs? [Find projects and tasks](40-find-projects-and-tasks.md).
Not sure? Add `--dry-run` first: [Preview a write](50-dry-run.md).
Several entries at once? [Book a day in one go](25-book-a-day.md).

## See what is booked

```sh
odoo-work-cli entries                           # current week
odoo-work-cli entries --week 2026-W15
odoo-work-cli entries --date 2026-04-08
odoo-work-cli entries --project lighthouse --status draft
odoo-work-cli timesheets --week 2026-W15        # weekly summary with total
```

```console
$ odoo-work-cli timesheets --week 2026-W15
--8<-- "docs/assets/cli/timesheets.txt"
```

`--project` and `--task` match a part of the name, ignoring case, and keep all
that match. A number is an ID, and an
[alias](40-find-projects-and-tasks.md#aliases) stands for its IDs. `--status`
is Odoo's validation status (`draft`, `validated`).

## Check a day before and after booking

`day` shows one day in one call: the attendance, what is booked per project
and task, and the time that is still unbooked.

```sh
odoo-work-cli day                        # today
odoo-work-cli day --date 2026-04-08
```

1. **Before booking**, look at *Unbooked* and at the entries that are already
   there, so you don't book something twice.
2. **Book** the missing time with `entries add` (add `--dry-run` to preview).
3. **After booking**, run `day` again. *Unbooked* is attended minus booked
   time: `0:00` means everything is booked. If more is booked than attended,
   the line reads *Overbooked* instead: look for a double booking, or for
   attendance that is missing.

```console
$ odoo-work-cli day --date 2026-04-08
--8<-- "docs/assets/cli/day-date.txt"
```

A range prints one block per day, also for days without records, which shows
forgotten days:

```sh
odoo-work-cli day --since 2026-04-07 --until 2026-04-08
odoo-work-cli day --since 2026-04-07            # until today
odoo-work-cli day --week 2026-W15               # Monday to Sunday
```

`--skip-empty` leaves out days with neither attendance nor entries, such as
weekends. It also hides a forgotten workday, so leave it off when you look
for one. `--totals` adds the total of all days. The total is net: an
overbooked day offsets unbooked time of another, so check the days as well.

```console
$ odoo-work-cli day --week 2026-W14 --skip-empty --totals
--8<-- "docs/assets/cli/day-week-totals.txt"
```

*Attended* is counted like [`clock status`](30-clock-in-out.md): Odoo's
worked hours, which exclude the lunch break, plus the time until now of a
running record. See [The attendance model](../explanation/attendance-model.md).
With `--json` a single day is an object, a range is an array, and `--totals`
gives `{"days": […], "total": {…}}`; see
[JSON output](../reference/20-json-output.md#day).

## Change an entry

Only the flags you pass are sent:

```sh
odoo-work-cli entries update 4019 --hours 1:15
odoo-work-cli entries update 4019 --description "Customer call (pricing)" --date 2026-04-08
```

`update` also takes `--project` / `--project-id` and `--task` / `--task-id`. Preview with `--dry-run`:
it shows the entry with your changes merged in.

## Delete an entry

```sh
odoo-work-cli entries delete 4019
```

A wrong ID fails with `not_found` before anything is deleted. With `--json`
the output is the entry as it was, so you can book it again if needed.

## Book many entries at once

Don't call `entries add` once per entry: put them into a file and book it with
`entries add --file`, which checks every line before the first write; see
[Book a day in one go](25-book-a-day.md). To import the working time of
total-recall, see [Close a day as an agent](27-close-a-day.md). For other
scripting, see [Script with JSON output](60-json-output.md).
