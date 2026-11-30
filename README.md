# m365

A command-line client for Microsoft 365 Outlook (mail, calendar, contacts), built for AI agents
and for people: one static binary for Linux, macOS and Windows, no runtime dependencies.
stdout carries the result and nothing else; every failure leaves one line of JSON on stderr with a
stable `kind`.

> **Status:** mail. This version has configuration, sign-in, the Graph client, the error
> contract, the guardrails, `m365 me`, the raw `m365 api` escape hatch and the mail commands.
> Calendar, contacts and people commands follow.

## Install

```sh
go install github.com/wir-drei-digital/m365-cli/cmd/m365@latest
```

Or download a binary from [GitHub Releases](https://github.com/wir-drei-digital/m365-cli/releases):

| OS      | Architectures | Archive   |
| ------- | ------------- | --------- |
| Linux   | amd64, arm64  | `.tar.gz` |
| macOS   | amd64, arm64  | `.tar.gz` |
| Windows | amd64         | `.zip`    |

Each release also ships `checksums.txt` and a `m365-proxyonly` build for Linux (see
[Access modes](#access-modes)).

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
| mail read, drafts, mark, move            | `Mail.ReadWrite`                                        |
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

## Usage

```sh
m365 commands --json                       # the catalog: class, scopes, Graph path, flag_class, flag_scopes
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
  responses. A flag can raise the class of one call: `mail reply` and `mail forward` are
  `write`, with `--send` they are `send` and need `Mail.Send` (the catalog lists this under
  `flag_class` and `flag_scopes`).
- **`--force`** is required for `send` and `delete`. It is checked before any network I/O and
  cannot be set through the environment, so the decision stays visible in an agent's transcript.
- **`policy.send`** (per account, default `false`) refuses `send` even with `--force`.
- **Read-only:** `M365_READ_ONLY=1` or `policy.read_only` allows only `read`; `m365 api` then
  allows only `GET`.
- **`api` is not a bypass.** Known paths inherit their class (paths under `/users/<address>/`
  count like `/me/`); unknown mutations count as `send`; `DELETE` always needs `--force`. Calendar
  mutations through `api` count as `send`, since they may notify attendees. The path is classified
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
| `conflict`         | 412: the item changed since it was read                                       |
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

MIT, see [LICENSE](LICENSE).
