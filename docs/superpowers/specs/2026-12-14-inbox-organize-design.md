# m365 CLI: organising the inbox, editing drafts

Extends [2026-11-30-m365-cli-design.md](2026-11-30-m365-cli-design.md). Everything there (accounts,
refs, risk classes, `--force`, `policy.send`, read-only, error contract, rate limits, catalog, i18n)
applies unchanged unless this document says otherwise. Ships in `v0.1.0`.

## Intent

A person hands their inbox to their agent the way they would to an assistant. Two phases:

1. **Set-up, once.** The agent looks at what is in the mailbox, builds a folder structure (with
   subfolders), sorts the existing mail into it in bulk (hundreds or thousands of messages, not one
   call each), sets categories, and creates Outlook rules so that new mail is sorted on the server
   even when no agent runs.
2. **Maintenance, from time to time.** The agent looks at what still lands in the inbox, reads its
   rules back, changes or adds rules, renames or moves folders, and sorts by hand what no rule
   catches. The structure adapts over time.

Separately, the agent must be able to finish a draft: attach files to a draft that already exists,
remove an attachment, change text, subject and recipients. Attaching on a new draft, reply,
forward and send already works (`--attach`).

## Goals

- Folders: list as a tree with paths and counts, create (with parents), rename, move, delete.
- Messages in bulk: move, archive, delete (to Deleted Items), categorise, mark; by refs or by a
  selector, with `--dry-run`.
- Categories: list the mailbox's categories with colours, create one.
- An overview for planning rules: who sends how much into a folder.
- Inbox rules: list, show, create, update, enable, disable, delete. Rules are written as JSON in
  Graph's `messageRule` shape and checked by the CLI before they are saved.
- Drafts: edit an existing draft (attachments, body, subject, recipients).

## Non-goals

- Automatic replies (out of office), mailbox time zone or language settings.
- Rule simulation ("which of my mails would this rule have caught"). Graph has no endpoint for
  it; the agent judges by what remains in the inbox. Candidate for later.
- An undo journal. Bulk results carry each message's previous folder (see Output), which is enough
  to move things back. A persistent journal comes later if real use shows the need.
- Rules, category creation or the sender overview in shared mailboxes (see Shared mailboxes).
- Organising in proxy mode (see Proxy mode).

## Anti-goals

These would make the feature a failure even if every command works:

- **Mail is lost.** Nothing in this feature deletes permanently. "Delete" always means "move to
  Deleted Items". Rules with `permanentDelete` are refused, always.
- **Mail leaves silently.** A rule that forwards or redirects mail keeps doing so after the agent is
  gone. Creating or changing one is class `send` (needs `--force` and `policy.send`), and the
  refusal and the result both tell the agent to confirm with the person (see Rules).
- **The agent cannot see what it did.** Every write prints what changed; bulk commands report every
  message, including failures, never a silent partial success.

## Approaches

Three ways were considered:

- **A. A dedicated command with flags for everything,** rules included. Safe and convenient, but a
  rule has about 30 kinds of conditions and 10 kinds of actions; flags for all of them make a huge
  command that still never feels complete.
- **B. Mostly through `m365 api`,** with the CLI only learning risk classes for the new endpoints
  and recipes in `docs/agents.md`. Least code, but the agent writes raw JSON for every move, and the
  CLI would have to inspect bodies of raw requests to notice a forwarding rule, which weakens the
  safeguard that matters most.
- **C. Mixed (chosen by Daniel).** Real commands for the everyday work (folders, bulk moves,
  categories, draft editing); rules as a command that takes a JSON file in Graph's format and
  validates it (risk class from the actions, folder paths resolved, `permanentDelete` refused).

## Scopes

`MailboxSettings.ReadWrite` (rules, master category list) is added to the registration and is
requested together with `Mail.ReadWrite` for every account. **Builder's call made here:** no
separate feature switch. There are no installations yet, so no one is forced to sign in again,
and a switch would only add a configuration step. Accounts signed in before this change show the
scope under `missing` in `auth status`.

