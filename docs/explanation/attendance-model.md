---
title: The attendance model
icon: lucide/calendar-clock
weight: 40
---
# The attendance model

Odoo records attendance as `hr.attendance` records: one check-in, one
check-out, and the hours in between. This page explains how `odoo-work-cli`
maps them onto days.

## Records, not days

A record has `check_in`, `check_out` (empty while you are clocked in) and
`worked_hours`. A day can have none, one or several records: a day with a
lunch break taken off the clock is two records.

That is why there are three ways to write:

- `clock edit` changes *the* record of a day. With several records it needs
  `--id`.
- `clock edit --create-only` fills a day that must be empty and refuses a day
  that has a record. Safe for backfilling.
- `clock add` adds a record next to the existing ones and refuses overlaps.

## Whose records: one employee of several

Attendance belongs to an `hr.employee`, not to the user. A user employed in
several companies has one employee record per company, and the records of
each are separate. Every attendance command works with exactly one of them:

1. the one pinned in [`[attendance]`](../reference/40-configuration.md#attendance)
   (`employee_id` or `company`), if set;
2. else the employee of the user's **current company**
   (`res.users.employee_id`), which is also the one Odoo's attendance button
   (the systray) acts on;
3. else the first employee linked to the login.

Rule 2 makes plain `clock in`/`clock out` and reading agree: the button toggles
that record, and status reads it back. It fails a user whose attendance is kept
on the record of another company: status and lists look empty. Pinning that
record (rule 1) fixes reading, and since the button would still act on the
other record, `clock in`/`clock out` then write the pinned record directly over
XML-RPC, like `--at`. Without a pin, `whoami` and `clock status` compare the
newest record of each employee and warn when another one is more recent.

## A record belongs to the day of its check-in

A shift from 22:00 to 01:30 counts on the first day. `clock list` shows its
check-out with a date, the TUI with `HH:MM+`. The same rule decides what
`--create-only` considers "the day already has a record". To find a record
that runs past midnight, the CLI asks for records that checked in today and
for records that checked in earlier and are still open.

## Local time in, UTC in the database

Odoo stores datetimes in UTC. You type local times (`08:00`), the CLI
converts them (08:00 CEST is stored as 06:00), and every output converts
back. What you type is what you see. JSON timestamps carry the local offset
(`2026-04-08T08:30:00+02:00`).

## worked_hours excludes lunch

Odoo computes `worked_hours` from the working calendar and subtracts the
lunch break. A record from 08:00 to 16:30 can have 8:00 `worked_hours`.
`odoo-work-cli` shows Odoo's value, so the TUI's daily difference between
attendance and booked hours is `0:00` on a fully booked day. While a record
is running there is no `worked_hours` yet; the CLI counts the time elapsed
so far, without lunch deduction.

The fake backend does not know working calendars; its `worked_hours` is the
plain difference. The demo data in these docs uses it.

## Future times are rejected

A check-in or check-out in the future is an error (with one minute of grace
for clock skew). Attendance records what happened; to clock in now, use
`clock in` without `--at`.
