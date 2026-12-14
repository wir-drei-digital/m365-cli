# Task 4: Organising the inbox and editing drafts, Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let an agent build and maintain a person's folder structure, sort mail in bulk, manage
categories and inbox rules, and finish saved drafts, under the existing guardrails.

**Architecture:** New commands in `internal/cli` registered in `registry.go` like every other
command. Three new building blocks are shared: a folder tree with path resolution
(`folders.go`), a bulk engine over Graph `$batch` with selectors (`bulk.go`), and a rule validator
that derives the risk class from the rule's actions (`rules.go`). The fake Graph in
`internal/testfake` learns nested folders, `$batch`, categories and rules.

**Tech Stack:** Go, cobra, the existing `internal/api` client, `internal/refs`, `internal/i18n`.

**Spec:** `docs/superpowers/specs/2026-12-14-inbox-organize-design.md` (extends
`docs/superpowers/specs/2026-11-30-m365-cli-design.md`). Read both.

## Global Constraints

- Risk classes are checked before any network I/O (`checkRisk`); a refusal sends zero requests.
- Every route into Deleted Items is class `delete`; moving to Archive is `write`; nothing inside
  Deleted Items can be deleted (kind `refused`); never send `DELETE` for messages or folders.
- Rules: `forwardTo`, `forwardAsAttachmentTo`, `redirectTo` make a rule `send`; `delete` or
  `moveToFolder` to Deleted Items make it `delete`; `permanentDelete` is refused always.
- `--dry-run` is class `read`: no `--force`, no `policy.send`, allowed in read-only mode, no write
  request.
- Bulk: `--limit` default 500, max 5,000; at most 5,000 refs; `$batch` of 20; existing concurrency
  (2 per mailbox) and retry rules; bulk never allocates new refs.
- Rules, `categories` and `categories create` with `--mailbox`: kind `refused`.
- Proxy mode refuses (`LeavesMailbox`): message and folder moves, archive, delete, folder delete,
  every rule write. Allowed: categorize, mark, folder create and rename, draft edit.
- New error kind `partial`, exit 1, stdout carries the done and failed lists.
- `MailboxSettings.ReadWrite` is always requested with `Mail.ReadWrite`.
- Every message in English and German (`internal/i18n`); no mail content, addresses or folder names
  in error messages; fixtures invented.
- `make check` passes: gofmt, vet (both builds), staticcheck, catalog golden updated
  (`make golden` after review of the diff), proxyonly deps.

## Review Focus

1. **A selector that matches tens of thousands of mails.** Expect: the first `--limit`, a correct
   `remaining`, and a re-run that continues (Task 2, `TestBulkLimitAndRerun`).
2. **A rule update that keeps or adds forwarding without the agent noticing.** Expect: class `send`
   whenever the old or new rule forwards and the result still forwards (Task 3,
   `TestRuleClassTable`).
3. **Folder names with `/`, duplicate names under different parents, and well-known names in
   another language** (`Posteingang` is still `inbox`). Expect: paths resolve by display name per
   level, `\/` escapes a slash, duplicates at the same level are ambiguous (Task 1,
   `TestFolderPaths`).
4. **A `$batch` where some items fail or the whole batch is throttled.** Expect: per-item `failed`
   entries with kinds, a 429 item retried within the budget, kind `partial` (Task 2,
   `TestBulkPartial`).
5. **`mail draft edit --body` on a forward draft.** Expect: refused, forwarded content intact
   (Task 3, `TestDraftEditBodyOnForwardRefused`).

---

### Task 1: Folder tree, paths and folder commands; scope; Deleted Items guard

**Files:**
- Create: `internal/cli/folders.go`, `internal/cli/folders_test.go`
- Modify: `internal/config/scopes.go` (add `ScopeMailboxSettingsRW = "MailboxSettings.ReadWrite"`
  to `Scopes`), `internal/cli/mail.go` (register commands; `resolveFolder` delegates to paths),
  `internal/cli/mailwrite.go` (`mail move` to Deleted Items is `delete`), `internal/cli/registry.go`
  (specs and `apiRules`), `internal/i18n/messages.go`, `internal/testfake/mail.go` (nested folders:
  `Folder.Parent`, `childFolders`, folder POST/PATCH/move, counts), `e2e/mail_test.go`,
  `internal/cli/testdata/catalog.golden`
