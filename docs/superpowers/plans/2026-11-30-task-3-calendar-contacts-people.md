# Task 3: Calendar, contacts, people

**Spec:** `docs/superpowers/specs/2026-11-30-m365-cli-design.md` (approved). Where this plan and the
spec differ, the spec wins and the difference is reported.
**Builds on:** Task 1 (foundation) and Task 2 (mail) on `main`: registry with classes and
`flag_class`/`flag_scopes`, guardrails, Graph client (incl. `Request.Calendar` timezone
preference), refs with mailbox namespaces, dates, i18n, output helpers, fake Graph, e2e harness.
**Branch:** `build/task-3-calendar` from `main`.

## Goal

A person or agent can see what is coming up, find a slot, create and change their own events,
answer invitations, and look up contacts and people, in their own and in shared calendars, with
everything that notifies other people gated as `send`. After this task `v0.1.0` is feature
complete.

## Measured facts this plan relies on (real tenant)

- `calendarView` with `Prefer: outlook.timezone="Europe/Zurich", IdType="ImmutableId"` applies
  both (`Preference-Applied`); times come back as `YYYY-MM-DDThh:mm:ss.fffffff` in that zone.
- Series are expanded into `type: occurrence` items with `seriesMasterId`; single events are
  `singleInstance`. Immutable ids: 68 chars, occurrences 84.
- Every event has `@odata.etag`. `PATCH` with the current etag in `If-Match` -> 200; with a stale
  one -> 412 `ErrorIrresolvableConflict`.
- `POST /me/calendar/getSchedule` works with `Calendars.ReadWrite` and returns an
  `availabilityView` string (one digit per interval).
- Shared mailbox calendars work under `/users/{address}/calendarView` once permissions have
  propagated.

## Scope

### Reading

- `today`, `week`: shortcuts for `events --from today --days 1|2` and `--days 7`, matching the
  internal mail CLI (`today` shows today and tomorrow there; read
  `/Users/daniel/Development/workspace/_system/mail-calendar/pim.py` for conventions and output
  layout, never copy data). State what you chose.
- `events [words…] [--from <date>] [--to <date>] [--days N] [--calendar <name>] [--mailbox …]
  [--top N]`: `GET {prefix}/calendarView` (or `/calendars/{id}/calendarView` for `--calendar`),
  `startDateTime`/`endDateTime` in UTC from the parsed local range, max 100 days (`usage` above),
  `$select` `id,subject,start,end,isAllDay,location,organizer,attendees,isOrganizer,
  responseStatus,type,seriesMasterId,showAs,onlineMeeting,isCancelled`, `$orderby start/dateTime`,
  `$top` with paging up to the cap (`incomplete` if more remain). Words filter client-side on
  subject and location (case-insensitive). `--calendar` resolves by display name among
  `/me/calendars` (ambiguous or missing -> `usage` without listing names in the error; point to a
  way to list them on stdout).
- Output like the internal CLI: grouped by day, time range or "all day", subject, location,
  markers for series, cancelled, response status, online meeting. `--json` with `schema_version: 1`
  and fields `ref`, `id`, `subject`, `start`, `end` (RFC 3339 with offset), `all_day`, `location`,
  `organizer`, `attendees` (name, address, type, response), `is_organizer`, `response`, `type`,
  `series_master_id`, `show_as`, `online_meeting_url`, `cancelled`, `etag`.
- Refs: events get refs in their own namespace so `event update <ref>` is unambiguous (e.g.
  `<account>/e<n>` or a separate index file; choose and document). Full ids accepted.
- `freebusy --user <addr> [--user …] --from <date> --to <date> [--interval 30]`: `POST
  {prefix}/calendar/getSchedule`; output per person: busy blocks merged from `scheduleItems` (fall
  back to `availabilityView`), and free gaps within working hours if the response includes
  `workingHours`. Max 100 days, max 20 users. Class `read`.

### Writing

