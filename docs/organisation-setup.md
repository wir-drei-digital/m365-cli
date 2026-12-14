# Setting up m365 in an organisation

What an organisation does once, and what each person whose mailbox an agent uses does. The
[reference](reference.md) has the details; this is the order.

## 1. The administrator, once per tenant

**Approve the app.** Release builds use the published app registration. Most tenants let users
approve apps only from verified publishers, so an administrator approves it once:

1. On any machine with `m365`, set up an account the way people will use it (step 2), including
   `policy.send` and shared mailboxes if they will be used. The link covers exactly the
   permissions that configuration needs.
2. Run `m365 auth consent-url --tenant <your-domain>`, open the link and sign in as a Global
   Administrator, Cloud Application Administrator or Application Administrator.
3. If people later turn on sending or add a shared mailbox, `auth status` lists the new
   permissions under `missing`; repeat with that configuration.

Without this, sign-in ends with kind `consent_required`.

**Shared mailboxes.** Grant the person Full Access to the mailbox in Exchange (and Send As, if
the agent may send from it). Permissions can take up to 60 minutes to reach Microsoft Graph;
until then the mailbox answers `not_found`.

**Conditional Access.** Policies that block the device code flow stop `m365 auth login
--device-code`; browser sign-in still works. Policies that require a compliant device apply as
for any other app.

## 2. Each person, once per machine

1. Download the archive for the machine from
   [Releases](https://github.com/wir-drei-digital/m365-cli/releases) and check it against
   `checksums.txt`. On Windows, unpack `m365.exe` into a folder on `PATH`, for example
   `%LOCALAPPDATA%\Programs\m365`. See [Windows](../README.md#windows) for PowerShell 5.1 and
   Defender.
2. Run `m365 init` in a terminal: account name, login, shared mailboxes, whether sending is
   allowed, language. It signs in with the browser and checks the result. On a machine without
   a browser, use `m365 init --device-code`.
3. `m365 auth status` shows `"missing": []` when everything is in place.

The token is stored in the operating system's credential store (on Windows, encrypted with a key
in the Credential Manager). The sign-in lasts as long as it is used at least every 90 days and
the organisation's policies allow; after that `m365 auth login` again.

## 3. The agent

Paste the block from [agents.md](agents.md) into the agent's instructions. The agent never signs
in: on kind `auth` it asks the person to run `m365 auth login`. Sending stays off
(`policy.send: false`) unless the person turned it on in step 2, and even then every send and
every forwarding rule needs `--force`.