Categories on a message and everything about folders and moving need only `Mail.ReadWrite`.

## Command surface

New and changed commands. "Paths" are folder paths like `Kunden/Muster`; well-known names
(`inbox`, `archive`, `deleted`, `junk`, `drafts`, `sent`) work everywhere a folder is expected and
at the start of a path (`inbox/Newsletter`). A path without a well-known first segment starts at
the top level of the mailbox.

| Command | Class | Graph |
|---|---|---|
| `mail folders [--counts]` | read | `GET …/mailFolders` and `…/childFolders`, recursive |
| `mail folder create <path> [--parents]` | write | `POST …/mailFolders` / `…/childFolders` |
| `mail folder rename <path> <new-name>` | write | `PATCH …/mailFolders/{id}` |
| `mail folder move <path> --to <path>` | write | `POST …/mailFolders/{id}/move` |
| `mail folder delete <path>` | delete | `POST …/mailFolders/{id}/move` to `deleteditems`; never `DELETE` |
| `mail move <refs…\|selector> --folder <path>` | write | `POST …/messages/{id}/move`, batched |
| `mail archive <refs…\|selector>` | write | as move, to `archive` |
| `mail delete <refs…\|selector>` | delete | as move, to `deleteditems`; never `DELETE` |
| `mail categorize <refs…\|selector> [--add …] [--remove …] [--clear]` | write | `PATCH …/messages/{id}` `categories`, batched |
| `mail mark <refs…\|selector> …` | write | existing command, now bulk |
| `mail senders [--folder] [--since] [--limit N]` | read | pages through `…/messages?$select=from`, groups by address and domain |
| `categories` | read | `GET /me/outlook/masterCategories` |
| `categories create <name> [--color <name>]` | write | `POST /me/outlook/masterCategories` |
| `rules [--json]` | read | `GET /me/mailFolders/inbox/messageRules` |
| `rules show <n\|id>` | read | `GET …/messageRules/{id}` |
| `rules create --file <rule.json\|->` | write, `delete` or `send` by actions | `POST …/messageRules` |
| `rules update <n\|id> --file <rule.json\|->` | as create, from the new actions | `PATCH …/messageRules/{id}` |
| `rules enable\|disable <n\|id>` | write (`send` when enabling a forwarding rule) | `PATCH` `isEnabled` |
| `rules delete <n\|id>` | delete | `DELETE …/messageRules/{id}` |
| `mail draft edit <ref> [--to…] [--cc…] [--bcc…] [--subject] [--body\|--body-file] [--html] [--attach…] [--remove-attachment <n>…]` | write | `PATCH …/messages/{id}`, attachments as for `mail draft` |

Exact flag names, output wording and how arguments are parsed are left to the builder within the
conventions of the existing commands.

### Selecting messages in bulk

Bulk commands take either refs (`work/12 work/13`, full ids too) or a selector, not both:

- `--in <path>` (default `inbox`), `--from <address|@domain>` (repeatable), `--subject <words>`,
  `--before <date>`, `--since <date>`, `--unread`, `--search <words>` (Microsoft search, cannot be
  combined with the date filters; Graph does not allow `$search` with `$filter`).
- `--limit N` caps how many messages one call touches: default 500, at most 5,000. When the selector
  matches more, the command does the first N (newest first), says how many remain, and exits 0; the
  agent runs it again. This keeps one call within throttling limits and keeps output readable.
- `--dry-run` reports what would be touched (count, and per message ref, date, sender, subject,
  current folder) and makes no write request.

Refs are limited to 5,000 per call as well.