- `event create [title] --start <date-time> [--end <date-time> | --duration 1h30m] [--all-day]
  [--location …] [--body … | --body-file …] [--attendee "Name <addr>"…] [--online]
  [--calendar …] [--mailbox …]`: `POST {prefix}/events` (or a named calendar). Default duration
  1 hour like the internal CLI. Times in the configured timezone (`start.timeZone` set
  accordingly). All-day: dates only, end exclusive next day. Class `write`; with any `--attendee`
  class `send` (`flag_class`, `flag_scopes` unchanged since `Calendars.ReadWrite` covers it), which
  needs `--force` and `policy.send`. Read the created event back and print its ref and times.
- `event update <ref> [--title …] [--start …] [--end …|--duration …] [--location …] [--body…]
  [--add-attendee …] [--remove-attendee …]`: GET current event (etag, attendees), then `PATCH` with
  `If-Match`; 412 -> `conflict` with a message that someone changed it. Class `write`, but `send`
  if the event has attendees (other than the user) or attendees are added/removed, because
  Exchange notifies them. The class is decided after the GET and before the PATCH; refusal then
  sends no PATCH. Series: updating an occurrence changes only that occurrence; updating a series
  master needs `--series` (explicit); document.
- `event delete <ref> [--series]`: class `delete` (`--force`), and `send` if the user is organizer
  and there are attendees (Exchange sends cancellations); attendee-side delete of an invitation
  counts as `send` too (decline notification). Use `If-Match` where the API allows.
- `event respond <ref> accept|decline|tentative [--comment …] [--no-notify]`: `POST …/accept` etc.
  with `sendResponse` (false with `--no-notify`). Class `send` unless `--no-notify`, then `write`.
- All writes refused in proxy mode (spec).

### Contacts and people

- `contacts [words…] [--top N]`: `GET /me/contacts` with `$select
  displayName,emailAddresses,companyName,jobTitle,businessPhones,mobilePhone`; words via `$search`
  if supported for contacts, else `$filter startswith(displayName,…)` with proper escaping
  (single quotes doubled), else client-side; choose what the fake and the docs support and
  document it.
- `people <name> [--top N]`: `GET /me/people?$search="<name>"` with `$select
  displayName,scoredEmailAddresses,companyName,jobTitle`; useful to resolve a name to an address
  before `--to`/`--attendee`.
- Both class `read`; names and addresses appear on stdout only, never in errors.

### Docs

- README: calendar, contacts and people sections with examples (week overview, find a slot, create
  an event, update with conflict, respond, why attendees mean `--force`). `docs/agents.md`: the
  rules (attendees = send, etag conflicts, series flag). Catalog golden.

## Tests

**Unit:** range computation (local -> UTC, DST days, 100-day cap), all-day handling, duration
parsing, class decision for update/delete/respond/create (table), etag handling, freebusy merging
and working-hours gaps, contact filter escaping, output grouping by day.

**e2e** (real binary, fake Graph with an in-memory calendar that honours `If-Match` with 412,
expands a simple weekly series into occurrences, and records requests):
- `week` text and `--json`; `today`; `events` with words, `--calendar`, `--mailbox`; refs reusable.
- `freebusy` for two users.
- `event create` without attendees (write) works; with `--attendee` refused without `--force`,
  refused with `--force` when `policy.send` false, works with both; read-back prints the ref.
- `event update` changes title; concurrent change in the fake -> `conflict`; event with attendees
  refused without `--force` and no PATCH recorded.
- `event delete` needs `--force`; organizer with attendees needs `policy.send` too.
- `event respond accept` needs `--force`/policy; `--no-notify` works as write.
- `contacts`, `people`.
- Proxy mode: reading works without `Authorization`, all writes refused.
- German output for a day header and one refusal.

**Live** (`M365_LIVE=1`, read-only): `week --json` returns events with refs and RFC 3339 times;
`freebusy` for the signed-in user.

## Acceptance

- `make check` green; CI green on all three OSes.
- A human can, against the test tenant: see the week (series shown as occurrences), find free
  time, create an event without attendees, change it, provoke a conflict, see attendee changes
  refused without `--force`, respond to an invitation, look up a contact and a person.
