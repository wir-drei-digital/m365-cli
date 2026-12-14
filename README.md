# m365

A command-line client for Microsoft 365 Outlook (mail, calendar, contacts), built for AI agents
and for people. One static binary for Linux, macOS and Windows. stdout carries the result and
nothing else; every failure is one line of JSON on stderr with a stable `kind`.

- **For agents:** paste [docs/agents.md](docs/agents.md) into the agent's instructions.
- **For an organisation:** [docs/organisation-setup.md](docs/organisation-setup.md) (admin
  consent, shared mailboxes, first sign-in).
- **Every detail:** [docs/reference.md](docs/reference.md).

## Install

Download a binary from [Releases](https://github.com/wir-drei-digital/m365-cli/releases)
(Linux and macOS `.tar.gz`, Windows `.zip`, each amd64 and arm64; `checksums.txt` alongside), or:

```sh
go install github.com/wir-drei-digital/m365-cli/cmd/m365@latest   # needs M365_CLIENT_ID
```

Release binaries carry the published app registration. A build from source needs a client ID of
your own (`M365_CLIENT_ID`); see [Sign in](docs/reference.md#sign-in).

### Windows

Tested on Windows 11, ARM64 and amd64.

- **Windows PowerShell 5.1** decodes captured output (`$r = m365 today`, a pipe) with the console
  code page. Set `[Console]::OutputEncoding = [Text.Encoding]::UTF8` once per session.
  PowerShell 7, `cmd` and Git Bash need nothing.
- **Defender.** The binaries are not code-signed yet. The current build passes Defender; if a
  later verdict quarantines `m365.exe`, restore and allow it in the protection history.

## Sign in

A human signs in; agents never do.

```sh
m365 init                  # asks for login, shared mailboxes, sending, language; signs in
m365 auth status           # one line of JSON; "missing": [] when all is in place
m365 me
```

`m365 init --device-code` works without a browser. Permissions are requested from what the
configuration enables (sending, shared mailboxes); the token sits in the OS credential store.

## What it does

```sh
# Mail
m365 mail list --unread --since monday      # refs: work/1, work/2, ...
m365 mail search offer 2026
m365 mail read work/1                       # clean text, no tracking links
m365 mail attachment work/2 1               # save attachment 1
m365 mail reply work/1 --body "Thanks."     # a draft; sending is separate
m365 mail draft --to anna@example.com --subject Offer --body-file offer.txt --attach offer.pdf
m365 mail draft edit work/7 --attach v2.pdf --remove-attachment 1
m365 mail send work/7 --force               # needs policy.send

# Organizing
m365 mail folders --counts
m365 mail folder create Kunden/Muster --parents
m365 mail senders --since -90               # who fills the inbox
m365 mail archive --from @newsletter.example.com --before -30 --dry-run
m365 mail move --from anna@example.com --folder Kunden/Muster
m365 mail categorize work/3 --add Rechnung
m365 rules create --file rule.json --dry-run

# Calendar, contacts
m365 today
m365 week
m365 freebusy --user anna@example.com --from tomorrow --to tomorrow
m365 event create Lunch --start "tomorrow 12:30" --duration 1h
m365 contacts ben
m365 people anna

# Anything else
m365 api GET /me/mailFolders                # raw Graph v1.0, same guardrails
m365 commands --json                        # the catalog: class, scopes, path per command
```

Every command takes `--account`, `--json` and `--verbose`. Shared mailboxes: configure them
once, then add `--mailbox <alias>`.

## Guardrails

- Every command is class `read`, `write`, `send` (something leaves the mailbox: mail,
  invitations, forwarding rules) or `delete`.
- `send` and `delete` need `--force`, checked before any network call.
- `send` also needs `policy.send: true` on the account; it is off by default.
- `M365_READ_ONLY=1` or `policy.read_only` allows reads only.
- Mail is never deleted for good: deleting moves to Deleted Items, and `permanentDelete` rules are
  refused.
- `m365 api` is no way around this: known paths keep their class, unknown writes count as `send`.
- In `proxy` mode the binary holds no credential at all.

A refusal is kind `refused`, exit code 2, and nothing was sent.
[Guardrails](docs/reference.md#guardrails) has the full rules.

## Errors

Exactly one line of JSON on stderr; branch on `kind` (`auth`, `refused`, `not_found`,
`conflict`, `partial`, `incomplete`, `outcome_unknown`, …). Exit code 0 is success, 1 an API or
network error, 2 a usage error or refusal. The table is in
[Error contract](docs/reference.md#error-contract-and-exit-codes).

SemVer: commands, flags, exit codes and the JSON schemas are the public API; message wording is
not.

## Development

```sh
make build            # bin/m365; CLIENT_ID=... VERSION=... to embed them
make check            # gofmt, vet, staticcheck, tests, cross-compile: what CI runs
make golden           # regenerate the catalog golden file after reviewing the diff
```

`e2e/` drives the real binary against a fake Graph and identity provider. The live test runs
read-only against a real account: `M365_LIVE=1 M365_ACCOUNT=work go test ./e2e -run TestLive -v`.

No real tenant ID, client ID, address or token may appear in the repository; CI scans for them.
Use values such as `someone@example.com`.

## License

MIT, see [LICENSE](LICENSE). The binary contains the Windows time zone table of Unicode CLDR
under the Unicode License v3; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
