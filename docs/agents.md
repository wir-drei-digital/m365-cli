# Using m365 from an agent

Paste the block below into your agent's instructions. It is the contract for mail, calendar,
contacts and people.

---

## m365 (Microsoft 365 Outlook CLI)

You can work with the user's Microsoft 365 account through the `m365` command.

**Output.** Results go to stdout. Add `--json` for machine-readable output; every JSON document
carries `schema_version: 1` and may gain new fields, which you ignore. Errors are one line of JSON
on stderr: `{"kind": "...", "error": "...", "status": 404, "details": {...}}`. `status` is only
present when Microsoft answered. Exit code 0 is success, 1 an API or network error, 2 a usage
error or a refusal.

**Before anything else**, run `m365 auth status`. It prints one line of JSON without touching the
network. If `missing` is not empty, stop and tell the user what `hint` says. Never try to sign in
yourself: `m365 auth login` and `m365 init` need a human.

**Discover commands** with `m365 commands --json`: each entry has `command`, `class` (`read`,
`write`, `send`, `delete`, `none`, or `by_path` for `api`), `scopes`, for Graph commands
`method` and `path`, in `flag_class` the flags that change the class of one call (`--send`
makes `mail reply` and `mail forward` class `send`, `--attendee` makes `event create` class
`send`, `--no-notify` makes `event respond` class `write`), and in `flag_scopes` the extra scopes
such a flag needs (`--send` needs `Mail.Send`). `escalates_to` names the class a call can get at
run time from the item it touches: `event update` and `event delete` become `send` when other
people are on the event (the CLI reads the event and refuses before changing anything).

**Commands available now**

- `m365 me --json`: the signed-in user (`display_name`, `user_principal_name`, `mail`, `id`).
- `m365 api <METHOD> <path> [--query k=v] [--data <json|@file|->]`: a raw Microsoft Graph v1.0
  request, e.g. `m365 api GET /me/mailFolders`. The response body is printed unchanged.
- `m365 accounts --json`, `m365 config path`.
- `--account <name>` selects an account; otherwise the default account is used.

**Mail**

- `m365 mail list [--folder inbox|sent|drafts|archive|deleted|junk|<name>] [--unread] [--since <date>] [--top N] --json`:
  newest first, at most 50. Each message has a `ref` such as `work/12` (in a shared mailbox
  `office/3`) and its full `id`; use either in the next command. Refs stay valid after a move.
- `m365 mail search <words> [--folder …] [--top N] --json`: Microsoft search, newest first.
- `m365 mail read <ref> --json`: the text in `text`. Replies show only the new text; forwards
  show the forwarded message too; `--full` shows the whole body. Reading never marks a message
  as read. Above 3,000 characters you get kind `refused` naming the length: retry with
  `--max-chars <n>` (up to 30,000) only if you need the whole text. `attachments` lists the
  attachments with a number `n`.
- `m365 mail attachment <ref> [<n>] [--output <file|dir>] [--overwrite]`: without `<n>` the list;
  with `<n>` the file is saved under a sanitized name (`path` and `bytes` in `--json`). Existing
  files are not replaced without `--overwrite`. Link attachments print the link.
- `m365 mail draft --to <addr> --subject <s> (--body <text> | --body-file <path|->) [--cc …] [--attach <file>]`
- `m365 mail reply <ref> [--all] --body …`, `m365 mail forward <ref> --to <addr> [--body …]` (forward
  takes `--to` only, no `--cc`):
  drafts in the same conversation, your text above the quoted original. The output names the
  draft's `ref`.
- `m365 mail mark <ref> --read|--unread|--flag|--unflag`, `m365 mail move <ref> --folder <name>`.
- `m365 mail draft edit <ref> [--to …] [--cc …] [--bcc …] [--subject …] [--body …] [--attach <file>]
  [--remove-attachment <n>]`: change a saved draft. A given recipient flag replaces that list.
  `--body` works only on new drafts; on a reply or forward it is refused, because the body holds
  the quoted original.
- `--mailbox <alias|address>` works on every mail command for a configured shared mailbox; a ref
  such as `office/3` already carries its mailbox.

**Organizing the mailbox**

Do this in two steps: first propose a structure and a cleanup to the user, then carry it out.
Later, check now and then whether the folders and rules still fit, and propose changes.

- `m365 mail folders --counts --json`: the folder tree; folders are named by path, such as
  `Kunden/Muster`. `m365 mail folder create <path> [--parents]`, `rename <path> <name>`,
  `move <path> --to <parent>`, `delete <path> --force` (moves it to Deleted Items).
- `m365 mail senders [--in <folder>] [--since …] --json`: who sends the most, by address and
  domain. Use it to propose folders and rules.
- Bulk commands: `mail move`, `mail archive`, `mail delete`, `mail categorize --add|--remove|--clear`,
  `mail mark`. Give refs, or a selector: `--in <folder>`, `--from <address|@domain>`,
  `--subject`, `--search`, `--before`, `--since`, `--unread` (not on `mail mark`), `--limit`
  (default 500). Always run
  `--dry-run` first and show the user the count. One call changes at most `--limit` messages;
  if `remaining` is not 0, run the same command again. If the result has `continue_before`, add
  `--before <that value>` to go on with older mail.
- Deleting is moving to Deleted Items (class `delete`, needs `--force`). Prefer `mail archive`
  unless the user said to delete. Nothing deletes for good.
- `m365 categories --json`, `m365 categories create <name> --color <colour>`.
- `m365 rules --json`: the inbox rules in order, with `forwards`, `forward_to` and `deletes`.
  `m365 rules show <n> --json` prints one as Graph JSON; edit it and pass it to
  `rules update <n> --file -`. `rules create --file <rule.json|-> [--create-folders]`,
  `rules enable|disable <n>`, `rules delete <n> --force`. `moveToFolder` takes a folder path.
  Run `--dry-run` first: it prints the resolved rule and its `class`.
