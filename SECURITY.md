# Security

## What the token can do

`m365` signs in as you, with delegated permissions only: it can never do more than you can, and
only within the scopes it asked for. Which scopes those are depends on the account's
configuration (see the table in [docs/reference.md](docs/reference.md#sign-in)). With the defaults that means:
read and change your mail and drafts, read and change your calendar, read your contacts and
people. It can send mail only if you set `policy.send: true`, which adds `Mail.Send` to the next
sign-in. It reaches shared mailboxes only if you configure them, which adds the `.Shared` scopes.
`m365 auth status` shows the scopes the current sign-in holds.

The durable credential is the **refresh token** in the MSAL token cache. Microsoft rotates it on
use and lets it expire after 90 days without use. Anyone who copies the cache and, for keychain
storage, its key, can act as you within those scopes until the token is revoked.

The guardrails (`--force`, `policy.send`, read-only mode, proxy mode) protect against an agent
making a mistake. They are not a defence against someone who already has your token cache, and
not a boundary against an agent with shell access as your user: the `M365_*` variables can be set
(or unset) by anything that runs the binary, and the cache file and your keychain are readable by
any process running as you. To confine an agent, run it in a sandbox with the `m365-proxyonly`
build and let a proxy outside the sandbox hold the credential and enforce the policy.

## Where it lives

- **`keychain` storage** (default where available): a random 256-bit key in the OS keychain
  (macOS Keychain, Windows Credential Manager, Secret Service on Linux); the token cache
  AES-GCM-encrypted with that key in a `0600` file under the config directory (`tokens/`). The
  encrypted file alone is useless. With `storage: auto`, a keychain that refuses writes (locked,
  for example over SSH) makes the CLI fall back to `file` storage and say so.
- **`file` storage**: the token cache as a plain `0600` file in a `0700` directory. Use it only on
  hosts without a keychain, and protect the host like the credential it holds.

On Windows file modes do not apply; the files are protected by the ACLs of your user profile.
- **Proxy mode** and the `m365-proxyonly` build hold no token at all: a trusted proxy adds it.

The config file holds no secrets: the tenant ID and the home account ID are identifiers. `auth
status` reads neither the keychain nor the network. Its `refresh_expires_at` is an estimate (last
token use plus 90 days), not a value Microsoft reports; the sign-in can end earlier, for example
when it is revoked. Logs and error messages never contain tokens
or mail content; `--verbose` redacts bearer tokens, JWTs and email addresses.

The token is only sent to `https://graph.microsoft.com`, and sign-in only talks to
`https://login.microsoftonline.com`. Another Graph host needs `M365_ALLOW_CUSTOM_BASE=1`; another
sign-in host is accepted only on loopback, for tests, so nobody can point the tool at their own
login page. Plain `http` is refused except on loopback, and redirects are never followed, so a
redirect cannot carry the token elsewhere. Attachments of 3 MB or more are uploaded to the pre-authenticated
URL of an upload session that Graph returns; the CLI accepts that URL only over HTTPS on a
Microsoft mail host (`*.office365.com`, `*.office.com`, `*.outlook.com`) and never sends the token
there. Removing an account (`config unset account.<name>`) or
changing its `login` also removes its tokens.

## Mail content and attachments

Mail content goes to stdout only, never into error messages or the `--verbose` log; search words
are not logged either. That includes names taken from the mailbox: an error about an attachment
names its number and the target directory, not its file name, and an unknown folder is reported
without listing the mailbox's folder names. Attachment names come from the sender and are treated as hostile: they are
reduced to a plain file name (no directories, `..`, control or direction-override characters,
reserved Windows names or leading dots), written only directly into the target directory, `0600`,
and never over an existing file without `--overwrite`. Nothing is opened or executed.

## How to revoke

1. `m365 auth logout` removes the token cache (and its keychain key) from this machine and
   forgets the account's tenant and account IDs. It does not revoke the token at Microsoft.
2. To end the sign-in everywhere, go to <https://myapps.microsoft.com> or your account's
   security settings and sign out of all sessions, or revoke the app's permissions.
3. An administrator can revoke a user's sessions in the Microsoft Entra admin center (user,
   "Revoke sessions") or with `Revoke-MgUserSignInSession`, and can remove the app's consent under
   "Enterprise applications".

## Reporting a vulnerability

Report security issues privately through GitHub Security Advisories on this repository
(Security, then "Report a vulnerability"). Please do not open a public issue for a vulnerability.