- Test: `internal/cli/folders_test.go`, `e2e/mail_test.go`, `internal/config/scopes_test.go`

**Interfaces:**
- Produces:
  - `type folderNode struct { ID, Name, Path, WellKnown string; Total, Unread int; Children []*folderNode }`
  - `func (s *mailSession) folderTree(counts bool) ([]*folderNode, error)` (recursive
    `childFolders`, `$top=100` with `@odata.nextLink` paging)
  - `func splitFolderPath(p string) ([]string, error)` (`/` separates, `\/` is a literal slash,
    empty segment is a usage error)
  - `func (s *mailSession) resolvePath(p string) (*folderNode, error)` (first segment may be a
    well-known name; kinds `usage` for not found or ambiguous)
  - `func (s *mailSession) resolveFolder(name string) (string, error)` keeps its signature, now
    path-aware (callers unchanged)
  - `func (s *mailSession) isUnderDeleted(n *folderNode) bool`
  - Specs: `mail folders` (read), `mail folder create` (write), `mail folder rename` (write),
    `mail folder move` (write, `LeavesMailbox`, `EscalatesTo: delete`), `mail folder delete`
    (delete, `LeavesMailbox`)

- [ ] **Step 1: Failing tests**
  - `TestFolderPaths`: `splitFolderPath("Kunden/Muster") == ["Kunden","Muster"]`;
    `splitFolderPath(`a\/b/c`) == ["a/b","c"]`; `""`, `"a//b"` give kind `usage`. Against a fake tree
    `Kunden/Muster`, `inbox/Newsletter`, two `Projekte` under different parents:
    `resolvePath("inbox/newsletter")` finds it (case-insensitive), `resolvePath("Posteingang")`
    with WellKnown `inbox` resolves through the well-known name `inbox` only (display names match
    literally), `resolvePath("Projekte")` at top level is unique, `resolvePath("X/Y")` is `usage`.
  - `TestScopesIncludeMailboxSettings`: `Scopes(nil)` contains `MailboxSettings.ReadWrite`.
  - e2e `TestFolderCommands`: `mail folders --counts --json` returns nested paths with counts;
    `mail folder create Kunden/Muster` without `--parents` is `usage` when `Kunden` is missing, with
    `--parents` creates both; `rename`; `move Kunden/Muster --to Archiv`; `move X --to deleted`
    without `--force` is `refused` with zero write requests; `delete Kunden --force` sends
    `POST …/move` with `destinationId: deleteditems` and no `DELETE`; deleting a folder under
    Deleted Items is `refused`; deleting a well-known folder is `refused`; `ErrorFolderExists` maps
    to `conflict`; proxy mode refuses `move` and `delete`, allows `create`.
  - e2e `TestMoveToDeletedNeedsForce`: `mail move <ref> --folder deleted` without `--force` is
    `refused`, with it moves.

- [ ] **Step 2:** Run `go test ./internal/... ./e2e/ -run 'Folder|Scopes|MoveToDeleted'`; expect FAIL.

- [ ] **Step 3: Implement** the interfaces above and the commands. The class of `folder move` and
  `mail move` rises to `delete` when the destination resolves to Deleted Items or below; check it
  with `checkRisk` after resolving and before the move (same pattern as `EscalatesTo` on events).
  `apiRules`: `POST /me/mailFolders`, `POST /me/mailFolders/*/childFolders` write;
  `PATCH /me/mailFolders/*` write; `POST /me/mailFolders/*/move` write+leaves;
  `DELETE /me/mailFolders/*` delete; `POST /me/messages/*/move` stays write+leaves (a raw request is
  not inspected; documented).

- [ ] **Step 4:** Run the tests; then `make check`; expect PASS. Review the catalog diff, then
  `make golden`.

