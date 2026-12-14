# m365

A command-line client for Microsoft 365 Outlook (mail, calendar, contacts), built for AI agents
and for people: one static binary for Linux, macOS and Windows, no runtime dependencies.
stdout carries the result and nothing else; every failure leaves one line of JSON on stderr with a
stable `kind`.

> **Status:** feature complete for `v0.1.0`: configuration, sign-in, the Graph client, the error
> contract, the guardrails, `m365 me`, the raw `m365 api` escape hatch, and the mail, calendar,
> contacts and people commands.

## Install

```sh
go install github.com/wir-drei-digital/m365-cli/cmd/m365@latest
```

Or download a binary from [GitHub Releases](https://github.com/wir-drei-digital/m365-cli/releases):

| OS      | Architectures | Archive   |
| ------- | ------------- | --------- |
| Linux   | amd64, arm64  | `.tar.gz` |
| macOS   | amd64, arm64  | `.tar.gz` |
| Windows | amd64, arm64  | `.zip`    |

Each release also ships `checksums.txt` and a `m365-proxyonly` build for Linux (see
[Access modes](#access-modes)).

Setting it up for a whole organisation (admin consent, shared mailboxes, each person's first
sign-in): [docs/organisation-setup.md](docs/organisation-setup.md).

### Windows

Tested on Windows 11 (ARM64 natively, amd64 under emulation): browser sign-in, the token key in
the Credential Manager, mail, calendar and contacts.

- **Windows PowerShell 5.1 and UTF-8.** The CLI writes UTF-8. In the console that shows
  correctly, but when Windows PowerShell 5.1 captures the output (`$r = m365 today`, a pipe), it
  decodes with the console code page and turns `·` or `ü` into garbage. Set this once per session
  (or in the profile) before capturing: `[Console]::OutputEncoding = [Text.Encoding]::UTF8`.
  PowerShell 7, `cmd` and Git Bash need nothing.
- **Microsoft Defender.** The binaries are not code-signed yet. An early build that opened the
  browser through `rundll32` and carried no version information was quarantined right after
  `m365 auth login` (`Trojan:Win32/Bearfoos.B!ml`, a false positive). Since then the CLI opens
  the browser with ShellExecute and the `.exe` carries version information and a manifest
  (`winres/winres.json`); that build signed in without a detection. Machine-learning verdicts can
  still change. If Defender quarantines `m365.exe`, restore it from the protection history and
  allow it there.

## Sign in

The CLI is a public client (no secret) using the Microsoft identity platform with delegated
permissions only. It needs an app registration's client ID: releases carry the published one;
development builds need `M365_CLIENT_ID` or a per-account `client_id` (your organisation's own
registration also works; it needs the redirect URI `http://localhost` as a mobile and desktop
platform and "Allow public client flows" for the device code).

The quickest way in:

```sh
m365 init
```

It asks for the account name, your login, shared mailboxes, whether sending is allowed and the
language, signs you in and checks the result with `GET /me`. It needs a terminal. The
non-interactive path:

```sh
m365 config set account.work.login someone@example.com
m365 auth login                 # browser (auth code with PKCE, loopback redirect)
m365 auth login --device-code   # or a code to type on another device
m365 auth status                # one line of JSON, no network
m365 me
```

`auth login` uses the device code flow automatically when no browser can be opened. The first
sign-in goes through `organizations`; the tenant from the ID token is then pinned to the account
and used for every later sign-in and token refresh. Without any configured account, `auth login`
creates one named after the local part of the login and makes it the default. With a configured
`login`, a sign-in as anyone else is refused and nothing is stored.

Agents never sign in: `auth login` and `init` need a human. When an agent sees kind `auth`, the
fix is a human running `m365 auth login`.

**Admin consent.** If your organisation requires an administrator to approve the permissions,
sign-in fails with kind `consent_required`. `m365 auth consent-url --tenant example.com` prints
the link for exactly the permissions your configuration needs.

**Permissions** are requested per account from what the configuration enables:

| Feature                                  | Delegated scopes                                        |
| ---------------------------------------- | ------------------------------------------------------- |
| always                                   | `User.Read` (MSAL adds `openid profile offline_access`) |
| mail read, drafts, mark, move, folders   | `Mail.ReadWrite`                                        |
| inbox rules, categories                  | `MailboxSettings.ReadWrite`                             |
| sending (only with `policy.send: true`)  | `Mail.Send`                                             |
| calendar                                 | `Calendars.ReadWrite`                                   |
| contacts, people                         | `Contacts.Read People.Read`                             |
| shared mailboxes (only if configured)    | `Mail.ReadWrite.Shared Calendars.ReadWrite.Shared`, with sending also `Mail.Send.Shared` |

Changing the configuration so that it needs more (enabling sending, adding a shared mailbox)
makes `auth status` list the missing scopes under `missing`, and Graph commands answer kind
`auth` until you run `m365 auth login` again.

`auth status` also reports `expires_at` (the current access token) and `refresh_expires_at`. The
latter is an estimate, last token use plus 90 days; Microsoft does not report it, and a revoked
sign-in ends earlier.

**Where the tokens live.** `storage: keychain` keeps a random 256-bit key in the OS keychain
(macOS Keychain, Windows Credential Manager, Secret Service on Linux) and the MSAL token cache
AES-GCM-encrypted in a `0600` file. `storage: file` keeps the cache as a plain `0600` file in a
`0700` directory, for hosts without a keychain. `storage: auto` (default) picks the keychain when
it accepts a write; otherwise (for example a locked keychain over SSH) it uses a file and the
sign-in says so on stderr. `auth status` names the location. On Windows the `0600`/`0700` modes do
not apply; the files are protected by the ACLs of your user profile. `auth logout` removes the tokens from this
machine. See [SECURITY.md](SECURITY.md) for what the token can do and how to revoke it.

## Configuration

`m365 config path` prints the location: `<user config dir>/m365/config.json`, or `M365_CONFIG`.
The file is written `0600` in a `0700` directory via temp file and rename (on Windows the
profile's ACLs apply instead of modes). Token caches (`tokens/`) and state such as refs and
remembered throttling (`state/`) live next to it. In proxy mode the config file is optional: in a
sandbox without `HOME` or a config directory the CLI runs with an empty configuration, without
throttle memory, and keeps refs in memory for the process only.

```json
{
  "default_account": "work",
  "timezone": "Europe/Zurich",
  "lang": "en",
  "accounts": {
    "work": {
      "login": "someone@example.com",
      "tenant": "<set by auth login>",
      "home_account_id": "<set by auth login>",
      "mailboxes": { "office": "office@example.com" },
      "storage": "auto",
      "policy": { "send": false, "read_only": false, "signoff": "" }
    }
  }
}
```

`m365 config set <key> <value>` and `m365 config unset <key>` take `default_account`, `timezone`,
`lang`, and `account.<name>.` followed by `login`, `client_id`, `storage`, `policy.send`,
`policy.read_only`, `policy.signoff` or `mailboxes.<alias>`. `config unset account.<name>` removes
an account together with its tokens. Setting a key of an account that does not exist creates it
and prints `created account <name>` on stderr, so a typo is visible. Setting a different `login`
on a signed-in account signs it out (its tokens are removed). `m365 accounts` lists the accounts
and marks the default.

Environment variables win over the file:

| Variable                  | Purpose                                                        |
| ------------------------- | -------------------------------------------------------------- |
| `M365_MODE`               | `local` (default) or `proxy`                                   |
| `M365_URL`                | proxy root URL (proxy mode); the CLI appends `/v1.0`           |
| `M365_CONFIG`             | alternative config path                                        |
| `M365_ACCOUNT`            | account for this process (`--account` wins)                    |
| `M365_READ_ONLY=1`        | only read-class commands                                       |
| `M365_LANG`               | `en` or `de` (then `lang`, then `LANG`)                        |
| `M365_CLIENT_ID`          | app registration client ID                                     |
| `M365_GRAPH_BASE_URL`     | other Graph root, only with `M365_ALLOW_CUSTOM_BASE=1`         |
| `M365_AUTHORITY_HOST`     | sign-in host for tests: loopback addresses only, and only with `M365_ALLOW_CUSTOM_BASE=1` |
| `M365_LIVE=1`             | enables the live end-to-end test                               |
| `M365_TEST_NOW`           | test only: the date and time (RFC 3339) the calendar commands count from; honoured only with `M365_ALLOW_CUSTOM_BASE=1` |

## Access modes

- **`local`** (default): the binary signs the user in and holds the token cache.
- **`proxy`** (`M365_MODE=proxy`): requests go to `M365_URL`, a trusted proxy that adds the
  credential and talks TLS to Microsoft Graph. The binary sends no `Authorization` header, reads
  no token, and refuses sign-in and config changes. Writes that leave the mailbox (sending,
  calendar changes, moves) are refused locally; the proxy is expected to enforce the same and more.

The `m365-proxyonly` build contains no sign-in and no token storage code at all and is always in
proxy mode, so a misconfigured sandbox can never start a sign-in. Without `M365_URL` it fails with
kind `auth`.

`M365_URL` should be `https`, or plain `http` only on loopback or inside the sandbox's own
network: over plain `http` mail content travels in clear text, even though no credential does.

## Mail

```sh
m365 mail list                              # inbox, newest 20: work/1, work/2, ...
m365 mail list --unread --since monday      # --since takes today, monday, -7, 2026-11-01, 1.11.
m365 mail list --folder sent --top 50       # inbox, sent, drafts, archive, deleted, junk, or a folder name
m365 mail search offer 2026                 # Microsoft search, sorted newest first
m365 mail read work/1                       # clean text; does not mark the message as read
m365 mail mark work/1 --read                # or --unread, --flag, --unflag
m365 mail move work/1 --folder archive
m365 mail draft edit work/7 --subject "Offer v2" --attach offer.pdf --remove-attachment 1
```

**Refs.** Listings show messages as `<account>/<n>` (`work/12`), or `<alias>/<n>` in a shared
mailbox (`office/3`). The numbers stay with the message, also after a move, and every command
that takes a ref also takes a full message id. `--json` carries both (`ref`, `id`) next to
`received`, `from`, `to`, `cc`, `subject`, `is_read`, `flagged`, `has_attachments`,
`conversation_id`.

**Reading.** `mail read` shows the new text of a reply only: Microsoft drops the quoted history
(`uniqueBody`). Forwards (`FW:`, `Fwd:`, `WG:`, `TR:`, `RV:`, `VS:`, `I:`, also behind tags such
as `[EXTERNAL]`) show the whole body, because there the new text would drop the forwarded
message. `--full` always shows the whole body. The text is cleaned without changing its words:
Safe Links and Proofpoint links are unwrapped, `utm_*` and similar tracking parameters removed,
invisible fill characters and image placeholders dropped. Above 3,000 characters the command
refuses with kind `refused` and names the length; `--max-chars` raises the limit up to 30,000.
It never cuts a text short.

**Attachments.**

```sh
m365 mail attachment work/2                 # numbered list
m365 mail attachment work/2 1               # save number 1 in the current directory
m365 mail attachment work/2 1 --output ~/Downloads/ --overwrite
```

Names from the mail are sanitized (no directories, no `..`, no control characters, no reserved
Windows names, no leading dot), so a file always lands directly in the target directory. An
existing file is only replaced with `--overwrite`. Files are written `0600`. Attached messages are
saved as `.eml`; link attachments print their link. At most 150 MB. Downloads stream into a
temporary file next to the target; a download stops only when no data arrives for 30 seconds,
and one that breaks off or passes the limit leaves nothing behind.

**Drafts first.** Writing commands save drafts; a human (or an agent the human told to) sends.

```sh
m365 mail draft --to "Anna Example <anna@example.com>" --subject "Offer" --body-file offer.txt --attach offer.pdf
m365 mail reply work/1 --body "Thanks, that works."          # draft in the same conversation
m365 mail reply work/1 --all --body-file - < answer.txt      # body from stdin
m365 mail forward work/2 --to someone@example.com --body "FYI"
m365 mail send work/7 --force                                # send a saved draft as it is
```

Recipients (`--to`, `--cc`, `--bcc`) are repeatable and comma-separated, each `addr` or
`Name <addr>`; `mail forward` takes `--to` only for now (no `--cc`/`--bcc`). The body comes from `--body`, `--body-file <path>` or `--body-file -`; `--html`
sends it as HTML. Attachments below 3 MB are sent with the draft, larger ones through an upload
session (150 MB in total). Replies and forwards put your text above the quoted original; a
plain-text body is converted to HTML there (paragraphs and line breaks kept), because Outlook
inserts it into the HTML conversation.

**Editing a draft.** `mail draft edit <ref>` changes the recipients (a given `--to`, `--cc` or
`--bcc` replaces that list), `--subject`, attachments (`--attach`, `--remove-attachment <n>` by
the number `mail attachment` shows) and, on new drafts only, the text. On a reply or forward the
text holds the quoted original, so `--body` is refused there: create the reply again instead.

**Sending** is class `send`: it needs `--force` and `policy.send: true` on the account (which adds
`Mail.Send` at the next `m365 auth login`). `mail reply … --send`, `mail forward … --send` and
`mail send --to … --subject … --body …` send in one call and append `policy.signoff` (after a
blank line) unless `--no-signoff`; `mail send <ref>` sends a saved draft unchanged. If the
connection breaks after a send left, the answer is `outcome_unknown`: look in Sent Items before
sending again. Nothing is retried.

**Shared mailboxes.** Configure them once, then add `--mailbox <alias|address>`:

```sh
m365 config set account.work.mailboxes.office office@example.com
m365 auth login                                   # grants the .Shared scopes
m365 mail list --mailbox office                   # office/1, office/2, ...
m365 mail read office/1                           # the ref knows its mailbox
```

An address that is not configured is a `usage` error. A Microsoft 365 group address answers
`forbidden` ("a group, not a shared mailbox"); a mailbox whose permissions are still propagating
(up to 60 minutes) answers `not_found`.

## Organizing the mailbox

Folders, bulk moves, categories and inbox rules, so an agent can set up a mailbox once and keep
it in order afterwards.

```sh
m365 mail folders --counts                            # the tree with paths: Kunden/Muster
m365 mail folder create Kunden/Muster --parents
m365 mail folder rename Kunden/Muster "Muster AG"     # also: move --to, delete (to Deleted Items)
m365 mail senders --since -90 --json                  # who fills the inbox, by address and domain
m365 mail archive --from @newsletter.example.com --before -30 --dry-run
m365 mail archive --from @newsletter.example.com --before -30
m365 mail move --from anna@example.com --folder Kunden/Muster
m365 mail categorize work/3 work/4 --add Rechnung      # or a selector; --remove, --clear
m365 mail mark --in archive --before -30 --read      # mark has no --unread selector
m365 mail delete --subject "Webinar" --before -60 --force
m365 categories create Rechnung --color green
```

**Folders.** A folder is named by its path (`Kunden/Muster`; `\/` for a slash in a name) or a
well-known name (inbox, sent, drafts, archive, deleted, junk). The six standard folders cannot be
renamed, moved or deleted. Deleting a folder moves it to Deleted Items; it is class `delete`.

**Bulk commands** (`mail move`, `archive`, `delete`, `categorize`, `mark`) take refs, or a
selector: `--in <folder>` (default inbox), `--from <address|@domain>` (repeatable), `--subject`,
`--search`, `--before`, `--since`, `--unread` (not on `mail mark`), `--limit` (default 500, at most 5,000). They never
change more than `--limit` messages: the output says how many are left (`remaining`), so the same
command run again takes the next batch. One call scans at most 50,000 messages; when a sparse
selection stops there, the output carries `continue_before`, and the same command with
`--before <that time>` goes on with the older mail. Requests go out in batches of 20. `--dry-run` lists what
would change, as class `read`. If some messages fail, the others stay done: the result lists
`done` and `failed` on stdout, and the error line on stderr is kind `partial`.

**Deleting is moving.** `mail delete` and any move into Deleted Items are class `delete` and need
`--force`. Nothing here deletes for good: mail already in Deleted Items is refused. Prefer
`mail archive` when the person only wants the inbox clean.

**Categories** live in the own mailbox (`m365 categories`, `categories create`). `mail
categorize` warns about names that are not in the list, since Outlook shows those without a
colour.

**Inbox rules** are Microsoft's messageRule JSON, as `rules show` prints it:

```sh
m365 rules                                   # numbered in the order they run; forwards marked
m365 rules show 2 --json > rule.json
m365 rules create --file rule.json --dry-run # the resolved rule and its class, nothing saved
m365 rules create --file rule.json --create-folders
m365 rules update 2 --file rule.json
m365 rules disable 2                         # enable, and delete --force
```

```json
{"displayName": "Muster", "sequence": 1,
 "conditions": {"senderContains": ["muster.example.com"]},
 "actions": {"moveToFolder": "Kunden/Muster", "stopProcessingRules": true}}
```

`moveToFolder` and `copyToFolder` take a folder path; the CLI saves the folder's id. A rule
that forwards or redirects (`forwardTo`, `forwardAsAttachmentTo`, `redirectTo`) keeps sending
mail out of the mailbox on its own, so it is class `send`: it needs `--force` and
`policy.send`, and the output carries a warning that names the recipients. Agents must confirm
such a rule with the person first. Changing only the conditions of a forwarding rule stays class
`send`; new `actions` replace the old ones whole (as Microsoft does) and are classed alone. A rule that deletes is class `delete`. `permanentDelete` is
always refused. Rules and categories exist only in the own mailbox; `--mailbox` is refused.

## Calendar

```sh
m365 today                                  # today and tomorrow, days without events too
m365 week                                   # the next seven days from today
m365 events --from monday --days 5          # --from, --to (the last day) or --days; at most 100 days
m365 events review                          # words: 14 days back, 100 days in total, subject and location
m365 events --calendar Team                 # a calendar by its name (default: the main calendar)
m365 events --mailbox office                # a shared mailbox's calendar: office/e1, office/e2, ...
```

```
work · Mon 30.11.2026 to Sun 06.12.2026

today, Mon 30.11.2026
  09:00-09:15  work/e1  Standup · series
  14:00-15:30  work/e2  Review · Room 1 · tentative · online

Wed 02.12.2026
  all day until Thu 03.12.  work/e3  Offsite
```

Events are grouped by day; an event that covers several days shows on each of them, marked
`continues` after its first (in `--json` it stays one entry). A series shows as its single
occurrences (`series`), and an invitation shows your answer (`accepted`, `tentative`, `declined`,
`not answered`). Words are matched on subject and location; without `--from` a search covers 14
days back and 100 days in total, and it reads up to 1,000 events of the range before keeping
`--top` of the hits. Events have their own
refs, `<account>/e<n>` (`work/e3`), apart from message refs; every command that takes an event
ref also takes a full event id. `--json` carries `ref`, `id`, `subject`, `start` and `end` (RFC
3339 in the configured timezone; all-day events run from midnight to the midnight after the last
day), `all_day`, `location`, `organizer`, `attendees` (`name`, `address`, `type`, `response`),
`is_organizer`, `response`, `type` (`singleInstance`, `occurrence`, `exception`), `series_master_id`,
`show_as`, `online_meeting_url`, `cancelled` and `etag`. A listing returns at most `--top` events
(at most 50); when the range holds more, the partial list is printed and the command ends with
kind `incomplete`: narrow the range.

**Find a slot.**

```sh
m365 freebusy --user anna@example.com --user ben@example.com --from tomorrow --to tomorrow
```

```
anna@example.com · working hours Mon,Tue,Wed,Thu,Fri 08:00-17:00
  Tue 01.12. 08:00-09:00  free
  Tue 01.12. 09:00-11:00  busy
  Tue 01.12. 11:00-17:00  free
```

Busy blocks are merged (the strongest status wins); free times are shown within the working
hours Microsoft reports, in that person's zone (the zone is named in the header when its offset
differs from yours). Microsoft names these zones the Windows way (`W. Europe Standard Time`);
the CLI maps them to IANA zones with CLDR's `windowsZones` table (generated into
`internal/tz` by `tools/genwinzones`). A custom zone without a usable name falls back to the
configured timezone. A day at `--to` counts until its end; `--interval` (minutes, default 30)
is the resolution of `availability_view`. Up to 20 people, at most 100 days.

**Create, change, delete.**

```sh
m365 event create Lunch with Anna --start "tomorrow 12:30" --duration 1h30m --location Cafe
m365 event create Holiday --all-day --start 2026-12-24 --end 2026-12-26      # --end is the last day
m365 event update work/e3 --start "friday 15:00"          # keeps the length; --end 16:00 is on the start's day
m365 event update work/e3 --title "Dentist" --location "Main street 1"
m365 event delete work/e3 --force
m365 event respond work/e2 accept --comment "See you there" --force
m365 event respond work/e2 tentative --no-notify          # only your calendar, nothing is sent
```

`decline` removes the event from your calendar (Outlook moves it to Deleted Items); with
`--no-notify` the organizer is not told, and `--comment` is refused because it would reach no one.

Times are in the configured timezone. Without `--end` or `--duration` an event lasts an hour
(all day: one day). Creating reads the event back and prints its ref and times as stored.

**Why attendees mean `--force`.** Exchange tells the people on an event about every change, so
anything that involves them is class `send` and needs `--force` and `policy.send`:
`event create --attendee …` (invitations), `event update` of an event that has attendees or with
`--add-attendee`/`--remove-attendee` (updates, invitations, cancellations), `event delete` of a
meeting you organize with attendees (cancellations) or of an invitation (counts as a decline), and
`event respond` (the answer goes to the organizer) unless `--no-notify`. `event update` and
`event delete` read the event first and decide the class from it before changing anything; a
refusal changes nothing. Changing your own copy of someone else's invitation also counts as
`send`: Exchange may not tell anyone, but the CLI cannot be sure, so it errs on the safe side.

**Conflicts.** `event update` sends the event's etag (`If-Match`). If someone changed the event
between the read and the write, the answer is kind `conflict` (HTTP 412) and nothing changed:

```sh
m365 event update work/e3 --title "Moved"
# {"kind":"conflict","error":"someone changed the event since it was read; nothing was changed. …","status":412,…}
m365 week                                   # read it again, then retry
```

`--etag <etag>` (from `--json`) changes the event only if it is still exactly as you saw it.

Deletes are protected less: Microsoft ignores `If-Match` on `DELETE` (measured: a stale etag
still deletes). `event delete` therefore reads the event once more right before deleting it and
answers `conflict` (without an HTTP status) if the etag changed since the first read, or since
the listing with `--etag`; if someone added attendees meanwhile, the fresh read makes it class
`send`. This is best effort: a change in the moment between that read and the delete is not
caught, and Microsoft deletes the changed event.

**Series.** A ref from a listing is one occurrence; changing or deleting it affects only that
occurrence. `--series` applies the change to the whole series; a series itself (given by its
full id) needs `--series`.

All calendar changes are refused in proxy mode. With `--mailbox` every command works on a shared
mailbox's calendar (`Calendars.ReadWrite.Shared`).

## Contacts and people

```sh
m365 contacts                               # your Outlook contacts, by name (20, --top up to 50)
m365 contacts example ben                   # the first word: name starts with it; every word must match
m365 people anna                            # people you work with, most relevant first
```

```
  Anna Example · anna@example.com · Example AG
```

`contacts` asks Microsoft for contacts whose display name, given name or surname starts with the
first word, then keeps those where every word appears in the name, an address or the company.
`people` is the quick way to turn a name into an address for `--to` or `--attendee`. Both are
read-only; names and addresses only ever appear on stdout, never in error messages. `--json`
gives `contacts` (`name`, `emails`, `company`, `job_title`, `business_phones`, `mobile_phone`) or
`people` (`name`, `emails`, `company`, `job_title`) and `more`.

## Usage

```sh
m365 commands --json                       # the catalog: class, scopes, Graph path, flag_class, flag_scopes, escalates_to
m365 me --json
m365 api GET /me/mailFolders               # raw Graph v1.0 request, guardrails apply
m365 api GET /me/messages --query '$top=5' --query '$select=subject'
m365 api PATCH /me/messages/<id> --data '{"isRead":true}'
m365 api DELETE /me/messages/<id> --force
```

Every command takes `--account <name>`, `--json` (output with `schema_version: 1`) and
`--verbose` (method, shortened path, status and timing on stderr; tokens, JWTs and addresses are
always redacted).

Every request sends `Prefer: IdType="ImmutableId"`, so ids survive moves. Requests are retried
on `429` and on `503` with `Retry-After` (at most 3 attempts, at most 60 seconds per wait, within
a total budget); Ctrl-C cancels a wait, a second Ctrl-C ends the process. When the budget runs
out, the end of the throttle is remembered per account and mailbox, and the next call for that
account and mailbox before it fails fast. At most 2 requests per mailbox run at once. Network
errors and server errors are retried for reads only; a write that may have reached Microsoft is
never replayed (`outcome_unknown`).

## Guardrails

- **Risk classes.** Every command and every known `api` path is `read`, `write`, `send` or
  `delete`. `send` means something leaves the mailbox: mail, invitations, cancellations, meeting
  responses. A flag can change the class of one call: `mail reply` and `mail forward` are
  `write`, with `--send` they are `send` and need `Mail.Send`; `event create --attendee` is
  `send`; `event respond --no-notify` is `write` (the catalog lists this under `flag_class` and
  `flag_scopes`). `event update` and `event delete` also become `send` when the event they touch
  involves other people; that is decided after reading the event and before changing it, and the
  catalog says so with `escalates_to: "send"`. Likewise `mail move` becomes `delete` into Deleted
  Items, and `rules create`, `rules update` and `rules enable` become `send` for a forwarding rule.
- **`--force`** is required for `send` and `delete`. It is checked before any network I/O and
  cannot be set through the environment, so the decision stays visible in an agent's transcript.
- **`policy.send`** (per account, default `false`) refuses `send` even with `--force`.
- **Read-only:** `M365_READ_ONLY=1` or `policy.read_only` allows only `read`; `m365 api` then
  allows only `GET`.
- **`api` is not a bypass.** Known paths inherit their class (paths under `/users/<address>/`
  count like `/me/`); unknown mutations count as `send`; `DELETE` always needs `--force`. Calendar
  mutations through `api` count as `send`, since they may notify attendees; `…/move` of messages
  or folders counts as `delete`, since it may target Deleted Items. The path is classified
  exactly as it is sent: paths with `#`, backslashes, encoded slashes or backslashes (`%2F`,
  `%5C`) or `.`/`..` segments are refused with kind `usage`.
- **Credential confinement.** In local mode the token goes only to `https://graph.microsoft.com`
  and sign-in only to `https://login.microsoftonline.com`. Another Graph host needs
  `M365_ALLOW_CUSTOM_BASE=1`; another sign-in host is accepted only on loopback (for tests), so
  the tool can never show someone else's login page or device code. Plain `http` is refused
  except on loopback, base URLs with a user name or password are refused, and redirects are never
  followed.

Every refusal is kind `refused`, exit code 2, and nothing was sent.

## Error contract and exit codes

Errors are exactly one line of JSON on stderr; stdout stays empty:

```json
{"kind":"not_found","error":"GET /me/messages/AAkALg…: HTTP 404, not found [ErrorItemNotFound]","status":404,"details":{"error":{"code":"ErrorItemNotFound","message":"…"}}}
```

`status` is omitted when no HTTP response was involved; `details` carries the parsed Graph error
or `null`. The interactive commands `auth login` and `init` print human instructions (such as the
device code) on stderr before that line. Branch on `kind`:

| `kind`             | Meaning                                                                       |
| ------------------ | ----------------------------------------------------------------------------- |
| `auth`             | 401, sign-in missing, expired (90 days unused) or revoked; proxy mode without `M365_URL` |
| `consent_required` | admin consent missing; the message names `auth consent-url`                   |
| `forbidden`        | 403; also "this is a Microsoft 365 group, not a shared mailbox"               |
| `not_found`        | 404/410; under `/users/<mailbox>/` also "no access, or permissions still propagating" |
| `conflict`         | the item changed since it was read: 412 on `event update`; on `event delete` found by reading again (best effort) |
| `validation`       | other 4xx; an unexpected 3xx (names the `Location`)                           |
| `rate_limited`     | 429 after the retry budget, or a remembered throttle still running            |
| `server`           | 5xx                                                                           |
| `transport`        | network failure, safe to retry                                                |
| `outcome_unknown`  | a write may have been applied; verify before retrying                         |
| `incomplete`       | a list hit its limit; stdout is partial                                       |
| `refused`          | blocked by mode, `--force`, `policy.send` or read-only; nothing was sent       |
| `usage`            | wrong invocation; nothing was sent                                            |

| Exit code | Meaning                              |
| --------- | ------------------------------------ |
| `0`       | success                              |
| `1`       | API or network error                 |
| `2`       | usage error or refusal (`usage`, `refused`) |

Messages are short, in English or German, and never contain mail content or credentials. Their
wording is not part of the public API; `kind` is.

## Compatibility

SemVer. The public API is: commands, flags, exit codes, the error schema, the `--json` schema and
the catalog schema (`schema_version`). New optional fields may appear under the same
`schema_version`; ignore fields you do not know. Go packages under `internal/` and message
wording are not public API.

## Development

```sh
make build            # bin/m365 (CGO_ENABLED=0); CLIENT_ID=... VERSION=... to embed them
make build-proxyonly  # bin/m365-proxyonly
make test             # go test ./...
make golden           # regenerate the catalog golden file after reviewing the diff
make check            # gofmt, vet, staticcheck, tests (both builds), cross-compile: what CI runs
```

`e2e/` builds the real binary and drives it against a fake Graph and a fake identity provider on
loopback, each run with its own `HOME` and config. `e2e/live_test.go` runs read-only checks
against a real account and is skipped unless `M365_LIVE=1`:

```sh
m365 auth login
M365_LIVE=1 M365_ACCOUNT=work go test ./e2e -run TestLive -v
```

No real tenant ID, client ID, address or token may appear in the repository; a test and a secret
scan in CI enforce it. Use invented values such as `00000000-0000-0000-0000-000000000000` and
`someone@example.com`.

## License

MIT, see [LICENSE](LICENSE). The binary contains the Windows time zone table of Unicode CLDR
(release-47, `windowsZones.xml`) under the Unicode License v3; see
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) and [LICENSES/Unicode-3.0.txt](LICENSES/Unicode-3.0.txt).
Release archives include both files next to `LICENSE`.