**Re-runs make progress (builder's call).** For `move`, `archive` and `delete` the handled messages
leave the selection by themselves. For `categorize` and `mark`, messages already in the target state
are skipped: through `$filter` where Graph allows it, otherwise (with `--search`) on the client while
paging. So `remaining` always falls on a re-run. Requests go through Graph JSON batching (`$batch`, 20
per request), with the existing concurrency limit (2 per mailbox) and retry rules. A batch item that
fails does not stop the others; the result lists it with its error `kind`.

### Output of bulk commands

Text: one summary line (`moved 312 of 312 to Kunden/Muster`), then failures. `--json`:
`{"schema_version":1,"done":[…],"failed":[…],"remaining":N}`, where each entry has `id`,
`from_folder`, `ref` only when the message already has one, and for failures `kind` and `error`.
**Builder's call:** bulk commands never allocate new refs. The ref index keeps 2,000 entries per
mailbox; one bulk call over 5,000 messages would otherwise push out the refs the agent got from its
own listings. `from_folder` is what lets the agent move
things back. Exit code 1 if any item failed, with kind `partial` on stderr naming the counts (new
kind, see Errors).

### Moves into Deleted Items

**Builder's call, following "deleting needs `--force`":** every route that puts mail or folders
into Deleted Items is class **delete**: `mail delete`, `mail move … --folder deleted`,
`mail folder move … --to deleted`, a rule action `delete`, a rule action `moveToFolder` with
`deleted`, and the matching `api` paths where the destination is in the request body the CLI builds
itself. Moving to Archive stays **write**. Nothing that is already inside Deleted Items can be
deleted by this CLI (kind `refused`), because the next step there is permanent.

### Dry runs

**Builder's call:** `--dry-run` is class **read**. It needs no `--force`, no `policy.send`, and works
in read-only mode, so the agent can show the person a forwarding rule before asking for consent.

## Rules

A rule file is Graph's `messageRule` resource as JSON: `displayName`, `sequence`, `isEnabled`,
`conditions`, `exceptions`, `actions`. The CLI does not invent its own format; Microsoft's
documentation is the reference for the agent, and `rules show --json` prints exactly that shape so
an existing rule can be edited and written back.

Before saving, the CLI:

1. **Resolves folders.** `moveToFolder` and `copyToFolder` accept a path or well-known name instead
   of a folder id. A folder that does not exist is an error (kind `validation`), unless
   `--create-folders` is given.
2. **Derives the risk class from the actions:**
   - `forwardTo`, `forwardAsAttachmentTo`, `redirectTo`: **send**. Needs `--force` and
     `policy.send`. The refusal message tells the agent that this rule sends mail outside the
     mailbox on its own from now on and that it must confirm with the person first, naming the
     recipients. On success the result carries a `warnings` entry with the same content, which the
     agent passes on.
   - `delete` (to Deleted Items): **delete**, needs `--force`.
   - `permanentDelete`: **refused**, always (kind `refused`), also with `--force`.
   - everything else (`moveToFolder`, `copyToFolder`, `assignCategories`, `markAsRead`,
     `markImportance`, `stopProcessingRules`): **write**.
3. **Checks the shape** enough to give a clear `validation` error before Graph does (unknown
   top-level fields, empty actions). Graph remains the authority on conditions.

`rules update` classifies by the new actions, and additionally as `send` if the existing rule
forwards and the update keeps it forwarding. `rules enable` on a forwarding rule is `send`.

`rules` (the list) marks forwarding and deleting rules in both outputs, so the agent sees them when
it reviews; this also surfaces forwarding rules it did not create. Rules are numbered by their
`sequence` order; the number is a convenience, the id is authoritative (same idea as refs).

`--dry-run` on `create` and `update` prints the resolved rule and its class and sends nothing.

## Categories

`mail categorize` sets names on messages. A name that does not exist in the master list is still
set (Outlook shows it without colour) and the result carries a warning naming it, with the hint to
run `categories create`. Colours are given by name (`red`, `orange`, `yellow`, `green`, `blue`,
`purple`, and the rest of Outlook's 25 presets by their display names); the CLI maps them to
`preset0`…`preset24`. Renaming or deleting master categories is not offered.

## Drafts

`mail draft edit` works only on messages with `isDraft: true`; otherwise kind `refused` ("not a
draft"). Given recipient flags replace that recipient list; omitted flags leave it as it is.
`--body` replaces the body (plain text unless `--html`), **but only on new drafts.** On a reply or
forward draft the body holds the quoted original, and on a forward the forwarded message itself;
replacing it would lose them (measured for replies in Task 2). **Builder's call:** `--body` on a
draft that is a reply or forward, or where the CLI cannot rule that out, is refused with the hint
to create a new reply or forward with the right text and delete the old draft. Subject,
recipients and attachments can be changed on every draft. Attachments are added with the existing
upload logic (small inline, above 3 MB via upload session, 150 MB in total including the ones
already on the draft) and removed by their number from `mail attachment <ref>`. The sign-off is
never added to a draft, and `mail send <ref>` sends a saved draft unchanged, as today: an agent
that wants the sign-off writes it into the body.

Removing an attachment from one's own draft is class **write**, not delete: nothing has left the
mailbox and the draft is the agent's own work. The `api` rule for `DELETE …/attachments/*` stays
`delete`, because a raw request does not know whether the message is a draft.

## Shared mailboxes

With `--mailbox`, folders, moving, archiving, deleting, categorising and draft editing work as in
the own mailbox (scope `Mail.ReadWrite.Shared`). Rules, `categories` and `categories create` are
refused with `--mailbox` (kind `refused`, saying that Microsoft only allows this in the signed-in
person's own mailbox): there is no delegated shared scope for mailbox settings. `mail senders`
works in shared mailboxes too.

## Proxy mode

As today, writes that leave the mailbox are refused locally in proxy mode. New commands that move
messages or folders, delete anything, or touch rules carry `LeavesMailbox` and are refused there;
categorising, marking, creating and renaming folders and editing drafts are allowed. Bulk commands
use `$batch` in both modes; whether the platform's proxy lets `$batch` through, and what else it
permits, is a platform decision, not part of this CLI.

## Errors

One new kind:

| `kind` | Meaning |
|---|---|
| `partial` | a bulk command finished, some items failed; stdout lists done and failed |

Everything else maps to the existing kinds. `ErrorFolderExists` maps to `conflict`. Graph errors
on rule conditions map to `validation` with Graph's message (it contains no mail content).

## `api` rules

The raw `api` command learns the classes of the new endpoints so it is not a bypass:
`…/mailFolders` POST, PATCH and `/move` write (move with `LeavesMailbox`), `DELETE` delete;
`/me/outlook/masterCategories` POST write, PATCH and DELETE delete; `…/messageRules` POST and PATCH
**send** (a raw request may forward, and the CLI does not inspect raw bodies), DELETE delete;
`/$batch` **send** (it can contain anything).

## Testing

As in the main design: fake Graph for every command, refusal before any request, golden catalog,
both languages. In addition:

- Rule classification as a table test over every action, including combinations and updates that
  add or remove forwarding.
- Bulk: batching in 20s, mixed success and failure, `--limit` and `remaining`, `--dry-run` sends
  only reads.
- Folder paths: nested, well-known prefixes, names with `/` (escaping is the builder's call),
  ambiguous names.
- **Live acceptance by hand** against the test tenant before the release: create a folder tree,
  move and categorise 20+ test messages in bulk and back, create a moving rule and see it act on a
  new mail, create a forwarding rule (refused without `--force`, then created, then deleted), edit a
  draft with an attachment above 3 MB. On Windows in the VM as well.

## Measure before relying on

Graph behaviour to verify in the test tenant during the build, the same way the main design did:

- `$batch` with `Prefer: IdType="ImmutableId"` per item: are ids immutable inside batch responses?
- Throttling of `$batch` against the 4-concurrent-requests-per-mailbox limit.
- Whether `moveToFolder` in rules accepts an immutable folder id.

## Left to the builder

Flag spelling, text output, folder-path escaping, colour name list, internal package layout, how
`mail senders` presents domains, the exact order of work. Anything that changes a goal, an
anti-goal or a risk class goes back to Daniel.