- [ ] **Step 5: Commit** `feat: folder tree, paths and folder commands; Deleted Items needs --force`

### Task 2: Bulk engine, selectors, bulk message commands, senders, categories

**Files:**
- Create: `internal/cli/bulk.go`, `internal/cli/bulk_test.go`, `internal/cli/categories.go`,
  `internal/api/batch.go`, `internal/api/batch_test.go`
- Modify: `internal/api/errors.go` (`KindPartial = "partial"`, exit 1), `internal/cli/mailwrite.go`
  (`mail move` and `mail mark` become bulk; new `mail archive`, `mail delete`, `mail categorize`),
  `internal/cli/mailread.go` (`mail senders`), `internal/cli/registry.go`,
  `internal/i18n/messages.go`, `internal/testfake/mail.go` (`$batch`, categories on messages,
  `$filter` on `from/emailAddress/address`, `subject`, `receivedDateTime lt`, `categories/any`,
  `masterCategories`), `e2e/mail_test.go`, catalog golden
- Test: `internal/api/batch_test.go`, `internal/cli/bulk_test.go`, `e2e/mail_test.go`

**Interfaces:**
- Consumes: `resolveFolder`, `resolvePath`, `isUnderDeleted` (Task 1).
- Produces:
  - `api.BatchItem { ID, Method, URL string; Body any; Headers map[string]string }`,
    `api.BatchResult { ID string; Status int; Body []byte; Err *Error }`,
    `func (c *Client) Batch(ctx context.Context, items []BatchItem) ([]BatchResult, error)`:
    splits into requests of 20, sends `Prefer: IdType="ImmutableId"` per item, retries items
    answered 429/503 within the existing budget, maps item errors with the same `statusError`
    logic.
  - `type selector struct { In string; From []string; Subject, Search string; Before, Since time.Time; Unread bool; Limit int }`
  - `func (s *mailSession) selectMessages(sel selector, skip func(graphMessage) bool) (msgs []graphMessage, remaining int, err error)`
    pages newest first, applies `skip` (already in target state) so re-runs progress, stops after
    `Limit`, counts the rest (`remaining`, exact up to 5,000 beyond the limit, else the field says
    `"more"`; builder's call how to cap counting).
  - `func (a *app) bulkTargets(cmd *cobra.Command, s *mailSession, args []string, skip func(graphMessage) bool) ([]graphMessage, int, error)`
    refs or selector, never both (`usage`).
  - `type bulkEntry struct { Ref string `json:"ref,omitempty"`; ID string `json:"id"`; FromFolder string `json:"from_folder,omitempty"`; Kind string `json:"kind,omitempty"`; Error string `json:"error,omitempty"` }`
  - `func (s *mailSession) runBulk(cmd *cobra.Command, verb string, msgs []graphMessage, remaining int, item func(graphMessage) api.BatchItem) error`
    prints text or `{"schema_version":1,"done":[],"failed":[],"remaining":N}`, returns kind
    `partial` when anything failed; with `--dry-run` prints the would-be list and sends nothing.
  - `refs.Index` gains `func (x *Index) Lookup(ns Namespace, id string) (string, bool)`
    (existing ref without allocating).
  - Commands: `mail move|archive|delete|categorize|mark <refs…|selector>`, `mail senders`,
    `categories`, `categories create`.

- [ ] **Step 1: Failing tests**
  - `TestBatchSplitsAndRetries` (api): 45 items make 3 POSTs to `/$batch`; one item answered 429
    with `Retry-After` is retried once and succeeds; one 404 item comes back with
    `Err.Kind == "not_found"`; the others succeed.
  - `TestBulkLimitAndRerun` (e2e): 1,200 inbox mails from `news@example.org`;
    `mail archive --from @example.org --json` moves 500, `remaining` 700; second run 500,
    `remaining` 200; third run 200, `remaining` 0. `mail categorize --from @example.org --add News`
    run three times with `--limit 500` touches 500, 500, 200 and a fourth run touches 0.
  - `TestBulkPartial` (e2e): 30 refs, the fake fails 2 with `ErrorItemNotFound`; exit 1, kind
    `partial`, stdout JSON `done` 28 and `failed` 2 with `kind: not_found`, each `done` entry has
    `from_folder`.
  - `TestBulkDryRun` (e2e): `mail delete --from x@example.org --dry-run` without `--force` exits 0,
    lists the messages, the fake saw only GETs; in read-only mode the same works.
  - `TestBulkGuards` (e2e): `mail delete` without `--force` `refused`, zero requests;
    `mail move --folder deleted` same; refs and `--from` together is `usage`; `--limit 5001` is
    `usage`; proxy mode refuses archive and delete, allows categorize and mark; deleting messages
    already in Deleted Items is `refused`.
  - `TestBulkNoNewRefs` (e2e): after `mail list --top 3` gives `me/1..3`, a bulk move over 20
    messages returns `ref` only for those three and `mail read me/1` still works.
  - `TestSenders` (e2e): counts per address and per domain over the selection, newest first by
    count, `--limit` respected.
  - `TestCategories` (e2e): `categories --json` lists names and colour names;
    `categories create Offerte --color orange` posts `preset1`; `mail categorize --add Neu` with a
    name missing from the master list succeeds with a `warnings` entry; with `--mailbox office`
    `categories` is `refused`, `mail categorize` works.

- [ ] **Step 2:** Run the tests; expect FAIL.

- [ ] **Step 3: Implement.** Moves: `POST …/messages/{id}/move` with `destinationId`; archive is
  move to `archive`; delete is move to `deleteditems` (class `delete`); categorize reads current
  categories from the selection (`$select` includes `categories`, `parentFolderId`) and PATCHes the
  resulting list; mark PATCHes as today. Single-ref `mail move` and `mail mark` keep their current
  text and JSON output when exactly one ref is given (no regression in existing tests). Colour map:
  Outlook's 25 presets by lower-case English name (`red`=preset0, `orange`=preset1, `brown`=preset2,
  `yellow`=preset3, `green`=preset4, `teal`=preset5, `olive`=preset6, `blue`=preset7,
  `purple`=preset8, `cranberry`=preset9, `steel`=preset10, `darksteel`=preset11, `gray`=preset12,
  `darkgray`=preset13, `black`=preset14, `darkred`=preset15, `darkorange`=preset16,
  `darkbrown`=preset17, `darkyellow`=preset18, `darkgreen`=preset19, `darkteal`=preset20,
  `darkolive`=preset21, `darkblue`=preset22, `darkpurple`=preset23, `darkcranberry`=preset24).
  `apiRules`: `POST /$batch` send+leaves; `POST /me/outlook/masterCategories` write;
  `PATCH|DELETE /me/outlook/masterCategories/*` delete.

