# Using m365 from an agent

Paste the block below into your agent's instructions. It is the contract so far; commands for
mail, calendar, contacts and people will be added here as they ship.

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
`write`, `send`, `delete`, `none`, or `by_path` for `api`), `scopes`, and for Graph commands
`method` and `path`.

**Commands available now**

- `m365 me --json`: the signed-in user (`display_name`, `user_principal_name`, `mail`, `id`).
- `m365 api <METHOD> <path> [--query k=v] [--data <json|@file|->]`: a raw Microsoft Graph v1.0
  request, e.g. `m365 api GET /me/mailFolders`. The response body is printed unchanged.
- `m365 accounts --json`, `m365 config path`.
- `--account <name>` selects an account; otherwise the default account is used.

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
| `refused`          | A guardrail blocked it; nothing was sent. Tell the user, do not work around it. |
| `usage`            | The command was wrong. Check `m365 <command> --help`.                   |

---
