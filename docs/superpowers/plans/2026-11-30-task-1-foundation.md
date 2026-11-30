# Task 1: Foundation

**Spec:** `docs/superpowers/specs/2026-11-30-m365-cli-design.md` (approved). This plan does not
repeat it; where they differ, the spec wins and the difference is reported.
**Reference implementation:** `bexio-cli` (github.com/wir-drei-digital/bexio-cli). Copy and adapt
its structure and proven pieces; do not import it.
**Branch:** `build/task-1-foundation` from `main`.

## Goal

Everything every later command needs, plus enough real commands that a person can install the
binary, sign in, and exercise configuration, auth, the Graph client, the error contract and the
guardrails exactly like a user would. Mail (Task 2) and calendar/contacts/people (Task 3) build on
this without touching its foundations.

## Scope

### Repository and build

- `go.mod` module `github.com/wir-drei-digital/m365-cli`, Go 1.26, `CGO_ENABLED=0` everywhere.
- Layout as in the spec: `cmd/m365`, `internal/{cli,api,auth,store,config,refs,i18n,log}`,
  `internal/clean` is Task 2. `e2e/`, `docs/agents.md`, `README.md`, `SECURITY.md`, `LICENSE` (MIT,
  copyright "wirdrei.digital"), `Makefile` (`build`, `test`, `check`), `.gitignore`.
- Build tags: default build has `local` and `proxy` mode; `proxyonly` build has no MSAL and no
  cache/store code linked in.
- `-ldflags` set `Version` and `DefaultClientID`. The default client ID may be empty in this task;
  then `auth login` without `client_id` (config) or `M365_CLIENT_ID` (env) fails with `usage` and a
  hint. No client ID, tenant ID or real address is ever written into the repository.
- CI (`.github/workflows/ci.yml`): matrix ubuntu/macos/windows running `go vet` and `go test`;
  `staticcheck`; cross-compile check for linux/arm64, darwin/arm64, windows/amd64 and the
  `proxyonly` linux build; a secret scan (gitleaks action or equivalent); catalog golden check.
- Release (`.github/workflows/release.yml`, `.goreleaser.yaml`): on tag `v*`, five platform
  archives plus `proxyonly` linux amd64/arm64, `checksums.txt`. No signing yet.

### Configuration (`internal/config`)

- JSON config per spec, path from `os.UserConfigDir()`/`m365/config.json`, overridable by
  `M365_CONFIG`. Written `0600` in a `0700` dir via temp file and rename. Missing file = empty
  config; corrupt file = error naming the path.
- Accounts with `login`, `tenant`, `home_account_id`, `client_id`, `mailboxes`, `storage`,
  `policy{send,read_only,signoff}`; globals `default_account`, `timezone` (default
  `Europe/Zurich`), `lang` (default from `M365_LANG`, then `LANG`, then `en`).
- Env overrides: `M365_MODE`, `M365_URL`, `M365_CONFIG`, `M365_ACCOUNT`, `M365_READ_ONLY`,
  `M365_LANG`, `M365_CLIENT_ID`, `M365_GRAPH_BASE_URL` + `M365_ALLOW_CUSTOM_BASE`, and a test-only
  `M365_AUTHORITY_HOST` (also gated by `M365_ALLOW_CUSTOM_BASE`).
- Commands: `config path`, `config set <key> <value>`, `config unset <key>` with keys addressed as
  `account.<name>.<field>` or global names; unknown keys fail with a message naming valid keys.
  `accounts` lists accounts (text and `--json`), marking the default.

### Authentication (`internal/auth`, `internal/store`)

- MSAL Go public client. First login against `organizations`; store `tid` and `home_account_id` in
  the account; afterwards always the tenant authority. Select the cache account by
  `home_account_id`, never the first. Silent acquisition before each request; the
  read-refresh-write cycle under a cross-process lock (port `bexio-cli` `acquireLock`); single
  flight per process.
- `auth login [--account <name>] [--device-code]`: browser (PKCE, loopback `http://localhost`)
  by default; device code with the flag or when no browser can be opened (print Microsoft's message
  to stderr). Creates the account if missing (name = local part of the login, first one becomes
  default). Refuses to persist when the signed-in user differs from a configured `login`, naming
  both.
- `auth status`: no network, one JSON line per spec, including `missing` and `hint`. Works in proxy
  mode (reports mode and `M365_URL` presence).
- `auth logout`: removes all cache entries of that person and the account's ids; keeps config
  values the user typed.
- `auth consent-url --tenant <domain|id>`: admin consent URL for the account's client ID and
  configured scopes. No network.
- Error mapping: `invalid_grant`, `interaction_required`, expired/absent sign-in -> `auth`;
  `AADSTS65001`, `AADSTS90094` -> `consent_required` naming `auth consent-url`; duplicate refresh
  token symptoms -> `auth` saying "run auth logout, then auth login".
- Scopes computed from the account (spec table). `Mail.Send` only with `policy.send: true`, `.Shared`
  scopes only with configured mailboxes. A scope change makes `auth status` report `missing` with
  hint "auth login".
- Storage: `keychain` = random 32-byte key in the OS keychain (pure-Go library, e.g.
  `zalando/go-keyring`), MSAL cache AES-GCM-encrypted in a `0600` file; `file` = plain `0600` file;
  `auto` = keychain if reachable, else file. Keychain access behind an interface so tests use an
  in-memory fake.
- `init`: interactive (refuses without a terminal with `usage`): asks account name, login, shared
  mailboxes, send policy, language; runs `auth login`; verifies with `GET /me`.

### Graph client (`internal/api`)