- [ ] **Step 4:** Run the tests and `make check`; PASS; `make golden` after review.

- [ ] **Step 5: Commit** `feat: bulk moves, archive, delete, categorize and mark; senders; categories`

### Task 3: Rules, draft editing, documentation

**Files:**
- Create: `internal/cli/rules.go`, `internal/cli/rules_test.go`, `internal/cli/draftedit.go`
- Modify: `internal/cli/registry.go`, `internal/cli/mailwrite.go` (register `mail draft edit` as a
  subcommand of `mail draft`), `internal/i18n/messages.go`, `internal/testfake/mail.go`
  (`messageRules` CRUD, attachment DELETE, draft PATCH of recipients), `e2e/mail_test.go`,
  `README.md`, `docs/agents.md`, `docs/superpowers/specs/2026-11-30-m365-cli-design.md` (command
  table, scopes, kinds), catalog golden
- Test: `internal/cli/rules_test.go`, `e2e/mail_test.go`

**Interfaces:**
- Consumes: `resolvePath`, `isUnderDeleted` (Task 1); `prepareAttachments`, `attach` (existing).
- Produces:
  - `type ruleCheck struct { Class string; Forwards []string; Deletes bool; Warnings []string }`
  - `func classifyRule(actions map[string]any, toDeleted func(folder string) bool) (ruleCheck, error)`
    (error kind `refused` for `permanentDelete`, `validation` for empty actions)
  - `func (s *mailSession) prepareRule(raw []byte, createFolders bool) (body map[string]any, check ruleCheck, err error)`
    (decodes, rejects unknown top-level fields, resolves `moveToFolder`/`copyToFolder` paths)
  - Commands: `rules`, `rules show|create|update|enable|disable|delete`, `mail draft edit`.