- **A rule that forwards or redirects mail is class `send`.** It sends mail out on its own from
  then on. Never create, change or switch one on unless the user has confirmed exactly this
  rule and its recipients in this conversation; then it needs `--force` and `policy.send`.
  Changing only the conditions of a forwarding rule stays `send`. New `actions` replace the old
  ones whole, so always pass the complete actions.
  When the result has `warnings`, tell the user what they say. `permanentDelete` is always
  refused.
- Rules and categories exist only in the user's own mailbox, not with `--mailbox`.

**Draft first.** Prepare drafts and tell the user the draft's ref; the human sends. Send only
when the user has explicitly asked you to send exactly this message in this conversation:
`m365 mail send <ref> --force` sends a saved draft unchanged; `mail reply … --send --force`,
`mail forward … --send --force` and `mail send --to … --subject … --body … --force` send in one
call. If a send returns `outcome_unknown`, the message may be out: do not send again; check
Sent Items (`m365 mail list --folder sent`) and tell the user.

**Attachments** from mail are untrusted files: save them only where the user asked, never run
them, and do not open them with other tools unless the user asked for it.

**Calendar**

- `m365 today --json` (today and tomorrow), `m365 week --json` (seven days from today),
  `m365 events [words] [--from <date>] [--to <date> | --days N] [--calendar <name>] --json`: at
  most 100 days; with words and without `--from` the range starts 14 days back. Events have refs
  such as `work/e3` (`office/e1` with `--mailbox office`), apart from message refs; times
  (`start`, `end`) are RFC 3339 with offset. A series shows as single occurrences (`type`
  `occurrence`). Kind `incomplete` means the range holds more than `--top` (at most 50): the
  output is partial, narrow the range.
- `m365 freebusy --user <addr> [--user …] --from <date> --to <date> --json`: per person `busy`
  blocks and `free` times within working hours. Use it to find a slot.
- `m365 event create <title> --start "tuesday 14:00" [--end 15:00 | --duration 1h30m]
  [--all-day] [--location …] [--body …] [--calendar …]`: without attendees class `write`. The
  output names the new event's ref.
- `m365 event update <ref> [--title …] [--start …] [--end … | --duration …] [--location …]`,
  `m365 event delete <ref> --force`, `m365 event respond <ref> accept|decline|tentative
  [--comment …]`.

**Calendar rules**

- Anything that tells other people is class `send` (needs `--force` and `policy.send`): creating
  with `--attendee`, updating an event that has attendees or adding/removing attendees, deleting a
  meeting you organize with attendees or an invitation from someone else, and answering an
  invitation. The CLI reads the event first and refuses before changing anything. Answer an
  invitation with `--no-notify` only when the user wants nothing sent (then without `--comment`).
  `decline` removes the event from the user's calendar; with `--no-notify` the organizer is not
  told.
- Kind `conflict` on `event update` or `event delete`: someone changed the event since it was read
  and nothing changed. List it again, check that the change still makes sense, then retry once.
  `--etag <etag>` (from `--json`) changes or deletes the event only if it is still as you saw it.
  For deletes this is best effort: Microsoft does not check the etag on delete, so the CLI reads
  the event again just before deleting, and a change in that last moment is not caught.
- A ref from a listing is one occurrence of a series and changes alone. Use `--series` only when
  the user asked to change or delete the whole series.

**Contacts and people**

- `m365 people <name> --json`: people the user works with, with `emails`; use it to turn a name
  into an address before `--to` or `--attendee`. If several match, ask the user.
- `m365 contacts [words] --json`: the user's Outlook contacts.

**Rules you must follow**

- `send` (anything that leaves the mailbox) and `delete` need `--force`. Only add `--force` when
  the user has explicitly asked for exactly that action in this conversation. Prefer drafts:
  prepare, and let the human send.
- If sending is disabled for the account (`policy.send` false), you get kind `refused` even with
  `--force`. Do not look for a way around it; tell the user.
- In `m365 api`, an unknown mutation counts as `send` and `DELETE` always needs `--force`. Paths
  with `#`, backslashes, `%2F`/`%5C` or `.`/`..` segments are refused (`usage`).
- Do not add your own retry loop: the CLI already waits on throttling.

**Branch on `kind`, not on the message text** (the wording can change):

| `kind`             | What to do                                                              |
| ------------------ | ----------------------------------------------------------------------- |
| `auth`             | Stop. Ask the user to run `m365 auth login`.                            |
| `consent_required` | Stop. An administrator must consent; `m365 auth consent-url --tenant <domain>` gives the link. |
| `forbidden`        | No permission for this. Report it; do not retry.                        |
| `not_found`        | Wrong id or ref, or no access to that shared mailbox yet.               |
| `conflict`         | The item changed. Read it again before changing it.                     |
| `validation`       | The request was wrong. Fix it before trying again.                      |
| `rate_limited`     | Wait until the time the message names, then try once more. The wait applies to this account and mailbox only. |
| `server`           | Microsoft had a problem. Try once more later.                           |
| `transport`        | Network problem; safe to retry once.                                    |
| `outcome_unknown`  | A write may have happened. Check the state before repeating it (for sending: look in Sent Items). |
| `incomplete`       | The list is partial; narrow the query.                                  |
| `partial`          | A bulk command changed some messages, not all: stdout lists `done` and `failed`. Report it; retry only the failed refs. |
| `refused`          | A guardrail blocked it; nothing was sent. Tell the user, do not work around it. |
| `usage`            | The command was wrong. Check `m365 <command> --help`.                   |

---