- Base `https://graph.microsoft.com/v1.0`; proxy mode uses `M365_URL` and never sets
  `Authorization`; custom base only with `M365_ALLOW_CUSTOM_BASE=1`, non-HTTPS refused except
  loopback. Redirects refused (3xx -> `validation` naming `Location`).
- Always `Prefer: IdType="ImmutableId"`; calendar requests also add the timezone preference (helper
  for Task 3).
- At most 2 concurrent requests per mailbox per process.
- 429/503: honour `Retry-After` with jitter, at most 3 attempts, at most 60 s per wait, total
  budget; Ctrl-C cancels. After the budget `rate_limited`, and the retry-until time is remembered in
  the state dir so the next call before it fails fast naming the time.
- Network errors and 5xx retried for reads only; a write failing after send is `outcome_unknown`.
  30 s per attempt.
- Graph error bodies parsed into `details`; mapping of `ErrorItemNotFound` under `/users/{x}/` and
  `ErrorGroupIsUsedInNonGroupURI` to the spec's messages.

### Errors, output, messages, logging

- Error contract exactly as in the spec (kinds, one JSON line on stderr, exit codes 0/1/2).
- Output helpers: text by default, `--json` with `schema_version: 1`.
- `internal/i18n`: all user-facing messages in `en` and `de` (Swiss German spelling: "ss", no
  "ß"); a test fails if a key exists in one language only.
- `--verbose`: method, shortened path, status, timing on stderr; bearer tokens, JWTs and email
  addresses always redacted.

### Guardrails and catalog

- Every command declares risk class, scopes and Graph path in one registry. `commands --json`
  prints it (`schema_version: 1`); a golden file in tests catches any change.
- `--force` required for `send` and `delete`, checked before network I/O, not settable by env.
- `policy.send: false` refuses `send` even with `--force` (`refused`). Read-only allows only `read`.
- Proxy mode refuses login/config-writing commands and the classes the spec lists.
- `api <METHOD> <path> [--data …] [--query k=v]`: known paths inherit their class (registry match
  on method + path pattern), unknown mutations count as `send`, `DELETE` always needs `--force`,
  read-only allows only GET.

### Refs and dates (shared helpers for Task 2 and 3)

- `internal/refs`: per account/mailbox index file in the state dir mapping `<name>/<n>` to
  immutable ids; full ids accepted everywhere; concurrent-safe writes.
- Date parsing for `today/tomorrow/weekday/next week/+N/-N/ISO/DD.MM.[YYYY]`, with times, in
  English and German, in the configured timezone.

### First real command

- `me`: `GET /me?$select=displayName,userPrincipalName,mail,id` (class `read`). Proves the whole
  path as a user would use it.

### Docs

- README skeleton per `bexio-cli` (install, sign-in, configuration, guardrails, error contract,
  compatibility, development); `SECURITY.md` (what the token can do, where it lives, how to revoke:
  `auth logout` plus "My Apps"/admin revoke); `docs/agents.md` skeleton with the contract so far.

## Tests

**Unit** (per package, table-driven where it fits): config load/save/permissions/env precedence;
scope computation; account selection by `home_account_id`; lock (contention, stale takeover,
cancel); store (encrypt/decrypt round trip, wrong key, file mode, fake keychain, auto selection);
client (proxy mode has no `Authorization`, custom base gate, redirect refusal, `Retry-After`
handling and budget, remembered throttle, concurrency cap, `outcome_unknown` for writes, error
mapping incl. the two shared-mailbox cases); errors JSON shape; guardrails per class; `api` class
inference; refs; dates; i18n completeness; redaction.

**e2e** (`e2e/`, builds the real binary, isolated `HOME`/config/state in a temp dir, fake Graph via
`httptest`):
- `version`, `commands --json` shape, unknown command -> `usage` exit 2 with one JSON line.
- `config set/unset/path`, `accounts`; file mode `0600` (skip mode check on Windows).
- `auth status` with nothing configured -> `missing` + `hint`, no network (fake counts zero).
- `me` and `api GET /me` against the fake with a pre-seeded token (file storage) or through a fake
  identity provider (see below); `--json` output shape.
- Guardrails: `api DELETE …` without `--force` -> `refused`, zero requests; `M365_READ_ONLY=1`
  `api POST …` -> `refused`; `policy.send` false + `--force` -> `refused`.
- Proxy mode: `M365_MODE=proxy` + `M365_URL=<fake>`: `me` works, fake sees no `Authorization`;
  without `M365_URL` -> `auth`; `auth login` -> `refused`.
- `proxyonly` build: built with the tag; `go list -deps` shows no MSAL package.
- Custom base without opt-in -> `usage`; 3xx from fake -> `validation`; 429 with `Retry-After: 1`
  then 200 -> success; 429 x3 -> `rate_limited`, next call fails fast.
- Login: if MSAL can be pointed at a fake identity provider in tests (via `M365_AUTHORITY_HOST`
  and instance discovery disabled), cover device-code login end to end, including wrong-account
  refusal and `consent_required`. If MSAL insists on real HTTPS authorities, use an
  `httptest.NewTLSServer` with the test's own CA; if that is not workable on all CI platforms, cover
  these flows with unit tests against a token-source seam and document why.

**Live** (`e2e/live_test.go`, skipped unless `M365_LIVE=1`): `auth status` and `me` against a real
account configured by environment; read-only.

## Acceptance

- `make check` green locally; CI green on all three OSes.
- A human can: build, `m365 config set …`, `m365 auth login` (browser and device code) against a
  real tenant using `M365_CLIENT_ID`, `m365 auth status`, `m365 me`, `m365 api GET /me/mailFolders`,
  see a `refused` error for `m365 api DELETE /me/messages/x`, `m365 auth logout`.
- No tenant ID, client ID, real address or token anywhere in the repository or test output.