- [ ] **Step 1: Failing tests**
  - `TestRuleClassTable`: table over actions: `{moveToFolder: Kunden}` write;
    `{assignCategories, markAsRead, markImportance, stopProcessingRules, copyToFolder}` write;
    `{delete: true}` delete; `{moveToFolder: deleted}` delete; `{forwardTo:[x]}` send with
    `Forwards == [x]` and one warning; `{redirectTo}` send; `{forwardAsAttachmentTo}` send;
    `{permanentDelete: true}` error kind `refused`; `{}` error `validation`. Update cases: old
    forwards and new keeps forwarding: send; old forwards and new does not: write; enable of a
    forwarding rule: send.
  - e2e `TestRulesLifecycle`: `rules create --file move.json` with `moveToFolder: "Kunden/Muster"`
    sends the folder id; `rules --json` marks no forwarding; `rules create --file fwd.json` without
    `--force` is `refused` and the message names the recipients and says to confirm with the
    person, zero requests; with `--force` but `policy.send` off is `refused`; with both it is
    created and the JSON result has `warnings`; `rules --json` marks it `forwards: true`;
    `rules create --file perm.json --force` with `permanentDelete` is `refused`;
    `rules create --dry-run --file fwd.json` without `--force` exits 0 and prints the resolved rule
    and class `send`; a rule naming a missing folder is `validation`, and with `--create-folders`
    creates it; `rules disable 1`, `rules delete 1 --force`; with `--mailbox office` every
    rules command is `refused`; proxy mode refuses create.
  - e2e `TestDraftEdit`: on a new draft `--subject`, `--to`, `--body`, `--attach small.txt
    --attach big.bin` (4 MB, upload session), `--remove-attachment 1` all apply; on a sent message
    `refused` (not a draft); `TestDraftEditBodyOnForwardRefused`: a draft from `mail forward` with
    `--body` is `refused` and its body is unchanged, while `--attach` on it works.

- [ ] **Step 2:** Run the tests; expect FAIL.

- [ ] **Step 3: Implement.** Rule numbers are positions in `sequence` order of the current list;
  ids are always accepted. `rules update` reads the existing rule first (for the forwarding
  comparison). Refusal and warning messages say: the rule sends mail to <recipients> outside this
  mailbox on its own from now on; confirm with the person first. Reply/forward detection for
  `--body`: refuse when the draft's `conversationId` has any other message, or its subject is a
  reply or forward (`isForward`, and the reply prefixes); builder's call on the exact query.
  `apiRules`: `POST|PATCH /me/mailFolders/*/messageRules[/*]` send+leaves (raw bodies are not
  inspected), `DELETE …/messageRules/*` delete+leaves.

- [ ] **Step 4: Documentation.** README: new commands, the Deleted Items and forwarding rules,
  `MailboxSettings.ReadWrite` in the scopes table. `docs/agents.md`: how to organise an inbox
  (look with `mail folders --counts` and `mail senders`, plan folders, dry-run, bulk, rules for what
  recurs, review later with `rules` and what is left in the inbox; always tell the person about a
  forwarding rule). Main spec: command table, scopes, kind `partial`.

- [ ] **Step 5:** Run `make check`; PASS; `make golden` after review.

- [ ] **Step 6: Commit** `feat: inbox rules with risk classes, mail draft edit, docs`

### After the three tasks

- Fable reviews the whole branch (cross-task defects, guardrail holes, spec coverage).
- One fix wave, re-run `make check`.
- Live acceptance against the test tenant as listed in the spec's Testing section, also in the
  Windows VM, recording the measured Graph behaviour from "Measure before relying on" in the spec.
