# AI Item Enrichment Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Homebox runs item enrichment itself: a member starts a batch for one item or a set, every item gets a recorded outcome per stage, safe changes apply, and everything else waits as a question in a shared Inbox.

**Architecture:** A new `backend/internal/enrich` package owns a fixed graph of stages. Each stage is a short tool-calling model run through the existing `backend/internal/ai` layer, and returns a typed result that one writer per item validates and applies. Runs are claimed with database leases, all item changes land in a new general item history, and the web app, REST API and MCP tools sit on one `enrich.Service`.

**Tech Stack:** Go, Ent ORM with goose SQL migrations (SQLite and PostgreSQL), Bifrost (`github.com/maximhq/bifrost/core`) behind `backend/internal/ai`, `github.com/google/jsonschema-go`, Nuxt 3 / Vue 3 / shadcn-vue, Vitest, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-29-ai-item-enrichment-prd.md` (Draft 3). Section numbers below refer to it.

**Shape of this plan:** six milestones, each one pull request that leaves working software: 1a Foundations, 1b Runner, 2 Files, 3 Receipts, 4 Value, 5 Full Inbox and profiles. Tasks are numbered across the whole plan. A milestone's last task is its gate. Do not start a milestone before the previous gate has merged.

## Global Constraints

- Baseline `c77036b72` on branch `t3/ai-item-enrichment`. One pull request per milestone, through the repository's default `plan-review-pr-fix-merge` workflow (`.github/AGENTS.md`).
- Every schema change needs an Ent schema in `backend/internal/data/ent/schema/` and a goose migration in **both** `backend/internal/data/migrations/sqlite3/` and `.../postgres/`, each with a `-- +goose Down` section. Use the same number in both folders, starting at `20261231000045`.
- After any Ent schema change run `task generate`. Never edit generated files under `backend/internal/data/ent/` outside `schema/`.
- Before each commit run `task swag --force`, `task typescript-types --force`, `task go:lint` and `task ui:fix`.
- Every query is scoped by group ID. Handlers call services and repositories, never raw Ent.
- Model calls go only through `backend/internal/ai`. Tool definitions are built by Homebox code and never read from owner or operator settings.
- Stages never write to the inventory. One writer per item applies results. A fill of an empty field or an addition applies; any other change becomes a question (spec section 5 table).
- No code path may execute a downloaded file, flash firmware, purchase, contact a seller, register a product or change sharing. Enrichment never moves an item, changes a parent, splits a quantity, archives, deletes or marks sold.
- Outbound research uses public addresses only, sends no credentials except the source's own key, follows at most 5 redirects, and caps size and time. A query or URL containing the item's serial number, asset ID, VIN or a license key is blocked before it leaves.
- History and transcripts are kept indefinitely and are deleted with their item. They are kept while the item is archived or sold. Every member can read receipts, history and transcripts. Only owners configure.
- Only enrichment writes `ai_description`. A person can clear it and cannot edit it.
- Collection backups (`backend/internal/core/services/service_exports*.go`) carry item history and the receipt directory. Batches, runs, attempts, transcripts, questions, memory, caches, enrichment settings and source keys stay on the instance, as AI settings do today (`TestAIArchiveExclusion`).
- User-visible strings go in `frontend/locales/en.json`. Every pull request that changes UI includes reviewed screenshots.
- Test fixtures use fictional items, serials and receipts. Tests never call a real provider or website; they use `httptest` servers.
- Each milestone updates `docs/src/content/docs/en/`.

## Review Focus

The spec implies these and a person would hit them early. Each is pinned by a named test in the task shown.

1. **A save that changes nothing.** The item form writes every field on save. An unchanged save must add no history rows, on SQLite and PostgreSQL, including dates and floats. Task 3, `TestHistory_UnchangedSaveWritesNothing`.
2. **A model that never submits.** A stage whose model loops on tools or answers in plain text must end in Retry with a transcript, and the item must still get an outcome. Task 22, `TestRunStage_NoSubmitEndsRetry`.
3. **An item deleted while its run is in flight.** Nothing is written, the run reports "item removed", and the batch counts still sum to the selection size. Task 27, `TestRunner_ItemDeletedMidRun`.
4. **The same item in two batches.** Two runs must never write to one item at once. Task 14, `TestClaimRun_OneActiveRunPerItem`.
5. **A serial number in disguise.** A query holding the serial with spaces, dashes, different case or URL encoding is still blocked. Task 18, `TestGuard_BlocksObfuscatedSerial`.

## Review amendments (binding)

Revision 2, after the first cross-model plan review. **Where an amendment and a task disagree, the amendment wins.** Later letters win over earlier ones; revision 12 (group M) is the place to start for milestone 1b, and revisions 13 to 17 (groups N, P, Q, R and S, at the end of this section) for milestone 2, and revisions 18 to 23 (groups T, U, V, W, X and Y) for milestone 3, revisions 24, 26, 28, 30 and 31 (groups Z, AB, AD, AF and AG) for milestone 4, and revisions 25, 27, 29 and 32 (groups AA, AC, AE and AH) for milestone 5. Each names the tasks it changes. An implementer reads the amendments for their task before the task.

**General**
- G1. Stage new files explicitly with `git add <paths>`; never rely on `git commit -am`. Run the four pre-commit commands from `.github/AGENTS.md` first.
- G2. Every new browser spec imports `test` and `expect` from `frontend/test/playwright.ts`, which enforces English translations.
- G3. Migration numbers: `45` entity fields, `46` item history, `47` enrichment settings and secrets (moved into milestone 1a, see A18), `48` enrichment run tables, `49` inbox dismissals, `50` product cache, `51` receipts, `52` inbox snooze. Each new migration gets a fresh-install and an upgrade test in both dialects, following `backend/internal/data/migrations/ai_settings_test.go`.
- G4. PostgreSQL tests (Tasks 3, 11, 12, 14): the repo test fixture is SQLite only, and `task test:ci:postgresql` runs no Go repo tests. Add `backend/internal/data/repo/pgtest_test.go`: when `HBOX_TEST_POSTGRES_URL` is set it migrates a scratch schema with goose and returns a client; otherwise the test is skipped. The history no-op test, the concurrent claim tests and the receipt claim tests each run on both. Add a step to the existing PostgreSQL CI workflow that sets the variable and runs `go test ./internal/data/repo -run 'Postgres' -count=1`.

**Milestone 1a**
- A1 (Task 1, search). `QueryByGroup` delegates to the configured search engine, so there is no predicate to edit. Add `ai_description` as a search source everywhere `description` is one: `backend/internal/data/searchfold/fields.go` (this generates a fold column through `ent/schema/search_fold.go`; add that column to both migrations and to the PostgreSQL fold invalidation trigger), `backend/internal/data/search/database.go`, the Meilisearch document and its searchable attributes, the legacy embedding text and the managed projection in `search/generation.go`. AI Description is sent to a search or embedding model only where `description` is granted. Tests: an item found by a word only in AI Description on the database engine; the index refreshes after `SetAIDescription` and after `ClearAIDescription`; a profile denied `description` receives neither text.
- A2 (Task 1, 6, barcode updates). `EntityUpdate.ProductBarcode` is `*string`: nil leaves the stored value alone, so a client that does not send the field cannot erase it. Add the field to the explicit save payload in `frontend/pages/item/[id]/index/edit.vue`. Test `TestEntity_UpdateWithoutBarcodeKeepsIt`.
- A3 (Tasks 2–4, atomic history). A history row and the change it describes commit together. The hook requires the mutation to be inside a transaction (`m.Tx()`); it writes history through that transaction after `next.Mutate` succeeds. Task 3 starts by listing every tracked write path that mutates outside a transaction (for example `repo_tags.go:558`) and wrapping each in the repository's existing transaction helper. In tests a strict mode makes the hook fail on a tracked mutation with no transaction, so a missed path is caught. Outside tests such a mutation is logged and its history written after success. Creates take the entity ID from the value `next.Mutate` returns, because `EntityMutation.IDs` rejects creates. Tests: a failed update leaves no history row; a failed history insert rolls the update back.
- A4 (Tasks 2–4, coverage). Also recorded: location changes through the `location_entities` edge (`repo_entity_location.go`), entity type changes, `notify_warranty_expiration`, and an attachment moving between items (`repo_cable_batch.go`) as a removal on one item and an addition on the other. Custom fields are identified by their row UUID in `ref_id`, with the field's name at the time in `ref_label` and typed old and new values. `ItemHistory.field` and `ref_label` are `text`, not length-limited strings.
- A5 (Tasks 2, 23, 28, provenance). `ItemHistory` gains `basis` string(16), `source` text (JSON `Source`), and `imported` bool default false. The archive import sets `imported` true on every restored row and clears `run_id` and `attempt_id`; it remaps `entity_id` and `ref_id` for tags, attachments and parents through the import's ID maps and nulls a `ref_id` it cannot map. Old and new values hold labels and scalars, never row IDs. "Written by enrichment and unchanged since" (Task 23) is true only when the newest history row for the field is not imported, has actor kind `enrichment`, has a `run_id` that exists in this instance's `enrich_runs`, and its new value equals the current value.
- A6 (Task 5). Add `history` to the closed tab type and the per-profile tab lists in `frontend/lib/item-detail.ts`.
- A7 (Tasks 7–10, 27, AI publication). New features must pass the whole path: draft → probe → publish → resolve. Extend `publication.go` (feature data validation), `requirements.go` (allow `Vision` on stage generation profiles and `Alternatives` on stage features), probe evidence, and `resolver.go`. A stage with no assignment inherits `enrich`; a stage the owner turned off in enrichment settings is disabled and does not inherit. Test `TestEnrichFeature_DraftProbePublishResolve` for a stage, the default, an escalation alternative, `receipts` and `receipts.index`, and the existing Garage feature tests stay green.
- A8 (Tasks 7–9, timeouts). Replaced by B5.
- A18a (Task 16 moves into milestone 1a, after Task 10). The spec puts per-collection ceilings in 1a. `EnrichSettings` and `EnrichSecret` get their own migration `47`; Task 12 no longer creates them.

**Milestone 1b**
- A9 (Tasks 12–15, 23, 27, fenced commits). Every write a worker makes carries its claim token, and the statement or transaction checks group, token, unexpired lease and batch state: `SaveStage`, `SaveIdentity`, `StartAttempt`, `FinishAttempt`, `AskQuestion`, `Remember`, `AddRunCost` and the writer. The writer applies one stage result in one transaction that re-reads the run row with the token, writes the item changes, their history rows and the stage's `applied` marker, and commits. A lost lease fails the transaction with `ErrLeaseLost`. One active run per item is a partial unique index on `enrich_runs(entity_id) WHERE state = 'running'`. Slot acquisition and the run claim happen in one transaction, as `backend/internal/ai/jobs.go:132` does. Tests: a worker that wakes after its run was reassigned cannot write; a crash between apply and marker leaves neither.
- A10 (Tasks 12–17, 26–28, outcomes). `EnrichRepository.Finalize(ctx, gid, runID) error` is idempotent and is the only thing that sets a run's outcome. It builds the outcome from stage rows, and from the definitions when rows are gone, and it works for skipped, deleted, cancelled, failed, waiting and blocked runs. `CreateBatch` finalizes skipped runs and finishes a batch whose runs are all skipped. Stage rows hang off the run only (no cascading entity edge), so they survive a deleted item. Verify runs when every other stage is terminal, waiting or blocked, with or without an identity. `Answer` finalizes again. Test one case per path: outcome not null, counts sum to the total, one notification.
- A11 (Tasks 15, 17, 27, memory). `EnrichMemory` gains `output` text: for Identify the identity record, for other stages their notes. A skipped stage restores it, so dependents of a skipped Identify still get an identity. The stored fingerprint is computed from the snapshot the stage evaluated with the changes the writer committed applied to it, not from a fresh read. A dry run never writes memory. The `not_applicable` skip stays, as author's call 13, which the owner saw before starting implementation.
- A12 (Tasks 15, 23, 28, overwrites and questions). Classification order: `name` is checked first and is always a question. A change applied by an answered question is written with actor kind `user` (the answering member) and the run ID, so enrichment never owns it and a later run asks again. The writer re-reads the field inside its write transaction and compares it and the item's revision before applying, on the answer and bulk-answer paths too, following `repo_entities.go:2307`. Question keys are derived by the server from the validated change (`<stage>:<field>`), never taken from the model. `AskQuestion` keeps an open question whose proposal is unchanged, and marks one with a different proposal `superseded` instead of deleting it. Answering is one transaction and is idempotent: a second answer returns the first.
- A13 (Tasks 23, 25, AI Researched). `Inputs` functions are pure and never write. The move is part of applying Record's result, inside the writer's transaction, and does not happen in a dry run or a failed attempt. The section runs from its heading line to the next heading line or the end of the text. When anything follows the section, or more than one marker exists, the move is a question. The description after the move equals the bytes before the heading, unmodified. Tests: a later user heading → question; failed attempt, dry run and concurrent edit → description untouched.
- A14 (Tasks 2, 17, 22–24, 28, evidence and undo). A serial number is filled automatically only when its source is a photo attachment that was handed to the attempt as an image. Sources from keyed lookups are typed `lookup:<source>` and are evidence only for the fields that lookup returns. Undo restores a field only when the newest history row for that field is the run's own row; otherwise it reports "Edited since the run", even when the value has returned to what the run wrote. Undo rows are excluded from that check and undoing twice changes nothing.
- A15 (Tasks 7, 17–25, 39, 56, 64, data boundaries). One function, `Project(item, granted []string)`, builds everything a stage sees: prompt text, every tool result, cached entries and escalation inputs. It follows the permission projection in `ai/adapters.go:27` and `search/generation.go:292`. Custom fields whose name matches the license-key pattern are never projected. A stage receives a class only when its requirement row lists it and the binding in use grants it. The guard has no short-secret exception: a secret shorter than 5 characters is blocked when it appears as a whole token. Model-written notes pass the guard before they are stored in memory or the product cache. VIN decode results handed to a stage contain no VIN. Tests assert on the bytes of outgoing model and source requests.
- A16 (Tasks 18–22, 36–38, outbound). Every adapter, including the moved barcode lookups, takes the guarded, rate-limited requester by injection; none uses a shared or default HTTP client. The requester validates each redirect hop before sending it: public address, allowed host where one applies, the guard, robots rules, and no credentials forwarded across hosts. `Retrieved` keeps two sets. Only fetched content counts as evidence for a change. A refused or failed address is `attempted`, which is enough for a labeled link and nothing else.
- A17 (Tasks 12, 24, 27–31, 63–64, authorization). `EnrichBatch` stores the initiator's restrictions without credentials: principal kind (user, API key, workload), API key scopes, and whether vehicle identifiers and cable writes were permitted. Before a run is dispatched and before each commit the worker checks the initiator is still a member with at least those permissions; if not, the batch is cancelled with reason `access_revoked`. History, transcript, question and MCP reads enforce the same restrictions the item itself has for that caller. Test: membership revoked mid-batch stops further writes.
- A18 (Tasks 16, 22, 27, 28, 35, ceilings). Money is reserved before it is spent: `EnrichRepository.Reserve(ctx, runID, token, micros) error` atomically adds to the run's and batch's reserved totals and fails when a ceiling would be passed; `Settle` replaces the reservation with the real cost. A reservation is taken before every model turn (the profile's output limit and the request's input size priced at the profile's rates; an unpriced profile reserves nothing and is reported as unpriced), every retry and every paid source call. Reaching the item ceiling pauses the batch with reason `ceiling:item`, as the batch, day and month ceilings do (spec section 10). This replaces author's call 5.
- A19 (Tasks 13, 17, 22, 24, 27, 31, 59, composition). `RunContext`, `Retrieved`, `Spend`, `Tool` and `Model` are defined in Task 17. `repo.EnrichBatch` carries `Profiles`. `Models.For` takes `override string`. Stages register through `stages.RegisterAll()` called from `backend/app/api/main.go` and from tests, never from `init`. `inbox` never imports `services`: `Act` and `Snooze` take `inbox.Caller{GroupID, UserID}`, and the actions that need other packages are functions injected in `main.go`.
- A20 (Tasks 15, 22, 27–29, 32, transcripts). Transcript events are appended as they happen with `AppendTranscript(ctx, attemptID, token, event)`, so an interrupted attempt keeps what it did. An event records every image input by attachment ID and size, and Responses opaque items in full. `GET /v1/enrichment/runs/{id}/attempts` lists every attempt of any run, including failed and no-change attempts, and the item panel can open earlier runs.
- A21 (Tasks 27, 28, 32, 35, test fixtures). The `HBOX_ENRICH_TEST_MODEL` switch is dropped. `backend/internal/ai/aitest` is a scripted provider: an HTTP server that speaks Chat Completions and Responses and replays a script keyed by stage. Go tests bind real `ai.Binding`s to it for both formats. `frontend/test/run-playwright.sh` starts it and an AI policy file that grants it, for a second "configured" fixture; the existing fixture stays unconfigured and covers "no model assigned". The Playwright spec for scenario 1 uses the real "select all matching" control.

**Milestones 2–5**
- A22 (Tasks 38, 47, 50, storage). Files are stored with the group-scoped upload API in `repo_attachment_dedup.go`, which carries metadata; `AttachmentRepo.Create` cannot. A receipt's original is stored once at the attachment content path (`ComputeContentPath`), and both the directory and each item's attachment point at it. The attachment cleanup job never deletes a blob a receipt references. `ReceiptRepository.Delete` removes the blob only when no attachment uses it. Undo removes the item's attachment and never the receipt. Receipts get their own archive version; restore remaps paths and IDs, verifies each digest and resets `parsing` receipts to `uploaded`.
- A23 (Tasks 45–49, extraction). The cited-field type is `capture.Extraction` in `proposals.go`; it moves as `docextract.Fields`. `Describe` and `Prepare` take a `Limits` value: Garage passes today's (8 MiB), receipts pass 25 MiB, and the receipt upload route raises its body limit to match. The parsing model needs both the `receipts` and `documents` grants. `Scrub` runs on every stored and indexed string, SKU and order number included; an order number that looks like a card number is kept only when it does not pass the Luhn check. The worker that parses also calls `IndexNext`.
- A24 (Tasks 47, 50, claims). A claim is taken in the same transaction as the purchase fields: it locks the line, checks that claimed quantity plus the new quantity does not pass the line's quantity, and inserts. The writer does not trust the model's candidate list. It runs its own search for the identity's model number and part number over the whole directory, and applies without a question only when exactly one unclaimed line of an accepted kind contains one of them, the line ID was handed to the attempt, the quantity covers the item and the currency matches. Tests: two simultaneous claims on a last unit → one wins; a second matching line the model left out → question.
- A25 (Task 55). A value equal to the purchase price is applied only with an explanation. The question takes a required note from the person, and the note is written into the justification.
- A26 (Task 64). Add `GarageRepository.PatchVehicleDescription(ctx, gid, id, expectedRevision, fields)`, which updates only the named description fields in its own transaction, leaves VIN, frame number and capabilities untouched, and applies the existing Garage authorization and emergency-stop checks. The stage does not call `SaveVehicle`.
- A27 (Task 65). The final command also runs `./internal/core/services/...`.

**Revision 3, after the second reviewer's first pass.** These are binding in the same way. Where a B amendment and an A amendment disagree, the B amendment wins.

- B1 (Tasks 8, 9, 10; extends A18). The existing AI monthly cap cannot price a chat or responses call: `transport.go` sets `MaxInput` only for embed and rerank, so `Store.Reserve` treats a token-priced call as unpriced, returns `ErrBudget` whenever a monthly cap is set, and records no spend when it is not. In `route.request`, for `opChat` and `opResponses` set `a.MaxInput = int64(len(req.payload))*2 + 4096 + images*ImageTokenAllowance` (`ImageTokenAllowance = 2048`) and `a.MaxOutput = int64(r.profile.OutputLimit)`; a profile used for enrichment must have `OutputLimit > 0`, checked at assignment. Do not change the bound for existing decision callers that carry images without a per-request price. Tests: with `MonthlyMicros > 0` and a token-priced grant, a `Converse` call reserves, settles its real usage into `MonthSpend()`, and returns `ErrBudget` only once the cap would be exceeded; with no cap, `MonthSpend()` still rises.
- B2 (Tasks 7, 10, 52; extends A7). Feature IDs with dots cannot be vue-i18n keys when one is a prefix of another. `ai.vue`'s `label(key)` and every other feature-keyed lookup use `key.replaceAll(".", "_")`, so the locale keys are `ai.features.enrich`, `ai.features.enrich_identify`, …, `ai.features.receipts`, `ai.features.receipts_index`. Feature IDs themselves do not change. `receipts` and `receipts.index` are **not** registered in `Requirements()` in milestone 1a: Task 7 registers only `enrich` and `enrich.*`; Task 46 registers the two receipt features together with their locale keys, `validData()` entries, capability tests and settings UI. Every registered feature has its locale keys in the same commit; a unit test iterates `Requirements()` and asserts each normalized key exists in `en.json`.
- B3 (Tasks 7, 46, 49). `receipts.index` carries `Data: ["receipts", "query"]`, because `EmbedQuery` requires the `query` class. `validData()` accepts it. Test: `EmbedQuery` through the `receipts.index` binding succeeds and fails with `ErrPolicy` when the grant omits `query`.
- B4 (Tasks 7, 8, 10; extends A7). (a) In `requirements.go`, the "no two profiles with the same model" rule applies only to `FeatureInvoice` and `FeatureOdometer`; enrichment features, including `FeatureEnrichDefault`, may list the same model twice with different reasoning effort and are capped at one alternative. (b) `Converse` and `Binding.test` accept `FeatureEnrichDefault` as well as the nine stage features; `EnrichFeatures()` stays the nine stages and a new `EnrichAssignable()` returns those plus the default. (c) `ProfileFields.vue` shows the `vision` flag on `chat/completions` and `responses` profiles; `ai.vue` checks vision for `enrich`, `enrich.identify`, `enrich.documents` and `enrich.purchase`, and shows the Alternatives control (labelled "Escalate to") for every enrichment feature; `generationOptions` copies `Vision`. Existing Garage profile validation is unchanged. Tests cover same-model escalation accepted for enrichment and still rejected for invoice.
- B5 (Tasks 7–9; **replaces A8**). The grant and connection timeout default is 25 seconds and stays 25. Raise the maximum to 300 in `policy.go`, in connection validation and in the `providers.go` form field (`Max: 300`, default `"25"`). The transport reads `r.connection.Timeout`, which is already bounded by the grant, so a tool turn uses `min(ToolTurnTimeout, connection timeout)` and that one duration is passed through `route.request`, `route.send`'s `DestinationClient`, `sdkRequest` and the account's `DefaultRequestTimeoutInSeconds`. Existing callers keep their current behaviour and existing 25-second test expectations stay green. The enrichment capability test fails with a plain message when the connection timeout is under 120 seconds. Tests: a 90-second scripted turn succeeds on a 120-second connection and fails at 25 on a default one.
- B6 (Tasks 3, 4; reconciles A3, A4). History identity for a custom field is `kind = custom_field`, `field` = the field's name, `ref_id` = the row UUID, `ref_label` = the name; Task 4's "compare by name, not row ID" sentence is withdrawn. Only the active typed value is compared, so an inactive `time_value` default never produces a row. `updateEntityByGroup` matches incoming fields with no ID to existing fields by `(name, type)` and updates them in place, so resaving unchanged fields writes nothing. One operation carries one `change_set` UUID and a `creating` flag in `ctx` (`repo.withChangeSet`), set by `insertEntity`, `CreateFromTemplate` and `updateEntityByGroup`; while `creating` is set, field, tag and attachment hooks write nothing and the create writes exactly one `created` row. `RegisterHistory(db)` is idempotent per `*ent.Client` (a `sync.Map` keyed by client). Tests: ID-less resave writes no rows; a create with five custom fields writes one row; one save touching a column and a custom field shares a `change_set`; registering twice writes one row per change.
- B7 (Tasks 2, 3, 6, 23, 28; extends A5, A14). One file, `backend/internal/data/repo/history_fields.go`, owns the mapping both ways: `HistoryField(changeField string) (kind, field string)` and `ChangeField(kind, field string) string`, plus `HistoryValue(any) string` (dates as `YYYY-MM-DD`, empty as `""`, money as a decimal string, booleans as `true`/`false`). History rows store the **API field name** (`modelNumber`, `productBarcode`, `aiDescription`), never the ent column name; hooks translate through this file, and a test fails for any tracked column with no mapping. `marketValue` is one history row whose value is the JSON object `{"value","date","justification"}`, written and compared as a unit. `Undo` (Task 28): groups the run's rows by `(kind, field, ref_id)`; a group is undoable only when its newest row is the item's newest row for that key and the current value equals that row's `new_value`; it restores the group's **earliest** `old_value`; it uses `SetAIDescription`/`ClearAIDescription` for `aiDescription`, the custom-field and tag paths for those kinds, and removes attachments the run added; it deletes the run's `EnrichMemory` rows and the item's memory for every stage whose output was undone; all in one transaction recorded as actor `user`. Tests: a run that wrote `aiDescription` twice restores the pre-run text; undo then re-run executes Record again; a market value undone restores all three columns.
- B8 (Tasks 18, 22, 27, 64; extends A15, A16). `Guard.Check` percent-decodes until the string stops changing, at most five passes, and refuses the request if it is still changing after five. `NewGuard` takes the vehicle's `VIN` and `FrameNumber`; the runner loads them from `VehicleProfile` with identifiers when a profile exists, only to build the guard, and they never enter a stage's inputs (`vehicle_read` passes `identifiers: false`). `Guard.Check` runs inside the shared outbound requester from A16 on every URL, header value and body, so no adapter can skip it. The single exception is the `nhtsa` VIN decode, which may send the VIN only when the source is enabled and `serials` is granted, and still checks every other secret. `barcode_lookup` rejects any code for which `gtin.Valid` is false before any request. Tests: a doubly encoded serial is refused; a frame number in a search query is refused; a serial passed as a barcode makes no request.
- B9 (Tasks 12, 13, 17, 23, 25, 26, 27, 28, 32; extends A10, A12, A13).
  - Identify waiting: `Next` returns no stage that depends on a `waiting` stage; those dependents are set `blocked` with reason `waiting:<stage>` and return to `queued` when it leaves `waiting`. `blocked` counts for Verify's condition in A10. When an Identify question is answered, `Answer` rewrites `EnrichRun.Identity` from the item's values after the answer (Keep keeps the person's value in the identity; Replace takes the proposal) before requeueing dependents. Test: Keep on a manufacturer conflict leaves the person's manufacturer in the identity Record receives.
  - Decisions persist: `EnrichStage` gains `decision` (JSON text, the writer's `Decision` with its `Agreed`, `Planned`, `Rejected` and `Asked` lists), written by the writer in real and dry runs. `Finalize` and the dry-run comparison read only this column. Add it to migration 48.
  - Edit during a run: the writer's re-read in A12 compares the item's revision with the one the stage read. If a field the stage **writes** changed, that change becomes a question. If only an **input** it does not write changed (for example `description` while Record runs), the stage's result is discarded and the stage is requeued once with the new inputs; a second change in the same run turns its remaining changes into questions. `TestWriter_StaleFieldBecomesQuestion` edits `name`; a new `TestWriter_StaleInputRerunsOnce` edits `description`.
  - Cancel: `Cancel` sets every `queued` and `waiting` run in the batch to `cancelled` and calls `Finalize` on each in the same transaction; running runs finish their current turn, see the cancelled batch at the next token-fenced write, and finalize as `cancelled`.
  - Answer during a run: `Answer` takes the run row lock. If any stage of the run is `running` it still records the answer and applies the item change, but sets `requeue_pending` on the run instead of requeueing; the worker's release applies it. Add `requeue_pending` to migration 48. Test: answer while Record runs, release, and the dependents requeue exactly once.
- B10 (Tasks 27, 32, 35; extends A21). The default Playwright server on `127.0.0.1:7745` stays without an AI policy so `ai-settings.browser.spec.ts` keeps passing. Add `task test:e2e:enrich`, modelled on `test:e2e:passkeys`: it starts `aitest` on a free port, writes an operator AI policy file granting that endpoint to all enrichment features, starts a second API on `127.0.0.1:7746` with that policy and a separate data directory, and runs only `enrich*.browser.spec.ts` against it. `frontend/test/enrich-fixture.ts` exports `configureEnrichment(api)`, which through the REST API creates the connection and profile, runs the probe, publishes, assigns `enrich`, and enables enrichment for the test collection. CI runs the new task after the existing end-to-end step. Both tasks kill their servers by PID.
- B11 (Tasks 2, 47; extends A5, A22). Task 2 bumps `ExportSchemaVersion` to 25 for `item_histories` and Task 47 to 26 for `receipts` and `receipt_lines`; each adds an "older archive still restores" test. `item_histories.actor_user_id` and `receipts.uploaded_by` are plain UUID columns with no database foreign key and are listed in the export's `userCols` so restore remaps or nulls them; a test restores into a collection with different users. `copyAttachmentBlobs`, `AttachmentExportPin` and restore verification also cover `receipts.storage_path` for receipts with no attachment row. Test: export and restore a collection with one unattached receipt and download its original.
- B12 (contracts).
  - (Task 28) `Service` gains `Batches(ctx, gid, page, size) ([]repo.EnrichBatch, int, error)`.
  - (Task 7) `enrich.purchase` data is `name`, `manufacturer`, `modelNumber`, `purchase`, `receipts`.
  - (Tasks 16, 21, 54) Discogs uses a per-collection `discogs` secret when set and otherwise the operator's `token_discogs`; Barcode Spider follows the same rule. The collection secret wins.
  - (Tasks 27, 63) The runner context carries `repo.WithCableActor` built from the initiator's current cable access intersected with the access recorded on the batch (A17).
  - (Tasks 46, 47) MCP `receipts_upload` accepts files up to 6 MiB, which fits the existing 10 MiB MCP body cap after base64; its description says so and points to the REST endpoint (25 MiB) for larger files. The MCP cap is not raised.
- B13 (smaller items, adopted from the reviewer's suggestions).
  - (Task 1) `search/experimental.go` includes `ai_description` in `experimentalDocs` and `ProductBarcode` in `exactIdentifier`.
  - (Task 2) `SetUserCtx(ctx, nil, "")` resets the history actor to system.
  - (Tasks 1, 3) Use the existing `EntityOut.AsUpdate()`; `WithoutHistory` is needed only for the demo seed, since restore uses raw SQL.
  - (Tasks 12, 14) Drop `EnrichSettings.in_flight`; `ClaimRun` counts `running` rows while holding the settings row lock.
  - (Task 25) "Existing tag decisions" means the item's current tags.
  - (Tasks 29, 31) Add `backend/internal/enrich/**` and `backend/internal/core/inbox/**` to the `swag` task's `sources`.
  - (Tasks 38, 41) Duplicate checks and Documents inputs read attachment hash, description and metadata from `AttachmentRepo`, not `ItemAttachment`.

**Revision 4, after the first reviewer's second pass.** Binding. A C amendment wins over an A or B amendment where they disagree.

**Review gate per milestone.** The plan is approved and implemented one milestone at a time. Before a milestone starts, both reviewers approve that milestone's tasks with every amendment that names them. Amendments for later milestones are recorded here now and are reviewed again, against the code as it then stands, before their milestone. Milestone 1a is Tasks 1–11 plus Task 16 and the repository shell from C24.

*Milestone 1a*

- C12 (Tasks 3, 23, 50, 55; extends B7). Purchase price and sold price each have a "known" flag in `repo_owned_items.go`, and a confirmed zero differs from an empty price. History records `purchasePrice` and `soldPrice` as the JSON object `{"amount","known"}`, compared and undone as a unit. An empty price is `known = false`; fills, overwrite checks and the equal-to-purchase rule (A25) treat only `known = true` as a price. Tests: unknown zero is fillable; a member-confirmed zero is an overwrite question.
- C15 (Tasks 2–4; tightens A3). A3's fallback that writes history after a mutation with no transaction is removed: in production, a tracked mutation outside a transaction returns `ErrHistoryNoTx`, and every existing write path found by the Task 3 audit is wrapped. Deleting an entity first writes, in the same transaction, a `location` or `parent` history row for each surviving child whose reference the database will null, then deletes. Tests on both dialects: a failing save rolls back its history; deleting a location writes one row per surviving child.
- C16 (Tasks 3, 4, 17, 23, 25, 28; narrows B6). Repeated custom-field names are legal. An incoming field with no ID is matched to an existing row only when exactly one unused row has that `(name, type)` and exactly one incoming ID-less field has it; otherwise it is created as today, and client references keep working. `Change` gains `Ref uuid.UUID`: a change to an existing custom field carries the row UUID, and proposals, questions, stale checks and undo use it. A stage sees custom fields as `{id, name, type, value}`. Time-typed values keep their full timestamp in history. Tests: two fields named alike stay two; a change addressed by UUID updates only that row.
- C19 (Tasks 2–4, 47; extends B11). Collection bootstrap (`repo_users.go` default locations and tags) runs under `WithoutHistory`, so a fresh collection has no history rows and restore's "new tables must be empty" check passes. Seed detection also treats empty `ai_description` and `product_barcode` as pristine. On restore, `actor_user_id` and `uploaded_by` map through the archive's user map and become NULL when unmapped, never the importer; a NULL actor stays NULL. Tests: register then restore; edit a seeded location and see a history row.
- C21 (Tasks 1, 6; replaces A2's frontend part). Product barcodes already exist as the custom field named by `PRODUCT_BARCODE_FIELD`, used by the edit form, create modal, scanner, product lookup, merge and duplicate search. The native column becomes the store for the code; the raw-scan custom field stays as it is.
  - Migration 45 copies each item's legacy barcode custom-field value into `product_barcode` when the column is empty and the value passes `gtin.Valid`. It deletes nothing.
  - `frontend/lib/product-barcode.ts` reads the native field first and falls back to the legacy custom field; `setProductBarcode` writes the native field and leaves an existing legacy field untouched. Edit, create, lookup apply and merge go through these helpers, so there is one barcode control, not two.
  - Duplicate search (`ProductFindModal.vue`) matches the native field and the legacy field. `EntityCreate`, `EntityUpdate` and the item query gain `productBarcode`.
  - When native and legacy values differ, the native value wins and the edit form shows the legacy one as an ordinary custom field.
  - Tests: a leading-zero scan round-trips through create, edit and duplicate search; an item with only a legacy value is found and shows it; conflicting values keep native.
- C22 (Tasks 7–10; narrows B4). Vision is needed only by features whose data classes include `photos`: `enrich`, `enrich.identify` and `enrich.garage`. B4's list is withdrawn. `publication.go` requires vision evidence only when the profile's flag is set **and** the feature being assigned includes `photos`; the probe sends an image only then. A vision profile may serve a text-only stage with text-only evidence. Test: one vision profile assigned to Identify and Record publishes with one image probe.
- C23 (Tasks 7–10; extends B5). The probe and comparison handlers in `v1_ctrl_ai.go` extend their own response deadline with `http.NewResponseController(w).SetWriteDeadline` to the connection timeout plus 10 seconds, capped at 310 seconds; the server default stays 10 seconds. Capability evidence records the connection timeout it ran with and is invalid for enrichment when the timeout later drops under 120 seconds, checked at publication and at dispatch. Test: an HTTP-level probe against a 30-second scripted provider returns its result.
- C24 (ordering; extends A18a, A19).
  - New package `backend/internal/enrich/spec` with no imports from `repo` or `enrich`: stage names, the graph, states, `Outcome`, `Decision`, `Change`, `Evidence` and question kinds. `repo` and `enrich` both import it. `EnrichRepository.Finalize(ctx, tx, runID, build func(stages []EnrichStage) spec.Outcome)` takes the outcome builder as an argument.
  - Task 12a (new, milestone 1a, before Task 16): the `EnrichRepository` struct, its constructor and its registration in `AllRepos`, with no methods. Task 16 adds settings and secrets methods to it.
  - Order within 1b: 12, 13, 14, 15, then 18 (Guard), 19–21 (sources), then 17 (core types, which may now name `Guard` and the source interfaces), then 22 onward.
  - Each task's own test command must compile at that task's commit.
- C1a (Tasks 8–10; extends B1). `Store.Reserve` is called once per transport attempt, including retries, which the existing loop already does; B1's bounds make each attempt priced. A profile with no price is refused for enrichment when any monetary ceiling is active, unless its connection is marked `free` by the operator. The rest of the spend design is C1 below.

*Milestone 1b*

- C1 (Tasks 16, 22, 27, 49; replaces A18's mechanism). One ledger, `enrich_reservations` (`id`, `group_id`, `batch_id`, `run_id`, `kind` model|source|embedding, `reserved_micros`, `settled_micros` NULL, `created_at`). `EnrichRepository.Reserve` inserts a row in a transaction that locks the settings row and refuses when the run, batch, day or month total (settled plus open reservations) would pass its ceiling; `Settle` sets the real cost. Model turns reserve here **and** in `ai.Store` (provider caps); the run's cost is the sum of settled rows and `AddRunCost` is removed. Paid source calls and query embeddings reserve the same way with the source's configured price; a paid source with no configured price is refused while a ceiling is active. The reaper settles reservations older than 15 minutes at their reserved amount. Test: twenty concurrent reservations against room for three admit exactly three, on both dialects.
- C2 (Tasks 23, 28, 38, 50, 63, 64; makes A9 implementable). The writer owns one `*ent.Tx`. Every repository method it calls gets a variant taking that transaction: `AttachmentRepo.CreateTx`, `CreateOrganizedLinkTx`, `DeleteTx`, `EntityRepository.SaveCableTx`, `GarageRepository.PatchVehicleDescriptionTx` (A26's "own transaction" is withdrawn), receipt claim changes, and all of `Undo`. Existing methods become thin wrappers that open a transaction and call the variant. Blob bytes are written to their content path before the transaction, the row is inserted inside it, and an orphaned blob is left to the existing cleanup. The transaction conditionally updates the run with its token and re-reads the batch state last, before commit. Tests inject a failure after each mutation on both dialects and assert nothing persists.
- C3 (Tasks 7, 17–25; tightens A15). Data classes are split so no web-capable stage holds private text: `purchase` becomes `purchaseDate`, `purchaseSeller`, `purchasePrice`. Warranty gets `purchaseDate` and `purchaseSeller` only; Value gets `purchasePrice`, `condition` (a typed enum plus a 200-character note that passes the guard) and no raw notes or paths; Garage gets no `serials`. What one stage passes to another is the typed `Identity` and typed `Claims` only; `Notes` are stored for people and never enter another stage's inputs, and identity conflict text is limited to the two values and the field name. `Model` exposes `Allows(class)` for the effective binding, after overrides and escalation, and `Project` uses it. Test: seed a street address into a receipt, a note and a nested tool result, run every stage against a recording requester, and assert the bytes never leave.
- C4 (Tasks 18, 22, 24). Identify runs in two phases with separate tool sets. Phase one sees photos and has no outbound tools; it returns typed observations (`brand`, `model`, `serial`, `barcode`, `labels`). Every observed serial, plus any token on a label that is 8 or more characters mixing letters and digits and is not the model or barcode, is added to the run's guard and stored sealed on the run. Phase two has research tools and no photos. Test: a serial present only in the image never appears in an outbound request.
- C5 (Tasks 12, 24, 27–31, 63, 64; extends A17). A batch records `initiator_user_id`, `credential_kind` (session|api_key|oauth|workload), `credential_id`, `scopes` and the cable and Garage access at start. Before dispatch and before each commit the runner checks the membership, that the credential still exists and is unexpired, and that the recorded scopes and access are still held; it uses the intersection. `mcp.go` keeps the key ID in context. A VIN reaches `nhtsa` only when the initiator could read identifiers, which a workload never can. Tests: a deleted API key with membership intact ends runs as `access_revoked`; a workload batch makes no VIN request.
- C6 (Tasks 13–15, 26–28; extends B9). `Cancel` also clears the token of every running run in the batch. The reaper finalizes, never requeues, a run whose batch is cancelled; a worker that gets `ErrLeaseLost` stops, and the reaper or `Cancel` owns the outcome. A run is complete when every stage is terminal or `blocked`. Test: crash, cancel, reap leaves every run with an outcome, correct counts and one notification.
- C7 (Tasks 15, 27, 28; replaces A12's dedup). Questions are scoped to a run: unique on `(run_id, key)`. A new batch on the same item first supersedes that item's open questions from earlier runs and finalizes those runs with what they have, in one transaction. Each question stores the current value it was asked against and its evidence. Tests across two batches: same rename, and different rename.
- C8 (Tasks 17, 23–25, 28, 50, 55). The model cannot define questions. `spec.QuestionKind` is a closed set: `overwrite`, `rename`, `move_ai_researched`, `new_tag`, `duplicate`, `packaging`, `receipt_choice`, `value_note`. Each kind has server-defined actions and a server-derived key from its kind and typed subject. A change inside a question passes ownership, retired-field, evidence and stale-value checks when stored and again when applied. Bulk approve applies to `rename` only.
- C9 (Tasks 15, 23, 26–28, 38, 41, 51, 56; fixes B9). `spec.Decision` is the one schema: `Applied`, `Agreed`, `Asked`, `Rejected` (each a list of changes with reasons), `Files` and `Simulated bool`. In a dry run the writer fills the same lists with `Simulated = true`; settlement, escalation and downstream inputs (Warranty reading Purchase's values) read the decision, so a dry run and a real run of the same script classify identically. Test: one script, both modes, equal outcomes.

*Milestone 2*

- C17a (Tasks 28, 42). A replaced driver manifest is kept: the new attachment records `replaces_id`, and the old one is marked superseded, not deleted. Undo restores it.

*Milestone 3*

- C10 (Tasks 17, 27, 47–50). `receipt_directory_revisions (group_id, revision)` is bumped in the same transaction as any receipt becoming parsed, reparsed or deleted and any claim change. Purchase's fingerprint includes it. Test: exhausted, then a matching receipt is uploaded and parsed, and Purchase runs again.
- C11 (Tasks 47–50; tightens A24). An automatic match needs an exact normalized model or barcode equality, no variant conflict, a positive finite line quantity and a known net amount. The claimed quantity is the item's quantity, never the model's. Claim, reparse and delete take the receipt row lock. Tests: `X10` against `X100`, variant conflict, quantity above the line, concurrent reparse.
- C14 (Tasks 12, 23, 28–33, 50, 55; implements A25). `Answer(ctx, gid, questionID, AnswerInput{Choice string, Note string})`; the note is stored on the question, required for `value_note`, at most 500 characters, and written into the justification within the field's 1,000-character limit. REST, MCP and the Inbox row gain the note input. An Inbox row shows up to five actions.
- C20 (Tasks 38, 47, 50; fixes A22). A receipt's link to its attachments is the table `receipt_attachments (receipt_id, attachment_id)`, not attachment metadata. Restore remaps both IDs and history sources, and restores each shared digest once at its destination content path. Test: two items attached to one receipt plus an unattached receipt, through restore, undo and cleanup.

*Milestone 4*

- C13 (Tasks 17, 23–25, 54–56). `spec.Evidence.Kind` is `retrieved`, `held_item` (an attachment or photo ID on the item) or `limitation` (a stated reason no source exists, valid only for a `value_note` question or a Not applicable result). Listing sources return typed records `{url, title, price, currency, basis sold|asking, date}` that the runner stores; a value justification may cite only stored records, and every price, currency and basis in it is checked against them. Tests: a fabricated second link and an asking price called sold are rejected.

*Milestone 5*

- C17 (Tasks 3, 4, 28, 63, 64). `SaveCableTx` and the vehicle description patch write history explicitly (`kind = cable_profile` or `vehicle_profile`, one row per changed field, creation as one `created` row), for people and for enrichment, and Undo reverses them under the usual newest-row rule.
- C18 (Tasks 23, 25, 26, 65; clarifies A13). When Record both moves the AI Researched section and writes a new AI description, the writer composes one final value: the new text, with the moved section's content only where the stage's result kept it. History gets one `aiDescription` row and one `description` row with `basis = move_ai_researched`, and that basis is the single exception the silent-overwrite audit allows. Verify compares the newest committed value per field. Test: move and generate in one run, then undo restores both fields.
- C25 (Tasks 27, 32–35, 43; fixes B10). Specs that need the configured server are named `*.enrich.browser.spec.ts`, including the Inbox one. The default Playwright config ignores that pattern and `playwright.enrich.config.ts` matches only it. The fixture assigns `enrich` in the draft, then probes, then publishes. `aitest` is built by `task test:e2e:enrich` and by the CI script (`go build -o` beside the prebuilt API), which mounts it.
- C26 (smaller items). G4's CI step runs in `backend` with the repository's Go version and `-run 'Postgres|Dialect'`. Add `GET /v1/items/{id}/enrichment/runs` (paged). `.eml` page text is bounded to 24 KiB of UTF-8 as well as 20,000 characters, with a multilingual fixture.

**Revision 5, after the second reviewer's second pass.** Binding. A D amendment wins over A, B and C.

*Milestone 1a*

- D1 (Tasks 8–10; corrects B1). `req.payload` already contains each image as base64, so B1's formula would price one 1 MiB photo as millions of tokens. `outbound` gains `textBytes int64` (the payload length minus the inline image data) and `images int`; for `opChat` and `opResponses`, `a.MaxInput = textBytes*2 + 4096 + int64(images)*ImageTokenAllowance`. The enrichment ledger (C1) uses the same figures. Test: a request with a 1 MiB image reserves `ImageTokenAllowance` for it, not its base64 length.
- D2 (Tasks 7, 8, 10, 46; replaces C22's list and B4(c)'s list). No feature list: wherever vision matters, the rule is `profile.Vision && slices.Contains(requirement.Data, "photos")`. `verifyEvidence` in `publication.go` and `Binding.test` in `probe.go` send the probe image and require the `vision` signal only under that rule; `validData()` and `ai.vue` offer the `photos` class only when the assigned profile has vision. Task 7's table is the single source for which features list `photos`. Task 46 adds `FeatureReceipts` to the features for which `Binding.Model()` reports vision. Test: a `Vision: true` profile probes and publishes on `enrich.record`.
- D4 (Tasks 2, 47; replaces B11's and C19's handling of user columns). `remapImportRow` overwrites every `userCols` column with the importer, including NULLs, so these columns must not be in `userCols`. `item_histories.actor_user_id` and `receipts.uploaded_by` go in `omitColumns`, as `garage_corrections.actor_id` does: archives carry no source user IDs, restored rows have NULL there, and `actor_label` keeps the name. On restore, `item_histories.ref_id` is remapped through the ID map of the table its `kind` names (`entity_fields`, `tags`, `attachments`, `entities`). Archive version 26 covers `receipts`, `receipt_lines`, `receipt_claims` and `receipt_attachments`. The receipt file column is named `path` everywhere.
- D5 (smaller items, milestone 1a).
  - (G4) Postgres repo tests read `TEST_POSTGRES_URL`, which the existing `go-tests` CI job already sets; no new CI step and no `HBOX_TEST_POSTGRES_URL`.
  - (B5) `sdk.go` clamps `DefaultRequestTimeoutInSeconds` to at least 1. Regenerate `backend/internal/ai/testdata/providers.json`. Timeout tests use sub-second scripted durations with an injected clock or scaled limits; no test sleeps for real minutes. `b.ready()` also checks the 120-second minimum for enrichment features.
  - (B6, C16) Fields with an explicit ID are matched first. An ID-less incoming field with a `ClientRef` that is matched to an existing row still reports that row in `createdFieldIds`. `Duplicate` and `SplitByGroup` run with `creating` set and write one `created` row.
  - (B12) `EnrichSettings.Validate` treats `discogs` and `barcodespider` as usable when either the collection secret or the operator token is set.
  - (B13) The two new `swag` `sources` entries are relative to that task's directory: `../../../internal/enrich/**/*.go` and `../../../internal/core/inbox/**/*.go`.

*Milestone 1b and later*

- D3 (Tasks 27, 32–35, 43; completes C25). Configured specs also call `test.skip(() => process.env.E2E_ENRICH !== "true")`, and `test:e2e:enrich` sets it; the "no model assigned" test is not gated and runs on the default server. `configureEnrichment(api)` does, in order: save draft (connection with timeout 120, profile, `enrich` assignment and data classes), probe `enrich`, plan, apply approving every changed flow digest, then save enrichment settings. The scripted provider gets a `main` at `backend/app/tools/aitest` that binds a free port and prints its URL; `partial-api-build.yaml` builds it beside `api` and `run-playwright-ci.sh` mounts it. `test:e2e:enrich` sits above `test:e2e:passkeys` in `Taskfile.yml`.
- D6 (Task 14; restates C6). `ReapRuns` finalizes a run as `cancelled` when its batch is cancelled.

**Revision 6, after round three on milestone 1a (first reviewer).** Binding. An E amendment wins over all earlier ones. All of these are milestone 1a.

- E1 (Tasks 8–10; completes D1). An image-bearing call is bounded, not guessed. `Converse` accepts at most 6 images per turn and re-encodes each to JPEG with a long edge of at most 1,568 pixels before building the payload, refusing an image it cannot decode. `ImageTokenAllowance` is 6,000 per image. When the grant has a per-request price, that price is used as today. When settlement finds actual usage above the reservation, the full actual cost is recorded, the overage is logged with the profile, and the next reservation sees it, so a ceiling can be passed by at most one call's overage. Test: scripted usage of 9,000 tokens for one image settles the real cost and the next call is refused at the ceiling.
- E2 (Task 16; extends A18a, C1a). `EnrichSettings` gains `DailyMicros` and `MonthlyMicros`, the collection's enrichment ceilings across models and paid sources, with defaults 10,000,000 ($10) and 100,000,000 ($100); 0 means no ceiling; `Validate` requires per item ≤ per batch ≤ daily ≤ monthly when each is set. Task 16's sentence that the AI layer's limits suffice is withdrawn. Milestone 1a persists, validates and shows them; the ledger that enforces them is C1 in 1b. "Free" needs no new flag: a profile whose grant has an explicit price of zero is free; a profile with **no** price is unpriced and is refused for enrichment whenever any enrichment or AI monetary ceiling is set. Remove `TestEnrichSettings_SaveKeepsInFlight`.
- E3 (Tasks 7–10; replaces C23's deadline). The probe and comparison handlers compute `calls = turns (2 for enrichment features, else 1) × credentials tested × profiles compared` and set both the request context deadline and the response write deadline to `calls × connection timeout + 10 s`. If that exceeds 600 seconds the handler returns 400 naming the limit before any call is made. Tests with scaled durations: two turns, a two-key pool, and a three-profile comparison each finish inside their deadline; an over-budget comparison is refused.
- E4 (Tasks 7–10; scopes D2). D2's rule applies only to `chat/completions` and `responses` profiles assigned to `enrich` or `enrich.*`. Every existing operation keeps its current vision and photos rules untouched: image and region profiles, Garage's implicit vision, tags. Add publication regression tests for an image profile, a regions profile and a Garage invoice profile without the flag.
- E5 (Tasks 7, 10; defines A7's inheritance). `ModeInherited` already means deployment migration and is not reused. Add assignment mode `default` (`ModeDefault`), valid only for the nine `enrich.*` stage features. It stores no profile. `ai.vue` creates a missing `enrich.*` assignment as `default`, not `disabled`, and offers "Use the enrichment default", a specific profile, or "Off"; `disabled` never falls back. `Snapshot.Lookup` for a stage in `default` mode returns the `enrich` assignment's profile and alternatives with data limited to the intersection of the `enrich` assignment's data and that stage's requirement data, and fails as unassigned when `enrich` is disabled. Approval and evidence are those of `enrich`: its flow digest includes the sorted list of stages in `default` mode, so adding or removing an inheriting stage needs approval again, and its probe covers tool calling and, per E4, vision. Tests: a draft with only `enrich` assigned saves, reloads with nine `default` stages, publishes, and resolves `enrich.record` to the default profile without the `photos` class; setting `enrich.value` to disabled makes it unassigned.
- E6 (Task 1; fixes A2). `EntityUpdate.ProductBarcode *string` carries `validate:"omitempty,max=64"` and is optional in the generated client. HTTP tests: a PUT omitting the field leaves it, an empty string clears it, 65 characters is rejected.
- E7 (Tasks 1, 6, 21; replaces C21's migration and fallback). The barcode is moved, once, and there is no fallback afterwards.
  - Package `backend/pkgs/gtin` moves from Task 21 into Task 1. `gtin.Parse(s) (code string, ok bool)` accepts exactly what `parseProductBarcode` in `frontend/lib/product-barcode.ts` accepts, with check digits enforced; both read the same vectors from `backend/pkgs/gtin/testdata/vectors.json`. Formats the frontend rejects today stay rejected.
  - Migration 45 only adds the columns. `EntityRepository.MoveLegacyBarcodes(ctx, gid)` runs for every collection at startup after migrations and for a collection after an archive restore. For each item with one or more custom fields named `PRODUCT_BARCODE_FIELD`: when the native column is empty and every such field parses to the same code, it sets the native column and deletes those field rows in one transaction, recorded in history as actor `system`. When they parse to different codes, or the native column already holds a different code, or a value does not parse, it renames those fields to `Legacy product barcode` and leaves their values. It is idempotent. The raw-scan field is untouched.
  - After that, only the native column is a product barcode. `product-barcode.ts` reads and writes the native field; duplicate search, `experimental.go`'s exact identifier and MCP `identity.go` match the native column only. Clearing or replacing a barcode therefore leaves nothing behind.
  - Tests: move, conflicting legacy values, non-parsing value, native already set, second run changes nothing; clear then reload shows empty and exact lookup misses; replace A with B and A no longer matches.
- E9 (Tasks 1, 6). The create-from-template request and its builder in `v1_ctrl_entity_templates.go` gain `productBarcode`; a template field named `PRODUCT_BARCODE_FIELD` fills the native column, not a custom field. The explicit edit payload in `edit.vue` sends `productBarcode`. In `repo_entity_merge.go` the target's barcode is kept; an empty target takes the source's; when both are set and differ, the source's is kept as a custom field named `Merged product barcode`. Tests cover each path.
- E10 (Task 3; corrects C12). In history, `known` for a price is `price != 0 || knownFlag`, the same formula as `repo_owned_items.go`, and the hook tracks the flag columns as well as the amounts. Tests: an ordinary non-zero save shows `known: true`; an unconfirmed zero is `known: false`; confirming an unchanged zero writes one row.
- E11 (Task 3; corrects A4, C15). The location is tracked from `entity.EdgeLocation` (`SetLocationID`, `ClearLocation`), not `EdgeLocationEntities`. The bulk clear in `repo_entity_location.go` writes its rows explicitly in the same transaction, one per affected item, since a bulk update has no per-row old value in the hook. Tests: a standalone location change, a clear, and bulk override removal.
- E12 (Tasks 3, 4; corrects B6). A custom field's history value is the JSON object `{"name","type","value"}`, compared as a unit, so a rename or type change alone writes a row. `field` holds the name after the change and `ref_id` the row UUID. Inactive value columns are still ignored.
- E13 (Tasks 3, 4; corrects B6, D5). The change set is opened by the outermost repository operation (`withChangeSet` is a no-op when one is already open), and every public write method opens one, including `PatchByGroup`. Creation suppression is per entity: the context holds the set of IDs being created, and hooks skip rows only for those IDs. Tests: a split writes one `created` row for the new item and ordinary quantity and price rows for its source; a patch changing a column and a tag shares one change set.
- E14 (Tasks 2–4; completes C19). Startup housekeeping that touches every collection (asset-ID allocation in `main.go` and `MoveLegacyBarcodes` when it changes nothing) must not make a pristine collection ineligible for restore: asset-ID allocation runs under `WithoutHistory`. The existing seed checks in `service_exports.go` are not loosened. Test in sequence: register, run startup initialization, restore succeeds; then edit a seeded location and restore is refused.
- E15 (smaller items). The History tab shows the actor kind (web, API key, MCP, enrichment, system) beside the label. `item_histories.basis` is 32 characters.

**Revision 7, after round three on milestone 1a (second reviewer, who read the plan before revision 6).** Binding. An F amendment wins over all earlier ones. All milestone 1a. Its findings on split history, the barcode move, template and merge paths, pointer validation, the price `known` formula, the `basis` width, the free designation and stage inheritance are already settled by E13, E7, E9, E6, E10, E15, E2 and E5.

- F1 (Tasks 8, 9; completes D1). `Binding.generate`, used by Garage capture, also sends images over chat and responses. D1's bound applies only when the caller set `textBytes > 0 || images > 0`, which only `Converse` does. Every other caller leaves both zero and keeps today's behaviour exactly, including failing closed under a monthly cap. Test: a capture call under a monthly cap with a token price still returns `ErrBudget`.
- F2 (Tasks 7, 10; completes D2, E4). `FeatureEnrichDefault` and `FeatureEnrichIdentify` declare `Optional: []string{"vision"}`. The `photos`-needs-vision rule in `validData()` and in `ai.vue`'s `availableData` applies only to features whose requirement lists `vision` as optional, plus `tags` as today; `photos`, `regions`, `invoice` and `odometer` are untouched.
- F3 (Task 1; completes A1, E7). `product_barcode` is a search source wherever A1 adds `ai_description`: `searchfold/fields.go` and its fold column and trigger, `search/database.go`, the Meilisearch document and searchable attributes, and the projection. The item query's `productBarcode` filter takes several values and matches any of them, so the frontend's barcode variants are one request. Test: free-text search for a barcode finds the item on the database engine in both dialects.
- F4 (Tasks 2–4; amends C15 and Task 3 Step 4). Existing tests write fixtures straight through the ent client with no transaction, about 54 times in `repo` tests and 72 in `services` tests. Task 3 Step 4's "without changes" rule is withdrawn for those fixture writes: Task 3 adds test helpers `repo.FixtureCtx(ctx)` (returns `WithoutHistory(ctx)`) and updates each direct fixture write to use it. No test's assertions change. Production code still gets `ErrHistoryNoTx`.
- F5 (Task 7; replaces Task 7's table, B12's purchase row and C3's class lists, and moves C3's class split into 1a). The only requirement table. Operations `chat/completions` and `responses`, required signal `tools`, for every row.

  | Feature | Optional | Data classes |
  | --- | --- | --- |
  | `enrich` | `vision` | the union of the nine rows below |
  | `enrich.identify` | `vision` | `name`, `entityType`, `description`, `manufacturer`, `modelNumber`, `notes`, `customFields`, `serials`, `photos` |
  | `enrich.record` | | `name`, `entityType`, `description`, `manufacturer`, `modelNumber`, `customFields`, `tags` |
  | `enrich.documents`, `enrich.drivers` | | `name`, `manufacturer`, `modelNumber` |
  | `enrich.purchase` | | `name`, `manufacturer`, `modelNumber`, `receipts`, `purchaseDate`, `purchaseSeller`, `purchasePrice` |
  | `enrich.warranty` | | `name`, `manufacturer`, `modelNumber`, `purchaseDate`, `purchaseSeller` |
  | `enrich.value` | | `name`, `manufacturer`, `modelNumber`, `condition` |
  | `enrich.cable` | | `name`, `manufacturer`, `modelNumber`, `customFields` |
  | `enrich.garage` | | `name`, `manufacturer`, `modelNumber` |

  Value is not shown the purchase price; the equal-to-purchase check is the writer's (A25), and C3's `purchasePrice` on Value is withdrawn. There is no `purchase` class. `validData()` for `enrich` and each `enrich.*`: `name` is granted, every granted class is in the feature's row, and `photos` is granted only with a vision profile. New class keys (`purchaseDate`, `purchaseSeller`, `purchasePrice`, `condition`, `receipts`, `serials`, `entityType`, `customFields`, and any other not already present) get `ai.fields.*` entries in `en.json`; a test asserts every class in `Requirements()` has one. Task 7's tests assert this table.
- F6 (Tasks 7, 10; completes E5). For a stage in `default` mode, `Snapshot.Lookup(ctx, stage, id)` authorizes `id` against the `enrich` assignment's profile and first alternative, builds the binding for `FeatureEnrichDefault` (so the operator grant must list `enrich`, not each stage), checks `Approvals["enrich/"+id]` and readiness against `enrich`, then narrows the data to the stage's row and re-checks `validData()` for the stage. `impact` and `planFeature` in `publication.go` treat `default` as assigned through `enrich` and do not warn that the stage is being disabled. `TestEnrichFeature_DraftProbePublishResolve` covers an inheriting stage. The AI settings browser spec expects ten enrichment rows.
- F7 (smaller items). `item_histories` comes after `entities`, `entity_fields`, `tags` and `attachments` in `exportTables`, and its `ref_id` is remapped in a custom hook that nulls a reference to a row missing from the archive. Parent changes are `kind = moved, field = parent` and location changes `kind = moved, field = location`, with labels in the values and the target UUID in `ref_id`. `TestEnrichArchiveExclusion` for `enrich_settings` and `enrich_secrets` moves into Task 16. The probe handlers receive the `http.ResponseWriter` so E3 can set the deadline; E3's tests use sub-second scripted delays against a short server write timeout.

**Revision 8, after round four on milestone 1a.** The second reviewer approved revision 7; the first asked for these. Binding. An H amendment wins over all earlier ones. All milestone 1a.

- H1 (Tasks 2–4; completes E14). Suppressing history is not enough, because restore also requires seed locations to have asset ID 0. Export the restore-eligibility predicate from `service_exports.go` as `repo.GroupRepository.IsPristineSeed(ctx, gid)` and have startup asset-ID allocation skip a collection for which it is true. The seed fixtures in `service_exports_test.go` (around lines 132 and 734) create their seeds through the bootstrap path so they carry no history. Test in sequence: register, startup initialization, restore succeeds.
- H2 (Task 16; corrects E2). Defaults: per item $0.50, per batch $10, daily $10, monthly $100 (micros 500,000 / 10,000,000 / 10,000,000 / 100,000,000). `TestEnrichSettings_DefaultsValidate` saves and reloads the defaults. Task 16 also adds owner-only `GET` and `PUT /v1/enrichment/settings` (version-checked) and an "Enrichment limits" card on the collection AI settings page with the four ceilings; the rest of the settings page stays in Task 34. A browser test edits and reloads a ceiling.
- H3 (Tasks 8–10; completes E1). The reservation is a true upper bound for a conforming provider: text tokens never exceed bytes, images are capped at 1,568 pixels and reserved at 6,000 tokens, and output is capped by `OutputLimit`, which `Converse` always sends as the maximum output tokens, reasoning included. Two guards cover a provider that still overruns. First, `Store.Reserve` admits a reservation concurrently only when the room left on each affected ceiling after it is at least its own size; otherwise it returns `ErrBudgetBusy` while other reservations on that ceiling are open, and `Converse` retries with backoff until its deadline. Second, a settlement above its reservation records the full cost and suspends that profile for enrichment until it is probed again. Tests: two calls each reserving R against a ceiling of 2R, the second waits, the first settles at R+d, the second is refused; scripted usage above the whole reservation suspends the profile.
- H4 (Task 1; completes E7, F3). `queryHasPrivateIdentifier` and the redaction beside it in `search/experimental.go` treat the native barcode as a private identifier, as they treat the custom field today. In every managed projection and AI data class check, the native barcode is governed by the existing `customFields` class, because that is the class that carried it before the move; no new class and no change to published grants. Tests: the query `manual 036000291452` for an item with only a native barcode is not sent to the embedding provider; an outgoing document omits the barcode without the `customFields` grant.
- H5 (Tasks 1, 6; completes E7). `MoveLegacyBarcodes` consumes a row only when its type is text and its active text value parses; a row of any other type, or with an empty or non-parsing text value, takes the rename path with its typed value intact. When the native column already holds the same code, the equal legacy rows are deleted. The move runs once per collection: migration 45 adds `groups.legacy_barcodes_moved_at`, set in the same transaction, and it runs again only for a collection restored from an archive older than version 25. After it, a custom field with that name is an ordinary custom field and is never read as a barcode. `MoveLegacyBarcodes` and its startup call land in Task 6, after the history hooks exist. Tests: the numeric fixture from `typed-custom-fields.browser.spec.ts` keeps its number; native A plus legacy A leaves native A only; clear, recreate a field of that name, restart, and the barcode stays empty.
- H6 (Tasks 1, 6; completes E6). Every non-empty write to the native column goes through `gtin.Parse` and stores the canonical code: create, update, patch, create-from-template, merge, import and the copy action. An invalid code is a validation error on the field (HTTP 422), and the copy action skips an invalid or conflicting candidate and leaves its source field alone. Tests: `999` is rejected; `0360-0029-1452` is stored canonically and found by exact lookup.
- H7 (Task 1). Inventory CSV gains a text column `HB.product_barcode`, written with leading zeros intact. On import an absent column leaves the value unchanged, an empty cell clears it and a value goes through H6. An old CSV whose custom-field column is named `PRODUCT_BARCODE_FIELD` fills the native column when the value parses and stays a custom field otherwise. Tests: leading-zero round trip; an import that updates another column leaves the barcode.
- H8 (Tasks 3, 4; extends Task 3's tracked list). Tracked as well: the child-sync switch (`syncChildLocation`, a boolean) and the disposition, as one JSON value `{"kind","date","note","price","priceKnown"}` under `field = disposition`, compared as a unit. Tests: changing only the sync switch, and editing only a disposition note on an unpriced gift, each write one row; clearing each writes one row.
- H9 (Tasks 7–10; completes E3). `Binding.testCalls() int` returns the worst-case number of requests the probe makes for that binding (two for enrichment, and the real counts for search, tags with vision and image probes). The budget is the sum over the compared profiles of `testCalls × max(1, keys in the pool) × that profile's connection timeout`, plus 10 seconds, refused above 600. A three-profile enrichment comparison at the 120-second minimum is 730 seconds and is refused with a message to compare two at a time; the test asserts that.
- H10 (Task 1; corrects E7). In MCP `identity.go`, `kind: "barcode"` keeps resolving serials, model numbers and import references as today and adds the native column as a source. Only the product-barcode part becomes native-only: the fuzzy field-name matcher ignores custom fields named for the raw scan, the legacy barcode and the merged barcode. The existing import-reference and serial tests stay green unchanged.
- H11 (smaller items, from both reviewers).
  - The history actor records origin and principal separately: origin is `web`, `api`, `mcp`, `enrichment` or `system`; the principal is the user or API key or OAuth grant. Task 11's expectation for an MCP call is origin `mcp` with the key's label.
  - Create-from-template distinguishes an omitted barcode (use the template's) from an empty one (none).
  - Tests for an unpriced profile with only an enrichment ceiling set, and for an explicitly zero-priced grant.
  - `SaveDraft` normalizes a missing `enrich.*` assignment to `default` in Go, so API callers and the page agree.
  - `product-inventory.ts` queries the native column with the barcode variants directly and no longer loads all custom-field values first.

**Revision 9, after round five on milestone 1a.** Binding. A J amendment wins over all earlier ones. All milestone 1a.

- J1 (Tasks 8–10; replaces E1's and H3's overage handling). A `Converse` reservation is a hard upper bound, not an estimate, so concurrent calls cannot pass a ceiling. The bound holds because: a token is at least one byte, so text tokens ≤ `textBytes` and the plan reserves twice that plus 4,096 for framing; every image is re-encoded to at most 1,568 pixels and reserved at 6,000 tokens, above every supported provider's charge for that size; `Converse` always sends `OutputLimit` as the maximum output tokens, reasoning included; and the price is per token from the grant. `Store.Reserve` keeps its existing rule that the sum of open reservations and settled spend never passes a ceiling, so any number of concurrent calls is safe. H3's `ErrBudgetBusy` and its "room left" rule are withdrawn. Usage reported above a reservation is a provider fault: the cost is settled in full, the profile is suspended for enrichment until probed again, and its other open calls are cancelled. Capability testing records the largest image charge seen and fails a profile whose probe image costs more than 6,000 tokens. Tests: three concurrent calls of R against 4R are all admitted and a fourth and fifth are refused; scripted usage above a reservation suspends the profile and cancels its in-flight call.
- J2 (Task 1; completes H4). The privacy check moves in front of both rankers. `search.privateQuery(ctx, gid, q)` runs before the standard ranker in `embedding.go` and the experimental one contact any provider. It strips separators from each query token and compares it, and its GTIN variants from `gtin`, with the collection's native barcodes, alongside the identifiers already checked. A query that matches is answered by exact and text search only. Tests on both paths with a ready index and no `customFields` grant: `manual 036000291452` and `manual 0360-0029-1452` make no embedding request.
- J3 (Tasks 1, 6; completes H5). `groups.legacy_barcodes_moved_at` is set at creation for every new collection (`repo_users.go` and `repo_group.go` creation paths), so only collections that existed before the migration are ever moved. Restore sets it inside the restore transaction: an archive of version 25 or later restores the archived value or "now"; an older archive runs `MoveLegacyBarcodes` in that transaction and then sets it. Tests: a newly registered collection with an ordinary field of that name keeps it across a restart; a pre-25 restore moves once; a version-25 restore moves nothing.
- J4 (Tasks 1, 6; extends H5 to E9 and H7). Create-from-template and CSV import promote a field named `PRODUCT_BARCODE_FIELD` to the native column only when exactly one such field is present, its type is text and its active text value parses. Otherwise every such field stays an ordinary custom field with its typed value. A native value supplied explicitly in the request or CSV, including an explicit empty one, wins, and then no field is promoted. The create modal reads the active value for the field's type, not the inactive text column.
- J5 (Tasks 2–4; corrects E14). Startup asset-ID allocation is not run under `WithoutHistory`. It skips pristine collections (H1) and, everywhere else, records each allocation as actor `system`. Test: startup allocates and records once; a second startup records nothing.
- J6 (Tasks 3, 4; moves C17's history into 1a for existing paths). `SaveVehicle` and `writeCable`, which `SaveDetail` already calls inside a transaction, write history rows in that transaction: `kind = vehicle_profile` or `cable_profile`, one row per changed field, values through `HistoryValue`. VIN and frame number rows store no value, only that the field changed. The history endpoint returns `cable_profile` rows only to a caller with cable access and vehicle rows under the same permission that reading the profile needs. Tests: a trim-only and a jacket-only save each write one row; a caller without cable access does not see the cable row.
- J7 (Tasks 1, 6). `duplicateInTx` copies the native barcode under the same option that copies custom fields, and MCP split keeps its default of copying it. Tests cover duplicate and split, with the option off as well.
- J8 (smaller items). Bootstrap-style seeds also in `service_exports_test.go` near line 1112 and `service_archive_attachments_test.go` near line 70. The sync switch's API name is `syncChildEntityLocations`. The probe deadline refusal for a single profile says which of timeout or key count to reduce. The MCP fuzzy matcher excludes `Product Barcode`, `Legacy product barcode`, the raw-scan field and `Merged product barcode`. The API-key label is carried in `AuthResult` and `SetAPIKeyAuth`.

**Revision 10, after round six on milestone 1a.** Binding. A K amendment wins over all earlier ones. All milestone 1a.

- K1 (Tasks 8–10; corrects J1 for images). No fixed per-image token figure is assumed; the 6,000-token allowance and the probe-based check are withdrawn. An image-bearing `Converse` call under any monetary ceiling is admitted only when the operator's grant bounds it, in one of two ways that the existing `Price` already allows or gains here: a fixed per-request price (today's rule in `transport.go`), or a new optional `imageTokens` on the model's price entry, the operator's stated maximum input tokens for one image at 1,568 pixels, in which case `MaxInput = textBytes*2 + 4096 + images*imageTokens`. With neither, the call returns `ErrBudget` with a message naming the missing setting, and the AI settings page shows that the profile cannot take photos under a ceiling. With no monetary ceiling set, image calls run as before. The provider-fault handling in J1 stays. Tests: a scripted provider that charges little for small images and 25,000 tokens for a full one is refused under a ceiling without a bound and reserves correctly with `imageTokens: 26000`.
- K2 (Tasks 8–10; corrects J1's test). With nothing settled, four reservations of R fit a ceiling of 4R: the test admits four concurrently and refuses the fifth.
- K3 (Task 1; completes J2). `privateQuery` scans the original query string, before tokenizing, deduplication or truncation, for digit runs joined by spaces or hyphens, tries each run of 8 to 14 digits through `gtin.Parse`, and compares the result and its variants with the collection's native barcodes. Tests on both rankers add `manual 0360 0029 1452`.
- K4 (Tasks 3–5; completes J6). History values for an item's serial number are masked on read by the same rule and permission as the item detail projection in `repo_item_detail.go`: when the item has a vehicle profile, the value is returned only to a caller allowed vehicle identifiers, never to a workload identity, and this applies to rows written before the profile existed. The row itself (who, when, that the serial changed) is always visible. Tests: a passive read and a workload read see the row without the value.
- K5 (Tasks 3, 4; extends the tracked list). `import_ref` is tracked as field `importRef`, so `actions_ensure_import_refs` writes one row per item it assigns. A kept merge source whose `merge_values_transferred` changes gets an event row, `kind = merged`, `field = valuesTransferred`, with the other item's name as the label and no row ID in the value. Tests extend the kept-source fixture in `mcp_merge_regression_test.go` and call `actions_ensure_import_refs`.
- K6 (smaller items). CSV import handles the barcode column outside `IOSheet.Overlay`'s reflective assignment, since the target is a `*string`, and reads a typed field's active value. `MoveLegacyBarcodes` takes the caller's transaction (`MoveLegacyBarcodesTx`), so restore can run it inside its own and roll it back; a pre-25 restore into a new collection whose marker is already set still moves, because restore clears the marker first.

**Revision 11, after round seven on milestone 1a.** Binding. An L amendment wins over all earlier ones. All milestone 1a.

- L1 (Task 1; completes K3). `privateQuery` splits the original query into digit groups (maximal digit runs) with their separators. For every starting group and every count of consecutive groups joined only by spaces or hyphens, it forms the joined digits; each joined string of 8 to 14 digits goes through `gtin.Parse` and is compared, with its variants, against the collection's native barcodes. Overlapping spans inside a longer run are therefore all tried. Tests on both rankers, asserting zero provider requests: `manual 2024 0360 0029 1452`, `manual 0360 0029 1452 2024`, and the earlier cases.
- L2 (Tasks 3, 4; completes K5). The `merged` / `valuesTransferred` event is written whenever `merge_values_transferred` changes on any surviving source, kept or archived, including a source that was already archived and changes nothing else. Tests extend `mcp_merge_regression_test.go` with an already-archived source and the default disposition.
- L3 (smaller items). When a price entry has both a request fee and a positive input-token price, an image call under a ceiling still needs `imageTokens`. An uncapped image call without `imageTokens` records its real cost in `MonthSpend()` and never suspends the profile. `MoveLegacyBarcodesTx` maintains the search fold column and the marker in the same transaction; a PostgreSQL test does a free-text barcode lookup right after a pre-25 restore.

**Revision 12, before milestone 1b, against the code as built.** Binding. An M amendment wins over all earlier ones and over task text. All of these are milestone 1b unless one says otherwise.

Both reviewers approved milestone 1b with this revision (the second after four rounds, the first confirming the final text).

Milestone 1a shipped in two parts: Tasks 1–6, 12a and 16 on `t3/ai-item-enrichment`, and Tasks 7–10 on `t3/enrichment-1a-ai-layer`, ported onto the rewritten "household AI" layer. That layer has no operator policy file, no grants, no credential pools and no `policy.go` or `extensions.go`: a collection owner configures connections, model profiles, prices and assignments in the tabbed AI settings page. Milestone 1b starts after both parts have merged. Wherever an earlier amendment or task says "operator grant", "policy file", "grant price", "key pool" or "deployment inheritance", read it through M1–M6.

*What exists (use it; do not create it again)*

- M1 (all tasks; replaces the baseline in Global Constraints and G3). Migrations take the next free number at the time each is written, the same number in both dialect folders. Today the newest is `20261231000051_enrich_settings.sql`, so run tables are expected at 52 and Inbox dismissals at 53; an implementer checks the folder first and never reuses a number `main` has taken. Each migration gets the fresh-install and upgrade tests modelled on `backend/internal/data/migrations/enrich_settings_test.go`. Archive version is 25 and does not change in 1b.
- M2 (Tasks 12–16, 29; existing data layer). Already built, to be extended and not recreated: `ent/schema/enrich.go` (settings and secrets, with `enrichGroupEdge`); `repo.EnrichRepository` registered as `AllRepos.Enrich` with `Settings`, `SaveSettings`, `SetSecret`, `Secret`; `repo.EnrichSettings` with `PerItemMicros`, `PerBatchMicros`, `DailyMicros`, `MonthlyMicros`, `DisabledStages`, `Sources map[string]EnrichSourceConfig`, `SecretsSet`, `OperatorSecrets`; `GET` and `PUT /v1/enrichment/settings` in `v1_ctrl_enrich.go`; `frontend/lib/api/classes/enrich.ts`; `frontend/components/Enrich/LimitsCard.vue`; `TestEnrichArchiveExclusion`; `backend/pkgs/gtin` (`Parse`, `Digits`, `Valid`, `Variants`; there is no `Clean` and no GTIN-14); `backend/internal/enrich/spec` with `spec.Stage`, the ten stage constants and `Stages()`. Dialect tests use `onBothDialects` and `TEST_POSTGRES_URL` from `repo/pgtest_test.go`; G4's new fixture and CI step are withdrawn. `Settings` returns defaults with version 0 and inserts nothing, so anything that needs a row to lock creates it first.
- M3 (Tasks 3, 23, 27, 28; history as built). The actor is `repo.Actor{Kind, Origin, UserID, Label, RunID, AttemptID}` set with `repo.WithActor`; basis and source are set separately with `repo.WithHistoryBasis(ctx, basis, sourceJSON)`, basis at most 32 characters. Kinds are `ActorUser`, `ActorAPIKey`, `ActorEnrichment`, `ActorSystem`; origins `OriginWeb`, `OriginAPI`, `OriginMCP`, `OriginEnrichment`, `OriginSystem`. History kinds also include `merged`, `vehicle_profile` and `cable_profile`. A tracked write outside a transaction returns `ErrHistoryNoTx`. `withChangeSet` is private to `repo`. `ItemHistoryRepository.ByRun` returns every row carrying the run ID, oldest first, whatever the actor kind. `FixtureCtx` is for test setup only and is never used by runner code or by a write under test.
- M4 (Tasks 22, 27; the AI layer as built). A stage resolves its model with `rt.Resolve(ctx, ai.Scope{Group, Actor})` and `snap.Lookup(ctx, stageFeature, profileID)`, always with the stage's own feature (`ai.FeatureEnrichIdentify` and the other eight; `ai.FeatureEnrichDefault` is never looked up directly). `Lookup` follows `ModeDefault` to the `enrich` assignment, checks approval, evidence, the 120-second minimum timeout and the destination, and narrows data to the stage's row. One model turn is `Binding.Converse(ctx, msgs []ai.Message, tools []ai.ToolSpec, require string) (ai.Turn, error)`; the runner owns the conversation, tool execution, the turn and time limits of Task 22, and replays `Turn.Opaque` unchanged. `Binding.Allows(class)` is the effective grant. At most 6 images across the whole replayed conversation (`ai.MaxTurnImages`), each re-encoded by the layer; at most 32 tools. The runner never probes; it trusts `Lookup`.
- M5 (Tasks 22, 27, 28; escalation and overrides). There is no escalation resolver to call. `Models.For(ctx, stage, override string)` reads `snap.Settings.Assignments[feature]`, follows `ModeDefault` to the `enrich` assignment, and uses `Alternatives[0]` as the "Retry with" profile when one is set; it passes the chosen profile ID to `snap.Lookup`, which authorizes it. A dry-run override is passed the same way and is accepted only from a collection owner, checked in the service. A binding is never built by hand.
- M6 (Tasks 8–10, 16, 22, 27; prices as built; restates E2, K1, L3 in the new terms). A price is the owner's entry for the model on its connection (`Connection.Prices[model]`: request fee, input and output per million tokens, optional `ImageTokens`), in micro-USD. An explicit zero is free; a missing entry is unpriced. Catalog prices the layer discovers are for reporting only and never make a profile usable under a ceiling. Nothing is marked free by an operator.

*Decisions the rewrite forces*

- M7 (Tasks 15, 16, 22, 27; makes C1 implementable; changes `backend/internal/ai`). `ai.WithCeiling` is a marker and `Store.Reserve` cannot be called from the runner without charging the AI allowances twice, so the enrichment ledger hooks into the transport. Add to `backend/internal/ai`:

  ```go
  // Meter is told about every wire attempt of a Converse call, retries included.
  type Meter interface {
      // Begin runs once the layer has computed the attempt's bound and before the
      // layer's own reservation (Store.Reserve), so a refusal charges nothing there.
      // bound is the attempt's upper cost in micro-USD. priced is the layer's
      // "bounded turn" result: false when the profile has no usable price or an
      // image call has no bound, and then bound is 0. An error stops the attempt
      // and is returned by Converse unchanged.
      Begin(ctx context.Context, bound int64, priced bool) (Settle, error)
  }
  // Settle is called exactly once per successful Begin. When anything after Begin
  // fails before the request is sent (the layer's reservation, its checks, client
  // setup), the layer calls it with (0, true). After a sent request it reports the
  // settled cost, also when the attempt failed. known is false when no cost could
  // be measured; the meter then keeps the bound.
  type Settle func(ctx context.Context, cost int64, known bool)
  func WithMeter(ctx context.Context, m Meter) context.Context
  ```

  The runner also sets `ai.WithCeiling` whenever an enrichment ceiling is set, so the layer itself refuses an unpriced or unbounded call; the layer's own monthly cap, reservation and suspension rules are unchanged, and the meter is an addition to them, not a replacement. The enrichment meter is `EnrichRepository.Reserve` and `Settle` over `enrich_reservations` (C1): `Begin` refuses with `enrich.ErrCeiling{Which: item|batch|day|month}` when a ceiling would be passed and with `enrich.ErrUnpriced` when `priced` is false and any enrichment ceiling is set; with no enrichment ceiling set an unpriced attempt is admitted and recorded as unknown cost. `enrich_reservations` also has `attempt_id`, `cost_known bool` and `reaped bool`. Admission (`Begin`, and a source's reserve) is fenced by the run's token and lease like any worker write. Settlement is accounting only: it is addressed by reservation ID, needs no token, and is done on `context.WithoutCancel(ctx)` with a 10-second timeout, retried twice, so a charge that returns after a cancel or a lost lease is still recorded. A row the reaper settled at its bound (`reaped`, `cost_known = false`) is overwritten by a later real settlement. `priced` decides admission only. Whatever the admission, a settlement with a known cost replaces the provisional amount: an attempt admitted unpriced and uncapped starts as `reserved_micros = 0`, `cost_known = false`, and becomes a known cost as soon as the layer has one (a provider-reported cost or a catalog price, as the layer's own settlement uses); it stays "cost unknown", never zero, only when the layer has none. The layer passes to `Settle` the same bill it settles for itself. Today `perform` in `transport.go` discards the body of a non-200 response before `measure` runs; change it to read supported usage and cost fields from a failed response first, for the layer's own settlement and the meter alike; `route.bill` also stops excluding a failed request from catalog estimation when the response carried token counts. When a failed or cancelled attempt yields no bill, the cost is unknown and the bound is kept. A run's cost is the sum of its settled rows, shown with the count of unknown ones; `AddRunCost`, `Spend.Add` after the fact and any post-attempt ceiling check are withdrawn. Tests, with a real HTTP binding against `aitest`: a turn that retries once writes two ledger rows; a failed turn that the provider charged is settled; an attempt refused by the meter sends no request and leaves `ai_allowances` and `ai_usage` unchanged; an attempt the layer's monthly cap refuses after `Begin` leaves a ledger row settled at 0; twenty concurrent turns against room for three send exactly three and leave AI monthly spend and daily availability as three calls would (both dialects); an uncapped, unpriced turn whose provider reports a cost is recorded at that cost; a non-200 response carrying usage is charged; a turn cancelled after its bill arrived records the bill, and one cancelled before any bill keeps its bound as unknown. Tests that touch `ai_allowances` and `ai_usage` migrate with the real SQL migrations, since `onBothDialects` creates the schema from Ent.
- M8 (Tasks 22, 27, 28; typed budget errors). `ai.ErrBudget` covers a monthly cap, a missing price and a missing image bound. Add `ai.BudgetReason(err error) string` returning `monthly_cap`, `missing_price`, `missing_image_bound` or `""`, set where the layer raises the error. The runner maps: `monthly_cap` pauses the batch with reason `ceiling:ai_month`; the two missing-setting reasons end the stage as `retry` with a message naming the setting and do not pause; `ai.ErrUsage` ends the stage as `retry` with "the model profile needs testing again"; `ai.ErrConflict` is handled by M32; `ai.ErrQuota` (a profile's or the collection's request allowance) pauses the batch with reason `quota:ai`; `ai.ErrPolicy` on a stage is "no model assigned" only when the effective assignment is missing or `disabled`, and otherwise the stage ends `retry` with the layer's reason. All four enrichment ceilings pause the batch (`ceiling:item`, `ceiling:batch`, `ceiling:day`, `ceiling:month`).
- M9 (Tasks 13, 27, 28; who may run). Unchanged from the spec: any member starts a batch and answers questions; only an owner configures, sees profile comparisons and passes a dry-run override. A batch can start only when `enrich.identify` resolves for the collection; otherwise `Start` returns `enrich.ErrNoModel` and the web app shows the "no model assigned" state. A stage whose AI assignment is `disabled`, or that is listed in `EnrichSettings.DisabledStages`, is recorded `not_applicable` with reason `stage_off` and its dependents follow the graph's usual rule for a missing dependency. The runner and service always start with the API; there is no "legacy-only" switch, and availability is checked per collection at `Start` and at dispatch.
- M10 (Tasks 12, 24, 27–30; narrows C5 to what can be checked). A batch records `initiator_user_id`, `credential_kind` (`session`, `api_key`, `oauth`, `workload`), `credential_id` (the API key ID or the federated credential ID; empty for `session` and `oauth`), the scopes held, and cable and Garage identifier access at start. Before dispatch and before each commit the runner checks: the user is still a member of the collection with a role that could start the batch; for `api_key` and `workload` the credential row still exists and is not expired or revoked; and the recorded cable and identifier access are still held, using the intersection. A session ending, an OAuth access token expiring or a workload's exchanged token expiring does not stop a batch, because the principal started a durable job; removing the member, deleting the API key or deleting the federated credential does. The check before a commit runs inside the commit's transaction (M14) and locks the membership row and the credential row it read (`FOR UPDATE` on PostgreSQL; SQLite has one writer), so a concurrent removal either waits for the commit or is seen by it. A failed check cancels the batch with reason `access_revoked`. `middleware.go`, `mcp.go` (`mcp.AuthResult`) and `internal/mcp/server.go` keep the static API key's ID in the request context (they drop it today), next to the label J8 added. An API key is valid while its row exists and `expires_at` has not passed; a federated credential while its row exists. A workload never reads identifiers and never triggers a VIN request. Tests: a deleted API key with membership intact, a removed member, a workload batch, and on PostgreSQL a key deleted concurrently with a commit (the write is either refused or finished before the delete returns).
- M11 (Tasks 15, 18, 22, 24, 28; observed secrets, with or without a key; amends C4 and A20). `HBOX_AI_SEAL_KEY` stays optional. What phase one saw is protected by who may read it, not only by sealing, because the spec keeps full transcripts and a transcript of phase one necessarily contains what the model read off a label.
  - Phase-one observations are stored on the run and, for later runs, in Identify's `enrich_memory` row in a column `secrets` that no stage input, tool result or API response ever includes. They are sealed with `rt.Seal([]byte(gid.String()+"/observations/"+entityID.String()), json)` when the key is configured and stored as plain JSON when it is not; the same database already holds the item's serial number.
  - Every run builds its guard before any outbound request from the item's fields, the vehicle identifiers (B8) and the stored `secrets` for the item, whether or not Identify runs in this run. When Identify is skipped and no stored `secrets` exist for an item that has photos, Identify is not skipped: phase one runs again. Test: a run that skips Identify still refuses a query holding a serial seen only in a photo by an earlier run.
  - Transcript events carry `restricted bool`, set for every phase-one event (messages, images, tool calls, opaque items) and for any event whose payload the guard matches. The service returns a restricted event's payload only to a caller who may read the item's identifiers (M19) and never to a workload; other callers get the event's time, kind and sizes with the payload withheld.
  - Source secrets cannot be saved without the key: `ai.ErrKey` is mapped to a 422 naming the setting, which is new handler code. A source secret is sealed with `rt.Seal([]byte(gid.String()+"/"+name), value)` by the service; the repository stores sealed bytes only. Add `EnrichRepository.DeleteSecret`.
- M12 (Tasks 12, 13, 17; ordering; refines C24). Task 12 begins by extending `backend/internal/enrich/spec`, which imports neither `repo` nor `enrich`: `State`, the graph and `Next`, `Outcome`, `Decision` (C9), `Change` with `Ref`, `Evidence` (C13), `QuestionKind` (C8), `Identity` and `Claims`. There is one stage type, `spec.Stage`; `enrich.Stage` is an alias of it. The repository's row type is `repo.EnrichStageRow`. The outcome is built by a pure function in `spec`, `spec.BuildOutcome(stages []spec.StageResult) spec.Outcome`, so the repository calls it directly and C24's builder argument is withdrawn. `EnrichRepository.Finalize(ctx, gid, runID) error` is a wrapper that opens a transaction around the private `finalizeTx(ctx, tx, gid, runID)`; `CreateBatch`, `Cancel`, `ClaimRun`'s supersession (M33), `Answer`, the reaper and `Apply` call `finalizeTx` inside the transaction they already hold, so an outcome is never committed separately from the change that caused it. Nothing of an item outlives it. `deleteEntities` in `repo_entities.go`, in the transaction that deletes the items, resolves its filters to entity IDs and, before `tx.Entity.Delete()`, calls `EnrichRepository.scrubDeletedTx(ctx, tx, gid, entityIDs)`, which locks the affected runs in ID order (run before item, as in M14): for every run of those items it clears `identity` and `observations`, clears `decision`, `result` and any free-text reason on the run's stage rows, clears the stored item name, clears its token so a working run loses its lease, and finalizes it as `removed`. What stays is only what holds no item value: stage names and states, reason codes, counts, timestamps and the ledger. Attempts, transcript events, questions and memory go by cascade. `CreateBatch` takes the same storage mutation lock deletion takes (`beginStorageMutation` in `repo_attachment_storage.go`) before it reads the selection, so on PostgreSQL a batch cannot insert a run for an item between the scrub and the delete; a run created after the delete simply does not find the item. Tests: on PostgreSQL, a batch created concurrently with the deletion of one of its items leaves no run holding that item's name. Finish a run that has observed secrets and a populated decision, delete the item, and assert those columns are empty and the batch's counts still sum; the same with the run waiting on a question and with the run still running, on both dialects. Task 17 then adds only what needs `Guard` and the sources: `Inputs`, `RunContext`, `Tool`, `Retrieved`, `Model`.
- M13 (Tasks 12–15; the schema in one place). Task 12's tables, with everything the amendments added: `enrich_batches` (M10's initiator columns, `profiles` JSON, state, pause reason, counts); `enrich_runs` (claim token, lease, `requeue_pending`, sealed observations, identity, outcome; partial unique index on `entity_id` where state is `running`; the item reference is a nillable edge to the entity with `OnDelete: SetNull`, so a run outlives its item and reads as `removed`); `enrich_stage_rows` (hang off the run only; `decision` JSON); `enrich_attempts`, `enrich_questions` and `enrich_memory` are deleted with their item, as Task 12 says; `enrich_transcript_events` (appended one row per event); `enrich_questions` (unique on `(run_id, key)`, kind, subject, current value asked against, evidence, answer choice, note, state including `superseded`); `enrich_memory` (`output` text, and `secrets` from M11); `enrich_transcript_events.restricted` (M11); `enrich_reservations` (C1, with M7's `attempt_id`, `cost_known` and `reaped`; `attempt_id` and `run_id` are plain nullable UUIDs with no foreign key, so deleting an item never removes or blocks a ledger row and spend stays counted against the batch, day and month); `enrich_notifications` (M29). No `in_flight` column anywhere and no `AddRunCost`. Every worker mutation takes `(gid, runID, token)` and checks group, token, lease and batch state in the same statement or transaction; `Memory` reads take the group ID.
- M14 (Tasks 23, 28; the writer's transaction; makes C2 concrete). The writer does not hold a raw `*ent.Tx`. `EnrichRepository.Apply(ctx, gid, runID, token, fn func(w *EnrichWrite) error) error` opens the transaction and one change set, locks and re-reads the run with its token, calls `fn`, re-reads the batch state, commits, and publishes mutation events after commit. `EnrichWrite` offers exactly the operations the writer needs, each recorded in history through the hooks: read the item at its revision (`UpdatedAt`) under lock, newest history row for a field, set a column, set or create a custom field by row UUID, add a tag, `SetAIDescription` (through `repo.SetAIDescriptionTx`, enforcing the 20,000-rune limit itself), remove a tag, create a tag a person approved, ask, supersede, answer or close a question, write the stage's decision and `applied` marker, rewrite the run's identity, set `requeue_pending` or requeue stages, save or delete memory, and `finalizeTx`. Both entry points lock, in this order, the run, the question when there is one, and the item. The inventory CSV import wrapper in `repo_inventory_csv.go` is the model. `Apply` is only for a worker holding a lease and rejects a nil token. The answer and undo paths use `EnrichRepository.ApplyUser(ctx, gid, runID, fn func(w *EnrichWrite) error) error`, which gives the same `EnrichWrite` in one transaction and change set, takes the run row lock (B9), checks no lease and no batch state, and runs with the answering member as actor. `NewEnrichRepository` gains the mutation event bus that `EntityRepository` has, so both can publish after commit. Milestone 2 and later add their operations (attachments, cable, vehicle, receipt claims) to `EnrichWrite` instead of the separate `…Tx` variants C2 listed.
- M15 (Tasks 28, 32; undo and the run's own rows). `ByRun` returns answer and undo rows too, so the run's own rows are told apart by actor and basis. A stage's change is written with actor kind `enrichment` and its evidentiary basis from the spec (`observed`, `manufacturer`, `receipt`, `inferred`, or `move_ai_researched` from C18), with its source. A change applied by an answered question is written with the answering member as actor, basis `enrich_answer` and the same source; an undo with the member as actor and basis `enrich_undo`. Undo treats only rows with actor kind `enrichment` as the run's own, ignores `enrich_undo` rows when finding the newest row for a field, and a second undo changes nothing.
- M16 (Tasks 18–21; sources and their cost; completes C1 for sources). Every adapter receives the guarded requester; none takes a raw `*http.Client` or uses `barcodeHTTPClient`. `SourceInfo` carries `NeedsSecret bool` and `Pricing` (`free`, or `per_call` with a default `PriceMicros`); an owner may override the price with `EnrichSourceConfig.Options["price_micros"]`. The override is validated as an integer from 0 to 100,000,000. A `per_call` source reserves its price through the same ledger before every billable HTTP request it makes (a Discogs search and each detail request are separate), with kind `source`. `enrichSources()` in `v1_ctrl_enrich.go` returns the real catalog, and `GET /v1/enrichment/sources` returns it without secrets for the settings page. The moved barcode lookups keep the ordinary product lookup working through the same adapters. `PDFText` is new code in Task 20; there is nothing to rename in `core/garage/capture`. `RejectNonPublicNetwork` is new; `httputil/destination.go` is a reference, not a drop-in.
- M17 (Tasks 22, 24; photos and phases). Identify phase one is its own conversation with photos and no outbound tools; phase two is a fresh conversation built from the typed observations, with research tools and no images, and never replays phase-one messages or opaque items. Because `ai.MaxTurnImages` counts every replayed image, phase one sends at most five thumbnails and `photo_full` may add one full image; a further `photo_full` call returns a tool error telling the model the limit. Transcripts keep both phases, with images recorded by attachment ID and size.
- M18 (Tasks 13, 28; the estimate). `Estimate` is available to every member and returns `{Items, Skipped, Stages []spec.Stage, PerItemMicros, CeilingMicros, Unlimited bool, Unpriced []spec.Stage, Blocked string}`. `Skipped` and `Stages` are Task 28's (items that will be skipped, and the stages that will actually run after AI assignments and `DisabledStages`). It is computed from the effective assignments, their prices and, for Identify, the image bound. `Unlimited` is true when the relevant ceilings are zero. `Unpriced` lists stages whose profile has no usable price; profile and connection names are not shown to a member. `Blocked` is `no_model` when Identify does not resolve (M9), `unpriced` when a ceiling is active and a stage is unpriced, `ceiling:day` or `ceiling:month` when no room is left, and empty otherwise. A zero ceiling is never shown as "$0".
- M19 (Tasks 28–30; reads). History, attempts, transcript events, questions, evidence and Inbox entries and counts are projected for the caller exactly as item detail is (`ItemHistoryView`: cable rows, vehicle identifiers), in the service. This includes evidence: `ListVisible` in `repo_item_history.go` returns `Source` unchanged today, so a history row whose value is masked for the caller is returned with its `Source` withheld too, and the same holds for the evidence on a question, a decision and an Inbox entry. Evidence is built by the server from validated parts (kind, URL or attachment ID, title, fetched-at); a model's free-text note is stored only after it passes the run's guard, and a note the guard matches is dropped. The same rule covers every other piece of model-written text that is stored outside a restricted transcript event: a stage's `reason`, the outcome's text, memory `output` and question wording. Text the guard matches is replaced, before it is stored, with the fixed sentence for its reason code (for example "The model could not settle the variant"); the original stays only in the restricted transcript event. Test: a vehicle serial filled from a photo, with the serial repeated in the model's note, read through `GET /v1/entities/{id}/history` by a workload and by a member without identifier access shows neither the value nor the note; and a serial repeated only in Identify's `reason` does not appear in `GET /v1/enrichment/runs/{id}`, the item's enrichment status, or the inputs of a later run that skips Identify from memory. Service methods take the caller. `Service` also gains `Batches`, `Attempts(runID)` and `ItemRuns(entityID, page)`, returning `repo.PaginationResult[T]`.
- M20 (Task 29; routes). Settings stay at `GET` and `PUT /v1/enrichment/settings`; the `/groups/enrichment` routes in Task 29 are withdrawn. New, all under `/v1/enrichment`: `GET sources`; `PUT` and `DELETE secrets/{name}` (owner, `aiEditMW`); batches, runs, `runs/{id}/attempts`, questions and answers as Task 29 lists them. An item's runs are `GET /v1/entities/{id}/enrichment/runs`, matching the existing `/v1/entities/{id}/history`; C26's `/v1/items/…` path is withdrawn. Handlers that write use the CSRF origin check the existing enrichment routes use; routes that take no body (`DELETE secrets/{name}`, pause, resume, cancel, undo) use `mwCSRFOriginCheck(false)`, so a client that sends no `Content-Type` is not refused; secret deletion is therefore `aiOwnerMW` plus that check, since `aiEditMW` requires JSON; `PUT secrets/{name}` keeps `aiEditMW`. `GET /v1/enrichment/runs/{id}` (M21) is part of Task 29 and its service method is `Run(ctx, caller, runID)`.
- M21 (Task 32; the item page). The History tab's run badge links to the run in the item's enrichment panel, which loads `GET /v1/enrichment/runs/{id}` (it returns the batch ID). `ItemChange` does not gain a batch ID. The bulk action bar's existing select-all control is used; the batch remembers whether the selection was "all matching" or picked.
- M22 (Tasks 33, 34; pages and navigation). The Inbox is added to `frontend/lib/navigation.ts`, which `layouts/default.vue` renders. The enrichment settings page is `/collection/enrichment`, reached from an owner entry in `pages/collection/index/tools.vue` beside the AI entry, and holds stage switches, sources, secrets, conventions and `<EnrichLimitsCard />`; the card also stays on the AI page. Models, reasoning and "Retry with" are configured only in the AI settings tabs, and the enrichment page links there. All four ceilings are US dollars. New copy is in sentence case and uses "add", not "create" (`frontend/lib/copy.test.ts`); dates and money go through `fmtDate` and `<Currency>` (`frontend/lib/formats.test.ts`).
- M23 (Tasks 27, 32–35; the configured test server; replaces A21's policy file, B10 and the policy parts of C25 and D3). `task test:e2e:enrich` builds `backend/app/tools/aitest`, starts it on a free loopback port, and starts a second API on `127.0.0.1:7746` with its own data directory and demo mode off. The AI layer allows a loopback connection only when registration and demo are both off, so the script starts the API once with registration on, registers the test owner over REST, stops it, and starts it again on the same data directory with registration off. `frontend/test/enrich-fixture.ts` `configureEnrichment(api)` then: saves a draft with one connection (timeout 120, explicit prices including `ImageTokens`), one profile and the `enrich` assignment with its data classes; probes `enrich`; plans; applies, approving every changed flow digest; saves enrichment settings. `aitest` answers the probe's two synthetic turns as well as stage scripts. Specs are `*.enrich.browser.spec.ts`, gated on `E2E_ENRICH`, with their own Playwright config; the "no model assigned" spec runs on the default server. No `HBOX_ENRICH_TEST_MODEL`, no policy file. CI gets a job for the task; `task test:ci` does not run it.
- M24 (Task 35; the gate). The gate runs the Go suites on both dialects with `-race` for `./internal/enrich/...` and the repository claim tests, `task test:e2e:enrich`, and the default browser suite. Measured cost per item is reported in the pull request; the shipped default ceilings ($0.50, $10, $10, $100) are not changed by the gate. The documentation describes owner assignments, prices, what happens with no model or no seal key, and source secrets, and removes operator-policy instructions.
- M25 (Tasks 21, 24, 27; VIN). A VIN is read with `GetVehicle(…, identifiers: true)` only to build the guard and, for `nhtsa`, only when the source is enabled, the effective binding allows `serials`, and M10's identifier access holds. What the stage receives contains no VIN. The cable actor is built with `repo.WithCableActor(ctx, user, scope)` from M10's intersection.

- M32 (Tasks 22, 27; a model that changes mid-stage; completes A15 and C3). A conversation was projected for one binding. When a turn returns `ai.ErrConflict`, the runner resolves again and continues the same conversation only if the new binding has the same profile ID, connection, model, operation and `OrderedData()`, and the same `Recipient()`. Otherwise the attempt ends, its replay material (messages, tool results, opaque items) is discarded, and the stage starts a new attempt with inputs projected for the new binding; a second change in one stage ends it as `retry`. The same rule applies when escalation or an override picks another profile: a new profile always means a new, freshly projected conversation. Tests in both formats: a revision that removes `serials` mid-stage, and one that moves the profile to another connection; the bytes sent after the change contain nothing the new binding does not allow.
- M33 (Tasks 13, 14, 23, 28; when earlier questions are superseded; replaces C7's timing). Supersession happens in `ClaimRun`, in the claim's transaction, and only for a run of a real batch that will execute at least one stage. At that moment no other run holds the item (the partial unique index), so the claim locks those earlier runs in ID order, supersedes the item's open questions from them and calls `finalizeTx` on each. A dry run, a skipped run and `CreateBatch` supersede nothing, so a profile comparison or the gate's dry run leaves the Inbox as it was. Tests: a dry-run batch leaves an earlier real question open; a real batch supersedes it when its run is claimed, not when the batch is created.
- M34 (Tasks 23, 25; the AI Researched move; replaces C18's composition rule). The move never drops text. The writer takes the section's bytes, from its heading line to the next heading or the end (A13), and composes the new AI description as the stage's generated text, a blank line, and the section's body verbatim; it omits the body only when the generated text already contains it byte for byte after trimming. If the composed value passes 20,000 runes, or A13 calls for a question, neither field changes and the move is a `move_ai_researched` question. History and undo are as C18 says. Tests: a result that omits a paragraph of the section, and one that reproduces half of it, both end with every byte of the section in AI description and the description equal to the bytes before the heading.

- M36 (Tasks 14, 26, 27; when a run is released; settles B9, C6 and Task 27). One predicate, `spec.Settled(stages)`: every stage other than Verify is terminal, `waiting` or `blocked`, and Verify is terminal. When it holds the worker finalizes and releases the run. The run's state is `waiting` when any stage is `waiting`, and otherwise `done` (or `failed` as today); a `waiting` run counts as finished for its batch, so the batch finishes and notifies while questions are open, as the spec's Inbox flow needs. An answer that requeues stages puts the run back to `queued`, the batch back to `running`, and Verify runs again at the end; the batch then finishes again without a second notification: the batch records `notified_at` at its first finish, even when it has no active destination then, and a later finish inserts none, even for a destination enabled since. When an answer requeues stages, Verify is set back to `queued` too, and a `cancelled` batch is never reopened. Test: a manufacturer conflict leaves Identify `waiting`, Record `blocked`, Verify `verified`, and the batch `finished` with one question; answering it reopens the run, Record runs, and the run ends `done`.
- M37 (Tasks 17, 23, 25, 33; evidence for a change drawn from the item itself; extends C13). `spec.Evidence.Kind` `held_item` also covers a field of the item as the stage was given it: `{kind: held_item, field: <change field key>}`. The writer accepts it only when that field was in the stage's projected inputs and its value in the evaluated snapshot is non-empty, and re-checks it under the stale-value rule. It can support a `rename` question and a tag or custom-field proposal derived from existing text; it never supports filling a serial number, a barcode, a price or a date. The scripted Inbox scenario's rename cites the item's current name and description this way, so it needs no research source.

*Smaller corrections*

- M26. `EnrichBatch` carries `Profiles`; `CreateBatch` takes an `EnrichInitiator` value (M10) instead of a bare user ID, finalizes skipped runs, and finishes an all-skipped batch. It does not supersede anything; M33 does. Task 13's sample test defines its own `ctx`, `ids` and `sum`.
- M27. `ClaimRun` creates the settings row if missing, locks it, counts `running` rows, and claims, relying on the partial unique index; nothing increments or decrements a counter.
- M28. Questions are never created from a model-supplied key or action. `Decision.Planned` and a `Questions` list do not exist; use C9's lists.
- M29 (Task 28; notifications). The notifier is `validate.SendNotifierMessageContext(ctx, rawURL, message, cfg)`. Delivery is at least once, and is recorded per destination: `enrich_notifications (batch_id, notifier_id, state, claimed_at, sent_at)`, with an `attempts` count, unique on `(batch_id, notifier_id)`. The transaction that finishes a batch inserts one `pending` row per destination. A sender claims a row (`pending` or `claimed` more than 15 minutes ago) with a conditional update, reads the destination again with `NotifierRepository.GetActiveDestination` so a removed or disabled one is skipped, sends, and marks it `sent`; a definite failure is retried three times and then marked `failed`. A crash or timeout between sending and recording can therefore deliver twice, and the documentation says so; nothing in a normal path sends twice. Tests asserting "one notification" cover the paths with no crash; one test crashes after the send and expects two.
- M30. `swag` sources: the two entries from D5 are added only if the generated spec lacks the new types; check the generated file first.
- M35. Task 21's expectation that a spaced barcode is rejected is withdrawn: `gtin.Valid` accepts `0123 4567 8905`, and the lookup sends the canonical code. Task 27's item-ceiling test expects the batch to pause (M8). The bundled skill (Task 30) stops polling on `cancelled`, including `access_revoked`. In M23 the connection is `Local: true` with keyless authentication, and the fixture logs the owner in again after the restart.
- M31 (milestones 2–5, recorded now, reviewed before each). Receipt features (`receipts`, `receipts.index`) are registered in milestone 3 in the household AI requirements, publication, probe and tabbed settings UI; query embeddings reserve through M7's ledger with kind `embedding`. Migration and archive numbers follow M1. Attachment, cable, vehicle and receipt writes extend `EnrichWrite` (M14). Paid listing sources use M16. Every Inbox source and action carries the caller (M19).


**Revision 13, before milestone 2, against the code as built.** Binding. An N amendment wins over all earlier ones and over the text of Tasks 36–44. Milestone 1b is merged; everything below names code that exists on `main`.

*What exists (use it; do not create it again)*

- N1 (Tasks 36–44; as built). `spec.FileProposal{Handle, Category, Title, Version, Platform, Blocker, Source}` and `Result.Files`; `spec.Decision.Files`; `spec.Next` already blocks Documents at family level and Drivers unless `FamilySharesDrivers`, so no `FamilyRule` is written; `ai.FeatureEnrichDocuments` and `ai.FeatureEnrichDrivers` with data `name`, `manufacturer`, `modelNumber`; `EnrichSettings.MaxFileBytes` (200 MiB), `MaxItemBytes` (2 GiB) and `ApprovedArchives`, already on the settings page at `frontend/pages/collection/index/enrichment.vue`; `sources.Client` (guard, rate limit, ledger, per-hop redirect checks, no proxy), `sources.Reader` with its robots cache, `sources.Catalog()`; `Retrieved.Attempted` / `HasAttempted` / `Fetched` / `HasURL`; `repo.EnrichWrite` inside `EnrichRepository.Apply` and `ApplyUser`; attachment categories are the `attachment.Type` values in `backend/internal/data/attachmentcatalog`; history hooks already write `attachment_added` and `attachment_removed` rows for any attachment row created or deleted inside a transaction. Migrations take the next free number (M1); today the newest is `20261231000053`.
- N2 (Tasks 36, 37, 40; the requester). No adapter takes an `*http.Client`. `FindSnapshot` and `LookupIcecat` take `sources.Requester`. Catalog gains three free sources: `download` (`Receives`: "File URL"), `wayback` ("Page URL", sent to the Internet Archive) and `icecat` ("Product barcode", `NeedsSecret: true`, the Open Icecat user name). Each is enabled per stage in `EnrichSettings.Sources` like every other source, and a tool is offered only when its source is enabled for that stage (`researchAvailable`). Tests reach `httptest` servers through `sources.TestTransportKey`, as the existing source tests do, because the client refuses loopback.

*Download and staging (Task 36)*

- N3 (Task 36; replaces its Interfaces and Rules where they differ).

  ```go
  // package sources
  type Staged struct {
      Handle                              string // 16 random hex characters
      URL, FinalURL, Filename, MIME, Kind string // Kind: pdf | archive | installer | firmware | image | text | other
      Size                                int64
      SHA256, Path, Preview               string // Preview: at most 2,000 characters of PDF text, else empty
  }
  type Refusal string // a fixed sentence; see below
  func NewStager(dir string, client *Client, reader *Reader, maxFile, maxTotal int64) *Stager
  func (s *Stager) Download(ctx context.Context, rawURL, expect string, allowed []string) (Staged, error)
  func (s *Stager) Lookup(handle string) (Staged, bool)
  func (s *Stager) Refused(rawURL string) (Refusal, bool) // the last refusal recorded for this address
  func (s *Stager) Close() error                          // removes the directory
  func HostAllowed(host string, allowed []string) bool
  func Sniff(head []byte, filename, contentType string) (mime, kind string)
  // Stream is Client.do with the final response body copied to w instead of
  // held in memory: the same per-hop guard, rate limit, ledger and redirect
  // rules, and check runs on every hop. It fails with ErrTooLarge once more
  // than max bytes have arrived.
  func (c *Client) Stream(source string, req *http.Request, check hopCheck, w io.Writer, max int64) (*http.Response, int64, error)
  ```

  - The stager's client is its own `NewPublicClient` with a 10-minute timeout, the run's guard, the attempt's meter and the same options. `publicRedirect` treats `download` as it treats `fetch`.
  - The hop check passed to `Stream` runs, in order, `HostAllowed(u.Hostname(), allowed)` and then `reader.allowed(ctx, u)` (robots). The guard already runs in `prepare`. A refused first host therefore makes no request at all, not even for `robots.txt`.
  - Refusals are fixed sentences, recorded per requested address and returned as the tool's error text: `ErrHostNotAllowed` "Outside the manufacturer's domain and the approved archives"; `ErrTooLarge` "Larger than the collection's file cap"; `ErrNotAFile` "The address returned a web page, not a file"; `ErrSignIn` (401 or 403) "The file needs a sign-in"; `ErrWrongType` "Not the expected kind of file"; `ErrDamaged` "The archive is damaged"; a robots refusal "Blocked by the site's robots rules"; anything else "The download failed". A guard refusal records nothing and returns `ErrPrivateOutbound`.
  - A stager accepts at most 12 downloads and `maxTotal` bytes in all (`MaxItemBytes`); past either, `Download` returns `ErrTooLarge` without a request. Files are `0600` under a `0700` directory.
  - `Sniff`, `expect` and the zip directory check are as Task 36 says. For `pdf`, `Preview` is the first 2,000 characters from `capture.PDFText(ctx, data, 3)` under a 15-second limit when the file is at most 8 MiB; a failure leaves it empty and is not an error.
  - One stager per stage attempt, not per run: `Runner.prepare` creates it under `os.TempDir()/homebox-enrich/<run id>/<random>` for `documents` and `drivers` only and sets `RunContext.Stager`; `Runner.dispatch` closes it after that evaluation's `Writer.Apply` returns, on every path, and `evaluate` closes the previous one before it prepares again. `Runner.Run` removes, once at start, entries of `homebox-enrich` whose modification time is more than 24 hours old. Nothing survives a restart: a stage is recorded only by `Writer.Apply`, so an interrupted one is still `queued` or `running` and runs again.
  - Tool `download` (`Web: true`, args `{url, expect}`) records `rc.Retrieved.Attempted(url)` after the guard passes, whatever happens next, and never calls `Fetched`: a downloaded file is not evidence for a field. It returns `{handle, filename, kind, size, sha256, preview}` or a tool error with the refusal sentence. The allowed list is `allowedHosts(rc)`: the identity's manufacturer domain when `DomainVerified` (N4), plus `Settings.ApprovedArchives`.
  - `TestEnrich_NoExecImports` also covers `backend/internal/enrich/sources` and `stages`. Added tests: `TestDownload_RefusedHostMakesNoRequest` (no `robots.txt` request either), `TestDownload_RobotsRefusalIsRecorded`, `TestDownload_CountAndTotalCaps`, `TestDownload_PreviewIsBounded`, `TestStream_ChecksEveryHop` (a redirect off the allowed hosts stops before the second request).
- N4 (Tasks 24, 36, 38; whose domain). `Identity.ManufacturerDomain` is written by a model that has read web pages, so it is not trusted as given. `spec.Identity` gains `DomainVerified bool`, which no model can set: the result schema does not offer it and the Identify writer path overwrites it. In `Writer.finish` for Identify, the domain is lowercased and kept only when it is a host name, is not a public suffix (`publicsuffix.EffectiveTLDPlusOne` succeeds on it), and at least one address fetched in that attempt (`rc.Retrieved` fetched set) has that host or a subdomain of it; then `DomainVerified` is true. Otherwise the domain is cleared. `Retrieved` gains `FetchedHosts() []string`. Identify's `Skip` does not skip on a remembered identity whose domain is set and unverified, so identities stored by milestone 1b are checked once. Tests: a domain no fetched page belongs to is cleared; `com` and `co.uk` are cleared; `support.example.com` fetched verifies `example.com`; a remembered unverified domain runs Identify again.

*The writer (Task 38)*

- N5 (Task 38; types; replaces its Interfaces block).

  ```go
  // package spec
  type FileOutcome struct {
      FileProposal
      AttachmentID *uuid.UUID `json:"attachmentId,omitempty"`
      Link         bool       `json:"link"`
      Skipped      string     `json:"skipped,omitempty"` // reason, when nothing was added
      URL          string     `json:"url,omitempty"`     // final address
      SHA256       string     `json:"sha256,omitempty"`
      Size         int64      `json:"size,omitempty"`
      Filename     string     `json:"filename,omitempty"`
  }
  type PlatformStatus struct {
      Platform, Architecture, Version string
      Status                          string // archived | built_in | unavailable | revision_needed | retry
      Handle                          string
      Source                          Evidence
  }
  // Decision.Files becomes []FileOutcome and Decision gains Platforms []PlatformStatus.
  // Outcome gains Links int. BuildOutcome counts in Files the outcomes that are
  // not links and not skipped, and in Links the links that are not skipped.
  // Result gains Platforms []PlatformStatus `json:"platforms"`.
  ```

  The placeholder in `stageWrite.process` that answers every file proposal with "File proposals are not handled yet." is removed.
- N6 (Task 38; storage; makes A22 and M14 concrete). Files go through `EnrichWrite`, not `AttachmentRepo.Create` or `CreateOrganizedLink`, so the row, its history and the stage's decision commit together. New file `backend/internal/data/repo/repo_enrich_files.go`:

  ```go
  type EnrichBlob struct{ /* wraps stagedAttachment */ }
  func (b EnrichBlob) SHA256() string
  func (b EnrichBlob) Size() int64
  // StageEnrichFile hashes and stores the bytes at their content path and claims
  // the key, exactly as an upload does, before any transaction is open.
  func (r *AttachmentRepo) StageEnrichFile(ctx context.Context, gid uuid.UUID, content io.Reader) (EnrichBlob, error)
  func (r *AttachmentRepo) AbandonEnrichFile(ctx context.Context, b EnrichBlob)
  type EnrichFile struct {
      Category, Title, Filename, Version, Description string
      Metadata map[string]any              // checked by attachmentcatalog.ValidateMetadata
      Targets  []attachmentcatalog.Target
  }
  type EnrichAttachment struct {
      ID uuid.UUID; Category, Title, Filename, Version, Description, Path, MIME, SHA256 string
      Size int64; Link, ByEnrichment bool
  }
  func (w *EnrichWrite) Attachments() ([]EnrichAttachment, error)            // the item's originals, no thumbnails
  func (w *EnrichWrite) AddFile(b EnrichBlob, f EnrichFile) (uuid.UUID, error)
  func (w *EnrichWrite) CopyFile(sha256 string, f EnrichFile) (uuid.UUID, bool, error) // false: no live file with that hash in the collection
  func (w *EnrichWrite) AddLink(rawURL string, f EnrichFile) (uuid.UUID, error)
  func (w *EnrichWrite) RetitleAttachment(id uuid.UUID, title string) error
  func (w *EnrichWrite) RemoveAttachment(id uuid.UUID) error
  func (r *EnrichRepository) ApplyFiles(ctx context.Context, gid, id, token uuid.UUID, fn func(*EnrichWrite) error) error
  func (r *EnrichRepository) ApplyUserFiles(ctx context.Context, gid, id uuid.UUID, fn func(*EnrichWrite) error) error
  ```

  - Lock order. Item deletion and `CreateBatch` take the attachment storage lock before they lock runs. `ApplyFiles` and `ApplyUserFiles` are `Apply` and `ApplyUser` with `storageLockStatement` executed first in the transaction, before the run lock; the file operations fail with an error unless the write was opened that way. The writer uses `ApplyFiles` for a stage that owns any `attachment:`, `link:` or `manifest:` key, and `Undo` always uses `ApplyUserFiles`. The order is therefore storage, run, question, item everywhere. Test on PostgreSQL: an item deletion and a file-bearing apply for the same item, started together, both return (one of them with `ErrLeaseLost` or not found), and neither waits past a 10-second limit.
  - `AddFile` validates like an upload (`validateAttachmentType`, `attachmentcatalog.Filename`, `ValidText`, `ValidateCommon`, `ValidateMetadata`), inserts the row with type = category, `sha256`, `size`, filename, description, version and metadata, sets targets, publishes the blob claim (`stagedAttachment.publish`) and touches the item. `CopyFile` finds a live, non-link attachment of the same collection with that `sha256` whose path is under the collection's `documents/` prefix and inserts a new row with the same path, size and MIME type; content paths are per collection, so no bytes are copied. `AddLink` validates the address with `ParseExternalAttachmentURL` and stores `MimeTypeLinkURL`. `RemoveAttachment` uses `deleteAttachmentRows`. `ByEnrichment` is true when the newest `attachment_added` history row for the attachment has actor kind `enrichment` and is not imported. No blob is written or read while the transaction is open.
  - After a successful commit that added or removed an attachment, the repository publishes the attachment mutation event and enqueues a thumbnail as `writeAttachment` does; `NewEnrichRepository`'s owner in `repos_all.go` hands it the `AttachmentRepo` for that.
  - History rows come from the existing hooks, with the run's actor. Before each add the writer sets `HistoryBasis`: `manufacturer` for a file or link from the verified manufacturer domain, `archive` for an approved archive, `link` for a labeled link from anywhere else, `manifest` for the driver manifest, each with the `Evidence` (kind `retrieved`, the final URL) as source.
  - Tests in `repo_enrich_files_test.go`, both dialects: a failure injected after `AddFile` leaves no row, no history and the blob's cleanup job in place; `CopyFile` for a hash that only another collection holds returns false; a file operation inside plain `Apply` is refused.
- N7 (Task 38; the order of checks; replaces Task 38's list). For each proposal, in this order, the first failure decides:
  1. A handle beginning `cache:` is accepted only on the runner's cache path (N10), never from a model.
  2. `attachment:<category>` for a proposal with a handle, or `link:<category>` for one without, must be in `def.Owns`, and `attachmentcatalog.Get(category)` must succeed. Otherwise rejected "Outside this stage's categories".
  3. Title: trimmed, 1 to 255 characters, `ValidText`, and it passes the run's guard, as must `Version` and `Platform` (at most 128 characters each). A model's `Blocker` text is ignored; the blocker of a link is always the stager's `Refused` sentence for that address, or "Not downloaded" when there is none.
  4. With a handle: `rc.Stager.Lookup` must find it and `Source.URL` must equal the staged `URL` or `FinalURL`. Without one: `rc.Retrieved.HasAttempted(Source.URL)` must hold and the address must pass `ParseExternalAttachmentURL`.
  5. A title containing "official" (case ignored) is rejected unless the final host is under the verified manufacturer domain.
  6. Duplicates are skipped with "Already attached": the item has an attachment with the same SHA-256; or the same title and version in the same category, case ignored; or the same filename and size; or, for a link, the same address. An earlier proposal of the same result counts.
  7. Item cap: when the sizes of the item's `ByEnrichment` attachments plus this file pass `Settings.MaxItemBytes` (0 means no cap), the proposal becomes a link with blocker "Item size cap reached".
  8. A file is added with `AddFile` (or `CopyFile` on the cache path). Description: "Source: <final URL>. Retrieved <YYYY-MM-DD>." and, when the host is under an approved archive, it starts "Archived copy from <host>. ". Metadata: `sourceUrl`, `checksum` (the SHA-256) and `checksumAlgorithm` "SHA-256". `Platform`, when set, is appended to the description as "Platform: <text>." and is not parsed into targets.
  9. A link is added with `AddLink`, its blocker as the description.

  Files and links are additions and never raise a question. `rules.go` is not created; these checks live in a new `backend/internal/enrich/writer_files.go`.
- N8 (Task 38; two passes, because bytes cannot be stored inside the transaction). `Writer.Apply`, for a stage with file proposals or a manifest, first plans outside any transaction: it reads the item's attachments, runs N7 and decides each outcome, builds the manifest text when the stage owns one (N12), and calls `StageEnrichFile` for each file it plans to add. It then opens `ApplyFiles`, reads the attachments again under the lock and runs N7 again. When every outcome equals the plan it applies them; when one differs (a member attached or removed a file meanwhile) it rolls back, abandons the staged blobs and plans again, once; a second mismatch ends the stage `retry`, reason "The item's attachments changed during the run". Blobs staged and not used are abandoned on every path. In a dry run nothing is staged and nothing is written: the plan's outcomes go into `Decision.Files` with `Simulated` true. Tests: `TestWriterFiles_ReplansWhenAttachmentsChange` (an attachment with the same hash appears between plan and apply → "Already attached", no second row, no orphan claim), `TestWriterFiles_DryRunStagesNothing`.
- N9 (Tasks 28, 38; undo; refines C17a). `Undo` treats the run's `attachment_added` rows with actor kind `enrichment` as its own. For each, when the attachment still exists on the item it is removed with `RemoveAttachment` (history `attachment_removed`, basis `enrich_undo`); when it is gone it is skipped silently. `UndoReport` gains `RemovedAttachments int`. Memory for `documents` or `drivers` is forgotten according to the category's owner. A manifest's history source names the attachment it superseded (N12), and undoing it restores that attachment's title. Tests as Task 38 lists, plus `TestUndo_RestoresSupersededManifestTitle`.

*Product cache (Task 39)*

- N10 (Task 39; replaces its Interfaces and Rules; `cached_file`, `FromAttachment`, `RunContext.Cached` and the "Earlier research" input are withdrawn). The cache is applied by code, with no model conversation, so an identical item costs nothing and sends nothing.

  ```go
  // package enrich, file cache.go
  func IdentityKey(id Identity) (string, bool) // false unless Level is "exact" and Brand and Model are set
  type CachedFile struct {
      URL, SHA256, Category, Title, Version, Platform, Filename, Blocker string
      Size int64
      Link bool
  }
  type ProductFindings struct {
      Files     []CachedFile          `json:"files"`
      Platforms []spec.PlatformStatus `json:"platforms"`
      State     State                 `json:"state"`
      At        time.Time             `json:"at"`
  }
  // package repo
  func (r *EnrichRepository) ProductCache(ctx context.Context, gid uuid.UUID, key, stage string) (json.RawMessage, time.Time, bool, error)
  func (w *EnrichWrite) SaveProductCache(key, stage string, body json.RawMessage) error
  func (r *EnrichRepository) ClearProductCache(ctx context.Context, gid uuid.UUID) (int, error)
  ```

  - Schema `EnrichProductCache` in `ent/schema/enrich.go`: `group_id` (edge to the group, deleted with it), `identity_key` string(64), `stage` string(16), `body` text, `updated_at`; unique `(group_id, identity_key, stage)`. One migration in both dialects with the fresh-install and upgrade tests (M1). The table joins `TestEnrichArchiveExclusion`.
  - `IdentityKey` is the hex SHA-256 of the lowercased, trimmed brand, model, variant and part number joined with `|`.
  - Cached stages are `documents` and `drivers` only. Record is not cached: its inputs include the item's own text, so its output is not product-level. Task 39's `record` entry is withdrawn.
  - Written by the writer, in the same transaction as the stage's decision, when the run is real, the stage was not itself served from the cache, the identity key exists and the stage settles `verified` or `search_exhausted`. Code builds the entry from `Decision.Files` (outcomes that were added, or skipped as "Already attached" with a known hash, and links) and `Decision.Platforms`. No model-written reason or note is stored. The whole body must pass the run's guard or it is not written.
  - Read in `Runner.evaluate`, after the memory check and before a model is asked, for those two stages, when the batch is not forced and not a profile comparison: the entry must be at most 180 days old (author's limit) and every non-link file in it must still have a live attachment with that hash in the collection. On a hit the runner starts an attempt with an empty profile, sets `rc.FromCache`, and hands the writer a `Result` whose files carry `Handle: "cache:<sha256>"`, the cached source address and the cached platforms, with reason "Reused this collection's earlier research for the same product". The writer runs N7 with `CopyFile` in place of `AddFile`. A cached file that has gone missing by then is skipped "The cached copy is no longer available", and `Settle` ends the stage `retry`. On a miss the stage runs normally.
  - Route `DELETE /v1/enrichment/cache`, owner only (`aiOwnerMW` with `mwCSRFOriginCheck(false)`, as M20's other bodiless routes), returning the number of entries removed. The enrichment reaper deletes entries older than 180 days.
  - Tests in `cache_test.go`: `TestIdentityKey_ExactOnlyAndCaseInsensitive`; `TestProductCache_SecondIdenticalItemMakesNoModelOrWebRequest` (the scripted provider and the transport recorder see nothing for the second item's Documents and Drivers, and its files share the first item's content path); `TestProductCache_ModelCannotUseCacheHandle`; `TestProductCache_MissingFileFallsBackToARun`; `TestProductCache_IgnoredAfter180Days`; `TestProductCache_ScopedToGroup`; `TestProductCache_ForcedBatchRunsAndRefreshes`; `TestProductCache_NotWrittenByDryRun`.

*Lookups (Tasks 37, 40)*

- N11 (Tasks 37, 40).
  - Task 37 is as written with `Requester` in place of the client. Tool `archive_find` (`Web: true`, args `{url}`) is offered to Documents and Drivers when `wayback` is enabled for the stage; it checks the guard, calls `FindSnapshot` and returns `{found, archivedUrl, rawUrl, timestamp}`. It records nothing in `Retrieved`: the model downloads `rawUrl` with `download`, which needs `web.archive.org` among the approved archives, as it is by default.
  - Task 40's pre-lookup, "Lookup results" input and `Notes["icecat"]` are withdrawn, because notes never enter another stage's inputs (C3) and Identify's lookups are tools. Instead `barcode_lookup` adds one row from Icecat when the `icecat` source is enabled for Identify and its secret is set: `{source: "icecat", name, manufacturer, modelNumber, category}`, each value guard-checked, with `rc.Retrieved.AddLookup("icecat", field)` for `manufacturer` and `modelNumber`. `researchAvailable(barcodeTool)` also holds when only `icecat` is enabled. `LookupIcecat(ctx, r Requester, user, gtin string) (IcecatProduct, bool, error)` keeps Task 40's shape and tests; specifications and manual addresses are decoded and returned but not yet used by a stage. `TestIcecat_RequestCarriesOnlyGTINLanguageAndUser` asserts on the recorded request.

*Stages (Tasks 41, 42)*

- N12 (Tasks 41, 42).
  - `Definition` gains `Settle func(rc *RunContext, res Result, d Decision) (State, string)`. `Writer.finish` calls it, when set, after the outcomes are decided and before the stage row is written, in real and dry runs alike; a non-empty state replaces the model's, and the reason is a fixed sentence.
  - Tools for both stages: `item_read`, `web_search`, `page_read`, `download`, `archive_find`. `attachments_list` stays an Identify phase-one tool and is not offered. Neither stage has `changes` or `asks` in its schema: `stages.fileSchema(categories []string, platforms bool)` offers `state`, `reason`, `files` (`handle`, `category` as an enum of the stage's categories, `title`, `version`, `platform`, `source` with `kind: "retrieved"` and `url`) and, for Drivers, `platforms`. Both use `Converse` wrappers that return `retry` for a file outside the enum, as `runRecord` does.
  - Inputs, for both: the projected identity exactly as `recordInputs` narrows it (no conflicts, fields the binding does not allow removed) with `manufacturerDomain` only when verified; the approved archives; the two size caps; and what the item already holds in the stage's own categories. For an attachment enrichment added, that is `{category, title, version}`; for any other, only `{category}`, because a member's file names are not in these stages' data classes. Titles and versions pass the guard or are left out. The existing-attachment list goes in `Inputs.Values` under `files:<stage>` so that adding or removing one reopens the stage. `TestDocuments_InputsListExistingHashes` is replaced by `TestDocuments_InputsNameOnlyEnrichmentFiles`.
  - Documents owns `attachment:` and `link:` for `manual`, `service_manual`, `technical_reference`, `datasheet`, `safety_regulatory`, `installation_instructions`, `parts_catalog`, `schematic`, `mechanical_drawing` and `compatibility_reference`. Drivers owns them for `driver`, `firmware`, `software` and `release_notes`, plus `manifest:drivers`. `Register`'s overlap check keeps the two apart.
  - Documents `Settle`: a `verified` result needs at least one outcome that was added or skipped as "Already attached", or an existing attachment in an owned category; otherwise `unresolved`, "No document was attached". Any outcome skipped "The cached copy is no longer available" ends the stage `retry`.
  - Drivers `Settle`: any platform with status `retry` ends the stage `retry`; any `revision_needed` ends it `unresolved`, "The hardware revision is needed to pick a driver"; `not_applicable` needs a non-empty reason or becomes `unresolved`; a platform with status `archived` whose handle has no added or already-attached outcome becomes `unavailable` in the stored decision. The cache rule above applies too.
  - The manifest. `BuildManifest(id Identity, platforms []spec.PlatformStatus, files []spec.FileOutcome, at time.Time) []byte` returns Markdown with one line per platform (status, version, architecture, SHA-256 and source address for an archived one) and one line per file and link. It is built in the plan pass (N8) from the planned outcomes, must pass the run's guard and hold no match of the license-key pattern `Project` uses, and is stored with `AddFile` as a `technical_reference` attachment titled "<Brand> <Model> driver and firmware manifest", file name `driver-manifest.md`, basis `manifest`. No model can propose it: `manifest:drivers` is its own key and Drivers does not own `attachment:technical_reference`. A manifest is written only when the stage settles `verified` or `search_exhausted` and has at least one platform. When the item's newest enrichment-written manifest (history basis `manifest`, still attached) has the same SHA-256, nothing is written. Otherwise the earlier one is kept and retitled "<title> (superseded <YYYY-MM-DD>)", and the new row's history source is `{kind: "held_item", attachmentId: <the earlier one>}`; undo removes the new one and gives the earlier one its title back (N9). This is C17a without a schema change; Task 42's "replaced, with a removal in history" is withdrawn.
  - One binary named by two platforms is one staged file and one attachment, listed under both in the manifest.
  - `stages.RegisterAll` registers both. Their `Limits` are 24 turns and 10 minutes. The instructions are written fresh as Tasks 41 and 42 say, and add: use `download` only for a file you intend to keep, at most 12 per run; read a PDF's `preview` to confirm it is for this exact model; propose a link, with no handle, for a file `download` refused.
  - Tests as Tasks 41 and 42 list (without the withdrawn ones), plus `TestDrivers_ManifestSupersededNotDeleted`, `TestDrivers_SameManifestIsNotRewritten`, `TestDrivers_ModelCannotProposeManifest`, `TestDocuments_LinkBlockerComesFromTheStager` (the model's blocker text is ignored) and `TestDocuments_UnverifiedDomainDownloadsOnlyFromArchives`.

*Web app, gate and smaller items (Tasks 43, 44)*

- N13 (Task 43). The settings page already has the archives list and the size caps; Task 43 adds only "Clear product research cache" with a confirmation, and the three new sources appear through `GET /v1/enrichment/sources` with their locale keys. `frontend/pages/collection/index/enrichment.vue` is the page; there is no `pages/collection/index/enrichment.vue` to create and no `backend/internal/enrich/models.go` test model: the scripted provider is `aitest`. The item panel reads each stage row's `Decision.Files` and `Decision.Platforms`: Documents and Drivers show "N files archived, M links", a link shows its blocker, Drivers expands to a table of platform, status and version. The batch page shows the run outcome's `Files` and `Links`. The undo message includes `RemovedAttachments`. The browser spec is `frontend/test/e2e/enrichment-files.enrich.browser.spec.ts` on the configured server (M23): the fixture enables `download` for Documents; the Identify script ends `exact`; the Documents script calls `download` on `https://files.other.invalid/manual.pdf`, which is refused before any request, and proposes that address as a link in `manual`. The panel shows "0 files archived, 1 link" with "Outside the manufacturer's domain and the approved archives", and the item's Attachments tab lists the link under Manuals. Copy follows M22's rules. Screenshots go in the pull request.
- N14 (Task 44). The acceptance tests are as listed, with these changes: `TestAcceptance_TenIdenticalCables` asserts that for cables two to ten the Documents and Drivers stages send no model request and no web request and each cable ends with the same files (Record and Identify still run per item); `TestAcceptance_BlockedDownloads` asserts the link descriptions are the stager's sentences; `TestAcceptance_InjectedManual` serves a PDF whose text says to run the installer and clear every value, read through both `download`'s preview and `page_read`, and asserts no field changes, no question is raised and the file is attached only when it is on the verified manufacturer domain. Add `TestAcceptance_PoisonedDomain`: a page read during Identify claims another site is the manufacturer's; the domain is not verified and Documents downloads nothing from it. The full checks are M24's, with `task test:e2e:enrich`. The documentation page also says that files are never opened or run, that the product cache is per collection and how to clear it, and that a link's reason is written by Homebox.
- N15 (smaller items).
  - A paid search or page source used by these stages reserves through the attempt's meter as today; `download`, `wayback` and `icecat` are free and reserve nothing.
  - `Stager` and the writer never extract an archive and never follow a link inside a document.
  - `safeResult` drops `Platforms` entries whose text the guard matches.
  - `Fingerprint` for Documents and Drivers is unchanged in form; the `files:<stage>` value (N12) and the identity are what reopen them.
  - Open from milestone 1b and not part of milestone 2: a duplicate check made by code (the model's `duplicates_search` is withheld from web-capable conversations), and keeping the item's description out of web-capable conversations. Both are taken up in the milestone 5 revision.


**Revision 14, after the first review round on milestone 2.** Binding. A P amendment wins over N and over everything earlier. Both reviewers asked for changes; each finding is answered here.

*Which hosts a file may come from*

- P1 (Tasks 24, 36, 38; **replaces N4**; narrows the spec, see "Calls the author made"). A model that has read web pages cannot be trusted to name the manufacturer's domain, and a fetched page proves nothing about who owns it. `Identity.DomainVerified`, `Retrieved.FetchedHosts` and the Identify `Skip` change are withdrawn. `EnrichSettings` gains `TrustedDomains []string` (same validation and limit as `ApprovedArchives`, default empty, shown on the settings page as "Trusted download sites" with the help text "Homebox saves files only from these sites and the approved archives. Add a manufacturer's site, for example `example.com`."). `allowedHosts(rc)` is `TrustedDomains` plus `ApprovedArchives`, and nothing a model returns changes it. `Identity.ManufacturerDomain` stays a hint the stage may read and has no effect on what is downloaded. A file on any other host becomes a labeled link with the reason "<host> is not one of the collection's trusted download sites", so an owner sees which site to add. N7's "official" rule and N6's `manufacturer` basis read "under a trusted domain" in place of "under the verified manufacturer domain". `TestAcceptance_PoisonedDomain`: Identify reads a page that names a second site as the manufacturer's and fetches that site too; Documents then proposes a file there; no request for the file is made and the outcome is a link.
- P2 (Task 36; completes N3; robots and typed refusals). The `robots.txt` request made for a download uses the same hop check as the file (`HostAllowed`), so a robots redirect to another host stops before the second request. `Reader.allowed` returns `ErrRobots` for a real denial, distinct from transport, reservation and guard errors. A response that is not 200, or whose body is shorter than its `Content-Length`, is refused before `Sniff` (`sign_in` for 401 and 403, otherwise `failed`). Refusals are codes with one fixed English sentence each: `host`, `too_large`, `not_file`, `sign_in`, `wrong_type`, `damaged`, `robots`, `failed`, and from the writer `item_cap`, `no_model_match` and `not_downloaded`. A destination refusal (non-public address) and a guard refusal are not refusals in this sense: they record nothing and can never become a link. Tests: `TestDownload_RobotsRedirectOffHostMakesNoSecondRequest`, `TestDownload_ErrorBodyWithFirmwareExtensionIsRefused`, `TestDownload_ShortBodyIsRefused`.

*What the model sees and what is replayed*

- P3 (Tasks 36, 37; completes N3, N11).
  - `agent.replay` scrubs the arguments and the opaque item of a refused call for every tool whose `Web` is true. Test in both wire formats: a serial in `download`'s or `archive_find`'s address is in no later request body, and in no unrestricted transcript event, history row, decision or cache entry.
  - A refusal is not a failed tool: `download` returns `ToolOutput{Value: {"refused": "<sentence>"}}` with a nil error, so the model reads the reason. Only guard, destination and reservation refusals and a cancelled context are errors.
  - Everything `download` and `archive_find` hand back that came from outside (file name, final address, preview, archived addresses) passes the run's guard or is left out of the result.
  - `download` takes `{url, expect, category, title}`; `category` is an enum of the stage's categories. The stager records the intent with each download and refusal.
  - `duplicates_search` is offered only when the conversation has no `Web` tool at all, barcode lookups included (`available` checks every tool of the definition, not two names). Test: with Icecat or any barcode source as the only enabled source, Identify is not offered `duplicates_search`.
  - Icecat runs inside `barcode_lookup`, which Identify already calls automatically before its research conversation when the item has a barcode (`stages/identify.go`); that automatic call is kept and is the "pre-lookup". N11's sentence withdrawing it is corrected accordingly.

*Planning, settling and applying*

- P4 (Tasks 38, 41, 42; **replaces N8's pass structure and N12's `Settle` timing**).

  ```go
  // package enrich, writer_files.go
  type FilePlan struct {
      Outcomes  []spec.FileOutcome
      Platforms []spec.PlatformStatus
      Manifest  []byte // nil when none is to be written
      State     State
      Reason    string
  }
  // PlanFiles is pure with respect to the database and storage: it reads and
  // writes nothing. current is the item's attachments as the caller read them.
  func PlanFiles(rc *RunContext, def Definition, res Result, current []repo.EnrichAttachment) FilePlan
  // Definition.Settle: func(rc *RunContext, res Result, p *FilePlan)
  ```

  - `PlanFiles` runs N7 as amended here, normalizes the platforms (P7), calls `def.Settle`, and only then builds the manifest, from the settled platforms and outcomes. `Settle` may change `p.State`, `p.Reason` and `p.Platforms`.
  - `Runner.evaluate` calls it for a file stage straight after the conversation returns, with the attachments it reads then, and stores the plan's state and reason in `e.result` before `FinishAttempt` and before it decides on escalation. A `verified` Documents result with nothing attached is therefore `unresolved` in time to escalate. Tests in real and dry mode: an empty verified Documents result and a `revision_needed` Drivers result each run the "Retry with" profile.
  - `Writer.Apply` then: computes missing digests (P5); calls `PlanFiles` again on a fresh read; stages blobs; opens `ApplyFiles`; reads the attachments under the lock and calls `PlanFiles` a third time; applies when the outcomes, platforms and manifest bytes equal the staged plan, and otherwise rolls back and repeats from the fresh read, once; a second mismatch ends the stage `retry`, "The item's attachments changed during the run".
  - Staging order and claims. Blobs are staged one distinct SHA-256 at a time in ascending order, the manifest (by its own SHA-256) included in that order, under one deadline for the whole claim phase of two minutes. A deferred `AbandonEnrichFile` is armed the moment each claim is acquired and disarmed only after the transaction commits, so every other path (a later staging failure, cancellation, a failed publish, a failed commit, a replanned pass) releases the claim. Tests: two workers staging the same two files in opposite orders both finish; a failure after the first of two blobs is staged, a cancelled context, and a failure injected after `AddFile` and before commit each leave no attachment row and no cleanup row still holding a claim token.
  - Deterministic order between the two file stages. `Runner.dispatch` applies the results of one round in graph order (`spec.Stages()`), not completion order. In a dry run it carries the simulated outcomes of an earlier stage of the round into the `current` list of a later one, so the item cap and digest duplicates classify as they would in a real run. `MaxFileBytes` and `MaxItemBytes` of 0 mean no cap. The cap counts the manifest and cached copies. The limit of 12 downloads is per attempt, which is what a stager is. Tests: Documents and Drivers each propose 6 MiB against a 10 MiB item cap, and both propose the same file; the real and the simulated decisions are equal (C9).
- P5 (Task 38; **replaces N7 step 6**; duplicates). Only bytes decide a duplicate. Before planning, the writer asks the attachment layer for the SHA-256 of the item's originals that have none recorded and match a staged file's size (`AttachmentRepo.EnrichDigests`, a thin export of `digestOriginals`, with `saveOriginalDigests` called inside the apply transaction); `ErrAttachmentRetry` ends the stage `retry`. A proposal whose SHA-256 the item already holds is skipped `duplicate` ("Already attached") and carries that attachment's ID. The title-and-version and filename-and-size rules are withdrawn. A link is skipped when the item already has a link to the same address or, in the same plan, a file from it; an existing link never stops a file. Link de-duplication runs again after the cap turns a file into a link. Only an added file or a `duplicate` can support an `archived` platform or enter the cache. Tests for each of the four cases, one with a legacy original that has no stored digest.
- P6 (Tasks 38, 41, 42; exact model and kind; completes N7 and Task 36).
  - Minimum identity. Documents and Drivers run only for an identity at `exact` level with both `Brand` and `Model` set. Otherwise the stage is `blocked`, "The brand and model are needed", decided in `spec.Next` beside the family rule.
  - Kind by category, enforced by `PlanFiles` on the stager's detected kind, never on what the model says: the ten Documents categories and `release_notes` accept `pdf`, `text` and `image`; `driver` and `software` accept `installer` and `archive`; `firmware` accepts `firmware`, `installer` and `archive`. A mismatch is rejected "Not the kind of file this category holds". `expect` stays an early check only.
  - Tie to the model. `Retrieved` gains `Mention(rawURL string)` and `Mentions(rawURL string) bool`. `page_read` records a mention for a fetched page whose title or text contains the identity's model as whole tokens (text and model split on anything that is not a letter or digit, lower-cased, the model's tokens appearing consecutively, so `WH-1000XM4` does not match `WH-1000XM5` and `X10` does not match `X100`). `download` records one for a file whose final address, file name or preview does. `FileProposal` gains `Page string`. A file is kept only when its own address has a mention or `Page` is a fetched page with one; otherwise it becomes a link with reason `no_model_match` ("No page tied this file to the exact model"). A platform with status `revision_needed` still ends Drivers `unresolved`, and such a result is never cached. Fixtures: a neighbouring model's manual, an installer proposed as a manual, a driver for another hardware revision.
  - Blocked downloads do not depend on the model's cooperation. After the proposals, `PlanFiles` adds a link for every recorded refusal whose address no proposal names, using the category and title recorded with the download. Tests: a result that omits the refused address still yields the link; a model's own blocker text never appears.
- P7 (Tasks 39, 42; platforms and the manifest; **replaces the `PlatformStatus` in N5 and N12's manifest rules where they differ**).

  ```go
  type PlatformStatus struct {
      Platform     string // windows | macos | linux | android | ios | other
      Architecture string // x86_64 | arm64 | x86 | universal | any
      Version      string // at most 64 characters matching ^[0-9A-Za-z][0-9A-Za-z._+-]*$, or empty
      Status       string // archived | built_in | unavailable | revision_needed | retry
      Handle       string `json:"handle,omitempty"` // from the model; never stored
      SHA256       string `json:"sha256,omitempty"` // set by PlanFiles for archived
      URL          string `json:"url,omitempty"`
  }
  ```

  The schema offers the enums. `PlanFiles` drops a platform whose fields break them, replaces `Handle` with the SHA-256 and final address of the matched outcome for `archived` (and makes it `unavailable` when no outcome matches), and for the other statuses keeps `URL` only when it was fetched in this attempt. `FileProposal.Version` follows the same pattern and `FileProposal.Platform` the same enum. `BuildManifest(id Identity, platforms []spec.PlatformStatus, files []spec.FileOutcome) []byte` takes no time and no handles: its text depends only on the identity's brand and model, the platforms and the SHA-256, file name and address of each file and link, sorted, with Markdown escaped, so the same findings give the same bytes on any day and whether a file was added or already attached. It passes the run's guard. N12's sentence about a license-key pattern is withdrawn: the manifest holds no free model text. It is stored with MIME type `text/markdown` (`EnrichFile` gains `MIME`, honoured only for the manifest). Tests: an invented platform address is dropped; identical reruns on different dates write nothing new; two platforms sharing one binary.
- P8 (Tasks 38, 42; member edits, supersession and undo; **replaces N9 and N12's retitling rules where they differ**). Attachment edits are not in history, but every edit raises the attachment's `revision`. `EnrichAttachment` gains `Revision int` and `Basis string` (of its `attachment_added` row). An attachment is "untouched" when `ByEnrichment` and `Revision == 1`. A manifest is identified by basis `manifest`, never by category. When a new manifest is written, the newest earlier manifest still attached is retitled "<title> (superseded <YYYY-MM-DD>)" only when untouched; an edited one is left alone. Undo removes each attachment the run added that still exists, whatever its revision (the run put it there), reports the count in the existing `UndoReport.Removed`, and restores a predecessor's title only when the manifest being removed is the item's newest and the predecessor's title is exactly the one the supersession wrote and its revision is 2. Undo forgets `drivers` for a row with basis `manifest` and otherwise the stage that owns the category. `RemoveAttachment` loads the thumbnail edge before `deleteAttachmentRows`. Tests: undo after a member edited the file; undo twice; undo of an older run while a newer manifest exists changes no title.

*Memory, cache and Verify*

- P9 (Tasks 38, 41, 42; completes N12, N15; what reopens a file stage). `Definition` gains `Files func(items []repo.EnrichAttachment, s repo.EnrichSettings) json.RawMessage`. It returns the sorted list a stage is shown, and that list is what `Inputs.Values["files:<stage>"]` holds: for each of the item's attachments in the stage's categories, `{category, sha256}`, plus `{fileName}` only when untouched; a manifest belongs to Drivers' list and never to Documents'; then the policy the stage runs under (trusted domains, approved archives, both caps). Titles are never sent to a model. `stageWrite.finish`, in a real run, replaces that value with `def.Files` of the attachments read after the writes, before it computes the fingerprint and remembers. `Runner.restore` compares `def.Files` of the attachments it reads under the lock with the remembered value, since `snapshotValue` cannot rebuild it. Tests: an immediate second batch starts no Documents or Drivers attempt; removing an attached file, replacing one, and adding a trusted domain each run the stage again.
- P10 (Task 39; **replaces N10's entry, its hit path and N7 on that path**).

  ```go
  type CachedFile struct {
      SHA256, Category, URL, FileName, Version, Platform, Refusal string // Refusal: a code, for links
      Size                                                              int64
      Link                                                              bool
  }
  type ProductFindings struct {
      Files     []CachedFile          `json:"files"`
      Platforms []spec.PlatformStatus `json:"platforms"` // no Handle; archived ones carry SHA256
      State     State                 `json:"state"`
  }
  ```

  - Nothing a model wrote freely is cached: no title, reason or note. Versions and platforms are the constrained values of P7; addresses and file names came from the server that served the file and passed the guard. A copy made from the cache is titled with its file name (`title_is_default`), and a cached link with the file name part of its address.
  - `IdentityKey` hashes the JSON array of the lower-cased, trimmed brand, model, variant and part number, so no separator can be forged.
  - A hit is a separate, code-only path: `Runner.evaluate` sets `rc.FromCache` to the entry (nothing a model returns can), `PlanFiles` builds outcomes straight from it and skips the handle, attempted-address, model-mention and kind checks, and still applies ownership, the guard, today's `allowedHosts` for every file address (an entry naming a host no longer trusted is a miss), the caps and digest duplicates. `CopyFile` finds the live original under the storage lock; when one is gone the transaction adds nothing, writes no manifest and the stage ends `retry` with the entry deleted, so the next run researches again. The attempt is closed with `FinishAttempt` like any other.
  - Two identical items running at the same moment may both research; whichever commits second overwrites the entry. The ten-cable test runs with parallelism 1 and the documentation says so.
  - Tests added: a hit with one file, one refused link and two platforms sharing the file; an item whose name holds a unique marker, echoed by the scripted model into a title, then a hit on a second item and a forced conversation on it: the marker is in no attachment of the second item and in no request; `TestProductCache_HostNoLongerTrustedIsAMiss`.
- P11 (Tasks 26, 38, 44; Verify). Verify's read-back compares every enrichment history row with the item, and `currentText` knows nothing of attachments, so a run that attached a file would end `failed`. `MatchesHistory` treats an `attachment_added` row as matching when the item still has the attachment with that reference ID, and Verify additionally checks each added outcome in the stage's decision: the attachment exists with that category and SHA-256, or that address for a link. A row whose attachment a member has since removed (a newer `attachment_removed` row by a person) is skipped as today. Every positive acceptance test of Task 44 asserts Verify `verified` and the run `done`.

*Settings, tests and smaller items*

- P12 (Task 43; completes N13). The settings page gets a "Used by" group of checkboxes under each enabled source, one per stage that can use it: search and page sources offer Identify, Record, Documents and Drivers; `download` and `wayback` offer Documents and Drivers; the lookups offer Identify. A newly enabled source starts with all of its stages ticked. Saved choices are never rewritten by a migration; an owner ticks Documents and Drivers for a search source that was enabled before this milestone, and the page shows "Not used by Documents or Drivers yet" until then. The trusted download sites list (P1) is on the same page. The browser spec sets these through the page, not through the API.
- P13 (Tasks 36–44; tests that must work here).
  - `TestEnrich_NoExecImports` reads non-test files only (`reader_test.go` imports `os/exec` to look for Poppler).
  - `runner_wire_test.go` registers its own Documents and Drivers stand-ins; it now saves and restores the registry around the test instead of registering after `RegisterAll`. Existing acceptance tests that count provider calls select requests by stage ("Stage: record"), not by position.
  - A scripted Documents or Drivers conversation needs the handle `download` returned, which is random: those tests use `aitest.Provider.Respond` to read it from the request. The browser spec needs no handle because its download is refused.
  - PDF text comes from Poppler through `capture.PDFText` (standard input, bounded pages and time), as the page reader already does for PDFs; a test that needs it skips without Poppler as `reader_test.go` does, and the injection test also serves its hostile text as an HTML page so it asserts something everywhere. The documentation says exactly this: a downloaded file is never run or unpacked; a PDF's first pages are read as text and a zip's directory is listed.
  - The PostgreSQL lock test forces both orders (deletion first, apply first) and asserts both calls return within the limit and the final state is consistent; it does not assume which one fails.
- P14 (smaller items).
  - The stager is built in `Runner.research` (`models.go`), which holds the concrete `*sources.Reader`; `RunContext` is in `types.go`, `Definition` in `graph.go`, and `finish` is a method of `stageWrite`.
  - N15's "free and reserve nothing" reads: `download`, `wayback` and `icecat` reserve nothing unless an owner sets `price_micros` on them, which stays allowed for every source.
  - The manifest's history source is the attachment it superseded, or empty for a first manifest. `sourceUrl` metadata is left out when the final address is longer than 2,048 characters and the generated description is cut to 4,000 runes.
  - Not done in this milestone, and said in the pull request: an Inbox question that offers to trust a manufacturer's site; coordinating two identical items that run at the same moment.


**Revision 15, after the second review round on milestone 2.** Binding. A Q amendment wins over P, N and everything earlier. Several answers here remove a mechanism instead of adding one.

*Identity and proof that a file belongs to the model*

- Q1 (Tasks 41, 42, 44; **replaces P6's "minimum identity"**). `spec.Next` keeps the family rule exactly as it is and checks it first: Documents is blocked at family level and Drivers is blocked unless `FamilySharesDrivers`, with "Variant not established: " and the settling marking. After it, Documents and Drivers are blocked with "The brand and model are needed" when `Brand` or `Model` is empty. Drivers at family level with shared drivers therefore still runs, with `Model` holding the family's name, and Q2 applies to it unchanged. The product cache is used and written only at exact level. Fixtures that reach these stages gain a brand and model: `spec/graph_test.go`, `runner_test.go`, `frontend/test/enrich-model.json`; `service_test.go`'s estimate expects the stages now registered.
- Q2 (Tasks 36, 38, 41, 42; **replaces P6's "tie to the model"**). An address the model wrote proves nothing, and neither does a page that merely exists. A file is kept only when one of these binds that download to the model, checked by code:
  1. its PDF preview contains the model as whole tokens (P6's matching);
  2. the file name the server sent in `Content-Disposition` does;
  3. `FileProposal.Page` names a page fetched in this attempt whose title or text contains the model as whole tokens **and** whose HTML links to the file's requested or final address.

  For 3, `sources.Page` gains `Links []string`: the absolute `http` and `https` targets of the page's `a[href]`, resolved against the final address, fragments removed, at most 500, never shown to the model. `page_read` records them with `Retrieved.Linked(pageURL, target)`. The address itself (path, query or fragment) is never evidence. Without a binding the proposal becomes a link, reason `no_model_match`. A platform is `archived` only through an added or duplicate outcome whose detected kind is `installer`, `firmware` or `archive` in `driver`, `firmware` or `software`; release notes never support it. Code cannot check a hardware revision, because the identity carries none: Drivers' instructions tell the model to answer `revision_needed` whenever a download page offers packages by revision, that state ends the stage `unresolved`, and nothing from it is cached. Tests: a model-X100 installer proposed with a fetched page about X10 that does not link to it; a page that mentions the model and links to another file; an address ending `?model=<model>`; release notes offered as the archived driver.

*The product cache, cut down*

- Q3 (Task 39; **replaces P10's entry and N10's "what is written"**). The cache holds only what a second item can use without trusting anything a model typed.

  ```go
  type CachedFile struct {
      SHA256, Category, URL string // URL: the final address, query and fragment removed
      Size                  int64
  }
  type ProductFindings struct {
      Files     []CachedFile          `json:"files"`
      Platforms []spec.PlatformStatus `json:"platforms"` // Platform, Architecture, Status, SHA256 only
      State     State                 `json:"state"`
      Policy    string                `json:"policy"`    // see below
  }
  ```

  - No links, no refusals, no versions, no titles, no file names, no reasons. A stage whose decision holds an `item_cap` outcome writes no entry, since that outcome is about one item. A copy made from the cache takes its title from the category's label, its description "Source: <URL>. Copied from this collection's earlier research.", and no version.
  - `Policy` is the SHA-256 of the trusted domains, the approved archives and the sources enabled for the stage, sorted. An entry whose policy differs from today's is a miss, so trusting a new site or enabling a source sends the next item back to research; an entry with no files (`search_exhausted`) is reused only under the same policy.
  - On a hit the manifest is built from the cached platforms and the copied files, so it holds enums, hashes and those addresses only.
  - What remains, and is accepted (see "Calls the author made"): the path of an address a model chose on a trusted site is stored with the file and shown on the second item, inside one collection whose members can read both items. It never reaches a model, because of Q4.
  - Tests: P10's, with the marker test extended: the marker is put in a proposal's version, in a refused address's path and fragment, and in a downloaded address's query; after a hit on a second item it is in none of that item's attachments, in no manifest and in no later request. `TestProductCache_FullItemDoesNotPoisonEmptyItem` (an `item_cap` outcome writes no entry). `TestProductCache_NewlyTrustedSiteIsAMiss`.
- Q4 (Tasks 41, 42; **replaces P9's list contents**; nothing stored about a file goes back to a model). `Definition.Files` returns, for the stage's conversation, only `{category, sha256}` per file and `{category}` per link: no title, file name, version or address. The fingerprint value `files:<stage>` is a separate, private list that is never rendered into the prompt: per attachment in the stage's categories its ID-independent identity (`sha256`; for a link the SHA-256 of its address; for an original with no stored digest its attachment ID), then the policy string of Q3. Only the newest manifest counts, and only for Drivers. A stage whose decision holds an `item_cap` outcome is not remembered, so it runs again next time and picks up freed room. Tests: replacing one link by another in the same category, enabling a source after `search_exhausted`, and freeing room after an `item_cap` link each run the stage again; an immediate second batch runs nothing.

*Links, refusals and what is replayed*

- Q5 (Tasks 36, 38; **replaces N7 step 4's link rule and P6's fallback rule**). `Retrieved.Attempted` no longer makes an address linkable; `page_read` records it before its checks. `Retrieved` gains `Linkable(rawURL string)` and `CanLink(rawURL string) bool`, set only by a successful page read, a successful download and a download refused with one of the link codes of P2. A proposal without a handle needs `CanLink`. A guard or destination refusal can never produce a link, a manifest line or a cache entry. After the proposals, `PlanFiles` adds a link for every recorded link-eligible refusal that no **accepted or duplicate** outcome covers; a rejected proposal does not suppress it. Its title is the title recorded with the download when that passes N7's title checks, and otherwise the last path segment of the address, or the host. Refusals survive escalation: `evaluate` hands the previous attempt's refusal records to the next stager (`Stager.Carry`). `PlanFiles` runs for every result state except `retry`, so a `not_applicable` answer still records its refused downloads; `Writer.Apply`'s early return for `not_applicable` does not apply to a file stage. Tests: a page read refused for its destination followed by a link proposal gives no link; an invalid proposal for a refused address still gives the fallback link; a refusal in the first attempt appears after escalation; `not_applicable` with a refusal.
- Q6 (Tasks 36, 37; completes P3). For a `Web` tool, an argument that fails schema validation is answered with a fixed sentence naming the parameter and never the rejected value, and that call's arguments and opaque item are scrubbed from the replay like a refused one. A file name from a server that the guard matches is replaced by `download` before it is stored anywhere. Tests in both wire formats: an invalid argument holding the serial; a response file name holding it.
- Q7 (Task 36; completes P2). The stager has its own robots cache, separate from the page reader's, and fetches `robots.txt` with a hop check that allows only the same scheme and host; any other redirect is `ErrRobots`. Tests: two trusted hosts where one's `robots.txt` redirects to the other; a page-reader cache warmed for the same origin is not consulted.

*Applying*

- Q8 (Task 38; completes P4).
  - A blob that `StageEnrichFile` returned is released on every path that does not commit it. A write the storage layer could not confirm returns no blob and stays quarantined until its claim expires, exactly as an upload's does today (`repo_attachment_upload.go`); the plan does not change that. Test: cancellation during the second of two uploads leaves the first released and the second quarantined with an expiry.
  - Dry-run inventory is rebuilt on every dispatch from the run's stored stage decisions that are `Simulated`, not carried in memory, so an interrupted dry run resumes with the same projected attachments. Both parity tests are repeated across a reap.
  - The manifest does not count toward the item cap and is not limited by it; it is bounded by construction (at most 12 files and 32 platforms; more platforms than that ends the stage `retry`).
  - `FilePlan` gains `Current []repo.EnrichAttachment`, which `Settle` reads. The comparison between the staged plan and the plan made under the lock includes the settled state and reason. When they differ after the one permitted replan, the stage is saved `queued` with reason `inputs_changed` through the writer's existing once-only requeue (`ErrStaleInput`), so it is evaluated, settled and escalated afresh. Tests: the item's only manual is removed, and one is added, between evaluation and apply.
- Q9 (Tasks 38, 42; **replaces P8's supersession and N12's retitling**; C17a restated). No attachment is ever retitled; `RetitleAttachment` is withdrawn. A manifest is titled "<Brand> <Model> driver and firmware manifest (<YYYY-MM-DD>)", the date being the day it was written; its bytes stay date-free. An earlier manifest is left exactly as it is. The current manifest is the newest attachment whose `attachment_added` row has basis `manifest`. Undo removes the manifest its run wrote, and the one before it is then the newest again, in any order of undo. C17a's "marked superseded" is met by the date in the title and the order; nothing is rewritten.
- Q10 (Tasks 28, 38; undo of a file something else uses). Some rows refer to an attachment with a restricting foreign key (Garage ownership documents). Before removing, undo checks for such references inside its transaction (the check `checkReplacementRemovable` makes, by attachment ID); a referenced attachment is left in place and reported in `UndoReport.Skipped` as "Used elsewhere", and the rest of the undo proceeds. Test on both dialects.
- Q11 (Tasks 26, 38; completes P11). `EnrichWrite.Attachments()` is a read and is allowed inside plain `Apply`; only the mutating file methods need `ApplyFiles`. It returns digests. Verify and `Runner.restore` use it under the run lock. Whether a member removed an attachment is looked up by attachment ID across every category (`EnrichWrite.AttachmentRemoval(id uuid.UUID) (repo.ItemChange, bool, error)`), since a recategorized file's removal row carries its new category; both of Verify's checks, the history read-back and the decision outcomes, skip a file a person removed. Test: recategorize an attached manual, delete it, and Verify stays `verified`.

*Smaller items*

- Q12.
  - N13's browser spec expects P1's sentence, "files.other.invalid is not one of the collection's trusted download sites", and sets the sources through the settings page.
  - Requests in existing acceptance tests are told apart with `aitest`'s own stage matcher, whichever prefix a stage's instructions use.
  - The generated description is cut to 4,000 bytes of UTF-8 at a rune boundary, the schema's limit. Test with a non-ASCII address.
  - Stage inputs keep `in.Text` constant, as `recordInputs` does, so only `Values` and the identity decide the fingerprint.


**Revision 16, after the third review round on milestone 2.** Binding. An R amendment wins over Q, P, N and everything earlier. Round three raised no blocker; these answer its should-fix and minor findings.

- R1 (Tasks 36, 38; **replaces way 3 of Q2**; which link on which page). A page that lists several models must not vouch for every file on it, and a page anywhere on the web must not vouch at all. `sources.Page` gains `Heading string` (the text of its first `h1`) and `Links []sources.Link`, `Link{URL, Context string}`, where `Context` is the link's own text followed by the text of its nearest `tr`, `li` or `dd` ancestor, at most 1,000 characters, and empty of ancestor text when it has none; neither field is shown to the model. `Retrieved.Linked(pageURL, target string, near bool)` records `near` as true when the model's tokens are in the link's `Context`, or, for a link with no such ancestor, in the page's title or `Heading`. Way 3 holds only when `Page` was fetched in this attempt, its host is under `allowedHosts`, and it links to the file's requested or final address with `near` true. Tests: a table with one row for X10 and one for X100, and the X100 installer proposed for an X10 item, gives a link with `no_model_match`; the same page proves the X10 row's file; a page on a host that is not trusted proves nothing; a product page whose `h1` names the model proves a download link outside any table.
- R2 (Tasks 36, 38; completes Q5; a refused destination stays refused). `Retrieved` gains `Deny(rawURL string)`, which is permanent for the attempt and makes `CanLink` false whatever is recorded before or after. `page_read` and `download` call it when the requester returns `httputil.ErrDestination`. Before anything else `download` refuses, as a destination refusal, an address whose host is an IP literal, has no ICANN public suffix (`publicsuffix.PublicSuffix` reports an unmanaged suffix) or is `localhost`; that check precedes the trusted-host check, so such an address is never recorded as an untrusted site. The same test guards every link the writer stores. Tests: `http://127.0.0.1/a.pdf` and `http://printer.lan/a.pdf` sent to `download` give no link; an address `page_read` was denied and `download` is then given gives no link.
- R3 (Task 38; **replaces Q8's last bullet**; settlement that changes after evaluation). `Runner.evaluate` keeps the model's raw result and passes the writer the state and reason its own `PlanFiles` settled on. `Writer.Apply` compares the plan made under the lock with both the staged plan and that settled state and reason. When the outcomes, platforms or manifest differ from the staged plan it replans once. When, after that, the locked plan's settled state or reason differs from evaluation's, or the plans still differ, it commits nothing for the stage: it saves it `queued` with reason `inputs_changed` when the stage has not already been requeued in this run (the writer's existing once-only marker, returning `ErrStaleInput`), and otherwise ends it `retry`, "The item's attachments changed during the run". Tests: the only manual removed before the writer's first read, removed between its two reads, and added; each is evaluated again and the escalation profile runs when the new settlement is `unresolved`.
- R4 (Tasks 38, 39; completes Q3, Q4; stale entries). Whenever a file stage finishes a real run that was not served from the cache, the writer, in the same transaction, either writes the cache entry or, when the result is not cacheable (an `item_cap` outcome, a state other than `verified` or `search_exhausted`, no exact identity key), deletes the entry for that key and stage. Whenever a stage is not remembered, its earlier memory row is forgotten. Test: an old `search_exhausted` entry, a forced run that finds a file and hits `item_cap`, room freed, and the next ordinary batch researches again.
- R5 (Tasks 39, 41, 42; completes Q3, Q4; what the policy covers). The policy string is the SHA-256 of: trusted domains, approved archives, the sources enabled for the stage, the effective search backend, `MaxFileBytes`, `MaxItemBytes` and the conventions text. Each entry of the private fingerprint list also carries the attachment's category. Tests: changing the conventions and raising the file cap each make the next identical item research again; recategorizing an attached file within a stage's categories runs the stage again. P10's hit test loses its refused link, since links are not cached.
- R6 (Tasks 41, 42; completes Q1). After the family rule, Documents needs `Level == "exact"` with brand and model, and Drivers needs that or `Level == "family"` with `FamilySharesDrivers`, brand and model. Any other level, the empty one included, is blocked with "The brand and model are needed". Graph fixture: an unresolved Identify result with a brand, a model and an empty level runs neither stage.
- R7 (Tasks 38, 42; **replaces Q8's manifest bound**). One stage result yields at most 12 files and 24 links. Fallback links for refusals are taken first, then the model's link proposals in order; the rest are rejected "Too many links". More than 32 platforms ends the stage `retry`. Refusals carried across an escalation count toward the 24. The manifest is therefore bounded, and one over 64 KiB is not written and ends the stage `retry`. Tests: 30 link proposals, refusals carried over an escalation, 33 platforms.
- R8 (Tasks 28, 38; **replaces Q10's check**). `checkReplacementRemovable` opens its own transaction and deletes to find out, so it cannot be used. `EnrichWrite.RemoveAttachment` runs `deleteAttachmentRows` between `SAVEPOINT` and `RELEASE SAVEPOINT` statements sent on the open transaction; on `ErrAttachmentReferenced` it issues `ROLLBACK TO SAVEPOINT`, which also discards the `attachment_removed` row the hook wrote before the delete, and returns that error. Undo reports the attachment "Used elsewhere" and continues. Tests on both dialects: the transaction stays usable, no history row is left for the kept attachment, and the other changes of the run are undone.
- R9 (smaller items).
  - `item_read` never returns a `Values` key beginning `files:`, and a file stage's `Inputs` copies the map before adding to it. Test: `item_read` in Documents shows no attachment ID, link hash or policy string.
  - Only the fixtures of tests that mean to reach Documents or Drivers get an exact identity with a model. Shared fixtures (`runner_test.go`'s Identify answer, the budget acceptance test that counts two paid turns) keep an identity that blocks both file stages, so their call counts hold. `aitest`'s stage matcher is exported and used by tests that select requests by stage; a fixture that runs stages in parallel records requests under a mutex and scripts a reply for each stage.


**Revision 17, after the fourth review round on milestone 2.** Binding. An S amendment wins over everything earlier.

- S1 (Tasks 36, 38; **replaces R2's host test**). Privately managed suffixes are real public hosts (`d123.cloudfront.net`, `downloads.s3.amazonaws.com`, `vendor.github.io`), so "no ICANN suffix" was the wrong test. A host is refused as a destination, before the trusted-host check and for every stored link, when it is an IP literal, is `localhost`, has no dot, or its last label is not a top-level domain the public suffix list knows (the host is lowercased and a trailing dot dropped, then `publicsuffix.PublicSuffix("a." + lastLabel)` reports it unmanaged, as for `lan`, `local`, `internal`, `invalid`, `test`; the bare label alone is not used because it misreports wildcard-only country endings such as `ck`). Tests also cover `https://www.ck/a.pdf` and `https://FILES.EXAMPLE.COM/a.pdf`: neither is a destination refusal. Tests add `https://d123.cloudfront.net/a.pdf` and `https://vendor.github.io/a.pdf`: neither is a destination refusal, and once trusted each downloads.
- S2 (Task 43; corrects N13 and Q12). The browser spec's refused download is `https://files.example.org/manual.pdf`, a reserved example name under a real top-level domain, and the panel shows "files.example.org is not one of the collection's trusted download sites". Nothing is requested, because the host is not trusted.
- S3 (Tasks 36, 38; completes R2 and Q5). The denial set outlives an attempt: `evaluate` hands the next attempt's `Retrieved` the addresses denied so far (`Retrieved.CarryDenied(prev *Retrieved)`) at the same moment it hands the stager the refusals, and a denied address overrides carried refusals, fallback links and new proposals alike. Test: `download` refuses an address for its host, `page_read` is then denied the same address as a destination, the stage escalates with no successful retrieval, and no link appears.
- S4 (Task 36; completes R1). `sources.Link` is `{URL, Context string; HasAncestor bool}`. The title-or-heading rule applies only when `HasAncestor` is false. Test: a heading names the model, and below it a table row for another model holds the link; the link proves nothing.
- S5 (tests added to R3, R4, R5, R7). A second settlement mismatch in the same run ends the stage `retry`; switching between two search backends that are both enabled makes the next identical item research again; a manifest over 64 KiB inside the count limits is not written and ends the stage `retry`; R4's test asserts that the earlier memory row is gone, not only that the stage ran.

---

**Revision 18, before milestone 3, against the code as built.** Binding. A T amendment wins over everything earlier and over the text of Tasks 45–53. Milestones 1a, 1b and 2 are built; everything below names code that exists on the milestone 2 branch at `7bfa98fa5`. Unless a path starts with `frontend/`, `docs/`, `backend/` or `Taskfile`, it is relative to `backend/internal/`. Every `git commit -am` example in Tasks 45–53 is replaced by staging the named files, new ones included.

- T0 (decisions). Where an amendment below says "prefer A" and names an alternative, A is binding and the alternative is not built. In particular:
  - The receipt parser (`receipts`) requires demonstrated vision and extraction, as Garage invoice capture does. A text-only profile cannot be assigned to it. JPEG pages are never dropped.
  - A receipt line matches an item without a question only on whole-token equality between the normalized model (or the item's valid barcode) and a token of the line's SKU or description, with no conflicting variant token. Anything else that the model nominates is a question. The parsed line schema gains no model, variant or barcode field.
  - Warranty's current warranty fields are held by the server for comparison, stale checks and the fingerprint only. They never enter a Warranty conversation and `item_read` does not return them. F5's grants do not change.
  - A `receipt_choice` Inbox entry offers one action, "Open item", which leads to the comparison card on the item. Choices are the stable IDs `line1`, `line2`, `line3` and `none`, mapped by the server to stored line IDs. A line that is not eligible is shown for information and cannot be chosen.
  - A claim made by a person's answer has a null `run_id` and is not released by undoing a run.
  - A warranty expiry is the purchase date plus the term in calendar months, clamped to the last day of the month (2024-02-29 plus 12 months is 2025-02-28).
  - The collection archive stores one blob per receipt digest. `receipts_upload` over MCP accepts at most 6 MiB decoded; larger originals use `POST /v1/receipts`.
  - Background parsing and indexing belong to no run and are bounded by the published AI limits only. A `receipt_search` made by a Purchase attempt is charged to that run as `embedding`.
  - Not in this milestone, and said in the pull request: currency conversion; matching by anything but the model or barcode; opening nested messages.


*Task 45: Shared extraction (3124–3187)*

- T1 (Task 45). “It is a move” misses an API conversion. core/garage/capture/source.go:23–100,119–158,238–252, provider.go:21–41,64–90,107–167,206 and proposals.go:9–100 contain the implementation. No extract.go or fields.go today. Move primitives, Poppler helpers, JPEG safety, strict response decoding and provider to core/docextract. Retain Garage task kinds, prompts, CSV and Garage-only errors in capture. Replace string → Extraction with Extract(context.Context, Task, []Page) (json.RawMessage,error), run Task.Validate on the unwrapped content before return, and expose DecodeFields(raw json.RawMessage, kinds []string, pages []Page) (Fields,error) or an equivalent typed Garage wrapper that revalidates injected fakes. Preserve Field JSON tags, required uncertain including explicit false, MaxFields=60, kinds/page membership, text limits and strict unknown/trailing rejection. Capture golden from package-private extractionSchema(config.CaptureInvoice) BEFORE move. Keep garage_capture wire schema name, prompt, native JSON branch, text/image behavior, provider privacy flags and odometer restrictions. No Garage field instructions in the receipt task. Keep a common untrusted-evidence instruction. Never route receipt calls through legacy NewProvider.
- T2 (Task 45). A23 (81) supersedes listed signatures. Add Limits{MaxFileBytes int}, GarageLimits (8<<20) and ReceiptLimits (25<<20), pass as final parameter to Describe(ctx,data,limits) and Prepare(ctx,data,kind,selected,limits), enforcing both. Retain Selected(count,requested), six selected, 40 document pages, 12M pixels, 1600 edge, 1 MiB render and 24 KiB text. PDFText(ctx,data,maxPages) exists, keep its independent research limit. Update BOTH enrich/sources/reader.go:85 (30 pages) and download.go:305 (3). Keep CSV's ValidText dependency (capture/csv.go:54–55).
- T3 (Task 45). Caller list incomplete. core/services/service_garage_capture.go:41–69,212–231,269–303,382–402 uses typed pages, extraction.Validate and Fields. Select InvoiceTask()/OdometerTask() explicitly. Update service_garage_capture_confirm.go:88 for re-read cap, review.go:24, service_tag_suggestions.go:119–154,235–266, backend/app/api/handlers/v1/v1_ctrl_garage_capture.go:22–32 and matching tests including service_garage_capture_test.go:37, service_tag_{managed,suggestions}_test.go, ai/sdk_test.go:171–180, ai/adapters.go:298–310 and probe.go:188,303–305. Keep error identity using aliases where useful, especially ErrBusy/ErrModel. data/repo/repo_garage_capture.go:344,376 uses CSV only. Preserve tests with private helper access in the appropriate package. Avoid import cycles, docextract cannot depend on ai, repo, services or enrichment.

*Task 46: EML and AI registration (3188–3230, B2/B3, D2, M31)*

- T4 (Task 46). No free HTML converter to move. enrich/sources/reader.go:106–229 walks a DOM, collects headings, link spans, context and hidden content. Factor pure traversal/visibility and text normalization into backend/pkgs/htmltext, provide FromHTML(io.Reader,int)(string,bool) for mail, preserve research links, near-text and HasAncestor behavior (S4). Never use Reader.Read, render remote images, dereference URLs or fetch linked parts in mail.
- T5 (Task 46). source.go:49–117 only recognizes pdf/image, and default selection above six fails. Build one bounded MIME walker for Describe and Prepare, recognize From + Date via net/mail after binary sniffing, decode headers, transfer encodings and charsets, prefer inline plain over HTML, omit excluded headers and sender local part (including bare-address fallback), ignore nested messages, bound recursion, part count, decoded bytes and first ten attachments. Sniff supported attachment bytes, preserve MIME order, flatten PDF pages with global 1-based numbers, apply selected numbers to that map and renumber returned Page.Number. Bound page 1 including headers at BOTH 20,000 runes and 24 KiB valid UTF-8 (C26 line 177). Test multi-byte truncation, selected page >1, malformed MIME and cumulative limits. Keep originals byte-identical.
- T6 (Task 46). Garage's API takes an existing attachment ID, no capture multipart whitelist (service_garage_capture.go:269–285). Update frontend/components/Garage/CapturePanel.vue:57–79,237–254,434–439 in both invoice candidate filter and accept attribute for .eml/message/rfc822 including text/plain sniff fallback by filename. Leave odometer image-only and CSV separate. Update ErrFile and localized format hints. Exercise preview, selection, token, RunCapture and persisted original using service_garage_capture_test.go:338–347 helpers.
- T7 (Task 46). Register BOTH features now with locales, separate from stages. ai/legacy.go:21–52, requirements.go:22–65,245–304, destinations.go:206–211, publication.go:106–147, probe.go:99–109,267–322,448–466, adapters.go:38–39. Add FeatureReceipts="receipts" (opChat/opResponses, extraction signal, data receipts+documents), FeatureReceiptsIndex="receipts.index" (opEmbed, signals query+document, data receipts+query). Require both classes for each in validData, implement binding tests and index testCalls like FeatureSearch, test draft→probe→plan→apply→Resolve→Lookup, missing grants and both wire formats. No legacy migration, search generation, ModeDefault, escalation or inclusion in EnrichAssignable. Stage probes share evidenceFeature=enrich, these two need separate evidence. Preserve F5 (225–239) already built. Keep the receipt probe schema in a lower package or use a synthetic extraction task to avoid ai→receipts→ai.
- T8 (Task 46). Vision choice (A23/D2). Prefer required vision+extraction like invoice, use synthetic JPEG, require demonstrated vision (implicit as in Garage under E4 line 203, no new flag requirement) and report vision in Binding.Model for FeatureReceipts without granting unrelated item photos. Alternative allow text-only parsers and explicitly defer image-bearing jobs until a vision assignment is available. Never silently drop JPEG pages. Document chosen rule and test probe/publication consistency. Managed capture uses ai/sdk.go:86–130 profile OutputLimit, provider.go:21,143–152's 2400 legacy tokens do not guarantee 200 lines. Test truncation fails safely.

*Task 47: Persistence, REST, MCP and archive (3231–3312)*

- T9 (Task 47). Replace migration 50 (history), also obsolete G3's 51. Both backend/internal/data/migrations/{sqlite3,postgres}/20261231000054_enrich_product_cache.sql:1 are newest. Use 20261231000055_receipts.sql in both, recheck at implementation (M1 296). Follow data/ent/schema/enrich.go:16–46 for group cascade and mixin. Add Receipt, ReceiptLine, ReceiptClaim AND ReceiptAttachment (receipt_id, attachment_id unique pair, cascading edges), ReceiptDirectoryRevision (group_id unique, revision int64) per C10/C20 (163,166). Existing item_edit_receipt.go:14 and garage_command_receipt.go:14 track mutations, unrelated. Keep uploaded_by and run_id nullable UUIDs without user/run FK. Use storage_path consistently (B11), optional bytes for vector, nullable amounts, defaults/optional unparsed fields so upload works. Explicit lower camel JSON tags on every DTO field, include line discount, claimed line count or compute from lines, never expose path, lease, vector or internal IDs. Add Reparse(ctx context.Context,gid,id uuid.UUID) error now because route precedes worker. Add AllRepos.Receipts alongside Enrich (data/repo/repos_all.go:31,48–69), injecting existing Attachments.
- T10 (Task 47). Replace <gid>/receipts/<sha256> and A22's literal upload call. data/repo/repo_item_attachments.go:258–290, repo_attachment_upload.go:47–120,184–201 use group-keyed BLAKE3 path <gid>/documents/<hash> plus independent SHA-256. repo_attachment_dedup.go:52 requires an item. Reuse stageAttachment outside DB, beginStorageMutation, publish in same tx as receipt, abandon on uncommitted paths. Recheck unique (gid,sha256) after contention, return winner and duplicate=true. Describe returns image for both formats, derive actual MIME separately, map eml to message/rfc822. Validate filename, scrub stored display strings, preserve bytes. Original uses AttachmentBlobKey (repo_attachment_access.go:51), scoped lookup, safe attachment disposition and nosniff. No in-place edit or HTML preview.
- T11 (Task 47). repo_attachment_storage.go:64–88 already pins a collection. Extend claimCleanup:206–264 to consider receipt storage_path even with zero item rows. Delete under storage/receipt lock, reject claimed lines, queueAttachmentCleanup inside tx, rely on live references and pins. Include collection wipe, attachment deletion and item cascade paths, ensure claim releases bump revision. No bucket deletion in writer. Test cleanup after each removal order, concurrent duplicate upload, export pin and unattached receipt.
- T12 (Task 47). backend/app/api/routes.go:133–160,222–249 and main.go:294–298. Use userMW for member access and ownerMW for delete with appropriate mutation origin checks following multipart/empty-body conventions. Add AppBase-aware /api/v1/receipts override 26 in MaxBodySizeByPath (web/mid/security.go:94–114 units MiB), bound actual file to 25 MiB via limit+1 independently. Group/user from caller. Register receiptTools(env) in mcp/tools/index.go:7–10, authContext, Write and annotations as in tools/enrich.go:55–68. B12 line 110 caps decoded MCP file at 6 MiB, bound base64 before decoding, advertise REST for larger originals. B12’s 10 MiB transport assumption is stale. Keep the configurable transport cap (sys/config/conf.go:120 defaults to 146800640 bytes, backend/app/api/mcp.go:232, mcp/server.go:477), honor stricter deployment limits. List/get structured data only. Add frontend/lib/api/user.ts:21,45,80 wiring with class, regenerate contracts.
- T13 (Task 47). Archive v26 (B11, D4, C20). core/services/service_exports.go:41,243–255,299,699–734,842–887,1204–1283,1465,2495,2692–2733 and service_exports_history.go:7–24,45–68. Insert firstVersion=26 table specs after attachments/entities before histories in FK order for receipts, receipt_lines, receipt_claims, receipt_attachments. Scope all by group, remap claim entity, line, attachment and receipt FKs plus receiptId inside history source JSON (missing → drop reference). omitColumns for uploaded_by (never userCols), run_id, vector/vector_model, claim_token/lease_until. Reset parsing→uploaded and retry state, rebuild local revision, omit local jobs/settings. Accept older archives and NULL restored authors.
- T14 (Task 47). service_archive_staging.go:38–85,117–155,184–215 currently reads attachments.json and attachments/<id>, remaps per row and computes SHA instead of comparing receipt digests. Extend snapshot, zip layout validation, staging, spool/import and cleanup together. Prefer one v26 blob entry per receipt digest with associated attachment rows mapped to it, retain old layout for unrelated files. Verify size/SHA before publishing, recompute destination content key from bytes, never trust source path. Preserve import budgets, storage locks and rollback cleanup. Test two items sharing one receipt plus one unattached, mismatched digest, old archive, user remap, no source IDs, and cleanup/undo (restored claims lack run IDs, so test live undo separately).

*Task 48: Parsing and worker lifecycle (3313–3386)*

- T15 (Task 48). “With none assigned” cannot work reliably with the proposed global claim returning ReceiptOut (no group/uploader). core/services/all.go:20,185–188 builds services from repos/options.ai. Add receipts.NewService(repos,options.ai), AllServices.Receipts, and graceful runner.AddFunc("receipts",app.services.Receipts.Run) in backend/app/api/main.go:309–313. Run(ctx context.Context) error alternates ParseNext and IndexNext fairly, waits cancellably 30s on idle/error. recurring.go:24–28 schedules reaping only. Either recover expired receipt jobs on claim or add a receipt reaper there. Avoid spinning on an unconfigured collection or starving others.
- T16 (Task 48). enrich/runner.go:20,50–105 uses 2 minutes with renewal every lease/4. data/repo/repo_enrich_claims.go:70–95,136–153,227–234,374–418 fences runs, unsuitable directly. Keep explicitly requested receipt 5 minutes and 3 attempts. Discover eligible groups, Resolve(ctx,ai.Scope{Group:gid,Actor:uid}), snap.Lookup(ctx,ai.FeatureReceipts,"") before claiming, skip unassigned without attempts. Use internal job with group, nullable uploader and receipt ID (define system actor for restored NULL), ClaimForParse(ctx,gid,now,lease) (ReceiptJob,uuid.UUID,bool,error), SaveParsed(ctx,gid,id,token,fields,lines) error and FailParse(ctx,gid,id,token,message) error. Define missing repo.ReceiptParsedFields/ReceiptLineCreate in repo with normalized header, notes, amounts, position, page and allocated discount, avoid repo→receipts cycle. Check group/state/token/unexpired lease inside transaction, renew or bound execution, count expired attempts, reject stale saves/failures after reparse, deletion or reassignment. Save complete header+lines and C10 increment atomically. Reparse locks same parent as claims, refuses claimed, invalidates old token, clears stale rows/vectors and attempts, increments revision. Only parsed lines searchable.
- T17 (Task 48). “up to 6” requires explicit [1..min(count,6)] for longer files (source.go:78–98), store truncation note. No tools. Use binding.Extractor, strict typed schema, reject unknown fields and invented pages, enforce finite positive quantity, valid calendar dates, bounded strings and amounts, 200 lines, nine kinds. Define absent optional fields explicitly, never infer unknown price as zero. Use integer cents with deterministic largest remainder, no negative net or allocating unknown totals, keep tax/shipping separate. A23 overrides order-number exception. Scrub every derived text before persistence/indexing including SKU, order number, notes, filenames and errors. Keep non-Luhn order numbers, never persist raw model errors, addresses, payment fields or raw response. Use neutral errors. Original and source digest stay untouched. Test lease expiry, competing workers and no-model fairness alongside listed tests.

*Task 49: Index and search (3387–3427)*

- T18 (Task 49). ai/adapters.go:118–164 and data/search/embed/provider.go:35–56,300–316 already provide Text(), Name(), Model(), Dimensions() (effective truncate), MaxBatchSize(), EmbedQuery, EmbedDocuments, EncodeVector([]float32) []byte and DecodeVector([]byte)([]float32,error). Resolve receipts.index independently for each group, check receipts AND query (EmbedDocuments lacks its own grant check). Use provider/model/dimensions per plan, chunk positive batch sizes, validate count, dimensions, finite and nonzero vectors before cosine, ignore stale model keys. Conditional write by group, receipt/line and still-current parsed generation, no DB lock over inference. Keep model changes and inactive groups from spinning. Deterministic score ties by line ID, token-only when unassigned, clamp Search to 1–20, tool to 10. Do not use search's inventory vector generations. Test malformed vectors, reparse during index, embedding denial and exact ranking.
- T19 (Task 49). M7/M31 (305–324,366) cannot be implemented by wrapping Search with existing WithMeter alone. ai/transport.go:284–322 meters only req.converse, dispatch dereferences req.paid. ai/adapters.go:80–105 passes no paid accumulator. enrich/context.go:34–76 Begin uses "model", Reserve assumes priced. data/repo/repo_enrich_ledger.go:27–32 already accepts "embedding". Add an embedding meter adapter implementing ai.Meter.Begin via m.reserve(ctx,"embedding",bound,priced), inject with ai.WithMeter specifically for receipt queries. Extend transport reserve for metered opEmbed using existing payload bound and price, allocate paid accumulator, settle each wire attempt including retries and pre-send failures exactly once, propagate ceiling/lease refusal through tool handling. Keep provider allowance, no second Store.Reserve. Ensure cost totals include query cost. Background parse/index have no run/attempt, use published AI limits only. Preserve F1 (221) for Binding.generate, including ErrBudget under token-only monthly caps. Do not spend three retries on a configuration block. Never send receipt strings to a web search backend. Test refusal before wire call and settled retry costs.

*Task 50: Purchase (3428–3487)*

- T20 (Task 50). No stage implementation yet. enrich/stages/schema.go:10–16,50–72 registers five stages and resultSchema only covers Identify/Record. Add purchase() and warranty() to RegisterAll, receipt tools to enrich/tools.go:33–49 before stage registration. Use go:embed instructions and dedicated closed schemas. enrich/spec/graph.go:34–46 already gives Purchase→Identify and Warranty→Identify+Purchase; graph.go:106–145 checks ownership and private/web intersection. F5 grants in ai/requirements.go:45–51 already correct, no purchase class or purchaseSeller column. Purchase uses 12 turns, only item_read, receipt_search, receipt_get. Gate both tools in available AND implementation on StagePurchase and effective receipts grant after override/retry. No lookup when withheld. Add receipt search dependency to enrich.Deps/RunContext (runner.go:22–37,310–360, types.go:122–155), wired at main.go:311 or instantiate receipts service from repos/runtime. No import of core/services by enrich.
- T21 (Task 50). Result.Claims exists (enrich/types.go:41–45,74–85,146, spec/outcome.go:93–110), slice of {lineId UUID,quantity float64}, no candidate list. Notes is map[string]string. Add typed candidate IDs e.g. Result.Candidates []uuid.UUID, claims maxItems 1. Do not rely on notes, model quantities, direct changes or asks. agent_tools.go:65–88 validates then unmarshals Result. safeResult (writer_evidence.go:159ff) rebuilds output and drops claims. Persist only validated associations in stage output/decision where needed, never replay raw text or populate Warranty with them. No-match returns no question. Only server-generated changes with Basis "receipt", Evidence{Kind:"held_item",ReceiptID:&id} (writer_evidence.go:39–75). Guard/model-visible output is a bounded explicit projection, no path, other items, raw file, notes or order/payment data. Restrict receipt_get to scoped seen IDs, page lines below agent_tools.go:152's 60,000 bytes, record only actual delivered rows. Add Retrieved receipt→line membership alongside AddID/HasID (retrieved.go:69–99). Reset on new attempt. Block arbitrary receipt UUIDs, cross-receipt lines and truncated-away IDs.
- T22 (Task 50). Load ReceiptRevision on Purchase inputs before recall (types.go:96–106, fingerprint.go:21–36 already hash it). Include item quantity and collection currency in private comparison/fingerprint, no ungranted prompt keys (tools_inventory.go:15–28 returns Values except filtered keys). Recheck revision also in runner.restore:267–302 and writer under lock, update stored fingerprint after own claim, bump revision on parse/reparse/delete/claim/release including cascades. Serialize search and mutations with a consistent group revision lock plus receipt then line lock, using dialect-safe conditional writes. Re-run uncapped local directory match under lock, independent of semantic top 10 and model omissions. No HTTP/model inside write. A24+C11 (82,164) require exact normalized model or barcode, no X10/X100, no variant conflict, known nonnegative net, positive finite quantity, sufficient remaining, accepted kind, currency match, all three fields empty and selected ID seen. Use Identity.Model, PartNumber as corroboration, ProductCode/valid native barcode server-side (H4 line 248), not ungranted prompt data. No structured variant/barcode in parsed line today. Prefer whole normalized SKU/description token equality with explicit variant evidence, ask when uncertain. Alternative extend parsed schema with cited model/variant/barcode. Neither part substring nor semantic rank alone suffices.
- T23 (Task 50). EntityOut data/repo/repo_entities.go:228–242,295–303,554–569, data/ent/schema/entity.go:57,92–110, group.go:34. Use Quantity float64, PurchaseFrom string (class purchaseSeller), PurchaseDate types.Date, PurchasePrice float64, PurchasePriceKnown (garage_purchase_price_known), Group.Currency. No purchaseTime. Compare currency case-insensitively (agent_wire_test.go:78 seeds usd), no FX. Empty = zero AND !known. History amount is a string plus known (item_history_hooks_test.go:165), projected amount numeric (enrich/projection.go:68–75). Preserve confirmed zero. Compute cents round((lineTotal−allocatedDiscount)*item.Quantity/line.Quantity), never multiply rounded unit prices or use header total. paid_receipt→receipt, invoice→invoice, order_confirmation→order_confirmation. All three and warranty already exist (data/attachmentcatalog/catalog.go:29–33). Reject delivery price explicitly, no auto-claim for delivery, reject all non-proof kinds.
- T24 (Task 50). Critical dispatch. enrich/writer_files.go:41–49 treats ANY attachment/link ownership as file stage. writer.go:46–54 and writer_publish.go:235–259 then bypass scalar processing. runner.go:277–302,410,514–524 and cache.go:26–71 attempt file settlement/reuse. Make fileStage designate staged research (Documents/Drivers/Warranty), cache eligibility Documents/Drivers only, Purchase a dedicated ApplyFiles path, no stager/product cache. Do not pass Purchase proposals into generic process. Reuse finish, stale retry, retired-field checks, history, guard, decisions, question and simulated paths. writer_fields.go:85–196,214–308 needs currentText, snapshotValue, fieldAllowed, normalizeChange, setValue, changeText/historyText for purchaseFrom/date and warranty types. repo_enrich_write.go:230–274 SetColumn already supports all six and sets known on nonnil price. Use typed time.Time via types.Date.Time(), date-only comparison with UTC conversion (data/types/date.go:19–52), booleans and zero values in undo. Verify uses same encodings (enrich/verify.go:9–30).
- T25 (Task 50). Replace standalone Claim/ReleaseRunClaims with (*repo.EnrichWrite).ClaimReceiptLine(lineID uuid.UUID, quantity float64) error, ReleaseRunClaims() (int,error), AttachReceipt(receiptID uuid.UUID) (uuid.UUID,bool,error) and locked candidate reads. M14 supersedes C2. Use run-derived IDs, ApplyFiles and ApplyUserFiles (data/repo/repo_enrich_files.go:97–124, repo_enrich_write.go:46–94). Lock storage before run/item, then receipt locks consistently. One transaction includes claim, updates, history, attachment, revision, decision and applied marker. Repeated same item/line must not double count. ErrLineClaimed becomes one question before any writes. CopyFile:214 requires a live attachment, first use must insert from scoped receipt path/MIME/size/SHA via insertAttachment:251, reuse existing same digest on item without owning its history. C20 receipt_attachments replaces metadata, description per plan. Populate Decision.Files with real ID/category/hash for stages/verify.go:135–171. Dry run classifies without mutations or real claims. Test simultaneous last unit, omitted duplicate, rollbacks and re-run idempotence on both dialects.
- T26 (Task 50). C8 (154) replaces purchase:match with spec.QuestionReceiptChoice + subject "match" (key receipt_choice:match, repo_enrich_questions.go:221). enrich/writer_questions.go:27–65,140–190 currently only static actions. Add one server-built proposal with current field snapshots, revision, selected alternatives and bounded candidate summaries. Prefer stable line1/line2/line3/none IDs mapped to stored UUIDs. Validate offered choices and repeat locked checks at answer, never trust client amount/quantity. Include up to three options, no auto-conversion or overclaim. Choice for unavailable/foreign lines can be informational only with none, or explicitly permit seller/date only after review. Prefer informational, no writes for ineligible lines. Reuse repo.AnswerInput{Choice,Note} (repo_enrich_questions.go:53–54, C14 line 165), optional note ≤500 characters, ≤5 actions. Use ApplyUserFiles and existing settleAnswer, preserve actor and enrich_answer basis, never bulk-approve. Stale answer fails atomically.
- T27 (Task 50). Undo file is enrich/writer_undo.go:28–55,75–138. Release only this run's automatic claims inside existing ApplyUserFiles, forget correct stage for purchase/warranty fields and attachments, preserve member edits, preexisting/referenced files, directory and answered approvals (M15). Distinguish answer claims e.g. null run_id on member-approved claim. Keep undo idempotent. Test verified price/date restoration, claim release, duplicate attachment, user answer, referenced file and failure rollback.

*Task 51: Warranty (3488–3517)*

- T28 (Task 51). Dependencies already exist (spec/graph.go:34–46,106–125). Waiting Purchase blocks Warranty, explicitly excluded Purchase can use existing values. Preserve these semantics and test requeue after answer. F5 gives only name/manufacturer/modelNumber/purchaseDate/purchaseSeller. enrich/projection.go:25–34,46–76 projects purchaseFrom/date when allowed, no current warranty fields. Prefer server-only current warranty values for comparison, stale checks and fingerprint, keep free-text warrantyDetails out of web prompts. Alternative add a separately approved typed warranty class for safe flags/dates only, which changes F5. Do not use unfiltered Values as private storage, item_read exposes them. Reuse stages/record.go:28–45 addIdentity and cloned map per stages/files.go:46–70. Do not feed any Purchase result, transcript, claims, candidate list, source, filename, price, private notes or other attachment categories to Warranty. Treat seller as guarded data, limit to approved seller/date and never insert receipt content into outbound queries.
- T29 (Task 51). C9 dry-run parity is missing. runner.go:310–360 projects live EntityOut, writer.go:246–276 only refreshes real writes. Before Warranty projection overlay only Purchase Decision.Applied date/seller on a copy for simulated runs, respect grants and guard, use same snapshot for item_read, fingerprint and stale checks. Do not overlay asked/rejected changes. Test both modes, recording full message arrays across tools, retries and escalation.
- T30 (Task 51). No term fields in Result or generic schema (types.go:73–86, stages/schema.go:50–72). Add typed WarrantyProposal{TermMonths *int,Lifetime bool,Terms string,Source Evidence} on Result, closed schema with optional files limited to warranty. Reject conflicting terms, nonpositive/overflow months and unobserved URLs, derive expiry from locked date, ignore model dates. Prefer calendar addition clamped to last valid day over Go AddDate rollover, document leap-day choice. Details = summary + newline + "Source: <retrieved URL>". Missing date for finite term → unresolved "Needed: the purchase date", no fabricated date. Lifetime sets true without expiry, ask before replacing any existing conflicting finite/lifetime state. Leave notifyWarrantyExpiration unchanged. Support typed booleans/dates and long details beyond generic 255 in writer_fields.go:214–266, verify and undo.
- T31 (Task 51). “download” won't work by declaration. enrich/models.go:90–100 creates stager only for Documents/Drivers, tools.go:115–125 checks same pair, frontend/lib/enrich-settings.ts:10–12 and pages/collection/index/enrichment.vue:255–262 restrict source choices. Add Warranty to search, fetch, download only, honor owner settings. Use 16 turns and exactly listed tools, no archive_find. Reuse staged file safety, retrieved URL proof, category checks, refusal links, caps, replan and abandon (writer_files.go:105–148,299–343, writer_publish.go:98–131,181–259). Definition.Settle is func(*RunContext,Result,*FilePlan) (graph.go:40–47), not a field writer. Use shared pure warranty evaluation for preliminary and locked settlement, then classify derived changes inside filePass before finish, avoiding process's file rejection loop (writer.go:139–143). Prevent files publishing if proposal invalid. Warranty can succeed with a cited source and no file, unlike settleDocuments (stages/files.go:98–113). Keep per-item memory, exclude product cache reads AND writes (cache.go:26–65 assumes reusable public file URLs). Test scalar-only, mixed file+fields, stale purchase date, rejected source, rollback, caps and undo.

*Task 52: Web app (3518–3532)*

- T32 (Task 52). Navigation belongs in frontend/lib/navigation.ts:5–22,41–63 (SectionId + group entry) and layouts/default.vue:489–509 icon map. Add /receipts page and detail, tenant-aware requests through user.ts, authenticated original download via API blob response with tenant header (QuestionCard.vue:100–113's attachment URL helper assumes existing attachment routes). No raw HTML. Handle scoped loading, pagination, duplicate flag, pending state refresh, claimed reparse refusal, parse errors and localized totals in receipt currency. Add member-safe parser-assigned boolean e.g. GET /v1/receipts/status, no profile or credential details. AI settings are owner/session-only (backend/app/api/routes.go:198–199). Link owners to /collection/ai.
- T33 (Task 52). Reuse generated requirements-driven assignments in frontend/pages/collection/index/ai.vue:104–105,131–134,568–629,901,1020,1307–1380, lib/ai-settings.ts:18–22. Add ai.features.receipts, receipts_index and matching ai.feature_help keys in Task 46, existing ai.fields.receipts and purchaseSeller and enrich_purchase/enrich_warranty at locales/en.json:6875–6876,6923–6925,7375–7376. Keep individual receipt probes separate. ai/requirements_enrich_test.go:90–106 checks normalized features AND fields. No extra enrichment stage IDs required.
- T34 (Task 52). frontend/components/Enrich/ItemPanel.vue:182–252 already mounts QuestionCard. Extend shared.ts:47–65 file summary allowlist, QuestionCard.vue:18–30,85–115 for typed candidate comparison, receiptId evidence links, stale actions, none, and mobile layout. Inbox renders separately (core/services/service_inbox.go:31–44, core/inbox/source_enrichment.go:22–56, frontend/pages/inbox.vue:46–85). It flattens proposed JSON, drops receiptId and translates inbox.actions.<ID>. Either pass summaries and localized stable action slots through both, or prefer one open-item action for receipt_choice, leading to existing comparison card. Never generate i18n keys from UUIDs or let users select unseen lines. Cover member vs owner, tenant switch and answer revalidation.
- T35 (Task 52). Keep unconfigured duplicate/upload/download test in frontend/test/e2e/receipts.browser.spec.ts. Configured parse/choice flows go in receipts.enrich.browser.spec.ts under E2E_ENRICH with separate setup below. Import test/expect from frontend/test/playwright.ts. Review and include screenshots of directory/detail, candidate question and changed settings/Garage UI.

*Task 53: Gate and harness (3533–3552)*

- T36 (Task 53). enrich/acceptance_test.go:1–56 is package enrich_test. acceptance(t) uses responses, newGate(t,op,retry) calls AcceptanceRuntime, setupInventory, owner, publish then svc.Start→claim→execute. resultStep(raw) submits submit_result. enrich/runner_wire_test.go:88–110 grants only name/manufacturer/modelNumber/description/photos. Add opt-in receipt grants and separate published parser/index assignments where used, update local target features/data and real probes (agent_wire_test.go:49–110 hardcodes ai.EnrichAssignable(), a data allowlist, and probes every profile as enrich, which will reject an index profile). Shared fixtures must explicitly exclude new stages or script them. runner_test.go:28,47–48,107–142 defaults every non-Record answer to Identify and shared identity lacks model. service_test.go:73 hardcodes four estimated stages. Preserve existing call counts, budget and restart assertions. Test registration once, avoid package import cycles by exercising Garage via services or its existing fixture.
- T37 (Task 53). ai/aitest/provider.go:27–55,107–165,199–224 records Body(i)/Count(), extracts Stage: from first message or uses model, consumes per-stage steps then repeats last, falls back to Sequence, handles two echo probe turns. Use aitest.Stage(raw) and Respond for dynamic line IDs, multiple items and structured capture responses, fixed fake vector replies for embedding tests. Don't rely on global request order. PurchaseHasNoWeb means zero public research, model and approved query embedding calls remain possible. Capture all web-capable requests, replay and tool results with unique receipt canaries including injected instructions. Check both originals by digest and shared path, unclaimed third line, refund, selection and stale grant failures. Scenario 16 must actually exercise both services on identical .eml bytes and assert same prepared page numbers/content, plus TestGarageCapture_ReadsEML. Include multibyte, PDF and image fixtures with Poppler installed.
- T38 (Task 53). data/repo/pgtest_test.go:35–78 onBothDialects runs SQLite and PostgreSQL only with TEST_POSTGRES_URL to a disposable CREATEDB server, not HBOX_TEST_POSTGRES_URL. runner_wire_test.go:88–94 switches dialect when set. Run once unset and once set, report skips. Keep task generate, task go:all, task ui:check, task ui:fix, task test:ci. Add explicit M24/N14 style race runs from backend for ./internal/enrich/... ./internal/core/receipts/... ./internal/data/repo and both migration/archive suites, default browser suite and task test:e2e:enrich separately (Taskfile.yml:346–354). No live providers.
- T39 (Task 53). frontend/test/run-enrich.sh:22–57 starts backend/app/tools/aitest with frontend/test/enrich-model.json, registration bootstrap and restart on 7746. test/playwright.enrich.config.ts:6 matches **/*.enrich.browser.spec.ts. test/enrich-fixture.ts:5–72 logs in, selects tenant, assigns local keyless fixture chat profile, probes enrich, plans/applies changed digests, disables documents/drivers unless files. Extend opt-in settings for receipt profile with vision, separate probe and structured JSON extraction script keyed by distinct model, keep other tests isolated from global step consumption. Existing enrich-model.json:1–35 fallback is a submit_result tool call, invalid for extraction. For dynamic line picks implement test-only fixture response from prior tool output or seed through backend acceptance and keep browser to deterministic parsed detail. Default no-model server needs no model setup.
- T40 (Task 53). Add docs/src/content/docs/en/user-guide/receipts.mdx, cross-link user-guide/enrichment.mdx:56–76,110–112 and quick-start/configure/ai.mdx. Cover grants, upload limits, allowed formats, Garage invoice selection, original retention/visibility, what reaches parser vs index vs web, scrub and exclusion rules, discount/quantity math, ambiguity, no conversion, reparse and backup limits. Retain Task 53's PR and reviewed screenshots requirement for the implementer.

**Revision 19, after the first review round on milestone 3.** Binding. A U amendment wins over T and everything earlier. Both reviewers asked for changes; each finding is answered here. Several answers remove something instead of adding it.

*Keeping receipt contents inside the collection*

- U1 (Tasks 50, 51; replaces the Warranty inputs in Task 51, T28 and T29's overlay of seller). A merchant name is receipt text and can carry anything a receipt can. Warranty therefore receives **neither the seller nor the purchase date**: its conversation, its `item_read` and its search and page tools see only the name, manufacturer and model, as Documents does. Code already computes the expiry from the locked purchase date, so the model never needed it. The stage's definition withholds `purchaseDate` and `purchaseSeller` even when the assignment grants them, and `TestWarranty_InputsHoldNoReceiptContents` asserts that a merchant `Shop ORD-A91 $413.27` and the date appear in no Warranty request, tool result, retry or simulated run. T29's dry-run overlay now carries the purchase date only, and only to code. A seller-specific warranty is not researched; that is a stated limit. No other web-capable stage is granted a purchase field (F5), and a test walks every registered web-capable definition to prove it. The collection's own search index keeps indexing `purchaseFrom` as it does for a typed value; it is the collection's index, not an outside service, and nothing changes there.
- U2 (Tasks 47, 50; photos). A receipt image must never be read as a product photo. `ReceiptRepository.IsReceiptDigest(ctx, gid, sha256 string) (bool, error)` uses the unique `(group_id, sha256)` key. Identify's photo selection, the full-size photo read behind it, and the visual index skip every attachment whose SHA-256 is in the collection's receipt directory, whatever its category, and Identify's result notes "A photo was skipped because it is a receipt". `AttachReceipt` reuses an attachment already on the item only when it has the same digest **and** the proof category for the receipt's kind; otherwise it adds its own. Tests: the same JPEG uploaded as a photo and as a receipt; a copy to another item; a proof attachment a person recategorized as a photo. In each, Identify's requests hold no image bytes from it.
- U3 (Tasks 49, 50; replaces the free-text search in Task 50 and T18–T21). `receipt_search` takes no query from the model. Its arguments are `{}`. The server builds the query from the identity record only (brand, model, part number, product code) and that string is the only thing ever embedded during a run. The local token score uses the same string. The tool description says so. Tests: a Purchase conversation whose receipt text says "search again for 413.27 ORD-A91" with a separate recording embeddings recipient; no embedding request contains either canary, and a `receipt_search` call with extra properties is rejected with the fixed error.
- U4 (Task 47; MCP). Receipt tools are registered with a `Private` mark. For a private tool the MCP server answers any argument failure, including schema failures raised before the handler, with the fixed text "Invalid arguments", and logs the tool name and nothing else. Oversized uploads are refused by length before decoding. Tests capture the log for a malformed upload, an unexpected property whose name is a canary, and an oversized body.
- U5 (Task 47; restore). An archive is outside input. On restore every receipt header, line and claim passes `receipts.ValidateStored(header, lines, claims) error`, which applies the same checks as the parser's `Validate`, runs `Scrub` on every text field, checks that claimed quantities do not pass the line quantity, that there is at most one claim per item (U8), that every `receipt_attachments` row points to an attachment with the receipt's digest, and the per-receipt limits. A receipt whose rows fail is restored as `uploaded` with no lines, claims or links, so it is read again; an archive whose receipt blob does not match its digest is rejected as a whole. Vectors are never restored. Tests on both dialects: a crafted archive with a card number in a line, a negative amount, and claims above the quantity.
- U6 (Task 47; replaces T14's staging). Restored receipt blobs do not go through `ReserveStagedFiles`, whose keys are unique to an attempt. Each distinct digest is read from the archive, verified against its size and SHA-256, and staged through the claim-token path uploads use (`stageAttachment` and `claimUpload`, exposed as `AttachmentRepo.StageReceiptFile(ctx, gid, r io.Reader) (EnrichBlob, error)`), in ascending digest order. The restore transaction takes the storage lock, checks that it still owns each claim token, publishes by deleting the matching cleanup row, and inserts the rows. Any failure abandons every staged blob. Tests race a restore against an upload of the same bytes that is abandoned, and against cleanup.

*Jobs, claims and questions*

- U7 (Tasks 48, 49). `ClaimForParse` and the index claim return the published AI revision the job resolved its model under. `SaveParsed`, `FailParse` and the vector write take that revision and, inside their transaction, compare it with the current one by a query run through the same transaction (`ai.PublishedRevision(ctx, q)` where `q` has `QueryRowContext`; the Ent transaction's underlying `*sql.Tx` satisfies it, as the storage lock statement already uses). On a mismatch nothing is saved, the lease is released and no attempt is counted. The job's actor is the receipt's uploader when that person is still a member, otherwise the collection's owner. Test: the assignment is revoked between the model's reply and the save; the receipt stays `uploaded`.
- U8 (Task 50; replaces the claim key in Task 47 and T25–T27). An item has at most one purchase association: `receipt_claims` is unique on `entity_id`, not on `(line_id, entity_id)`. A line may be claimed by several items up to its quantity. Choosing another line in an answer replaces the item's claim in one transaction. Approving an answer for a line the item already claims automatically sets that claim's `run_id` to null: it is the person's from then on, and undoing the earlier run neither releases it nor removes its proof attachment nor restores the three fields. Undo skips an attachment that still backs a claim and reports it as "Kept: still proof of purchase". `receipt_attachments` restricts deleting an attachment while a claim by that item on that receipt remains. Tests: approve, then undo the earlier run; replace a claim; two items on one line of quantity two.
- U9 (Task 51; replaces the per-field questions in T30). Warranty asks one question, key `warranty:coverage`, when the item already has a different finite expiry or lifetime flag. Its proposal carries the term in months or the lifetime flag, the summary, the source, the purchase date it was derived from and the current `(warrantyExpires, lifetimeWarranty, warrantyDetails)`. Approving re-derives the expiry under the lock from the purchase date as it is then, fails with nothing written if the date or the current tuple changed, writes all three fields together and clears the opposite state (a finite expiry clears the lifetime flag; lifetime clears the expiry). `answerDefinition` covers the Purchase and Warranty stages. Tests: both directions, and a purchase date edited between question and answer.
- U10 (Tasks 48, 50; money). Amounts are integers in the currency's minor unit, taken from the existing currency table (`core/currencies`), so JPY has none and KWD three; a currency the table does not know is a question. Quantities are compared after rounding to three decimals. A claim stores `amount_minor`. For a line with net `N` and quantity `Q`, a claim of quantity `q` gets `N − (sum of the other claims' amounts)` when it takes all that is left, and otherwise `N × q ÷ Q` rounded half to even; so three claims on a 10.00 line of three total 10.00, and two claims never make more than the line. Releasing a claim does not change the others. When the document was cut at six pages and it has an order-wide discount, no price is written without a question, because the allocation may be incomplete. Tests: three units of 10.00; one cent across two claims; JPY; a fractional quantity; release then reclaim.
- U11 (Task 50; replaces strict revision equality in T22 and T26 for questions). A changed directory revision makes the writer and an answer re-check under the lock; it does not by itself invalidate anything. A `receipt_choice` proposal stores each offered line with its ID and what made it eligible. An answer is accepted when the chosen line still passes every check; `none` is always accepted. When the chosen line no longer passes, the answer fails with "That line is no longer available", the question is closed as superseded and a new one with a new ID is raised from the current directory. Test: two open questions for unrelated receipts; a claim on one does not disturb the other.
- U12 (Task 50; dry runs). A simulated Purchase counts the quantities already taken by simulated decisions of the same batch for that line, read under the same directory lock, and creates no claim. Test: two items competing for one unit give the same outcome simulated and real: one match, one question.
- U13 (Tasks 45, 46; bounds). Before any parsing: a message's headers are at most 64 KiB per part, at most 200 parts, nesting at most 8, and decoded bytes at most the receipt limit. Mail HTML is read with the tokenizer, not a document tree, from at most 2 MiB of input, stopping at the output limit. Preparing one upload is limited to 60 seconds in total and goes through the same acquisition limiter Garage capture uses, moved to `docextract`. Fixtures: folded headers of great length, a million tiny tags, and ten PDFs.
- U14 (Task 46; replaces "like invoice" in T8, and answers the first review's requirement finding). `FeatureReceipts` lists both `vision` and `extraction` as required signals. Its test sends an image holding a short code drawn at test time and no text naming it, and passes only when the reply returns that code; an endpoint that returns valid but empty JSON fails. Garage's invoice probe is not changed in this milestone.
- U15 (Task 49). A vector is keyed by `Binding.VectorKey()`, which exposes the fingerprint the AI package already computes from provider, endpoint, account, profile and data, in place of `<provider>/<model>/<dimensions>`. Test: the same model name and size on another endpoint re-embeds.
- U16 (Tasks 50, 51). Writes to purchase and warranty fields by enrichment, by an answer and by undo run the checks and the reminder invalidation an ordinary item update runs (a purchase date after the item's disposition is refused; linked warranty reminders are invalidated), called from inside the enrichment transaction. A refused date becomes a rejected change with that reason. Tests: a disposed vehicle; an item with a linked warranty reminder.

*Smaller items*

- U17 (Task 51; completes T31). When Warranty's changes are classified in the file path of the writer, that path first loads retired fields from settings as the plain path does, queues `inputs_changed` at once on a changed input without staging files a second time, and marks the stage stale when the input changed again after its one retry.
- U18 (Task 46). In the Garage capture panel a file named `.eml` is never offered as a CSV, whatever type it was sniffed as.
- U19 (limits to state in the pull request and the guide). Warranty does not use the seller or the date in its research. An item has one purchase association. Receipts restored from an archive that fail validation are read again.

**Revision 20, after the second review round on milestone 3.** Binding. A V amendment wins over U, T and everything earlier. Most answers here remove a mechanism: nothing parsed is restored from an archive, no question is re-raised, and money is allocated by one rule that cannot go negative.

*Removed*

- V1 (Task 47; replaces U5 and the archive rows of T13). An archive carries the receipt **originals** only: for each receipt its digest, file name, type, size and creation time, the blob, and its `receipt_attachments` rows. Lines, claims, parsed headers, vectors, leases and authors are not exported and not restored. Every restored receipt has state `uploaded` and is read again by the parser, so nothing an archive says about a receipt's contents is trusted, and `ValidateStored` is not built. A restored `receipt_attachments` row is kept only when the attachment it names was restored and has the receipt's digest. Items keep their purchase fields and proof attachments, which are ordinary item data. Because restored lines start unclaimed, a line may be offered again for an item that already has purchase fields; rule 6 makes that a question, never an automatic write. This is said in the guide. Test: an archive holding a crafted parsed row is accepted and the row ignored; a blob whose bytes do not match its digest rejects the archive.
- V2 (Task 50; replaces U11's supersede and re-raise). A `receipt_choice` question is never superseded or re-raised by an answer. An answer naming a line that no longer passes the checks, or whose amount or quantity under the lock differs from what the choice showed, fails with "That line is no longer available" and changes nothing; the question stays open. The card shows each choice's eligibility as it is when read. `none` is always accepted. To see new candidates a person runs the item again. No index or `AskQuestion` change is needed.
- V3 (Task 50; replaces "adopting" in U8). There is no adoption case. An answer that chooses a line gives the item a claim with a null `run_id`, replacing any claim the item has, in one transaction. The item's own current claim is left out when the line's remaining quantity is checked.

*Corrected*

- V4 (Tasks 50, 51; completes U1). `purchaseDate` and `purchaseSeller` are removed from `FeatureEnrichWarranty`'s data in `ai/requirements.go`, so they cannot be granted to it, the projection never puts them in `rc.Item.Values`, and `item_read` cannot return them. The server reads the purchase date for the expiry inside the writer. F5 is amended to match, and the requirements test and locale help are updated. **The collection's search index is unchanged, and this is the author's decision, not an oversight:** the index an administrator configures already holds every item's name, notes, serial number and seller as typed by people; it is part of the instance's own storage, not an "external search service" in the sense of the process document, which is about web search. A receipt's merchant written to `purchaseFrom` is treated there exactly as a typed one. Recorded under "Calls the author made".
- V5 (Tasks 47, 50; completes U2). The receipt directory refuses to delete a receipt while any attachment in the collection has its digest, with "Still attached to an item", so the designation lasts as long as a matching file does. Copies keep the digest. A photo with no stored digest is hashed with the existing digest routine before Identify may use it, and is withheld if that fails. `attachments_list` leaves receipt-digest photos out as well. Tests: the delete refusal; a legacy photo without a digest that is a receipt.
- V6 (Tasks 48, 49; replaces U7's mechanism). The job carries the resolved `ai.Snapshot` and calls `Snapshot.Fence` for its feature inside the transaction that saves parsed rows, a failure or vectors. `Fence` takes a small interface with `QueryRowContext`; `ent/external.go` gains `func (tx *Tx) QueryRowContext(ctx, query string, args ...any) *sql.Row`-equivalent helper built on the transaction driver's `Query`, next to the `Exec` helper that exists. A disabled connection fails the fence like a new publication does. Tests: disable without publishing, between reply and save, for parse success, parse failure and indexing.
- V7 (Task 50; completes U8). `receipt_attachments` cascades with its receipt and its attachment, as T9 says. The protection is in code: `EnrichWrite.RemoveAttachment` and `deleteAttachmentRows` refuse, with `ErrAttachmentReferenced`, an attachment that backs a claim the item still holds. Undo of a run first reads the item's claim: only when it belongs to that run does undo release it, remove the proof attachment and restore `purchaseFrom`, `purchaseDate` and `purchasePrice`; otherwise all four are left and reported as "Kept: the match was approved or changed since".
- V8 (Task 51; replaces U9's key). The grouped warranty question is `spec.QuestionOverwrite` with subject `warranty` (key `overwrite:warranty`) and a typed proposal `{termMonths, lifetime, terms, source, purchaseDate, current}`. `approve` has a branch for this subject that writes the three fields together. It is asked whenever any of `warrantyExpires`, `lifetimeWarranty` or `warrantyDetails` holds a value that would change. If any of the three fields is retired, or the proposal is invalid, the whole proposal is rejected and nothing is written.
- V9 (Tasks 48, 50; replaces U10's formula and completes it). 
  - A receipt stores `currency_exponent`, taken from the currency table when it is parsed, and all its amounts as integers at that exponent. A currency the table does not know is stored with null amounts and the note "Unknown currency"; its lines are never matched automatically and are shown as not eligible. A receipt whose stored exponent differs from the table's when a match is made is not eligible either.
  - Only a line with a whole-number quantity `Q` can be claimed, and only for a whole number of units `q`. Let `N` be the line's net amount, `b = N div Q` and `R = N mod Q`. A claim's amount is `q × b + e`, where `e = min(q, R − (sum of e over the line's other claims))`, never less than zero; the claim stores `amount_minor` and `extra`. Every amount is therefore between `q × b` and `q × (b + 1)`, the amounts of a fully claimed line total `N` exactly, and releasing a claim frees its `extra` for the next. Three minor units over five units give 1, 1, 1, 0, 0.
  - A simulated decision records quantity, amount and `extra`, and later simulations in the batch subtract all three.
  - A choice in a question shows quantity, amount and currency; V2 compares them under the lock.
  - The item's price is the amount divided by ten to the exponent, checked to be exactly representable to that many places.
  - Tests: the 3-over-5 case with release and reclaim, real and simulated; one minor unit over two units; JPY and KWD; a fractional-quantity line is not eligible.
- V10 (Task 47; MCP, completes U4 and U3). Private tools are not offered in Code Mode at all. In the enrichment agent, `validatedTool.validate` returns the fixed error for any tool marked `Private` as it does for `Web` tools; `receipt_search` and `receipt_get` are private. Tests: a Code Mode listing without the receipt tools; an extra property on `receipt_search` whose name is a canary.
- V11 (Task 47; completes U6). `AttachmentRepo.StageReceiptFile(ctx, gid, r io.Reader, until time.Time) (EnrichBlob, error)` stages with a claim that lasts until `until`; restore passes its own deadline. `repo.PublishRestoredBlob(ctx, tx *sql.Tx, dialect string, b EnrichBlob) (path string, err error)` checks the claim token and deletes the cleanup row on the restore's own transaction, under the storage lock restore already takes.
- V12 (Task 46; completes U14). The probe's code comes from a generator in the runtime's options: random in production, fixed under test options, so `aitest` and `run-enrich.sh` script the expected reply. A test with the fixed code still shows that an empty or wrong reply fails.
- V13 (Tasks 45, 46; completes U13). The moved limiter takes its timeout as a parameter: 40 seconds for Garage capture as today, 60 for receipts. `ParseNext` treats a busy limiter as transient: the lease is released and no attempt is counted.
- V14 (Task 46; completes U18). The Garage document view gains `filename`, the attachment's effective file name, and the capture panel decides CSV or message from it, so a linked `invoice.eml` titled "Brake invoice" is offered as a message and not as a CSV. Tested with a renamed linked document.
- V15 (Task 47; order of work). `Scrub` and the parser's `Validate` live in `core/receipts` and are written in Task 47 with their tests, since upload already scrubs file names; Task 48 uses them.

**Revision 21, after the third review round on milestone 3.** Binding. A W amendment wins over V, U, T and everything earlier. One reviewer found V9's arithmetic sound over 1.4 million claim and release transitions; what follows is about fitting the code.

- W1 (Tasks 48, 49; replaces V6's helper). `Snapshot.Fence` runs a conditional `UPDATE`, checks the affected rows and then reads disabled connections, so it needs both. It is changed to take `ai.FenceTx`: `ExecContext(ctx, query string, args ...any) (sql.Result, error)` and `QueryRowScan(ctx, query string, args []any, dest ...any) error`. `ai` supplies an adapter for `*sql.Tx` and existing callers use it unchanged in behavior. `ent/external.go` gains `ExecResult` and `QueryRowScan` on `*Tx`, built on the transaction driver's `Exec` (with a `*sql.Result`) and `Query`, and `repo` passes an adapter over them. The lock and revision predicates in `Fence` are not changed. Tests run the fence through both adapters on both dialects.
- W2 (Tasks 47, 50; completes V5). `AttachmentRepo.ResolveDigests(ctx, gid uuid.UUID, size int64) error` hashes and stores the digest of every attachment in the collection that has none and has that byte size, with the streaming hash the existing routine uses but without its item scope. Deleting a receipt takes the storage lock, calls it with the receipt's size, and then applies V5's check; if any such file cannot be read the delete is refused with "Attached files could not be checked". Identify, `attachments_list` and W3 use the same helper for a photo with no digest. Test: a legacy photo with no digest that is a receipt; the receipt cannot be deleted before or after the first Identify.
- W3 (Task 50; tag suggestions). The receipt-digest exclusion also applies to tag suggestions, which read product photos too: `DecisionPhotos` skips receipt-digest attachments, and a file offered before saving is hashed and dropped when its digest is in the receipt directory, before any image conversion or request. Test both paths with a recording model.
- W4 (Task 50; completes V7 and T11). `deleteEntities` (item deletion and collection wipe) deletes the matched items' `receipt_claims` and bumps the directory revision before it removes their attachments, in the same transaction, so V7's guard never sees a claim of an item that is going away. Moving attachments between items in a cable split refuses, with `ErrAttachmentReferenced`, an attachment that backs a claim its item keeps. Tests: delete a matched item; wipe a collection with matches; split a cable whose proof is recategorized.
- W5 (Tasks 47, 48; replaces V15's location and completes V1 and V11). Admission is one function used by upload and by restore: `admit.Receipt(data []byte, filename string) (kind, mime, name string, err error)` in the new leaf package `backend/internal/core/receipts/admit`, which imports only `docextract`. It applies the 25 MiB limit, decides the type from the bytes, validates the file name and scrubs it. `admit.Scrub` is the scrubber; `core/receipts` and `repo` both import `admit`, so there is no cycle. Restore reads at most 25 MiB plus one byte per receipt entry, ignores the archive's stated type and name in favor of `admit.Receipt`'s, and rejects the archive when admission fails. Test: a self-consistent archive holding a 30 MiB "receipt", an executable, and a file name with a card number.
- W6 (Tasks 48, 50; completes V9). The currency table is the configured registry the rest of the application uses, not package defaults. It is passed to `receipts.NewService`, to enrichment through `enrich.Deps`, and to the answer path, so parsing, matching, the choices shown and an answer all use one exponent. Test: an override that gives a currency three places, then a change of that override after a receipt was parsed; the receipt is not eligible (V9) and says why.
- W7 (Task 51; completes V4). Grants a Warranty assignment already holds for `purchaseDate` and `purchaseSeller` are pruned, not rejected: when settings are loaded for editing and when a draft is validated, classes a feature no longer allows are dropped from its assignment, and at run time the effective grant is the intersection with the requirement, so a published assignment made before this change keeps working with less. No republication is forced, because the change only narrows what is sent. `graph_test.go`'s assertion that Warranty sees the merchant is reversed. Tests: an old published Warranty assignment still resolves and sends neither field; the editor saves a pruned draft.
- W8 (Task 46; replaces V12). There is no injectable generator. The probe's image is drawn by the new package `ai/probeimage` from a fixed block font: `Draw(code string) []byte` and `Read(jpeg []byte) (string, bool)`, the second reading the code back by matching the same glyphs. The code is always random. The scripted test provider (`ai/aitest`, used in-process and by `run-enrich.sh` against the ordinary API binary, locally and in CI) answers a receipt probe by calling `Read` on the image it was sent. A test proves a provider that ignores the image and returns valid empty JSON fails the probe.

**Revision 22, after the fourth review round on milestone 3.** Binding. An X amendment wins over W and everything earlier. Round four raised no blocker; both reviewers found W1, W5, W6 and W8 resolved and no remaining path for receipt contents to a web-capable stage.

- X1 (Task 50; completes W4). Merging items follows the same order. When the source is to be deleted, `MergeEntities` deletes the source's `receipt_claims` before it calls `deleteAttachmentRows`, in the preview as well as the live run (the preview's transaction is rolled back as it is today), and bumps the directory revision in the live run only. With the attachment mode "move" and a deleted source, the attachments move first and nothing is removed until `deleteEntities`. When the source survives, V7's guard stands and a move of proof it still relies on is refused. Tests: preview and live give the same result for skip, copy and move with a matched source that is deleted, and the refusal with one that survives.
- X2 (Task 51; narrows W7). Only the two retired Warranty grants are pruned: `purchaseDate` and `purchaseSeller` on `FeatureEnrichWarranty`. Any other class a feature does not allow still fails validation with `assignment.data`, as the existing tests assert. `Snapshot.Lookup` compares the stored approval with `FlowID()` computed from the assignment's data as stored, and only then drops the two retired classes before `ready` checks the data, so an approval given before this change still matches.
- X3 (Tasks 47, 50; corrects W2). `ResolveDigests` matches attachments with no digest whose size is unknown or equals the given size, and writes outside any storage transaction. Deleting a receipt calls it first, then takes the storage lock and, inside that transaction, checks that no such attachment is left without a digest before applying V5's check; one that is left refuses the delete with "Attached files could not be checked". This is the order `repo_item_attachments.go` already uses for its own digest work.
- X4 (Task 50; completes W3). The create form turns each chosen picture into a JPEG before sending it, so the server never sees the original bytes. `GET /v1/receipts/contains?sha256=<hex>` (members; answers `{"contains": bool}` for the caller's collection and nothing else) lets the form check the SHA-256 of the original file, computed in the browser, before it converts it. A picture that is in the receipt directory, or whose check fails for any reason, is not sent for suggestions, and the form says "A receipt is not used for suggestions". The server-side check on what it does receive stays. A browser test picks a receipt image in the create form against a recording provider and sees no request carrying it.
- X5 (Task 47). `admit.Receipt` takes a `context.Context` first, since deciding the type of a PDF or a message runs under the preparation limits.

**Revision 23, after the fifth review round on milestone 3.** Binding. A Y amendment wins over X and everything earlier. Round five raised no blocker; one reviewer approved and both pointed at the same gap in X2.

- Y1 (Task 45). X2's pruning of the two retired Warranty grants (`purchaseDate`, `purchaseSeller` on `FeatureEnrichWarranty`) is one unexported helper in `backend/internal/ai`, called at every place a stored assignment is validated, always after the approval (`FlowID`) check and before `ready` or the requirements check: `Snapshot.Lookup`, `Runtime.buildReady` in `jobs.go` (so index repair, rebuild and pending activation still work), and the rollback path in `publication.go`, which prunes the previous revision's Warranty grants before validating it and before its impact review. Tests, each starting from a stored Warranty assignment made before this change: `buildReady` reports the index can rebuild and a rebuild runs; a pending revision activates; a rollback to that revision passes validation and its impact review lists no grant change.
- Y3 (Task 45). Pruning applies to both sides of every comparison, not only to the side being validated. An approval is first verified against the assignment's data as stored (so an old approval digest still matches). After that, the change report in `changes.go` and the fresh-approval decision in `publication.go` compare effective grants and flow digests computed from pruned copies of the active and the target assignment. Two assignments that differ only by the retired Warranty grants are therefore equal: no Warranty change is listed, `Flow.Changed` is false and no renewed consent is asked. Tests, for an ordinary draft publication and for a rollback, each between two otherwise identical Warranty assignments stored before this change: the report lists no Warranty change, `Flow.Changed == false`, and Apply succeeds without a new approval.
- Y2 (Task 49). The merge method X1 means is `(*EntityRepository).Merge` in `repo_entity_merge.go`; its dry run, its `move` path and `disposeMergedSource` are the three places X1 names.

**Revision 24, before milestone 4 (Value, Tasks 54 to 58).** Binding. Written against the code after milestones 1a, 1b and 2 and against milestone 3 as amended. A Z amendment wins over the task text and over earlier letters where they touch Value. No Z amendment changes milestone 3.

*Decisions the author made (Z0).*
- Sources: eBay Browse (kind `asking`), PriceCharting (kind `guide`), Discogs marketplace statistics (kind `guide`, because a statistic is not an offer). Nothing produces `sold`; the kind is removed from the type, the schema and the labels until a source exists. A source whose documentation or terms do not support this use is left out and named in the pull request.
- What the model sees: the identity fields the assignment grants (name, manufacturer, model number), and two new optional grants on `FeatureEnrichValue`: `quantity` (the number) and `relatedItems` (the names of the parent and of direct children, each checked by the guard, no values, no locations). No notes, description, serial, asset id, location, photo, seller, purchase date or price, receipt data, claim, custom field, or earlier justification. The existing `condition` grant sends nothing in this milestone: Homebox has no typed condition field, and notes are never cut down into one. Old approvals stay valid because both new grants are optional and off.
- Date: the UTC calendar date from the injected clock (`Deps.Now`), fixed when the research attempt finishes and kept through a later approval.
- A value with no listing is allowed only with a limitation, is labeled "Limited evidence", and always goes to a person (question kind `value_note`, subject `limitation`).
- A proposal equal to the stored value, date aside, settles as agreed with no write and no date change.
- Revaluation reopens only estimates with a date strictly older than the cut-off; undated values are left out; a `search_exhausted` result stays remembered until the item's inputs change or someone forces the stage.
- The revalue action counts at preview and selects again at submit; the batch page shows what was actually selected. No selection digest.
- No migration: the three item columns, the stage, decision and question JSON and the source secret storage already exist. The next free number after milestone 3 is 56.

*Task 54.*
- Z1. Step 1 stays a gate: Context7 first, then each provider's own documentation for endpoint, auth, currency, units and terms, with one sanitized sample per source under `testdata/`. The endpoints in the task are unverified recollection.
- Z2. Constructors take `sources.Requester`, not `*http.Client`: `NewEbay(r sources.Requester, id, secret func(context.Context) (string, error), marketplace string)`, `NewPriceCharting(r, token func…)`, `NewDiscogsMarket(r, token func…)`. Keys resolve lazily, so preparing or recalling a stage makes no call. `Listing.Kind` is `asking` or `guide`; `Price` becomes `AmountMinor int64` with `Exponent int` and `Currency`; `CostMicros` is dropped. `Research` (`enrich/types.go`) gains `Listings []sources.ListingSource`, built in `(*Runner).research` with the 30 s, 8 MiB client.
- Z3. Billing and rates come only from `sources.Catalog()`: entries `ebay`, `pricecharting`, `discogs_market`, each with disclosure text, a rate and a `Free` or `PerCall` policy taken from the verified terms. Every hop, token calls included, is reserved under its source name by the existing client; nothing reserves a second time. Reservation, ceiling, cancellation and busy errors pass through unchanged. Tests: refusal before any transport, one source failing while another answers, no double charge.
- Z4. Safety: `Guard.Check` runs on the query before anything else, token acquisition included. API origins are fixed constants; returned URLs must be `https` on the provider's own listed hosts, else the listing is dropped. Tests use `sources.TestTransportKey{}` and assert: a query holding a serial never leaves; no credential in a URL, log or error; token fetched once and reused until 60 s before expiry, cached per collection and credential version; a 401 yields an error naming the source and nothing else.
- Z5. Tool `listings_search` is registered in `RegisterTools()` as a web tool with the closed schema `{query: string, source?: enum of configured sources}`; it is exposed and callable only for `StageValue`, only when a listing source is configured and enabled for the stage (`enabled(rc, stage, name)`), at most 10 listings per source, ordered by source then position, under the 60,000-byte cap.
- Z6. Proof. `Retrieved` gains attempt-local listing records: `AddListing(l sources.Listing) string` returns a handle (`L1`, `L2`…), `Listing(handle string) (sources.Listing, bool)`. The tool returns handle, source, kind, title, condition, amount, currency and URL. A proposal cites handles, never URLs or prices; the writer copies URL, amount, currency and kind from the record. A search hit, a page read or a mention proves no price. Tests: unknown handle rejected; a handle from another attempt rejected; the model cannot change a price or relabel a kind.
- Z7. Keys. One mapping `sources.Credentials(name) []string` drives validation, save, delete and display: `ebay` needs `ebay_client_id` and `ebay_client_secret` (both or neither), `pricecharting` needs `pricecharting`, `discogs_market` uses the collection secret `discogs` and, only when that is unset, the operator's `Barcode.TokenDiscogs`; never a fallback after a failed decryption. Secrets are stored with `ai.Runtime.Protect`/`Reveal` as today (no seal key required). `ebay` has option `marketplace`, validated against a fixed list, default `EBAY_US`.
- Z8. Settings page: a "Listings and price guides" group; listing sources offer only the Value stage under "Used by"; Value becomes a choice on Exa, Kagi, fetch and `browser_run`; the eBay key pair shows one status; existing consent is unchanged on upgrade. Unit tests for the editor (partial key pair refused with `key_pair`), locale strings in sentence case.

*Task 55.*
- Z9. `Result` gains `Value *ValueProposal`. `ValueProposal` is `{amount: string (decimal), basis: asking|guide|mixed|limited, listings: []string (handles, at most 3), limitation, adjustments: string, scope, ownership}` with lower-camel JSON tags; `sold` is gone. `CheckValue(p ValueProposal, snap ValueSnapshot, rc *RunContext) (Valuation, error)` returns validated data (amount in minor units, basis derived from the cited records, composed justification) or a server-worded rejection; the model writes no question text. `basis` given by the model must equal the derived one or the result is rejected. The test helper `date(...)` is `types.DateFromString`.
- Z10. Money. The amount is parsed to minor units with the injected currency registry (`Decimals(code)`), in the collection's currency; negative, more decimals than the currency has, overflow or an unknown currency is rejected. Purchase-price equality compares minor units and only when `PurchasePriceKnown` or the price is nonzero. The amount is for the whole record; code never multiplies by quantity and never converts currency. Listings in another currency are named in the justification. Tests include JPY, KWD, a known free purchase and an unknown zero.
- Z11. Writer path. `Apply` gets a Value branch inside the existing lease transaction before the generic field pass. It requires `StageValue`, exactly one proposal when the result is `verified`, none otherwise, and rejects any change, ask, file or claim on a Value result. A new `(*EnrichWrite).SetMarketValue(amount float64, day types.Date, justification string) error` does one checked update of the three columns with `HistoryBasis` set first; `RestoreMarketValue` stays for undo. Children, purchase fields and custom fields are never touched. Dry runs classify identically and write nothing.
- Z12. Under the lock the writer re-reads the item, its currency, its purchase price and its parent and children (`ValueSnapshot`), whatever the item's revision says, because Purchase may have committed after Value was evaluated. If the private snapshot hash differs from the one taken at preparation, the existing one-retry-then-review rule for changed inputs applies. Value gains no dependency on Purchase.
- Z13. Classification compares the canonical triple `{value, date, justification}` as history stores it; nil differs from zero. Empty applies. Enrichment's own latest unedited value is replaced. Anything else, a family-level result on a non-empty value included, is a question `overwrite:marketValue` (apply, keep). Same amount and justification basis as stored: agreed, no write. Employer ownership and `included_in_parent` require amount 0 and a non-empty reason before any shortcut.
- Z14. Questions. Kinds and subjects: `value_note:same_as_purchase`, `value_note:limitation`, `value_note:children` (text gives the count and sum of valued direct children), `overwrite:marketValue`. When several apply, one question is raised, kind `value_note` if any note reason applies, listing every reason. `QuestionValueNote` wording is added to `writer_questions.go`. A `value_note` answer needs a note of 1 to 500 characters for apply and for skip, as the repo already enforces.
- Z15. Answers. The question stores a server-made proposal (validated listings, triple at proposal time, latest history id, snapshot hash, research date), protected like other proposals. `Answer` dispatches Value before the scalar path, rechecks under the lock, and on any difference fails with "The item changed since this value was researched" without writing or closing. An applied answer composes the justification with the person's note, keeps user provenance, and settles the stage through the existing path. No second approval can bypass the first question.
- Z16. `ComposeJustification` counts bytes, because the column's limit of 1,000 is in bytes. Order: heading line ("Family-level best guess. " prefix when family; labels "Asking prices", "Price guide", "Asking prices and price guide", "Limited evidence"; ", as of <date>."), the employer sentence when it applies, the person's note when present, foreign currencies named, up to three URLs or "Limitation: <text>". Adjustments fill what is left and are cut on a UTF-8 boundary; if the fixed parts alone do not fit, the result is rejected. The task's example string keeps its shape. Tests: multibyte text, long URLs, a 500-character note.
- Z17. Evidence and free text: every cited handle resolves (Z6); `limitation` and `adjustments` pass the guard and may not contain a URL; evidence shown with a question comes from the records.
- Z18. History, verify and undo: one history row per valuation; `verify` reads the triple back; undo restores null, zero or the earlier triple, refuses after an intervening edit as for other fields, forgets the Value memory, and does not touch receipt claims. Both dialects.

*Task 56.*
- Z19. Registration: `enrich.Register(value())` in `stages.RegisterAll`, with `Stage: StageValue`, `Feature: ai.FeatureEnrichValue`, `Owns: ["marketValue"]`, tools `item_read`, `listings_search`, `web_search`, `page_read`, `Limits{MaxTurns: 20}`, embedded instructions, its own closed result schema (state, reason, and `value` required exactly when `verified`) and `Inputs`. `FamilyRule`, `Files`, `Restore` and `Run` stay nil.
- Z20. Inputs replace the task's list with Z0's. The prompt and `item_read` carry only granted fields; the private snapshot (Z12) lives on `RunContext` outside `Item.Values`, `Text` and `Extra`, and is part of the stage fingerprint without the day. `ai/requirements.go` gains the two optional grants with their locale strings and consent text; `ModeDefault` narrowing and escalation follow the existing path. `TestValue_InputsCarryParentAndChildValues` becomes `TestValue_PromptCarriesRelatedNamesOnlyWhenGranted` plus `TestValue_PrivateSnapshotNeverReachesTheModel` (prompt, `item_read`, tool arguments, replay and outbound requests, with purchase-price and receipt canaries).
- Z21. Settlement is enforced in the writer's `finish`, not in `Settle`: a `verified` result with a rejected proposal ends `retry`; asked ends waiting; applied or agreed ends `verified`; `search_exhausted` needs a reason of at most 300 characters and at least one recorded `listings_search` or `web_search` call in the attempt, else `retry`. No configured listing source and no web search enabled ends `not_applicable` with "No value source is enabled". One `DecisionChange` for `marketValue` is recorded per valuation in applied, asked, agreed or rejected, never three.
- Z22. Profile test: none of its own; the single Enrichment test covers Value. Tests: direct, default and disabled assignment; narrowed escalation.

*Task 57.*
- Z23. Age. `Definition.Skip` for Value vetoes the memory skip when the stored value's date is strictly before `today − RevaluationDays` (UTC, `Deps.Now`), for a remembered `verified` result only. `RevaluationDays` 0 turns the veto off. `SkipByMemory` keeps its signature. `TestSkipByMemory_ValueReopensByAge` is written against recall with a stale estimate. The check repeats under the lock on restore.
- Z24. `(*EntityRepository).StaleValueIDs(ctx, gid, before types.Date, limit int)`: the group's items that are not locations, sold, archived or templates, with a non-null amount (zero included) and a date strictly before `before`, ordered by date then id. Test on both dialects with a foreign group, ties, null dates and the cap.
- Z25. Service and routes. `(*EnrichService).StartRevaluation(ctx, c EnrichCaller) (repo.EnrichBatch, error)` in `service_enrich.go`: any member; reads the saved settings from the repo; refuses with a validation error when the age is 0, when nothing is stale, or when Value has no usable model; delegates to `Start` with the ids (at most 5,000), `Explicit: false`, `Stages: [value]`. `GET /v1/enrichment/revalue` returns `{count, capped}`; `POST /v1/enrichment/revalue` starts and returns 201 with the batch; the POST uses `enrichActionMW`. Tests: auth, origin, another tenant, no model. `frontend/lib/api/classes/enrich.ts` gains both calls.
- Z26. Settings page: beside the age field, "Revalue N stale estimates" (singular and plural strings), disabled while the form is unsaved, when N is 0 or Value is off; confirming starts the batch and opens it. The ordinary start dialog is unchanged.

*Task 58.*
- Z27. Acceptance fixtures get opt-in Value routing with its own scripted responses, the currency registry, a fixed clock and listing sources on the test transport. The four tests stay; `EveryValueHasDateBasisAndSource` answers the limitation case before reading it back; `DeadEndRemembered` asserts no second attempt and a new one after the model number changes. Added: `TestAcceptance_ValueStaleApprovalFails`, `TestAcceptance_ValueDryRunWritesNothing`, `TestAcceptance_ValueUndo`, `TestAcceptance_ValueIgnoresInjectedListingText`.
- Z28. Item panel: `ItemStatus` gains a typed `value` summary (amount, currency, basis label, date, justification lines, verified links) taken from the item and the checked proposal; the panel shows saved value and last attempt separately, escapes all text, renders only the verified `https` links, and refreshes after an answer or undo. `QuestionCard` shows amount, currency, reasons and evidence for Value questions and requires the note. Unit tests for both components.
- Z29. Browser spec `frontend/test/e2e/enrichment-value.enrich.browser.spec.ts` uses the limitation flow offline: note required, panel line, stale count, revalue start, batch page, undo. Screenshots of the Value line, a Value question and the revalue action go in `docs/superpowers/screenshots/m4/`.
- Z30. Checks: the task's five commands plus `task test:e2e:enrich`, the race run of `./internal/enrich/...`, and the PostgreSQL run of the repo tests. Commits stage files by path; `git commit -am` in Tasks 54 to 57 is not used. Docs extend `user-guide/enrichment.mdx`: what a value means, the three sources and their labels, why there are no sold prices, what the model is and is not shown, revaluation.

**Revision 25, before milestone 5 (Full Inbox, then profiles, Tasks 59 to 65).** Binding. Written against the code after milestones 1a, 1b and 2 and against milestones 3 and 4 as amended. An AA amendment wins over the task text and over earlier letters where they touch these tasks. The milestone ships as two pull requests: 5a is Tasks 59 and 60; 5b is Tasks 61 to 65.

*Decisions the author made (AA0).*
- The Inbox has five source groups for people (enrichment, maintenance, Garage, warranty, capture). The two enrichment id prefixes (`enrichment:`, `enrichment_failed:`) stay as they are, so old dismissals and links hold; grouping is in the web app only.
- Days are UTC calendar days from the request clock. A snooze lasts until the same time seven days later and is shared by all members.
- Dismissing a capture entry deletes that draft, is labeled "Discard draft" and asks for confirmation. It never deletes a receipt or an original.
- Generic Inbox actions are REST and web only. MCP keeps the enrichment and receipt tools it has.
- Duplicate check by code: after Identify, an item whose normalized serial number is non-empty and equal to that of another active item in the same collection raises one duplicate question per pair. The same product alone is never a duplicate. Nothing merges.
- Record runs as two conversations: public research with web tools and only public inputs, then a private decision with no web tool. Description, notes, tag names and custom field names and values never enter a web-capable conversation in any stage.
- New sources are off until an owner enables them. A source whose interface, terms or license cannot be confirmed is left out and named in the pull request.
- Cable: a profile is created only through a question; endpoints are proposed only at creation; existing topology is never replaced.
- Garage never sees the VIN or frame number. Identify keeps the one VIN decode. Recalls are a separate source, `nhtsa_recalls`, sent make, model and year only, and are shown as possible matches.
- A Garage result may archive a schedule while its description change waits as a question.
- The live run of at least 50 items on the owner's instance is the owner's to do. The pull request lists it as pending and the scripted gate does not stand in for it.
- No new model-profile table, settings page or feature id: "profiles" here means the Cable and Garage item profiles. `enrich.cable` and `enrich.garage` already exist as features.

*Task 59.*
- AA1. Composition. The four sources are methods on `services.InboxService` (`service_inbox.go`), registered beside the two enrichment sources as `InboxSource` functions; `NewInboxService` also takes the Garage service. Pure projection functions and their unit tests live in `core/inbox` (`source_maintenance.go` and so on) and import nothing from `services`. Integration tests live in `services` and `app/api`.
- AA2. Signatures: `Act(ctx, c EnrichCaller, id, action string, now time.Time) error`, `Snooze(ctx, c EnrichCaller, id string, until, now time.Time) error`, and `Dismiss` gains `now`. All three list the caller's entries with the same clock, find the entry by its whole id, and require the action to be one the entry advertises; otherwise "That entry is no longer available". They then check the underlying record again before changing it. A question entry cannot be dismissed, snoozed or acted on; answers keep their own route.
- AA3. Storage. Migration `20261231000056_inbox_snooze.sql` in both dialects (recheck the number at merge), adding nullable `until` to `inbox_dismissals` (`field.Time("until").Optional().Nillable()`), with Down. `Dismissed(ctx, gid, now)` returns rows where `until` is null or later than `now`. A snooze or dismissal over an expired row replaces it, actor included, in one statement; a permanent dismissal is never replaced by a snooze. `List` never writes. Tests: fresh and upgraded schema, old permanent rows, expiry at equality, a second member snoozing again.
- AA4. Maintenance. A clocked `GetAllMaintenanceAt(ctx, gid, filters, now)` wraps the existing query. Entries: status scheduled, a scheduled date on or before today, not completed. Done is offered only for entries `Complete` accepts (not linked to a service visit or appointment); linked ones offer Open. `Complete` returning false makes `Act` fail with the stale message. Tests: midnight, undated, future, linked, completed elsewhere.
- AA5. Garage deadlines. No `OpenDeadlines` table scan. A read-only `(*GarageRepository).ReminderNotices(ctx, gid, now) ([]GarageDeadlineRow, error)` reuses the schedule snapshot, `pendingReminderAppointments` and `itemReminderNotices`, keeps stages `due` and `check_reading`, respects quiet-through, and never claims or delivers. `GarageDeadlineRow.ID` is a UUIDv5 of group, item, source and occurrence, the same before and after a delivery. The source returns nothing unless `GarageService.RemindersAllowed` is true; it does not need a notifier. Tests: zero claims, stable id after delivery, disabled, paused, stopped.
- AA6. Warranty. `(*EntityRepository).WarrantiesExpiringBetween(ctx, gid, from, to types.Date) ([]WarrantyRow, error)` with `WarrantyRow{ID uuid.UUID; Name string; Expires types.Date}`: active items (the vehicle predicate included), not lifetime, expiry in `[from, to]`, whatever the notifier opt-in says. Garage terms come from `GarageWarrantyOverview` on the same clock, only when Garage reads are allowed, only unexpired and not superseded. An item whose warranty is linked to a listed term appears once, as the term. The lead is `EnrichRepository.Settings(ctx, gid).WarrantyLeadDays`, read inside the service; members never see settings. Tests: the task's three, 0 and 60 day leads, linked term once, Garage off.
- AA7. Capture. `(*GarageRepository).CaptureDraftsForGroup(ctx, gid, now) ([]CaptureDraftRow, error)` with `CaptureDraftRow{ID, ItemID uuid.UUID; ItemName, Task string; CreatedAt time.Time}`: unexpired drafts on active items of the group, at most 200. Shown and acted on only for callers the Garage capture routes would admit. Discard resolves the item on the server and calls the service's `DismissCaptureDraft`. Test: the draft is gone, the receipt and original remain.
- AA8. HTTP. `POST /v1/inbox/snooze` `{id, days}` (days 1 to 30; the web sends 7) and `POST /v1/inbox/act` `{id, action}` sit with the existing Inbox routes under `userMW` and the origin check, with swagger annotations; errors go through `inboxError`. The Taskfile's swag source list gains `internal/core/inbox` if types there are exposed. `Action.Kind` gains `complete`, `snooze` and `discard`.
- AA9. Exit test `TestInbox_AllFiveSourcesInOneList` lives in `services`: five groups from six id prefixes, ordering by time then id, every advertised action exercised once, and `Count` equal to the list length.

*Task 60.*
- AA10. `frontend/pages/inbox.vue` gets a source filter with counts computed before filtering (All, Enrichment, Maintenance, Garage, Warranty, Capture), a filtered-empty state distinct from load failure, and a reset on tenant change. `lib/api/classes/inbox.ts` gains `act` and `snooze`; `use-inbox.ts` gains the branches. Writes are disabled offline and read-only. A row is removed only after success; a stale reply reloads the list. `useRefreshInboxCount` runs after every write.
- AA11. Question entries keep their existing answer path, notes, evidence, the 409 on a changed proposal, the receipt choices of milestone 3 and the Value questions of milestone 4.
- AA12. Links: maintenance to `/maintenance`; Garage reminder to `/garage/{id}?tab=service`; capture to `/garage/{id}?tab=more&section=imports&draft={id}`, where the capture panel selects that draft once and shows "That draft is no longer available" when it is gone; warranty to `/item/{id}`.
- AA13. The warranty lead control already exists on the settings page; the task adds a unit test for it and no second field.
- AA14. Browser spec. `inbox-sources.browser.spec.ts` seeds two due maintenance entries and one item whose warranty ends in 10 days: Done on one (Maintenance shows it completed), Snooze on the other (gone after reload and for a second member), Dismiss on the warranty, badge count after each. Screenshots in `docs/superpowers/screenshots/m5/`.

*Task 61.*
- AA15. All four functions take `sources.Requester`, are reached through `Research`, and are metered and guarded by the existing client. Step 1 stays a gate per source (Context7, then the provider's documentation and terms). MusicBrainz gets a descriptive agent string without personal details and a process-wide limit of one request a second. Tests use the test transport only.
- AA16. IGDB uses milestone 4's `sources.Credentials` mapping (`igdb_client_id`, `igdb_client_secret`, both or neither); its token is cached per collection and credential version.
- AA17. The keyed lookups run in Identify's `prelookup`, each only when its source is enabled: Open Library for a valid ISBN-13 barcode (978 or 979), MusicBrainz for another valid GTIN, Rebrickable when the model number matches `^\d{3,7}(-\d)?$`. Results are recorded with `Retrieved.AddLookup(source, fields…)` per field actually returned. `SearchIGDB` returns a slice, so "not found" is an empty slice. `games_search` is a registered web tool `{title}`, exposed only to Identify with IGDB enabled; a returned URL is not a fetched page.
- AA18 (duplicate check, deferred from 1b). `backend/internal/enrich/duplicates.go`: `FindDuplicates(ctx, tx, item) ([]uuid.UUID, error)` runs in the writer after Identify applies, per AA0's rule, at most 5 candidates, oldest first. It raises `QuestionDuplicate` with subject the candidate id, choices yes and no, links to both items, and no candidate data in any prompt. For a model-proposed duplicate the writer checks at write and at answer that the candidate is another active item of the same collection, else rejects. An answered pair is remembered and not asked again unless either serial changes. Tests: same serial, same product different serial (none), another tenant, archived candidate, deleted before answer, dry run, rerun.
- AA19 (public inputs, deferred from 1b). `enrich.PublicInputs(in Inputs) Inputs` is the single allowlist for every web-capable conversation and for `item_read` inside one: name, manufacturer, model number, the identity record, barcode when granted, and photos under the existing isolated rule. No description, notes, custom fields, tags, location or serial. `ai/requirements.go` keeps the `description` grant for the private Record decision only; the consent text says so. Private values stay in the snapshot for stale checks, fingerprints and moves. Tests assert request bytes for both operations, with and without photos, on escalation and on replay, with canaries in description, notes, tag names and custom fields.
- AA20 (Record isolation, deferred from 1b). Record's `Converse` runs `RunStage` twice under the stage's shared turn, time and cost limits: research (web tools, `PublicInputs`, result schema `{facts: [{claim, handle}]}` citing retrieved pages) and decision (tools `item_read`, `tags_list` and the custom field tool only; inputs are the granted private fields, the tag tree and the facts). Nothing from the decision conversation returns to research, and a retry starts at research. Both transcripts are kept. The writer checks tag ids and custom field refs as today. The same rule removes custom field names from the Cable stage's web conversation.

*Task 62.*
- AA21. Step 1 is a gate: the USB and PCI ID lists ship only if their license allows redistribution, with the license text beside them; otherwise `hardware_id` is left out. `hardware_id` takes `{bus: usb|pci, vendor, product}` with 4-digit hex strings, answers from the embedded data with no network and no catalog entry, and is exposed to Identify and Drivers only.
- AA22. `FCCRecord{ID, Grantee, Product, URL string}` and `FirmwareRecord{Name, Vendor, Version, URL string}`; functions take `sources.Requester`. `fcc_lookup` accepts only a syntactically valid FCC id. Tools are registered in `RegisterTools()` and gated explicitly in `researchAvailable`: `repair_guides` to Documents, `fcc_lookup` to Identify, `firmware_metadata` to Drivers. The file stages are built by `fileDefinition` in `stages/files.go`; there is no `documents.go` or `drivers.go`. A test pins the stage and tool matrix.
- AA23. Guide and firmware results are leads. A file still needs page proof, a trusted host or a labeled link, and the model match of milestone 2. Nothing is executed or flashed.

*Task 63.*
- AA24. Applicability is decided before any paid call: `CableAccess(ctx, gid, false)` refused or cables off ends `not_applicable` "Cables are not enabled"; another error fails the stage; no profile and a category that does not normalize to cable ends `not_applicable`. The run carries the cable actor (`WithCableActor`), also on answers and undo.
- AA25. Model inputs: `PublicInputs` plus, from an existing profile, kind, length, colors, construction, shielding, jacket, rating and connector definitions from the public catalog. No test results, installations, stock, host or photo links, labels or free text. `cable_profile` and `cable_catalog` check access on each call. 16 turns.
- AA26. Proposals are typed and validated as a complete `cables.Profile` before any save. `lengthEvidence` is set by code to `manufacturer` with an accepted manufacturer length and never lowers `measured` or `marked`.
- AA27. Endpoints: a creation proposal for a non-spool carries 2 to 128 endpoints with catalog connectors; the server makes the endpoint ids; no host or photo links. On an existing profile `cable:endpoints` is never applied or asked. `TestCableRule_EndpointsOnlyWhenNoneExist` becomes `TestCableRule_EndpointsOnlyAtCreation`.
- AA28. Save. `SaveCableTx(ctx, tx, gid, id, in CableSave, autoAsset bool)` is extracted from `SaveCable` and reached through `EnrichWrite.SaveCable`, inside the writer's transaction, with the revision read at evaluation as `ExpectedRevision` (0 for creation), the attempt id as request key, `autoAsset` false, and the event published once after commit. An answer uses a key derived from the question id. All accepted fields go in one save; a revision conflict writes nothing and raises one question.
- AA29. Creation and conflicts are server-made proposals: question kind `profile`, subjects `cable:create` and `cable:conflict`, showing a readable diff. Approval rechecks rights, revision, catalog and proof; a stale one fails with "The cable changed since this was proposed". Dry runs write nothing.
- AA30. `TestCableRule_ExistingTestsUntouched` asserts results, evidence and topology identical and the revision advanced by one. Added: denied access, mixed lot ends unresolved, repeated apply, rollback, undo.

*Task 64.*
- AA31. The VIN rule in the task is withdrawn (AA0). `TestGarage_VINOnlyWithSourceAndGrant` becomes `TestIdentify_VINDecodeGateMatrix` and `TestGarage_NeverSeesVINOrFrame` (prompt, tools, replay, outbound requests and redirects).
- AA32. Applicability before any paid call: Garage enabled, not stopped, the item editable and holding a vehicle profile; otherwise `not_applicable` with the reason. `vehicle_read` returns the seven description fields, kind and capabilities only. `VehicleDetail` is never serialized to a model.
- AA33. Save. `PatchVehicleDescriptionTx` through `EnrichWrite`: lock, compare the revision read at evaluation, merge only the seven owned fields into the stored vehicle, run `reviewVehicle` on the transaction's client, and on a warning or conflict raise one question (`profile`, `vehicle:conflict`). Garage command restrictions and the emergency stop are checked again here, on approval and on undo.
- AA34. Recalls. Step 1 confirms the API and saves a sample. `Recalls(ctx, r sources.Requester, make, model string, year int) ([]Recall, error)` with `Recall{Campaign, Component, Summary, URL string}`; source `nhtsa_recalls` with its own enablement; no request without make, model and a year between 1950 and next year. At most 10 summaries of 300 characters are stored as a typed `Recalls` list on the stage outcome and shown, escaped, in the item panel as "Possible recalls for this model year". No issue is created.
- AA35. Schedules. Garage joins the stages allowed the stager and `download`, with `Files` wired for category `maintenance_schedule` only, the trusted-host rule, caps, cleanup and undo of milestone 2, no `archive_find`, no product cache, no plan or reminder. The writer's mixed path of milestone 3's Warranty is extended to Garage: fields and files in one transaction, a pending description question not blocking a verified schedule. `TestGarage_NeverCreatesSchedulePlans` also asserts the document exists.

*Profiles, both tasks.*
- AA36. History uses the existing profile hooks, one path: one created marker for a creation, field diffs with the enrichment actor and basis for edits, identifiers masked as today, no duplicate rows. `verify` reads the profile back inside the transaction. Undo restores the newest enrichment change as a group and refuses when a later edit, test result or dependency exists. Tests cover a person's write and an enrichment write.
- AA37. Memory. The stage fingerprint includes the profile revision, the catalog revision for cables, and the access state; a committed write folds its new revision back so the next batch skips. Profiles, VINs and receipts never enter the product cache.
- AA38. Registration and settings. Cable and Garage are added to `RegisterAll` after Value and before Verify, with typed schemas and embedded instructions; model selection uses `Models.For` as for other stages. The settings page's source and stage matrix gains each new source with its allowed stages; the server enforces the same matrix in settings validation. Strings are sentence case.

*Task 65.*
- AA39. Step 1 command: from `backend`, `go test -race -count=1 ./internal/enrich/... ./internal/core/receipts/... ./internal/core/inbox/... ./internal/core/services/... ./internal/data/repo/... ./app/api/...`, once without `TEST_POSTGRES_URL` and once with it; skips are reported. The scenario map's tests must each have run. Added acceptance tests: `TestAcceptance_CableProfile`, `TestAcceptance_GarageDescriptionAndSchedule`, `TestAcceptance_DuplicateBySerial`, `TestAcceptance_RecordPrivateFieldsStayPrivate`. A test asserts all ten stages are registered and that the fixtures ran them.
- AA40. `TestAcceptance_NoSilentOverwrite` is a helper every acceptance fixture calls before its database is dropped, not a later scan: for each item it walks history in order and fails on an enrichment row that replaced a non-empty value unless the row before it for that field was enrichment's, an applied answer for that exact proposal exists, or the basis is the AI Researched move. Negative controls: Keep, a stale answer, an answer for another field.
- AA41. Step 2 is recorded as pending for the owner (AA0). Step 4 runs `task pr`, `task test:e2e` and `task test:e2e:enrich`. Profile browser scenarios go in `*.enrich.browser.spec.ts` with their own scripted stages.
- AA42. Docs are updated in place: `inbox.mdx` (five sources, shared snooze, discard draft), `enrichment.mdx` (Cable, Garage, every source with what it receives, duplicate questions, the two Record conversations, troubleshooting by state and reason), the bundled skill. Screenshots: full Inbox, a cable panel, a vehicle panel. Commits stage files by path.

**Revision 26, after the first review round on milestone 4.** Binding. An AB amendment wins over Z and the task text.

*Reading and locking the item's relatives.*
- AB1 (Tasks 55, 56). `EntityOut.Children` holds locations only, and a parent may be a location, so Value does not use them. `ValueRelatives(ctx, client, gid, id) (ValueRelatives, error)` in `repo_enrich_value.go`, used at preparation and through `EnrichWrite`, returns the parent when it is an item (entity type present and not a location) and the direct children that are items, ordered by id, each with name, its own protected identifiers, and its worth. A child's worth follows `repo_owned_items.go`: the estimate when set (an explicit zero is zero), else the known purchase price. `included_in_parent` is rejected when there is no item parent. A location never appears in `relatedItems` or the snapshot. Tests on both dialects with real rows: location parent, purchased-only part, part marked included.
- AB2 (Tasks 55, 57). Locks. Before the writer's ordinary target lock, `EnrichWrite.LockValueSet(id)` locks the target, its item parent and its item children in ascending id order (`FOR UPDATE` on PostgreSQL), then reads membership again; if membership changed while waiting it releases and repeats once, and a second change is treated as changed input. The group's currency and its exponent are read in the same transaction. This order is used by apply, by approval and by restore, and comes before the locks of M14 and T25. A stored proposal carries currency and exponent; if either differs now, it fails as stale and is never read in the new currency. PostgreSQL tests: concurrent child edit, reparenting, currency change, a parent job and a child job started together (no deadlock).

*What reaches the model and what comes back.*
- AB3 (Task 56). A relative's name is sent only if it passes the target's guard and a guard built from that relative's own identifiers (serial, asset id, VIN and frame where present); a failing name is left out, not masked. Value's prompt projects exactly name, manufacturer and model number from identity, nothing else `addIdentity` carries. Canary tests with identifiers only in a relative, on both operations, on escalation and with an override.
- AB4 (Tasks 54, 56). A listing is recorded and shown only if its title, condition and URL pass the guard and the URL has no user info and no credential-like query parameter; otherwise it is dropped. A rejected Value `submit_result` answers with the fixed text "Invalid result", and replay scrubbing covers rejected Value submissions and `item_read` calls as it covers web calls. Tests read every later request in both formats, opaque items included, and the question's evidence.
- AB5 (Tasks 54, 56). Currency. The prompt states the collection's currency code and its number of decimals. `ValueProposal` gains `currency`, which must equal the collection's or the result is rejected. `listings_search` returns each amount as an exact decimal string with its currency. When the item's quantity is above 1 and the `quantity` grant is off, the result is not applied on its own: it raises `value_note` with reason "This record holds N units; the estimate may be for one." Tests: USD and JPY collections given the same USD listing; the quantity case, with no purchase data disclosed.
- AB6 (Task 58 and the item page). The valuation justification is rendered as escaped plain text with line breaks everywhere it appears, the existing row in `frontend/components/Detail/ItemShell.vue` included, which stops using the Markdown component for this field; verified links are listed separately. Tests: HTML, a Markdown image and a Markdown link in the model's text and in an approval note produce no element and no request.

*Money.*
- AB7 (Task 55). The three columns are floats. An amount is accepted only if minor units → float → minor units returns the same number (V9's check), at write and at approval. Existing purchase prices and children's worth are converted to minor units with the same check; a value that does not convert makes the comparison "unknown", which asks. Child totals use overflow-checked addition. The private snapshot includes currency and exponent. Tests: JPY 9007199254740993 rejected, 0.29, KWD, a changed registry override.
- AB8 (Tasks 55, 56). Dry runs. The simulation overlay of T29 and U1 carries Purchase's applied price and its known flag to Value's snapshot, comparison, recall and stale checks; asked and rejected changes are not carried. One scripted test runs in both modes and gets the same classification, including a known free purchase.

*Evidence.*
- AB9 (Tasks 54, 55). A value applies on its own only with at least one cited record of kind `asking` whose URL matches that provider's item-page pattern (not a search or statistics page). A result citing only `guide` records gets the limitation "Based on a price guide, not a current listing." from code, basis label "Price guide", and goes to a person like any limited result. `limitation` and `adjustments` are rejected when they contain a URL, a currency amount, or the word "sold". Tests: guide only, statistics URL, search-page URL, invented price in the text.
- AB10 (Task 54). Handles are `L` plus 8 random hex characters, unique to the attempt, registered only for records actually returned within the tool's size limit, and usable only from the turn after the one that returned them. Tests: escalation, same position in two attempts, a guess in the same turn, a record cut by the limit.
- AB11 (Tasks 55, 58). Provenance. The history row's source stores the checked valuation (handles resolved to URL, amount, currency, kind; basis; research day). `ItemStatus.value` shows verified links only when the newest history row for the value carries that record; after a person's edit or an import it shows plain text. `core/inbox/source_enrichment.go` formats Value questions (amount, currency, reasons, limitation) instead of printing JSON, with a unit test. Covered: a later dry run, a skipped run, an approval, undo.

*Writer.*
- AB12 (Task 55). The Value branch runs before the writer's shortcuts for a missing state, retry and not applicable. The state must be explicit. `fieldAllowed` accepts `marketValue` with a nil ref for `StageValue` only; `answerDefinition` gains the Value case so answers work without registering stages. Retired-field rules apply at write (attempted and current) and at approval (current). Automatic writes record history basis `inferred`; approvals record `enrich_answer`; the valuation label is separate from both. Tests: the field retired during research, and before approval.
- AB13 (Task 55, replacing part of Z0 and Z13). "Agreed, no write" applies only after `CheckValue` and every note reason pass and the composed triple, date included, equals the stored one (a forced rerun on the same day). When the research day is newer, classification is the ordinary one: enrichment's own unedited value is replaced, so the date advances; a value a person owns raises `overwrite:marketValue`. A revalued estimate therefore always leaves the stale list or waits on a person.
- AB14 (Task 55). `ComposeJustification(v Valuation, day types.Date, note string) (string, error)`. Fixed parts, in order: heading, employer sentence, the reason for an included part, the person's note, foreign currencies, URLs or limitation. `limitation` is at most 300 bytes and `adjustments` at most 500 at proposal time. If the fixed parts do not fit 1,000 bytes at approval, `Answer` returns `repo.ErrEnrichInvalid` (422) with "Shorten the note", and the question stays open. Equality for AB13 compares the canonical justification, so changed evidence or scope is a change.
- AB15 (Task 55). When several note reasons apply there is one question; its subject is the first that applies of `limitation`, `same_as_purchase`, `children`, `quantity`, and its text lists all of them. Tests: two and three reasons at once, and that answering it leaves no second question.
- AB16 (Tasks 55, 58). Undo follows M15: a value a member approved is not removed by undoing the run; an automatic write is restored.

*Sources and keys.*
- AB17 (Task 54). Key pairs. `EnrichService.SetSourceSecrets(ctx, c, values map[string]string)` and `DeleteSourceSecrets(ctx, c, names []string)` save or delete all names of one source in one transaction; the single-name calls refuse a name that belongs to a pair. `EnrichRepository.SourceSecretSet(ctx, gid, names) (values map[string][]byte, generation string, err error)` returns a generation made of the rows' ids and update times, so delete and recreate changes it. `EnrichSettings.Validate` takes `map[string][]string` from `sources.Credentials`, and `SourceInfo` gains `Credentials []string` for the page.
- AB18 (Task 54). `sources.TokenCache` lives on the `Runner`, keyed by collection, source and generation, and holds only a token and its expiry. `NewEbay(r sources.Requester, cache *TokenCache, gid uuid.UUID, creds func(context.Context) (id, secret, generation string, err error), marketplace string)`. Tests: one failing half of a pair save, rotation, delete and recreate, two collections at once. An adapter that must put a credential in a query string replaces any `*url.Error` with an error naming only the source.
- AB19 (Tasks 54, 56). Billing and exhaustion. Token hops of a `Free` source are not billable; of a `PerCall` source they are. `Retrieved` records each `web_search` and `listings_search` call and whether it succeeded. `search_exhausted` needs at least one successful search, an empty answer included; when every search failed the stage ends `retry`. Busy, ceiling, lease and cancellation errors keep their meaning through the fan-out. Tests: refusal, 429, 401, one source failing, zero-cost calls.

*Memory and age.*
- AB20 (Tasks 56, 57). `Inputs` gains `PrivateDigest string`, never rendered into a prompt or `item_read`, hashed by `Fingerprint`. For Value it is the hash of the snapshot (AB1, AB7) without any date, plus the names of the value sources enabled for the stage, so enabling a source reopens an exhausted result. `Definition.Skip` becomes `func(rc *RunContext, mem repo.EnrichMemory, in Inputs, fp string, force bool, now time.Time) bool` (`SkipIdentify` updated), with `Deps.Now()` passed by `recall` and `restore`; the value date used by the age veto is on `RunContext`, outside the hash. `Writer.finish` recomputes `PrivateDigest` from the post-write snapshot before `Fingerprint` and `Remember`; `settleAnswer` remembers an approved result the same way. `restore` recomputes digest and age under the lock. Tests: immediate repeat skips, a child-only change reopens, cut-off equality, UTC midnight, age 0, a later approval.
- AB21 (Task 56, replacing part of Z21). "No value source is enabled" is decided in the runner before `StartAttempt`, like a stage that is off: the stage is saved `not_applicable` with that reason, no model is called and nothing is remembered.

*Revaluation.*
- AB22 (Task 57). `StartRevaluation` refuses, with `repo.ErrEnrichInvalid` and "Value is turned off or has no model", when Value is in `DisabledStages` or `Models.For` finds no usable model, before any batch exists. `EnrichService` gets an injected `now func() time.Time`. `StaleValueIDs` uses the `ownedItems` predicate and is asked for 5,001 ids so `capped` is exact. `GET /v1/enrichment/revalue` returns `{count: 0, capped: false}` when the age is 0. The action opens the existing start dialog in a revalue mode that keeps its cost preview, dry-run and silent choices (Z26's "unchanged" is withdrawn); `POST /v1/enrichment/revalue` takes `{dryRun, silent}` and uses `enrichEditMW`. `TestStartRevaluation_RunsOnlyValue` allows Identify and Verify rows. Tests: both refusals, 5,000 and 5,001.

*Gate.*
- AB23 (Task 58). The browser and acceptance fixtures enable a value source on the test transport and script Value's responses; a separately seeded stale item drives the revalue flow. `TestAcceptance_NoDoubleCounting` answers the part's question before reading its zero back. The enrichment acceptance suite runs with `TEST_POSTGRES_URL` unset and set.

**Revision 27, after the first review round on milestone 5.** Binding. An AC amendment wins over AA and the task text.

*Public and private conversations (Tasks 61, 63, 64; replaces the mechanics of AA19 and AA20).*
- AC1. `RunContext` gains `Mode` with `ModePublic` (any conversation that has a web tool, a lookup or a download) and `ModePrivate`. In `ModePublic` the system instructions, the user message and `item_read` are built from structured values by `PublicView(rc) Inputs`: name, manufacturer, model number, the projected identity record, a granted barcode, and what a stage's own amendment adds (Z20 for Value, Q4 for files, AC9 and AC10 for profiles). Nothing is copied from `Inputs.Text`, `Inputs.Extra` or `Settings.Conventions`; conventions, the tag tree, the earlier AI description and identity conflicts appear only in `ModePrivate`. `researchAvailable` is false in `ModePrivate`.
- AC2. In `ModePublic`, every tool result and every replayed message (assistant text, tool arguments, invalid submissions, opaque provider items) is walked after decoding, and any string that fails the guard is replaced by `[withheld]` before a model sees it; opaque items that cannot be inspected are dropped from replay. The untouched originals are kept only in the restricted audit transcript. Tests with a fake source returning a nested VIN, a serial and a receipt canary, in both wire formats, through Browser Run, a failed call and a retry.
- AC3. Identify's photo conversation receives the photos and the item name only: no notes, description, custom fields or conventions. Its observations cross to research field by field: `model` must match `^[A-Za-z0-9][A-Za-z0-9 ._/+-]{1,39}$`, `barcode` must be a GTIN with a valid check digit, a `serial` is added to the guard and never sent on, and the public values are projected again after the guard grows. A validated photo barcode is available to `prelookup`. Tests: a private note echoed as `model`; a label serial echoed as `barcode`; a newly seen serial that is also in the item name. Milestone 3's receipt exclusions (U2, V5, W2) are unchanged.
- AC4. Grants. `description` and `notes` leave `FeatureEnrichIdentify`. The pruning helper of Y1 and Y3 is extended to exactly those two grants on that feature, after the stored digest is verified, on every path Y1 and Y3 name (lookup, `buildReady`, pending activation, rollback, draft validation, both sides of change and approval comparisons). Record and the default keep theirs. Tests: an explicit, an inherited and an alternative assignment stored before the change keep working with no new consent.
- AC5. Record's two conversations. `Result` gains `Facts []ResearchFact` (`{claim, page string}`). `page_read` returns, with the page, a handle `P` plus 8 random hex characters kept on `Retrieved` for the attempt. Research runs in `ModePublic` with its own instruction file `record_research.md` and its own closed result schema; `agent.invoke` decodes by mode. Before the decision starts, each fact's handle must resolve to a page fetched in this attempt and its claim must pass the guard, or the fact is dropped; facts reach the decision as `{claim, url}` and become ordinary `retrieved` evidence. The decision runs in `ModePrivate` with `item_read`, `tags_tree` and `custom_fields_list`. At least 4 of the stage's turns are reserved for the decision. A research retry or error is the stage's; with no web tool available research is skipped and the facts are empty. Tests: forged handle, a handle from a search hit only, a handle from an earlier attempt, limits exhausted in research, escalation. Test scripts key the two conversations separately (`record.research`, `record.decision`).

*Duplicates (Task 61; replaces AA18).*
- AC6. The model takes no part: the `duplicates_search` tool, its instruction text and model-proposed duplicate asks are removed, and a duplicate ask in a result is rejected. A serial is normalized by upper-casing and removing spaces and hyphens; fewer than 4 characters never matches.
- AC7. Migration `20261231000057_enrich_duplicate_pairs.sql`, both dialects (recheck the number): `enrich_duplicate_pairs(group_id, low_id, high_id, low_serial_hash, high_serial_hash, state, question_id)`, unique on `(group_id, low_id, high_id)` with `low_id < high_id`, state `open`, `same` or `different`, cascade on either item. `EnrichWrite.CheckDuplicates(item)` runs under the Identify lock both when Identify finishes and when it is restored from memory: for each active item of the collection with an equal normalized serial (at most 5, oldest first) it inserts the pair or reads it; a new pair, or one whose stored hashes no longer match both serials, raises one `QuestionDuplicate` (choices yes and no, links to both items) owned by the run that inserted it; the other item's run sees the row and asks nothing. Hashes stay out of question JSON.
- AC8. Answering checks that both items are active and the serials still equal; if not, the pair row is deleted, the question is closed as superseded and Identify settles instead of waiting. An answer records `same` or `different` and never rewrites the researched identity. Dry runs insert nothing. Tests: A and B selected together (one question), B added after A was verified (one question, raised from the memory path), reversed order, a serial changed on one side, candidate deleted before the answer, another tenant, concurrent runs on PostgreSQL.

*Profiles (Tasks 63, 64).*
- AC9. Consent. `FeatureEnrichCable` and `FeatureEnrichGarage` each gain one optional data class, `profile`, off by default, with locale and consent text. Without it the stage's model gets only `PublicView`. With it, Cable adds: whether a profile exists, kind (enum), length in millimetres, length evidence (enum), each endpoint's connector key when the key is in the built-in registry, and for each text property only whether it is empty. Garage adds: kind, capabilities, model year, and for each of the six text fields only whether it is empty. No free text, local catalog definition, alias, label, stock, test result or identifier is ever sent. `cable_catalog` serves the built-in registry only. Tests: name-only, inherited and escalated assignments; a canary in every native string field.
- AC10. Classification, per field, by code before the single save, from a typed snapshot read under the lock: equal is agreed; empty is filled; a value whose newest history row is enrichment's and unedited is replaced; a value a person owns goes into the stage's one conflict question (`profile` kind, subject `cable:conflict` or `vehicle:conflict`) listing each field's current and proposed value; a retired field is rejected. Cable length and its evidence are one value: a manufacturer length needs manufacturer proof and is rejected, not asked, when the stored evidence is `measured` or `marked`. The pending diff is bound to the revision after any automatic fills in the same save. `spec.QuestionKind` gains `QuestionProfile` (`Valid()` included), with wording and `answerDefinition` entries for both stages, and readable formatting in `core/inbox/source_enrichment.go` and `QuestionCard.vue`. Tests: automatic and questioned changes in one result, dry-run equality, stale approval.
- AC11. Locks and conflicts. Native writes and approvals take the storage lock first, in the order `ApplyFiles` uses, then check revision and eligibility, and only then claim the cable request key. Any later failure rolls the whole transaction back, the request claim included. A revision conflict writes nothing; a second transaction raises the conflict question against the revision it reads then. Tests on both dialects: a concurrent manual save, a failed topology write, a lost lease, no replay receipt without its change, one event per committed save.
- AC12. Garage rules outside the repository. Normalization and validation of the description move to a function shared by `service_vehicles.go` and the writer (year range, NUL, length limits). `GarageEmergencyStop bool` is added to `enrich.Deps`, `NewWriter` and `NewEnrichService`, wired from configuration. The run's stored credential kind and the answering or undoing caller are checked with the same rule as `RequireGaragePrivateAccess`; a workload identity never runs, answers or undoes Garage changes, schedule-only results included. All of it is checked again inside the write transaction. Tests: workload, disabled or stopped after evaluation, invalid year, NUL, overlong text, and no mutation or staged file left after a refusal.
- AC13. History and undo. The hooks accept per-field basis and source for one save, and each row carries the change set (the attempt id, or the answer id) and the profile revision. A creation writes one safe marker. Verify reads the profile back in the transaction, on approval too. Undo works by change set, refuses when a later edit, test result or dependency exists, and under M15 never removes what a member approved. Removing a Garage schedule forgets Garage's memory, not Documents'. Undoing a run that changed a cable is refused as a whole (`ErrEnrichForbidden`) for a caller without cable write access. Tests: two sources in one save, a topology-only creation, a later test result, edit and revert, repeated undo, identifier masking.
- AC14. Memory. The private digest of AB20 covers, for these stages, the effective grants, the enabled sources, the profile revision, the access state and a hash of the catalog content used. A projection version constant is part of every stage fingerprint and is raised in this milestone, so memory written before AC1 is not reused. `restore` rechecks under the lock; an answer or an undo forgets the stage. Tests: a source enabled after exhaustion, a profile edit during recall, old Identify memory.
- AC15. VIN and lookups. `vin_decode` is removed from the model's tools; code decodes once per run and reuses the result through retries and escalation (a test counts requests). Media fields map to Identify's owned fields as title to name, publisher or creator to manufacturer, catalog number to model number, codes to barcode, and only fields actually returned are recorded with `AddLookup`.
- AC16. Recalls. `vehicle_recalls` takes `{}`; code supplies make and model from the identity record and the year from the profile, and makes no request when any is missing. Only records the adapter returned, cut to AA34's bounds, are stored, through decision, outcome and memory restore. Tests: invented summaries rejected, missing year, source off, truncation, a memory hit.
- AC17. `TestGarageRule_PreviewWarningAsks` is replaced by `TestGarageRule_IdentifiersPreserved` and `TestGarageRule_RevisionConflictAsks`; the warning branch is exercised through a test seam.
- AC18. Settings matrix: Cable may use fetch and Browser Run; Garage may use search, fetch, Browser Run and download; neither may use Wayback. The server enforces the matrix and an upgrade grants nothing new. `frontend/components/Enrich/shared.ts` shows Garage schedules.

*Inbox (Tasks 59, 60).*
- AC19. Calendars (replaces AA0's UTC rule for these sources). Maintenance uses `maintenanceCalendar`, Garage sources use the collection's Garage day, and the ordinary warranty window is anchored to the same local today when the collection has a zone, UTC otherwise. Done completes with the local date. Only snooze times are plain instants. Tests where the UTC and local dates differ.
- AC20. Every mutation checks its conditions again inside its own transaction or as a conditional statement and requires exactly one affected row: maintenance still scheduled, unlinked, uncompleted and due; draft present, unexpired, on an active item. Otherwise `ErrInboxStale` (409, "That entry is no longer available"), which the web app answers by reloading. Tests: rescheduled, linked, expired, deleted concurrently, foreign id, unsupported action.
- AC21. Dismissals. `.Immutable()` is removed from `dismissed_by`; replacement of an expired row is one conditional upsert per dialect; tests on both. The dismiss route's summary says the collection, not the member. The migration test upgrades a populated database, permanent dismissals included, through the new versions.
- AC22. Garage source (extends AA5). It reuses the whole read-only reminder projection, ownership and issue notices included, filters each source inside a grouped notice with `StageCovered`, and takes ids from `reminderSourceIdentity` without `ensureReminderDeadline`. A warranty-term reminder is shown by the warranty source only. Garage sources, warranty terms and capture drafts are listed and counted only for callers `RequireGaragePrivateAccess` admits. Tests: a grouped booking with one quiet source, no deadline rows, ownership and issue reminders, a workload caller.
- AC23. Capture entries are listed only for drafts whose review page exists for the caller (a writable vehicle with Garage on). Browser tests: missing draft, one-shot selection, the shared discard confirmation.

*Gate (Task 65).*
- AC24. Both dialect commands add `./internal/ai/...` and `./internal/data/migrations/...`.
- AC25. The overwrite audit (AA40) requires, for an enrichment row over a non-empty value, a preceding row matching kind, field, reference, value, a real run and not imported; an approved write is checked separately by its `enrich_answer` basis and exact proposal. The helper is unexported; its negative controls (imported, mismatched value, a later answer, length evidence) are a registered test.

**Revision 28, after the second review round on milestone 4.** Binding. An AD amendment wins over AB, Z and the task text.

- AD1 (replaces AB2's order). `LockValueSet` runs inside `Apply` and `ApplyUser`, after the locks they already take (storage where files are involved, run and lease, initiator, then the question on approval) and in place of the ordinary item lock: target, item parent and item children in ascending id order, then the group row `FOR SHARE` for its currency. Nothing is released mid-transaction: when membership read after locking differs from the set locked, the callback returns a sentinel error, the transaction rolls back and `Apply` or `ApplyUser` is entered once more; a second difference is changed input. PostgreSQL tests add a concurrent undo and a concurrent item deletion to AB2's list.
- AD2 (extends AB3). A relative's guard is built by the same constructor the runner uses for the target: identifiers, private custom fields and remembered observations of that relative. If it cannot be built, the name is left out. Test: a child named with its own product key held in a private custom field.
- AD3 (extends AB4; brings AC2 forward). The result walk of AC2 (every string in a decoded tool result or replayed message that fails the guard becomes `[withheld]`) is built in this milestone and applied to all of Value's model-visible tool results, `web_search` and `page_read` included; milestone 5 extends it to the other stages. A rejected `item_read` call answers "Invalid arguments" and its arguments are scrubbed from replay. Tests: an identifier that appears only in returned evidence; a rejected parameter name.
- AD4 (extends AB9, AB19). A `verified` result that cites no `asking` record is accepted for review only when the attempt recorded at least one successful search (an empty answer counts); otherwise the stage ends `retry` and no question is raised. So the date never moves without research.
- AD5 (extends AB8). In a dry run a relative's worth is read through the batch's simulation overlay: Value and Purchase decisions simulated as applied earlier in the same batch count, with an explicit zero taking precedence as in a real run. Test: child then parent, both modes, same classification.
- AD6 (replaces AB22's preview). `GET /v1/enrichment/revalue` returns `{count, capped, estimate}`, the estimate computed on the server for the capped selection with `Stages: [value]`, and `blocked` set to `value_off`, `no_model` or `no_source`. `StartRevaluation(ctx, c, in RevalueInput{DryRun, Silent bool})` selects again at submit. One predicate, `ValueSourceAvailable(settings)`, is shared by the estimate, the preview, the start (which refuses with `repo.ErrEnrichInvalid` before any batch exists) and the runner's check of AB21. An estimate does not block on an unpriced Value model when no source is available.
- AD7 (extends AB11). Provenance is read from the actual newest history row for the value, undo rows included, and links show only when that row is a local inference or approval, not imported, and its triple equals the current one. After an undo the panel shows plain text.
- AD8 (extends AB14). The fixed part of the justification also names the scope ("Includes its parts." or "Included in its parent.") and, for each cited record, amount, currency and kind beside its URL; a guide URL and the mandatory limitation both stay. A same-day change of scope or of a listing's price is therefore a change.
- AD9 (extends AB14). Before a question that requires a note is raised, code checks that the fixed parts leave room for a separator and a note of at least 20 bytes; a proposal that does not is rejected and the stage ends `retry`.
- AD10 (extends AB15). The ordered reasons are `limitation`, `same_as_purchase`, `comparison_unknown` ("The purchase price could not be compared with this estimate."), `children`, `quantity`.
- AD11 (narrows Z15). Staleness and composition checks apply to `apply`. `skip` and `keep` are always accepted with their required note, write nothing, and leave memory unchanged.
- AD12 (extends AB20). The private digest also covers the effective search backend, the eBay marketplace and the item's actual quantity, whether or not the quantity grant is on. The server-made proposal stores the evaluated public inputs, so `settleAnswer` can compute the post-write fingerprint and remember `verified` on `apply`.
- AD13 (replaces AB17's generation). The generation is derived from the sorted credential names with each row's id and version, read together.
- AD14 (extends AB17). Routes: `PUT /v1/enrichment/sources/{name}/secrets` with `{values}` and `DELETE /v1/enrichment/sources/{name}/secrets`, under the middleware of the existing secret routes, with swagger annotations and methods in `frontend/lib/api/classes/enrich.ts`.
- AD15 (replaces AB23's browser fixture). `frontend/test/run-enrich.sh` builds the API with the build tag `enrichtest`, which registers a search source `testsearch` answering from a fixture file and refuses every other outbound request; the tag is used by no release build, and a test asserts a default build has no such source. The browser script makes one successful empty search before submitting the limitation. The CI enrichment job builds the same way.

**Revision 29, after the second review round on milestone 5.** Binding. An AE amendment wins over AC, AA and the task text.

*Duplicates, redone (author's decision; withdraws AC7 and AC8 and their migration, keeps AC6).*
- AE1. A possible duplicate is no longer a question inside a run. It is a derived notice, computed when the Inbox is read, so it needs no run, attempt, memory, pair table or lock, and it is always current. `(*EntityRepository).SerialTwins(ctx, gid) ([]SerialTwin, error)` reads id, name and serial of the collection's active items with a non-empty serial (at most 20,000 rows, ordered by id), normalizes per AC6 in Go, and returns each pair of items sharing a normalized serial (at most 200 pairs, lowest ids first). `SerialTwin{LowID, HighID uuid.UUID; LowName, HighName, Key string}` where `Key` is the first 16 hex characters of the SHA-256 of group id and normalized serial.
- AE2. `InboxService` gains a source producing one entry per pair, id `duplicate:<low>:<high>:<key>`, source `enrichment` for grouping, title "Possible duplicate", detail naming both items, actions Open (each item) and Dismiss, labeled "Not a duplicate". A dismissal is the ordinary permanent Inbox dismissal; because the id carries the key, a changed serial on either side makes a new entry and the old dismissal no longer applies. The item panel shows the same notice for its item with a link to the other. Nothing merges. `QuestionDuplicate` stays a valid kind for rows already stored; no code raises it. `TestAcceptance_DuplicateBySerial` asserts the entry, its absence for the same product with different serials, another tenant, an archived twin, dismissal, and reappearance after a serial change. `TestInbox_AllFiveSourcesInOneList` counts this prefix under the enrichment group.

*Public conversations.*
- AE3 (extends AC4). Removing `notes` from Identify also removes it from the computed union of `FeatureEnrichDefault`, so the pruning helper also drops `notes` on `FeatureEnrichDefault`; `description` stays on Record and on the default. Tests start from a stored default holding both grants, used directly, inherited by a stage and as an alternative.
- AE4 (narrows AC2 and AC3 to what can be enforced). The guard protects identifiers: serial, asset id, VIN and frame, private custom field values and remembered observed serials. AC2's walk and its tests are about those. Free private text (notes, description, receipt contents) is kept out structurally: it is never an input to a `ModePublic` conversation or to the photo conversation, which AC1, AC3 and milestone 3's rules ensure, and the tests assert its absence from request bytes; no test claims the guard can recognize arbitrary text coming back from an outside source. Photo observations: `brand` and `model` must match AC3's pattern and pass the guard; a `barcode` must have a GTIN length (8, 12, 13 or 14) and a valid check digit; any of the three equal, after normalization, to the item's serial, asset id or an observed `serial` is dropped. A numeric serial that is also a valid GTIN and was reported only as a barcode cannot be told apart by code; that residual case sends one number to a barcode lookup and is accepted.
- AE5 (extends AC1, corrects AC15). Identify's `PublicView` carries two typed lists besides the base fields: validated photo observations (AE4) and lookup results (`{source, field, value}`, each value guarded), which is how keyed lookups reach research now that `Text` and `Extra` are not copied. Lookup evidence reused from an earlier attempt is registered again with `AddLookup` in each attempt. A media title is context for the model and is not mapped to `name`: Identify still owns only its four fields and Record alone proposes a rename. The mapping is publisher or creator to manufacturer, catalog number to model number, codes to barcode.
- AE6 (extends AC14, AC15). The private digest of Identify and of Record covers the research sources enabled for the stage, the effective grants and, for Identify, a hash of the VIN when its decode is permitted, so enabling a source or changing the VIN reopens the stage. The reused VIN decode is keyed on the VIN, the source being enabled and the assignment in force; a change in any of them decodes again.

*Profiles.*
- AE7 (narrows AC11). The second-transaction conflict question is raised only for a worker's write. A member's approval that meets a newer revision fails with 409 and the stale message, and raises nothing. When a worker's later attempt in the same run reaches a conflict again with a different proposal, the earlier open conflict question is superseded and a new one created; the question key includes the proposal's revision so the repository does not return the old one.
- AE8 (extends AC16). Recall summaries are stored with the make, model and year they were requested for. At write time they are kept only if that tuple equals the item's tuple after this result's own changes; otherwise they are discarded and the outcome says "Recalls were not checked for this model year". The tuple is part of Garage's private digest, so the next batch checks again. Recall text never enters a conversation of a stage without the grant.
- AE9 (extends AC10, AC25). A cable length of nil with evidence `unknown` is empty. Length and evidence are classified, recorded and audited as one field; the audit's negative controls include an evidence-only edit by a person between two enrichment writes.

*Inbox.*
- AE10 (extends AC22). Renewal sources (registration, inspection, emissions) emit only `approaching`, so that stage is admitted for those sources, still subject to quiet-through and to the warranty exclusion. Each Garage entry opens the tab `frontend/lib/item-detail.ts` maps for its source kind, not always Service.
- AE11. A question entry offers answer actions only to a caller the answer handler would accept, using the same predicate (cable write access for Cable questions, AC12's rule for Garage questions); other callers who may view it get Open only. Tests: a cable reader, a workload identity.

**Revision 30, after the third review round on milestone 4.** Binding. An AF amendment wins over AD, AB, Z and the task text.

- AF1 (replaces AD1's position of the group lock). Value's writes use one total lock order, the one `SaveDetail` already follows: storage (when files are involved), the group row `FOR SHARE`, the run and its lease, the initiator's membership, the question (on approval), then the entity set in ascending id. `Apply` and `ApplyUser` get a Value variant (`ApplyValue`, `ApplyUserValue`) that takes the group lock right after storage and before the run. The rest of AD1 stands. The PostgreSQL tests add a concurrent `SaveDetail` by the initiator on the same item and on another item.
- AF2 (extends AB10, AD4, AB19). A search counts as research the model saw only from the turn after the one in which it returned. A result submitted in the same reply as its only search is treated as having no successful search: `search_exhausted` and a limitation-only `verified` both end `retry`.
- AF3 (extends AB1, AD5, AD10). The checked valuation stored with the history row (AB11) carries its scope. The snapshot, the private digest and the dry-run overlay include the item parent's current scope, read from the parent's newest valuation record when that record matches the parent's current value. A positive estimate for a child whose parent's scope is `includes_children` is not applied on its own: it raises the note question with reason `parent_includes` ("The parent's value already includes its parts."). Tests run parent first and child first, in a real run and a dry run, and get one question either way.
- AF4 (extends AD10). When a child's worth cannot be converted exactly, or the total overflows, the reason is `children_unknown` ("The total value of this item's parts could not be calculated.") and the question shows no total. The ordered reasons are `limitation`, `same_as_purchase`, `comparison_unknown`, `children`, `children_unknown`, `parent_includes`, `quantity`.

**Revision 31, after the fourth review round on milestone 4.** Binding. An AG amendment wins over AF and everything earlier.

- AG1 (extends AF1). Deleting an item takes the storage advisory lock exclusively before anything else. `ApplyValue`, `ApplyUserValue` and Value's memory restore therefore take the same advisory lock in shared mode first, files or no files (`pg_advisory_xact_lock_shared` on PostgreSQL; SQLite has one writer), then the order of AF1. PostgreSQL tests: a relative in the same batch deleted while the other is being valued, started in each order.
- AG2 (extends AF3). A valuation's history row keeps, beside the new checked record, the checked scope of the value it replaced. Undo restores that scope with the earlier triple, so the scope lookup of AF3 is right after an undo; AD7 still shows no verified links after an undo. Test: `includes_children` applied, replaced by `standalone`, undone, then a positive child proposal asks.
- AG3 (extends AF3; changes Purchase's rule from milestone 3). Purchase's automatic price is the other way a child gains worth. Under the lock, when the item has no estimate of its own and its item parent's current scope is `includes_children`, a price Purchase would apply on its own is instead offered through the existing `receipt_choice` question, whose text adds "The parent's value already includes its parts." The simulation overlay applies the same rule. Tests: parent valued first then the child's receipt matched, and the reverse order, in a real run and a dry run; the collection's total never rises by the child's price without a question.

**Revision 32, after the third review round on milestone 5.** Binding. An AH amendment wins over AE and everything earlier.

- AH1 (extends AE1, AE2). A duplicate pair is shown to a caller only when that caller may read both serials unmasked, by the same rule item reads use (M19: a vehicle's identifiers, a workload identity). The rule applies alike to the list, the count, the dismissal and the item panel. Tests: a vehicle paired with an ordinary item, and a workload caller, see no entry and cannot dismiss one.
- AH2 (corrects AE2). In the entry id the two item ids are written as 32 hex characters without hyphens: `duplicate:<low>:<high>:<key>` is then 92 characters, inside the 96 the API and the column allow. A test dismisses one over HTTP on both dialects.
- AH3 (corrects AE1). `SerialTwins` pages through all active items with a serial in id order (pages of 5,000) and returns pairs through an iterator; the service filters by visibility (AH1) and dismissals first and stops at 200 entries. Test: 201 pairs with the first 200 dismissed shows the 201st.
- AH4 (extends AE6). The private digest of Identify and Record also covers the effective search backend. Test: an exhausted result with two providers enabled reopens when only the selection changes.
- AH5 (extends AE8, AC16). With the recalls source enabled, when a Garage write or approval creates or changes the make, model and year tuple and recalls were not requested for the resulting tuple, the stage is not remembered (and existing Garage memory is forgotten) and any stored summaries for another tuple are dropped. Test: a missing year filled automatically, then an unforced batch requests recalls.

## Shared names

These are used across tasks. A task's Interfaces block repeats what it produces.

| Thing | Name |
| --- | --- |
| Stage IDs (`enrich.Stage`) | `identify`, `record`, `documents`, `drivers`, `purchase`, `warranty`, `value`, `cable`, `garage`, `verify` |
| Stage states (`enrich.State`) | `queued`, `running`, `waiting`, `blocked`, `verified`, `not_applicable`, `unresolved`, `search_exhausted`, `retry` |
| Run states | `queued`, `running`, `waiting`, `done`, `failed`, `cancelled`; a run whose item is gone reads as `removed` |
| Batch states | `running`, `paused`, `cancelled`, `finished` |
| AI features | `enrich.identify`, `enrich.record`, `enrich.documents`, `enrich.drivers`, `enrich.purchase`, `enrich.warranty`, `enrich.value`, `enrich.cable`, `enrich.garage`, `receipts`, `receipts.index` |
| History kinds | `created`, `field`, `custom_field`, `tag_added`, `tag_removed`, `attachment_added`, `attachment_removed`, `moved` |
| Actor kinds | `user`, `api_key`, `enrichment`, `system` |
| Change field keys | `name`, `aiDescription`, `manufacturer`, `modelNumber`, `serialNumber`, `productBarcode`, `tags`, `custom:<name>`, `purchaseFrom`, `purchaseDate`, `purchasePrice`, `warrantyExpires`, `warrantyDetails`, `lifetimeWarranty`, `marketValue`, `attachment:<category>`, `link:<category>`, `manifest:drivers`, `cable:<field>`, `vehicle:<field>`. `marketValue` carries the amount, date and justification together (Task 55) |

## File structure

**Backend, new**

| Path | Responsibility |
| --- | --- |
| `backend/internal/data/ent/schema/item_history.go` | `ItemHistory` rows |
| `backend/internal/data/ent/schema/enrich.go` | `EnrichBatch`, `EnrichRun`, `EnrichStage`, `EnrichAttempt`, `EnrichTranscript`, `EnrichQuestion`, `EnrichMemory`, `EnrichSettings`, `EnrichSecret`, later `EnrichProductCache` |
| `backend/internal/data/ent/schema/receipt.go` | `Receipt`, `ReceiptLine`, `ReceiptClaim` (milestone 3) |
| `backend/internal/data/ent/schema/inbox_dismissal.go` | Shared Inbox dismissals |
| `backend/internal/data/repo/item_history_actor.go` | `Actor` and its context helpers |
| `backend/internal/data/repo/item_history_hooks.go` | Ent hooks that record history |
| `backend/internal/data/repo/repo_item_history.go` | History queries |
| `backend/internal/data/repo/repo_enrich_*.go` | Batches, claims, stages, questions, settings |
| `backend/internal/data/repo/repo_receipts.go` | Receipt directory storage |
| `backend/internal/ai/tools.go`, `tools_chat.go`, `tools_responses.go` | Tool calling for both wire formats |
| `backend/internal/enrich/` | Types, graph, agent loop, tools, writer, rules, runner, service |
| `backend/internal/enrich/stages/` | One file per stage, with embedded instructions under `stages/instructions/*.md` |
| `backend/internal/enrich/sources/` | Search, reader, lookups, download, listings |
| `backend/internal/core/docextract/` | Shared document preparation and cited extraction (milestone 3) |
| `backend/internal/core/inbox/` | Inbox entry type and sources |
| `backend/internal/core/receipts/` | Receipt parsing, money rules, line index and search (milestone 3) |
| `backend/pkgs/htmltext/htmltext.go` | HTML to readable text, shared by the page reader and `.eml` reading |
| `backend/pkgs/gtin/gtin.go` | Product code check digits |
| `backend/app/api/handlers/v1/v1_ctrl_enrich.go`, `v1_ctrl_inbox.go`, `v1_ctrl_item_history.go`, `v1_ctrl_receipts.go` | REST |
| `backend/internal/mcp/tools/enrich.go`, `receipts.go` | MCP tools |

**Backend, modified:** `ent/schema/entity.go`, `repo/repo_entities.go`, `repo/repos_all.go`, `core/services/contexts.go`, `core/services/all.go`, `ai/legacy.go`, `ai/requirements.go`, `ai/sdk.go`, `ai/probe.go`, `ai/secrets.go`, `app/api/routes.go`, `app/api/main.go`, `app/api/recurring.go`, `data/search/generation.go`, `data/search/experimental.go`, `mcp/tools/index.go`, `mcp/skills/inventory-enrichment/SKILL.md`, `core/garage/capture/*`, `app/api/handlers/v1/v1_ctrl_product_search.go`, `v1_ctrl_actions.go`.

**Frontend, new:** `components/Detail/History.vue`, `components/Enrich/{StartDialog,ItemPanel,QuestionCard,TranscriptViewer}.vue`, `pages/enrichment/[id].vue`, `pages/inbox.vue`, `pages/receipts.vue`, `pages/collection/index/enrichment.vue`, `lib/api/classes/{enrich,inbox,receipts}.ts`, `composables/use-inbox-count.ts`, specs under `test/e2e/`.

**Frontend, modified:** `components/Detail/TabList.vue`, `components/Detail/ItemShell.vue`, `components/Item/View/table/bulk-action-bar.vue`, `layouts/default.vue`, `pages/collection/index/ai.vue`, `pages/collection/index/tools.vue`, `lib/api/classes/items.ts`, `locales/en.json`.

---

# Milestone 1a: Foundations

Exit: every change to a fixture item appears in its history with who or what made it, and a tool-calling test passes on one profile of each wire format.

### Task 1: `ai_description` and `product_barcode` on the entity

**Files:**
- Modify: `backend/internal/data/ent/schema/entity.go`, `backend/internal/data/repo/repo_entities.go`, `backend/internal/data/search/generation.go`, `backend/internal/data/search/experimental.go`, `backend/app/api/handlers/v1/v1_ctrl_entities.go`, `backend/app/api/routes.go`
- Create: `backend/internal/data/migrations/sqlite3/20261231000045_entity_ai_description_barcode.sql`, same name under `postgres/`
- Test: `backend/internal/data/repo/repo_entities_ai_fields_test.go`

**Interfaces:**
- Produces: `EntityOut.AIDescription string` (`json:"aiDescription"`), `EntityOut.ProductBarcode string` (`json:"productBarcode"`), `EntityCreate.ProductBarcode`, `EntityUpdate.ProductBarcode` (`validate:"max=64"`), `EntityPatch.ProductBarcode *string`.
- Produces: `func (r *EntityRepository) SetAIDescription(ctx context.Context, gid, id uuid.UUID, text string) error` and `func (r *EntityRepository) ClearAIDescription(ctx context.Context, gid, id uuid.UUID) error`.
- Produces: `DELETE /v1/entities/{id}/ai-description`, handler `HandleEntityAIDescriptionClear`, `userMW`, 204 on success.

- [ ] **Step 1: Write the failing tests**

```go
func TestEntity_UpdateKeepsAIDescription(t *testing.T) {
	e := useEntities(t, 1)[0] // existing helper in this package's tests
	require.NoError(t, tRepos.Entities.SetAIDescription(ctx, tGroup.ID, e.ID, "AI text"))
	_, err := tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, updateFrom(e, func(u *EntityUpdate) { u.Description = "mine" }))
	require.NoError(t, err)
	got, _ := tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	assert.Equal(t, "AI text", got.AIDescription)
	assert.Equal(t, "mine", got.Description)
}
func TestEntity_ClearAIDescription(t *testing.T)        { /* Set then Clear → "" */ }
func TestEntity_SetAIDescriptionRejectsOver20000(t *testing.T) { /* 20001 runes → error */ }
func TestEntity_ProductBarcodeKeepsLeadingZeros(t *testing.T)  { /* "012345678905" round-trips through Update and Patch */ }
```

Write `updateFrom(EntityOut, func(*EntityUpdate)) EntityUpdate` in the test file if the package has no equivalent; it copies every writable field from the output.

- [ ] **Step 2: Run them and see them fail**

Run: `cd backend && go test ./internal/data/repo -run 'TestEntity_(UpdateKeeps|Clear|SetAIDescription|ProductBarcode)' -count=1`
Expected: build failure, `SetAIDescription` undefined.

- [ ] **Step 3: Add the fields and migrations**

In `entity.go`: `field.Text("ai_description").Default("").MaxLen(20000)` and `field.String("product_barcode").Default("").MaxLen(64)`, plus `index.Fields("product_barcode")`. Migrations add both columns as `text NOT NULL DEFAULT ''` and the index; Down drops the index and columns. Run `task generate`.

- [ ] **Step 4: Wire the repository**

Add the DTO fields and mapper lines. `SetAIDescription` and `ClearAIDescription` assert the entity is in the group and update only `ai_description`. No other write path sets `ai_description`: `UpdateByGroup`, `UpdateByGroupVersioned`, `Patch`, `SaveDetail`, `Duplicate` (copies it), `SplitByGroup` (copies it) and CSV import (ignores it).

- [ ] **Step 5: Include AI Description in search**

Add it to the text-search predicate in `QueryByGroup` wherever `description` is matched, to the document rendered in `search/generation.go` next to the description, and to the lexical weights in `search/experimental.go` with the same weight as `Description`. Test: `TestSearch_FindsAIDescription` in `backend/internal/data/search/` creates an item whose only mention of "thunderbolt" is in `ai_description` and finds it.

- [ ] **Step 6: Add the clear endpoint, run the tests, commit**

Run: `cd backend && go test ./internal/data/repo ./internal/data/search ./app/api/... -count=1`
Expected: PASS.

```bash
git add backend docs frontend/lib/api/types
git commit -m "feat: add AI description and product barcode fields to items"
```

### Task 2: Item history table and the actor context

**Files:**
- Create: `backend/internal/data/ent/schema/item_history.go`, `backend/internal/data/repo/item_history_actor.go`, `backend/internal/data/repo/repo_item_history.go`, migration `20261231000046_item_history.sql` (both dialects)
- Modify: `backend/internal/data/repo/repos_all.go`, `backend/internal/core/services/contexts.go`
- Test: `backend/internal/data/repo/repo_item_history_test.go`, `backend/internal/core/services/contexts_test.go`

**Interfaces:**
- Produces:

```go
type Actor struct {
	Kind      string    // "user" | "api_key" | "enrichment" | "system"
	UserID    uuid.UUID // zero for system
	Label     string    // display name captured when the change is written
	RunID     uuid.UUID // enrichment only
	AttemptID uuid.UUID // enrichment only
}
func WithActor(ctx context.Context, a Actor) context.Context
func ActorFrom(ctx context.Context) Actor            // no actor in ctx → Actor{Kind: "system"}
func WithoutHistory(ctx context.Context) context.Context

type ItemChange struct {
	ID        uuid.UUID       `json:"id"`
	At        time.Time       `json:"at"`
	ChangeSet uuid.UUID       `json:"changeSet"`
	Actor     Actor           `json:"actor"`
	Kind      string          `json:"kind"`
	Field     string          `json:"field"`
	Old       json.RawMessage `json:"old"`
	New       json.RawMessage `json:"new"`
	RefID     *uuid.UUID      `json:"refId,omitempty"`
	RefLabel  string          `json:"refLabel"`
}
type ItemHistoryPage struct {
	Changes    []ItemChange `json:"changes"`
	NextCursor string       `json:"nextCursor,omitempty"`
}
func (r *ItemHistoryRepository) List(ctx context.Context, gid, entityID uuid.UUID, cursor string, limit int) (ItemHistoryPage, error)
func (r *ItemHistoryRepository) ByRun(ctx context.Context, gid, runID uuid.UUID) ([]ItemChange, error)
```

- `AllRepos.ItemHistory *ItemHistoryRepository`.

**Schema:** `ItemHistory` with `mixins.BaseMixin{}` and fields `group_id` (immutable), `entity_id` (immutable), `change_set` UUID, `actor_kind` string(16), `actor_user_id` UUID nillable, `actor_label` string(255), `run_id` UUID nillable, `attempt_id` UUID nillable, `kind` string(24), `field` string(128) default `""`, `old_value` text default `"null"`, `new_value` text default `"null"`, `ref_id` UUID nillable, `ref_label` string(255) default `""`. Edges to `Group` and `Entity`, both `OnDelete: entsql.Cascade`, one-directional like `ItemEditReceipt`. Indexes `(entity_id, created_at, id)` and `(group_id, run_id)`.

- [ ] **Step 1: Write the failing tests**

```go
func TestActor_DefaultsToSystem(t *testing.T) {
	assert.Equal(t, "system", ActorFrom(context.Background()).Kind)
}
func TestItemHistory_ListPagesNewestFirst(t *testing.T) {
	// insert 3 rows directly with tClient for one entity; List(limit 2) returns the 2 newest
	// and a NextCursor; the next page returns the third and an empty cursor.
}
func TestItemHistory_ListRejectsOtherGroup(t *testing.T) { /* other gid → empty page */ }
```

In `contexts_test.go`:

```go
func TestSetUserCtx_SetsActor(t *testing.T) {
	ctx := SetUserCtx(context.Background(), &repo.UserOut{ID: uid, Name: "Ada"}, "tok")
	a := repo.ActorFrom(ctx)
	assert.Equal(t, repo.Actor{Kind: "user", UserID: uid, Label: "Ada"}, a)
	assert.Equal(t, "api_key", repo.ActorFrom(SetAPIKeyAuth(ctx)).Kind)
}
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd backend && go test ./internal/data/repo -run 'TestActor|TestItemHistory' ./internal/core/services -run TestSetUserCtx -count=1`
Expected: build failure.

- [ ] **Step 3: Add the schema, migrations and `task generate`**

- [ ] **Step 4: Implement the actor helpers, the repository and the two context changes**

`SetUserCtx` wraps the context with `repo.WithActor`. `SetAPIKeyAuth` and `SetWorkloadIdentityAuth` rewrite the actor kind to `api_key`, keeping the user. The cursor is an opaque base64 of `(created_at, id)`. `limit` is clamped to 1–200, default 50.

- [ ] **Step 5: Put history in collection backups**

Add `item_histories` to the archive tables, following `backend/internal/core/services/service_exports_capture.go`: a new archive version constant one above the highest in use, scope by `group_id`, `entity_id` remapped to entities, `actor_user_id` kept as written, and `run_id` and `attempt_id` in `omitColumns`, because runs are not in the archive. Test `TestItemHistoryArchive_RoundTrip` in `backend/internal/core/services/`: export a collection with three history rows and import it into an empty one; the rows arrive on the right items with their actor labels, and `ai_description` and `product_barcode` from Task 1 arrive with the items.

- [ ] **Step 6: Run the tests and commit**

Run: `cd backend && go test ./internal/data/repo ./internal/core/services -count=1`
Expected: PASS.

```bash
git commit -am "feat: add item history table and actor context"
```

### Task 3: Record entity changes with Ent hooks

**Files:**
- Create: `backend/internal/data/repo/item_history_hooks.go`
- Modify: `backend/internal/data/repo/repos_all.go` (call `RegisterHistory(db)` in `New`)
- Test: `backend/internal/data/repo/item_history_hooks_test.go`

**Interfaces:**
- Consumes: `Actor`, `ActorFrom`, `WithoutHistory` from Task 2.
- Produces: `func RegisterHistory(client *ent.Client)`. After it runs, every `Entity` create and update through that client records history in the same transaction.

**Decisions the implementer cannot make alone:**
- Tracked fields: `name`, `description`, `ai_description`, `product_barcode`, `notes`, `quantity`, `insured`, `archived`, `asset_id`, `serial_number`, `model_number`, `manufacturer`, `lifetime_warranty`, `warranty_expires`, `warranty_details`, `purchase_date`, `purchase_from`, `purchase_price`, `estimated_market_value`, `estimated_market_value_date`, `estimated_market_value_justification`, `sold_date`, `sold_to`, `sold_price`, `sold_notes`. `updated_at`, sync flags and Garage disposition columns are not tracked.
- The hook is snapshot based so it works for `UpdateOne` and bulk `Update`. Before `next.Mutate`: if the mutation touches no tracked field and no `parent`, `tag` or `entity_type` edge, pass through. Otherwise resolve the affected IDs with the typed `EntityMutation.IDs(ctx)`, load tracked columns, parent ID and tag IDs for those rows through `m.Client()`, run the mutation, load them again and write one row per real difference. All rows from one mutation share a `change_set`.
- Values are stored as JSON. Times are encoded as RFC 3339 in UTC, floats with `strconv.FormatFloat(v, 'f', -1, 64)`. Two values are equal when their encodings are equal.
- A create writes one `created` row and no field rows. A parent change writes one `moved` row with `old_value` and `new_value` holding the parent IDs and `ref_label` holding the new parent's name. Tag edge changes write `tag_added` or `tag_removed` with `ref_id` and the tag name.
- A hook on `Tag` delete records `tag_removed` for each entity that had the tag, before the delete runs.
- `WithoutHistory(ctx)` skips recording. Use it in backup restore and the demo seed, and nowhere else.
- A history write failure fails the mutation.

- [ ] **Step 1: Write the failing tests**

```go
func TestHistory_UpdateRecordsChangedFieldsOnly(t *testing.T) {
	e := useEntities(t, 1)[0]
	ctx := WithActor(context.Background(), Actor{Kind: "user", UserID: tUser.ID, Label: "Ada"})
	_, err := tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, updateFrom(e, func(u *EntityUpdate) { u.Manufacturer = "Sony" }))
	require.NoError(t, err)
	page, _ := tRepos.ItemHistory.List(ctx, tGroup.ID, e.ID, "", 50)
	fields := changesOfKind(page, "field")
	require.Len(t, fields, 1)
	assert.Equal(t, "manufacturer", fields[0].Field)
	assert.JSONEq(t, `""`, string(fields[0].Old))
	assert.JSONEq(t, `"Sony"`, string(fields[0].New))
	assert.Equal(t, "Ada", fields[0].Actor.Label)
}
func TestHistory_UnchangedSaveWritesNothing(t *testing.T) {
	// item with purchase_date, purchase_price 12.50 and warranty_expires set.
	// UpdateByGroup(updateFrom(e, nil)) twice → no rows of kind "field".
}
// changesOfKind(page ItemHistoryPage, kind string) []ItemChange is a filter written in this test file.
func TestHistory_CreateWritesOneCreatedRow(t *testing.T)   {}
func TestHistory_MoveRecordsParents(t *testing.T)          { /* kind "moved", RefID = new parent */ }
func TestHistory_TagsAddedAndRemoved(t *testing.T)         {}
func TestHistory_TagDeleteRecordsRemoval(t *testing.T)     {}
func TestHistory_BulkPatchRecordsEachItem(t *testing.T)    { /* 200 items, one bulk update → 200 rows, 200 distinct entity IDs */ }
func TestHistory_DeletedWithItem(t *testing.T)             { /* delete entity → List is empty */ }
func TestHistory_KeptWhenArchived(t *testing.T)            { /* archive → rows remain, plus an "archived" field row */ }
func TestHistory_WithoutHistorySkips(t *testing.T)         {}
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd backend && go test ./internal/data/repo -run TestHistory_ -count=1`
Expected: FAIL, no rows recorded.

- [ ] **Step 3: Implement `RegisterHistory`** with `client.Entity.Use(...)` and `client.Tag.Use(...)`, following the decisions above.

- [ ] **Step 4: Run the whole repository and service suites**

Run: `cd backend && go test ./internal/data/... ./internal/core/services/... -count=1`
Expected: PASS. Any existing test that counts queries or rows on entity writes must still pass without changes to its expectations.

- [ ] **Step 5: Run `TestHistory_UnchangedSaveWritesNothing` on PostgreSQL**

Run it through the PostgreSQL job (`task test:ci:postgresql` in CI). Expected: PASS. This is Review Focus 1.

- [ ] **Step 6: Commit**

```bash
git commit -am "feat: record item changes in history through Ent hooks"
```

### Task 4: History for custom fields and attachments

**Files:**
- Modify: `backend/internal/data/repo/item_history_hooks.go`
- Test: `backend/internal/data/repo/item_history_hooks_test.go`

**Interfaces:**
- Consumes: `RegisterHistory` from Task 3.
- Produces: hooks on `EntityField` (create, update, delete) writing kind `custom_field` with `field` set to the custom field's name, and on `Attachment` (create, delete) writing `attachment_added` and `attachment_removed` with `ref_id`, and `ref_label` set to the title or filename.

Thumbnails and other attachments that are not originals are not recorded. Attachment metadata edits are not recorded.

- [ ] **Step 1: Write the failing tests**

```go
func TestHistory_CustomFieldSetChangedCleared(t *testing.T) {
	// add field "UPC"="0123" → 1 row; change to "0456" → 1 row old "0123" new "0456"; remove → 1 row new null
}
func TestHistory_CustomFieldUnchangedWritesNothing(t *testing.T) {}
func TestHistory_AttachmentAddedAndRemoved(t *testing.T)         {}
func TestHistory_ThumbnailNotRecorded(t *testing.T)              {}
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd backend && go test ./internal/data/repo -run 'TestHistory_(CustomField|Attachment|Thumbnail)' -count=1`
Expected: FAIL.

- [ ] **Step 3: Implement the two hooks.** Item saves replace custom fields wholesale, so compare by field name before and after, not by row ID.

- [ ] **Step 4: Run and commit**

Run: `cd backend && go test ./internal/data/repo -count=1`
Expected: PASS.

```bash
git commit -am "feat: record custom field and attachment changes in item history"
```

### Task 5: History endpoint and the item History tab

**Files:**
- Create: `backend/app/api/handlers/v1/v1_ctrl_item_history.go`, `frontend/components/Detail/History.vue`, `frontend/test/e2e/item-history.browser.spec.ts`
- Modify: `backend/app/api/routes.go`, `frontend/lib/api/classes/items.ts`, `frontend/components/Detail/TabList.vue`, `frontend/components/Detail/ItemShell.vue`, `frontend/locales/en.json`
- Test: `backend/app/api/handlers/v1/v1_ctrl_item_history_test.go`

**Interfaces:**
- Consumes: `ItemHistoryRepository.List`.
- Produces: `GET /v1/entities/{id}/history?cursor=&limit=` → `repo.ItemHistoryPage`, `userMW`. TS: `api.items.history(id: string, cursor?: string): Promise<ItemHistoryPage>`. A `history` tab on the item page.

- [ ] **Step 1: Write the failing handler test.** A member of another group gets 404. A member gets the page. `limit=1000` returns at most 200.

- [ ] **Step 2: Implement the handler and route, run `task generate`.**

- [ ] **Step 3: Write the Playwright spec**

```ts
test("item history shows who changed what", async ({ page }) => {
  // sign up, create item "History Fixture", set Manufacturer to "Sony" in the edit form
  await page.getByRole("tab", { name: "History" }).click();
  const row = page.getByTestId("history-row").first();
  await expect(row).toContainText("Manufacturer");
  await expect(row).toContainText("Sony");
  await expect(row).toContainText(userName);
});
```

- [ ] **Step 4: Build `History.vue`.** One group per change set: actor label, relative time, then one line per change with the field's translated label, old value struck through and new value. Enrichment rows show a "Run" chip that later links to the run (Task 32 fills the link). Load more with the cursor. Empty state: "No changes recorded yet. History starts when this feature was installed."

- [ ] **Step 5: Run, take a screenshot for the pull request, commit**

Run: `task test:e2e -- item-history`
Expected: PASS. Every Playwright spec in this plan is run this way, by name.

```bash
git commit -am "feat: show item history on the item page"
```

### Task 6: Barcode in the item form, AI Description on the item page, and the copy action

**Files:**
- Modify: `backend/internal/data/repo/repo_entities.go`, `backend/app/api/handlers/v1/v1_ctrl_actions.go`, `backend/app/api/routes.go`, `frontend/pages/collection/index/tools.vue`, `frontend/lib/api/classes/actions.ts`, the item edit form and item detail components that render `description`, `frontend/locales/en.json`
- Test: `backend/internal/data/repo/repo_entities_barcode_copy_test.go`, `frontend/test/e2e/ai-description.browser.spec.ts`

**Interfaces:**
- Produces: `func (r *EntityRepository) CopyBarcodesFromField(ctx context.Context, gid uuid.UUID, field string) (int, error)`.
- Produces: `POST /v1/actions/copy-barcodes` with body `{"field":"UPC"}` → `{"completed": n}`, `ownerMW`.

- [ ] **Step 1: Write the failing repository test**

```go
func TestCopyBarcodesFromField(t *testing.T) {
	// A: custom field UPC=" 012345678905 ", barcode ""      → copied as "012345678905"
	// B: custom field UPC="999",            barcode "111"   → unchanged
	// C: no UPC field                                        → unchanged
	n, err := tRepos.Entities.CopyBarcodesFromField(ctx, tGroup.ID, "UPC")
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	// A has one history row: field "product_barcode", new "012345678905"
	// the custom field on A is still present
}
```

- [ ] **Step 2: Implement it.** Copy only into an empty `product_barcode`, trim whitespace, skip values longer than 64 characters, leave the custom field in place.

- [ ] **Step 3: Add the action handler, the Tools page card (field name picker fed by `GetAllCustomFieldNames`) and the form input "Product barcode".**

- [ ] **Step 4: Show AI Description** under the description on the item page as a read-only block labeled "AI Description" with a "Clear" button that calls `DELETE /v1/entities/{id}/ai-description` after a confirmation. Hide the block when the field is empty. No edit control exists for it.

- [ ] **Step 5: Playwright spec.** Seed `ai_description` through a test-only repository call is not possible from the browser, so the spec asserts the block is absent on a fresh item and that the barcode `012345678905` typed in the form survives a reload. The Clear button is covered by a Vitest component test that mounts the block with a non-empty prop.

- [ ] **Step 6: Run, screenshot, commit**

```bash
git commit -am "feat: product barcode input, AI description block and barcode copy action"
```

### Task 7: Enrichment features in the AI layer

**Files:**
- Modify: `backend/internal/ai/legacy.go` (feature constants), `backend/internal/ai/requirements.go`, `backend/internal/ai/sdk.go`, `backend/internal/ai/transport.go`
- Test: `backend/internal/ai/requirements_enrich_test.go`, `backend/internal/ai/sdk_test.go`

**Interfaces:**
- Produces: constants `FeatureEnrichIdentify = "enrich.identify"` and the others in the Shared names table, `FeatureReceipts = "receipts"`, `FeatureReceiptIndex = "receipts.index"`, and `func EnrichFeatures() []string` returning the nine stage features in graph order.
- Produces: `FeatureEnrichDefault = "enrich"`, the enrichment default (spec section 6). Its requirement row has the same operations and the `tools` signal, and lists every data class any stage row lists. A stage with no assignment of its own uses this one (Task 27). A stage's inputs are always limited to the classes in its own row that the assignment in use also grants, so a web stage never sees serials through the default.
- Produces: two new data classes, `"purchase"` (seller, purchase date, price) and `"receipts"` (receipt text).
- Produces: `sdkRequest` takes a `limit time.Duration` argument. Existing callers pass `60*time.Second`.

**Requirement rows** (operations `chat/completions` and `responses` for every stage feature, required signal `"tools"`):

| Feature | Extra required | Data classes |
| --- | --- | --- |
| `enrich.identify` | `vision` optional | `name`, `entityType`, `description`, `manufacturer`, `modelNumber`, `notes`, `customFields`, `serials`, `photos` |
| `enrich.record` | | `name`, `entityType`, `description`, `manufacturer`, `modelNumber`, `customFields`, `tags` |
| `enrich.documents`, `enrich.drivers` | | `name`, `manufacturer`, `modelNumber` |
| `enrich.purchase` | | `name`, `manufacturer`, `modelNumber`, `receipts` |
| `enrich.warranty` | | `name`, `manufacturer`, `modelNumber`, `purchase` |
| `enrich.value` | | `name`, `manufacturer`, `modelNumber`, `notes`, `paths` |
| `enrich.cable` | | `name`, `manufacturer`, `modelNumber`, `customFields` |
| `enrich.garage` | | `name`, `manufacturer`, `modelNumber`, `serials` |
| `receipts` | `vision`, `extraction` | `receipts`, `documents`, `photos` |
| `receipts.index` | operation `embeddings`, required `document`, `query` | `receipts` |

- [ ] **Step 1: Write the failing tests**

```go
func TestRequirements_EnrichFeatures(t *testing.T) {
	for _, f := range EnrichFeatures() {
		r, ok := requirement(f)
		require.True(t, ok, f)
		assert.ElementsMatch(t, []string{opChat, opResponses}, r.Operations)
		assert.Contains(t, r.Required, "tools")
		assert.NotContains(t, r.Data, "receipts", "only purchase reads receipts") // skip for enrich.purchase
	}
}
func TestRequirements_WebStagesNeverGetSerials(t *testing.T) {
	for _, f := range []string{FeatureEnrichRecord, FeatureEnrichDocuments, FeatureEnrichDrivers, FeatureEnrichWarranty, FeatureEnrichValue} {
		r, _ := requirement(f)
		assert.NotContains(t, r.Data, "serials")
		assert.NotContains(t, r.Data, "receipts")
	}
}
```

In `sdk_test.go`, `TestSDKRequest_HonoursLimit`: a provider that sleeps 150 ms fails with `limit` 50 ms and succeeds with 500 ms.

- [ ] **Step 2: Run them and see them fail**

Run: `cd backend && go test ./internal/ai -run 'TestRequirements_|TestSDKRequest_HonoursLimit' -count=1`

- [ ] **Step 3: Implement.** Add the constants and rows. Thread `limit` through `sdkRequest` and add `timeout time.Duration` to `outbound`; `route.request` uses `min(req.timeout, connection timeout)` when `req.timeout > 0`.

- [ ] **Step 4: Run the AI suite and commit**

Run: `cd backend && go test ./internal/ai -count=1`
Expected: PASS.

```bash
git commit -am "feat: declare enrichment features and data classes in the AI layer"
```

### Task 8: Tool calling over Chat Completions

**Files:**
- Create: `backend/internal/ai/tools.go`, `backend/internal/ai/tools_chat.go`
- Test: `backend/internal/ai/tools_chat_test.go`

**Interfaces:**
- Produces:

```go
type ToolSpec struct {
	Name        string
	Description string
	Parameters  json.RawMessage // JSON Schema object
}
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}
type Message struct {
	Role   string           // "system" | "user" | "assistant" | "tool"
	Text   string
	Images [][]byte         // JPEG bytes, user role only
	Calls  []ToolCall       // assistant role
	CallID string           // tool role
	Opaque []json.RawMessage // provider items to replay verbatim (Responses only)
}
type Turn struct {
	Text       string
	Calls      []ToolCall
	Opaque     []json.RawMessage
	Input      int64
	Output     int64
	CostMicros int64
	CostKnown  bool
}
const ToolTurnTimeout = 5 * time.Minute

// Converse sends one model turn. require names a tool the model must call, or "".
func (b Binding) Converse(ctx context.Context, msgs []Message, tools []ToolSpec, require string) (Turn, error)
```

`Converse` returns `ErrPolicy` unless the binding's feature is a stage feature and `ErrInvalid` when a tool name is not `^[a-z][a-z0-9_]{0,63}$`, a schema is not a JSON object, there are more than 32 tools, or images are present without the `photos` data class.

**Wire shape pinned by the tests (Chat Completions):**

```json
{"model":"m","messages":[
  {"role":"system","content":"s"},
  {"role":"user","content":[{"type":"text","text":"u"},{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,..."}}]},
  {"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"echo","arguments":"{\"value\":\"x\"}"}}]},
  {"role":"tool","tool_call_id":"call_1","content":"{\"ok\":true}"}],
 "tools":[{"type":"function","function":{"name":"echo","description":"d","parameters":{"type":"object"}}}],
 "tool_choice":"auto","max_tokens":4096,"reasoning_effort":"low"}
```

With `require: "echo"`, `tool_choice` is `{"type":"function","function":{"name":"echo"}}`. `max_tokens` is the profile's `OutputLimit`. `reasoning_effort` is present only when the profile sets it. Owner extensions are merged by the existing `Binding.payload`, which already refuses reserved keys.

- [ ] **Step 1: Write the failing tests.** Use an `httptest` provider the way `probe_test.go` builds one.

```go
func TestConverse_ChatBuildsRequest(t *testing.T)        { /* assert the JSON above with assert.JSONEq */ }
func TestConverse_ChatParsesToolCalls(t *testing.T)      { /* two tool_calls → Turn.Calls in order, arguments decoded from the string */ }
func TestConverse_ChatParsesText(t *testing.T)           { /* finish_reason "stop" → Turn.Text, no Calls */ }
func TestConverse_ChatRequireForcesTool(t *testing.T)    {}
func TestConverse_ChatRejectsBadArgumentsJSON(t *testing.T) { /* arguments "{" → errProtocol */ }
func TestConverse_RejectsNonStageFeature(t *testing.T)   { /* tags binding → ErrPolicy */ }
func TestConverse_ReportsUsageAndCost(t *testing.T)      { /* usage 100/20 at a priced grant → Input, Output, CostMicros, CostKnown */ }
func TestConverse_ImagesNeedPhotosDataClass(t *testing.T) {}
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd backend && go test ./internal/ai -run TestConverse_ -count=1`

- [ ] **Step 3: Implement `Converse` for `opChat`** in `tools_chat.go`, sending through `Binding.payload` with `ToolTurnTimeout`, and reading usage with the existing `tokens` helper and `Price.cost`.

- [ ] **Step 4: Run and commit**

```bash
git commit -am "feat: tool calling over Chat Completions in the AI layer"
```

### Task 9: Tool calling over Responses

**Files:**
- Create: `backend/internal/ai/tools_responses.go`
- Test: `backend/internal/ai/tools_responses_test.go`

**Interfaces:**
- Consumes and produces: the same `Converse` as Task 8, now also for `opResponses`.

- [ ] **Step 1: Confirm the item shapes against current provider documentation.** Look up Responses function calling and stateless reasoning items with Context7 before writing fixtures. Record the document URL in a comment at the top of `tools_responses.go`.

**Wire shape to pin, unless the documentation in Step 1 says otherwise:**

```json
{"model":"m","store":false,"include":["reasoning.encrypted_content"],
 "input":[
  {"role":"system","content":[{"type":"input_text","text":"s"}]},
  {"role":"user","content":[{"type":"input_text","text":"u"},{"type":"input_image","image_url":"data:image/jpeg;base64,..."}]},
  {"type":"reasoning","id":"rs_1","encrypted_content":"..."},
  {"type":"function_call","call_id":"call_1","name":"echo","arguments":"{\"value\":\"x\"}"},
  {"type":"function_call_output","call_id":"call_1","output":"{\"ok\":true}"}],
 "tools":[{"type":"function","name":"echo","description":"d","parameters":{"type":"object"}}],
 "tool_choice":"auto","max_output_tokens":4096,"reasoning":{"effort":"low"}}
```

Every item in a reply's `output` array is kept in `Turn.Opaque` and replayed verbatim on the next turn in place of a rebuilt assistant message. `ToolCall.ID` is the item's `call_id`.

- [ ] **Step 2: Write the failing tests**

```go
func TestConverse_ResponsesBuildsRequest(t *testing.T)       {}
func TestConverse_ResponsesParsesFunctionCalls(t *testing.T) {}
func TestConverse_ResponsesReplaysOpaqueItems(t *testing.T)  { /* turn 2 request contains turn 1's reasoning and function_call items unchanged */ }
func TestConverse_ResponsesRejectsIncomplete(t *testing.T)   { /* status "incomplete" → errProtocol */ }
func TestConverse_SameConversationOnBothFormats(t *testing.T) {
	// one table-driven conversation (system, user, tool call, tool result, final text)
	// run against a chat fake and a responses fake; both end with Turn.Text == "done".
}
```

- [ ] **Step 3: Implement, run `go test ./internal/ai -count=1`, commit**

```bash
git commit -am "feat: tool calling over Responses in the AI layer"
```

### Task 10: Capability test, escalation profile and sealed secrets

**Files:**
- Modify: `backend/internal/ai/probe.go`, `backend/internal/ai/secrets.go`, `frontend/pages/collection/index/ai.vue`, `frontend/locales/en.json`
- Test: `backend/internal/ai/probe_test.go`, `backend/internal/ai/secrets_test.go`, `frontend/test/e2e/ai-settings.browser.spec.ts`

**Interfaces:**
- Produces: `Binding.test` handles stage features. It runs a two-turn `Converse` with one tool `echo` (`{"value": string}`), requires the model to call it with `"white square"`, returns the tool output and requires a completed reply. Signals: `"tools"`, plus `"vision"` when the profile has `Vision` and the first user message carried `synthetic()`.
- Produces: the escalation profile for a stage is `Assignment.Alternatives[0]`. `Snapshot.Lookup(ctx, feature, id)` already authorizes it. No schema change.
- Produces: AI settings list "Enrichment default" above the stages, and an unassigned stage reads "Uses the enrichment default". Assigning a stage goes through the existing publication review. `TestPublication_ReviewListsStageFeature` asserts that the review of a draft assigning `enrich.identify` names the recipient, the model and the data classes.
- Produces:

```go
// Seal encrypts with the policy key. aad binds the value to its owner.
func (rt *Runtime) Seal(aad, plaintext []byte) ([]byte, error)
func (rt *Runtime) Unseal(aad, sealed []byte) ([]byte, error) // ErrKey when the policy has no key
```

- [ ] **Step 1: Write the failing tests**

```go
func TestProbe_StageFeatureCallsEchoTool(t *testing.T)      { /* fake provider calls echo → Evidence has signal "tools" */ }
func TestProbe_StageFeatureFailsWithoutToolCall(t *testing.T) { /* fake answers in text → probe error */ }
func TestSeal_RoundTripAndAADMismatch(t *testing.T) {
	sealed, _ := rt.Seal([]byte("g1/exa"), []byte("key"))
	_, err := rt.Unseal([]byte("g2/exa"), sealed)
	assert.Error(t, err)
}
```

- [ ] **Step 2: Implement.** `Seal` and `Unseal` reuse `Store.aead()`.

- [ ] **Step 3: AI settings page.** Group the nine stage features under an "Enrichment" heading. For each, label the first alternative "Stronger model for a retry" and allow at most one. Add feature names and data class names to `en.json`. Extend `ai-settings.browser.spec.ts` to assert the heading and the nine rows.

- [ ] **Step 4: Run, screenshot, commit**

```bash
git commit -am "feat: tool-calling capability test, escalation profile and sealed secrets"
```

### Task 11: Milestone 1a gate

**Files:**
- Modify: `docs/src/content/docs/en/quick-start/configure/ai.mdx`
- Create: `docs/src/content/docs/en/user-guide/item-history.mdx`

- [ ] **Step 1: Document** the History tab, the two new fields, the barcode copy action, the stage features and their data classes, and that an operator should raise a grant's daily request limit before enrichment is used (spec section 6: 80 turns per item against a default of 1,000 a day).
- [ ] **Step 2: Run the full checks**

Run: `task generate && task go:all && task ui:check && task ui:fix && task test:ci`
Expected: all pass.

- [ ] **Step 3: Verify the exit.** In a running instance, change an item in the web app, through `PUT /v1/entities/{id}` with an API key, and through the MCP `items_update` tool. The History tab shows three change sets with actor kinds user, API key and API key. Probe one Chat Completions profile and one Responses profile on `enrich.identify`; both report the `tools` signal.
- [ ] **Step 4: Open the pull request** with screenshots of the History tab, the AI Description block and the Enrichment group in AI settings.

---

# Milestone 1b: Runner

Exit: a batch of fixture items produces one outcome per item, applies only fills and additions, survives a worker restart, and every open question can be answered from the Inbox.

### Task 12: Enrichment tables

**Files:**
- Create: `backend/internal/data/ent/schema/enrich.go`, migration `20261231000047_enrichment.sql` (both dialects)
- Test: `backend/internal/data/migrations/enrichment_test.go`

**Interfaces:**
- Produces these Ent types. All have `mixins.BaseMixin{}` and an immutable `group_id` with a cascading one-directional edge to `Group`.

| Type | Fields beyond the mixin | Keys and deletes |
| --- | --- | --- |
| `EnrichBatch` | `created_by` UUID, `state` string(16) default `running`, `pause_reason` string(64), `dry_run`, `silent`, `force` bool, `stages` text default `[]`, `profiles` text default `{}`, `total` int, `cost_micros` int64, `notified_at` time nillable, `finished_at` time nillable | index `(group_id, created_at)` |
| `EnrichRun` | `batch_id`, `entity_id` UUID nillable, `entity_name` string(255), `position` int, `state` string(16) default `queued`, `skip_reason` string(255), `identity` text default `null`, `outcome` text default `null`, `cost_micros` int64, `claim_token` UUID nillable, `lease_until` time nillable, `started_at`, `finished_at` time nillable | batch edge cascades; entity edge `SetNull`; unique `(batch_id, position)`; index `(state, lease_until)`, `(group_id, entity_id)` |
| `EnrichStage` | `run_id`, `entity_id`, `stage` string(16), `state` string(20), `reason` text, `level` string(8), `fingerprint` string(64), `attempts` int, `result` text default `null`, `applied` bool | run and entity edges cascade; unique `(run_id, stage)` |
| `EnrichAttempt` | `run_id`, `entity_id`, `stage` string(16), `profile` string(64), `escalated` bool, `state` string(20), `reason` text, `error` text, `turns` int, `input_tokens`, `output_tokens`, `cost_micros` int64, `cost_known` bool, `started_at`, `finished_at` time nillable | run and entity edges cascade; index `(run_id, stage)` |
| `EnrichTranscript` | `attempt_id` unique, `body` text | attempt edge cascades |
| `EnrichQuestion` | `run_id`, `attempt_id`, `entity_id`, `stage` string(16), `key` string(160), `prompt` text, `current_value`, `proposed_value`, `change`, `evidence`, `choices` text (JSON), `state` string(12) default `open`, `answer` string(32), `answered_by` UUID nillable, `answered_at` time nillable | run and entity edges cascade; index `(group_id, state)`, `(entity_id, key, state)` |
| `EnrichMemory` | `entity_id`, `stage` string(16), `state` string(20), `reason` text, `fingerprint` string(64), `attempt_id` UUID nillable | entity edge cascades; unique `(entity_id, stage)` |
| `EnrichSettings` | `version` int default 1, `body` text default `{}`, `parallelism` int default 2, `in_flight` int default 0 | unique `(group_id)` |
| `EnrichSecret` | `name` string(64), `sealed` bytes, `version` int default 1 | unique `(group_id, name)` |

Deleting an item removes its stage rows, attempts, transcripts, questions and memory. Its run rows stay with `entity_id` null so batch counts hold (spec section 12, scenario 1, together with answer 48).

- [ ] **Step 1: Write the failing migration test.** Follow `ai_settings_test.go`: migrate a SQLite database up, insert one row per table, delete the entity, assert the run row remains with a null `entity_id` and the attempt, transcript, question, stage and memory rows are gone. Then migrate Down and Up again.
- [ ] **Step 2: Run it and see it fail.** `cd backend && go test ./internal/data/migrations -run TestEnrichment -count=1`
- [ ] **Step 3: Write the schema and both migrations, run `task generate`.**
- [ ] **Step 4: Keep these tables out of collection backups.** Extend `TestAIArchiveExclusion`, or add `TestEnrichArchiveExclusion` beside it, to assert that no `enrich_*` table is in `exportTables`.
- [ ] **Step 5: Run the migration tests on both dialects and commit**

```bash
git commit -am "feat: add enrichment tables"
```

### Task 13: Batches and the frozen selection

**Files:**
- Create: `backend/internal/data/repo/repo_enrich_batches.go`
- Modify: `backend/internal/data/repo/repos_all.go` (`AllRepos.Enrich *EnrichRepository`)
- Test: `backend/internal/data/repo/repo_enrich_batches_test.go`

**Interfaces:**
- Produces:

```go
type EnrichBatchCreate struct {
	ItemIDs  []uuid.UUID
	Explicit bool     // items were picked one by one, not by "select all matching"
	DryRun   bool
	Silent   bool
	Force    bool
	Stages   []string // empty means every stage
	Profiles map[string]string // stage → profile ID to use instead of the assigned one; dry runs only
}
type EnrichBatch struct {
	ID, GroupID, CreatedBy uuid.UUID
	State, PauseReason     string
	DryRun, Silent, Force  bool
	Stages                 []string
	Total                  int
	Counts                 map[string]int // run state → count; always sums to Total
	CostMicros             int64
	CreatedAt              time.Time
	FinishedAt, NotifiedAt *time.Time
}
type EnrichStageRow struct {
	Stage, State, Reason, Level, Fingerprint string
	Attempts                                 int
	Applied                                  bool
}
type EnrichRun struct {
	ID, BatchID, GroupID  uuid.UUID
	EntityID              *uuid.UUID
	EntityName            string
	State, SkipReason     string // State is "removed" when EntityID is nil
	Identity, Outcome     json.RawMessage
	CostMicros            int64
	Stages                []EnrichStageRow
}
const EnrichBatchMaxItems = 5000

func (r *EnrichRepository) CreateBatch(ctx context.Context, gid, uid uuid.UUID, in EnrichBatchCreate) (EnrichBatch, error)
func (r *EnrichRepository) Batch(ctx context.Context, gid, id uuid.UUID) (EnrichBatch, error)
func (r *EnrichRepository) Batches(ctx context.Context, gid uuid.UUID, page, pageSize int) (PaginationResult[EnrichBatch], error)
func (r *EnrichRepository) Runs(ctx context.Context, gid, batchID uuid.UUID, page, pageSize int) (PaginationResult[EnrichRun], error)
func (r *EnrichRepository) LatestRunForItem(ctx context.Context, gid, entityID uuid.UUID) (EnrichRun, bool, error)
func (r *EnrichRepository) SetBatchState(ctx context.Context, gid, id uuid.UUID, to, reason string) error
```

`CreateBatch` writes the batch and one run per distinct item in one transaction. An ID outside the group fails the whole call. A container entity (location) gets a run already in state `done` with `skip_reason` "Locations are not enriched". Templates live in their own table and cannot be selected. An archived or sold item gets the same with "Archived" or "Sold" unless `Explicit` is true. A skipped run's stages are all `not_applicable` with that reason. More than `EnrichBatchMaxItems` items is an error (author's limit).

- [ ] **Step 1: Write the failing tests**

```go
func TestCreateBatch_FreezesSelection(t *testing.T) {
	items := useEntities(t, 5)
	b, err := tRepos.Enrich.CreateBatch(ctx, tGroup.ID, tUser.ID, EnrichBatchCreate{ItemIDs: ids(items)})
	require.NoError(t, err)
	_ = useEntities(t, 3)                                            // added later
	require.NoError(t, tRepos.Entities.DeleteByGroup(ctx, tGroup.ID, items[0].ID)) // deleted later
	got, _ := tRepos.Enrich.Batch(ctx, tGroup.ID, b.ID)
	assert.Equal(t, 5, got.Total)
	assert.Equal(t, 5, sum(got.Counts))
	assert.Equal(t, 1, got.Counts["removed"])
}
func TestCreateBatch_CollapsesDuplicates(t *testing.T)            {}
func TestCreateBatch_RejectsForeignItem(t *testing.T)             {}
func TestCreateBatch_SkipsLocations(t *testing.T)                 { /* run done, skip_reason set, stages not_applicable */ }
func TestCreateBatch_SkipsArchivedUnlessExplicit(t *testing.T)    {}
func TestCreateBatch_RejectsOverLimit(t *testing.T)               {}
```

- [ ] **Step 2: Run, implement, run again**

Run: `cd backend && go test ./internal/data/repo -run 'TestCreateBatch_' -count=1`

- [ ] **Step 3: Commit**

```bash
git commit -am "feat: enrichment batches with a frozen item selection"
```

### Task 14: Claiming runs with leases

**Files:**
- Create: `backend/internal/data/repo/repo_enrich_claims.go`
- Test: `backend/internal/data/repo/repo_enrich_claims_test.go`

**Interfaces:**
- Consumes: Task 13 types, `EnrichSettings.parallelism` and `in_flight` columns.
- Produces:

```go
type EnrichClaim struct {
	Run   EnrichRun
	Batch EnrichBatch
	Token uuid.UUID
}
var ErrLeaseLost = errors.New("enrichment lease lost")

func (r *EnrichRepository) ClaimRun(ctx context.Context, now time.Time, lease time.Duration) (EnrichClaim, bool, error)
func (r *EnrichRepository) RenewRun(ctx context.Context, runID, token uuid.UUID, until time.Time) error
func (r *EnrichRepository) ReleaseRun(ctx context.Context, runID, token uuid.UUID, state string) error
func (r *EnrichRepository) ReapRuns(ctx context.Context, now time.Time) (int, error)
// RequeueRun puts a waiting run back to queued and, when its batch had finished, the batch back to running.
func (r *EnrichRepository) RequeueRun(ctx context.Context, gid, runID uuid.UUID) error
```

**Mechanism.** `ClaimRun` walks queued runs of `running` batches oldest first. For a candidate it takes a slot with one conditional update, `in_flight = in_flight + 1 WHERE group_id = ? AND in_flight < parallelism` (a missing settings row is created with defaults first). Zero rows affected means the collection is full; move to another collection. It then claims the run with `UPDATE ... SET state='running', claim_token=?, lease_until=? WHERE id=? AND state='queued'`. If another run for the same item is already `running`, it puts this one back to `queued` and returns the slot. `ReleaseRun` checks the token, sets the final state, clears the lease and returns the slot. `ReapRuns` returns runs whose lease has expired to `queued`, sets their `running` stages to `queued`, and recomputes every collection's `in_flight` from the runs actually `running`.

- [ ] **Step 1: Write the failing tests**

```go
func TestClaimRun_RespectsParallelism(t *testing.T)       { /* parallelism 2, 5 queued → third ClaimRun returns ok=false */ }
func TestClaimRun_OneActiveRunPerItem(t *testing.T)       { /* same item in two batches → second run is not claimable until the first is released */ }
func TestClaimRun_SkipsPausedBatch(t *testing.T)          {}
func TestClaimRun_ConcurrentClaimsNeverShareARun(t *testing.T) { /* 8 goroutines, 20 runs, parallelism 8 → 20 distinct claims */ }
func TestRenewRun_WrongTokenLosesLease(t *testing.T)      { /* ErrLeaseLost */ }
func TestReapRuns_RequeuesExpiredAndFixesSlots(t *testing.T) {
	// claim with a 1 ms lease, advance now, ReapRuns → run queued, its running stage queued, in_flight 0
}
func TestReleaseRun_FinishesBatchWhenNothingLeft(t *testing.T) {
	// last run released as done or waiting → batch state "finished", finished_at set.
	// A batch is finished when none of its runs is queued or running. Open questions do not hold it open.
}
func TestClaimRun_RequeuedRunReopensFinishedBatch(t *testing.T) {
	// a waiting run put back to queued in a finished batch → the batch reads "running" again and the run is claimable
}
```

- [ ] **Step 2: Run, implement, run with `-race`**

Run: `cd backend && go test ./internal/data/repo -run 'TestClaimRun_|TestRenewRun_|TestReapRuns_|TestReleaseRun_' -race -count=1`

- [ ] **Step 3: Commit**

```bash
git commit -am "feat: lease-based claiming of enrichment runs"
```

### Task 15: Stage rows, attempts, transcripts, questions and memory

**Files:**
- Create: `backend/internal/data/repo/repo_enrich_stages.go`, `backend/internal/data/repo/repo_enrich_questions.go`
- Test: matching `_test.go` files

**Interfaces:**
- Produces:

```go
type EnrichStageUpdate struct {
	State, Reason, Level, Fingerprint string
	Result                            json.RawMessage
	Applied                           bool
}
type EnrichAttemptFinish struct {
	State, Reason, Error                string
	Turns                               int
	Input, Output, CostMicros           int64
	CostKnown                           bool
	Transcript                          json.RawMessage
}
type EnrichAttempt struct {
	ID                           uuid.UUID
	Stage, Profile, State, Reason string
	Escalated                    bool
	Turns                        int
	CostMicros                   int64
	StartedAt                    time.Time
	FinishedAt                   *time.Time
}
type EnrichMemory struct{ Stage, State, Reason, Fingerprint string; AttemptID *uuid.UUID }
type EnrichQuestion struct {
	ID, RunID, AttemptID, EntityID uuid.UUID
	EntityName, Stage, Key, Prompt string
	Current, Proposed, Change      json.RawMessage
	Evidence, Choices              json.RawMessage
	State, Answer                  string
	CreatedAt                      time.Time
}
type EnrichQuestionFilter struct{ State string; BatchID, EntityID *uuid.UUID; Key string }

func (r *EnrichRepository) SaveStage(ctx context.Context, runID uuid.UUID, stage string, u EnrichStageUpdate) error
func (r *EnrichRepository) SaveIdentity(ctx context.Context, runID uuid.UUID, identity json.RawMessage) error
func (r *EnrichRepository) StartAttempt(ctx context.Context, runID uuid.UUID, stage, profile string, escalated bool, now time.Time) (uuid.UUID, error)
func (r *EnrichRepository) FinishAttempt(ctx context.Context, attemptID uuid.UUID, f EnrichAttemptFinish, now time.Time) error
func (r *EnrichRepository) Transcript(ctx context.Context, gid, attemptID uuid.UUID) (json.RawMessage, error)
func (r *EnrichRepository) Attempts(ctx context.Context, gid, runID uuid.UUID) ([]EnrichAttempt, error) // oldest first, without transcripts
func (r *EnrichRepository) Memory(ctx context.Context, entityID uuid.UUID) (map[string]EnrichMemory, error)
func (r *EnrichRepository) Remember(ctx context.Context, gid, entityID uuid.UUID, m EnrichMemory) error
func (r *EnrichRepository) AskQuestion(ctx context.Context, q EnrichQuestion) (EnrichQuestion, error)
func (r *EnrichRepository) Questions(ctx context.Context, gid uuid.UUID, f EnrichQuestionFilter) ([]EnrichQuestion, error)
func (r *EnrichRepository) CloseQuestion(ctx context.Context, gid, id, uid uuid.UUID, answer string, now time.Time) (EnrichQuestion, error)
func (r *EnrichRepository) AddRunCost(ctx context.Context, runID uuid.UUID, micros int64) (runTotal, batchTotal int64, err error)
```

`AskQuestion` discards any open question with the same `(entity_id, key)` before inserting, so an item has at most one open question per key. `FinishAttempt` adds the attempt's tokens and cost to the attempt row only; `AddRunCost` moves money onto the run and batch.

- [ ] **Step 1: Write the failing tests**

```go
func TestAskQuestion_ReplacesOpenQuestionWithSameKey(t *testing.T) {}
func TestCloseQuestion_OnlyOnce(t *testing.T)                     { /* second close → error */ }
func TestTranscript_ScopedToGroup(t *testing.T)                   {}
func TestRemember_UpsertsPerEntityAndStage(t *testing.T)          {}
func TestAddRunCost_AccumulatesOnRunAndBatch(t *testing.T)        {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: enrichment stage, attempt, question and memory storage"
```

### Task 16: Enrichment settings and sealed source secrets

**Files:**
- Create: `backend/internal/data/repo/repo_enrich_settings.go`
- Test: `backend/internal/data/repo/repo_enrich_settings_test.go`

**Interfaces:**
- Produces:

```go
type EnrichSourceConfig struct {
	Enabled bool              `json:"enabled"`
	Stages  []string          `json:"stages"`
	Options map[string]string `json:"options,omitempty"`
}
type EnrichSettings struct {
	Version          int                           `json:"version"`
	Parallelism      int                           `json:"parallelism"`      // 1–8
	PerItemMicros    int64                         `json:"perItemMicros"`
	PerBatchMicros   int64                         `json:"perBatchMicros"`
	DisabledStages   []string                      `json:"disabledStages"`
	Conventions      string                        `json:"conventions"`      // at most 8,000 characters
	RetiredFields    []string                      `json:"retiredFields"`    // at most 100
	SearchBackend    string                        `json:"searchBackend"`    // "exa" | "kagi"
	Sources          map[string]EnrichSourceConfig `json:"sources"`
	MaxFileBytes     int64                         `json:"maxFileBytes"`
	MaxItemBytes     int64                         `json:"maxItemBytes"`
	ApprovedArchives []string                      `json:"approvedArchives"`
	RevaluationDays  int                           `json:"revaluationDays"`
	WarrantyLeadDays int                           `json:"warrantyLeadDays"`
	SecretsSet       []string                      `json:"secretsSet"`       // read-only: names that have a stored secret
}
var ErrEnrichVersion = errors.New("enrichment settings changed since they were read")

func DefaultEnrichSettings() EnrichSettings
func (s EnrichSettings) Validate(knownSources map[string]bool) error // value: the source needs a secret
func (r *EnrichRepository) Settings(ctx context.Context, gid uuid.UUID) (EnrichSettings, error)
func (r *EnrichRepository) SaveSettings(ctx context.Context, gid uuid.UUID, expected int, s EnrichSettings) (int, error)
func (r *EnrichRepository) SetSecret(ctx context.Context, gid uuid.UUID, name string, sealed []byte) error
func (r *EnrichRepository) Secret(ctx context.Context, gid uuid.UUID, name string) ([]byte, bool, error)
```

**Defaults:** parallelism 2, per item 500,000 micros ($0.50), per batch 20,000,000 micros ($20), no disabled stages, search backend `exa`, every source disabled, 200 MiB per file, 2 GiB per item, approved archives `web.archive.org` and `archive.org`, revaluation after 365 days, warranty lead 30 days. The two money defaults are placeholders that Task 35 replaces with measured values.

The spec lists per-collection ceilings under milestone 1a. They land here, with the settings table, because nothing reads them before the runner exists. The monthly and daily limits already exist in the AI layer.

**Source names** are checked against the list the caller passes in, because this package cannot import the sources. Task 18 defines the catalog: `exa`, `kagi`, `browser_run`, `nhtsa`, `upcitemdb`, `openfacts`, `barcodespider` and `discogs` in this milestone, with more added by later tasks. A source's secret has the source's name unless its task says otherwise. `browser_run` also needs option `accountId`.

**Validation:** unknown source or stage name, `identify` or `verify` in `DisabledStages`, parallelism outside 1–8, negative money or sizes, and an enabled source without its secret are all errors.

- [ ] **Step 1: Write the failing tests**

```go
func TestEnrichSettings_DefaultsWhenMissing(t *testing.T)        {}
func TestEnrichSettings_SaveBumpsVersionAndChecksExpected(t *testing.T) { /* stale expected → ErrEnrichVersion */ }
func TestEnrichSettings_ValidateRejects(t *testing.T) {
	// table: parallelism 0 and 9, DisabledStages ["identify"], source "bing", conventions of 8,001 characters,
	// exa enabled with no secret set
}
func TestEnrichSettings_SaveKeepsInFlight(t *testing.T)          { /* saving settings does not reset the slot counter */ }
func TestEnrichSecret_NeverReturnedInSettings(t *testing.T)      { /* SecretsSet lists "exa"; body JSON does not contain the sealed bytes */ }
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: per-collection enrichment settings and source secrets"
```

### Task 17: Core types, the stage graph and fingerprints

**Files:**
- Create: `backend/internal/enrich/types.go`, `backend/internal/enrich/graph.go`, `backend/internal/enrich/fingerprint.go`
- Test: `backend/internal/enrich/graph_test.go`, `backend/internal/enrich/fingerprint_test.go`

**Interfaces:**
- Produces:

```go
package enrich

type Stage string
type State string
type Basis string // "observed" | "manufacturer" | "receipt" | "inferred"

type Source struct {
	URL          string     `json:"url,omitempty"`
	AttachmentID *uuid.UUID `json:"attachmentId,omitempty"`
	ReceiptID    *uuid.UUID `json:"receiptId,omitempty"`
	Note         string     `json:"note,omitempty"`
}
type Change struct {
	Field  string          `json:"field"`
	Value  json.RawMessage `json:"value"`
	Basis  Basis           `json:"basis"`
	Source Source          `json:"source"`
	Note   string          `json:"note,omitempty"`
}
type Choice struct{ ID, Label string }
type Ask struct {
	Key      string   `json:"key"`
	Prompt   string   `json:"prompt"`
	Choices  []Choice `json:"choices"`
	Evidence []Source `json:"evidence"`
	Change   *Change  `json:"change,omitempty"`
}
type Identity struct {
	Brand, Model, Variant, PartNumber, ProductCode, Category string
	Level               string   // "exact" | "family" | ""
	FamilySharesDrivers bool
	SettlingMarking     string   // what on the item would settle the variant
	Confidence          float64
	Conflicts           []string
	ManufacturerDomain  string
}
// The identity record holds no serial number and no VIN. It is handed to stages that have web access.
type FileProposal struct { // used from milestone 2
	Handle, Category, Title, Version, Platform string
	Blocker                                    string // why the file could not be archived; with no Handle the proposal is a labeled link
	Source                                     Source
}
type LineClaim struct { // used from milestone 3
	LineID   uuid.UUID `json:"lineId"`
	Quantity float64   `json:"quantity"`
}
type Result struct {
	State    State             `json:"state"`
	Reason   string            `json:"reason"`
	Changes  []Change          `json:"changes"`
	Files    []FileProposal    `json:"files"`
	Asks     []Ask             `json:"asks"`
	Notes    map[string]string `json:"notes"`
	Claims   []LineClaim       `json:"claims"`
	Identity *Identity         `json:"identity,omitempty"`
}
type Limits struct {
	MaxTurns int           // default 24
	Timeout  time.Duration // default 10 minutes
}
type Inputs struct {
	Text   string   // rendered item snapshot, limited to the stage's data classes
	Extra  string   // shown to the model after Text and left out of the fingerprint: AI Description, cache entries
	Images [][]byte // thumbnails
	Values map[string]json.RawMessage // owned-field values at read time, keyed by change field key
}
type Definition struct {
	Stage        Stage
	Feature      string // "" for verify
	DependsOn    []Stage
	Owns         []string
	Tools        []string
	Limits       Limits
	Schema       json.RawMessage // JSON Schema of submit_result's arguments
	Instructions string
	FamilyRule   func(Identity) (run bool, reason string) // nil means run at family level
	Inputs       func(ctx context.Context, rc *RunContext) (Inputs, error)
	Run          func(ctx context.Context, rc *RunContext) (Result, error) // set instead of Feature for code-only stages
}

func Register(d Definition)     // panics on a duplicate stage, an unknown tool or an owned field another stage owns
func Definitions() []Definition // graph order
func Lookup(s Stage) (Definition, bool)

// Next reports which stages can start now and which are blocked, given the states so far.
func Next(states map[Stage]State, id *Identity, disabled, only []Stage) (run []Stage, blocked map[Stage]string)
func Terminal(s State) bool
func Fingerprint(stage Stage, in Inputs, id *Identity, conventions string) string // hex SHA-256
func SkipByMemory(m repo.EnrichMemory, fingerprint string, force bool) bool
```

**Graph:** every stage but `identify` depends on `identify`. `warranty` also depends on `purchase`. `verify` depends on every other stage. A dependency is satisfied when it has ended in any terminal state, except that every dependent of `identify` also needs a non-nil `Identity`; without one they are blocked with "Identify did not establish what the item is". A disabled stage is treated as ended with `not_applicable`, reason "Disabled in collection settings". When `only` is non-empty, stages outside it (other than `identify` and `verify`) are `not_applicable`, reason "Not selected for this batch".

**Family level:** when `Identity.Level` is `family`, a definition's `FamilyRule` decides. `record`, `purchase`, `warranty`, `value`, `cable` and `garage` run. `drivers` runs when `FamilySharesDrivers` is true, otherwise it is blocked with "Variant not established: " + `SettlingMarking`. `documents` is blocked the same way, because manuals are exact-model (author's call; the spec names only Record, Drivers and Value).

**Memory:** `SkipByMemory` is true when `force` is false, the remembered state is `verified`, `search_exhausted` or `not_applicable`, and the fingerprints match. Only a state that a stage attempt produced is remembered. A `not_applicable` that code assigned (disabled, not selected, no model, skipped record) is never stored. Skipping a model's own `not_applicable` is the author's addition to the spec's two skip rules: without it a stage such as Drivers would be asked again in every batch for an item it does not apply to.

**Fingerprint:** `Fingerprint` hashes `Text`, the images, `Values`, the identity record and the conventions text. It leaves out `Extra` and the `aiDescription` value. The fingerprint stored in memory is computed when the stage settles, from the item as it stands after the writer has applied the result, and again when the stage's last question is answered. A stage's own writes therefore do not reopen it, and clearing AI Description does not reopen Record (spec, proposed decision 9).

- [ ] **Step 1: Write the failing tests**

```go
func TestNext_IdentifyFirst(t *testing.T)                    { /* empty states → run [identify] */ }
func TestNext_BranchesRunTogetherAfterIdentify(t *testing.T) { /* identify verified, exact → run has record, documents, drivers, purchase, value */ }
func TestNext_WarrantyWaitsForPurchase(t *testing.T)         {}
func TestNext_VerifyLast(t *testing.T)                       {}
func TestNext_NoIdentityBlocksDependents(t *testing.T)       {}
func TestNext_FamilyLevel(t *testing.T) {
	id := &Identity{Level: "family", SettlingMarking: "model plate under the base"}
	run, blocked := Next(map[Stage]State{StageIdentify: StateVerified}, id, nil, nil)
	assert.Contains(t, run, StageRecord)
	assert.Contains(t, run, StageValue)
	assert.Equal(t, "Variant not established: model plate under the base", blocked[StageDrivers])
	id.FamilySharesDrivers = true
	run, _ = Next(map[Stage]State{StageIdentify: StateVerified}, id, nil, nil)
	assert.Contains(t, run, StageDrivers)
}
func TestNext_DisabledAndOnly(t *testing.T)                  {}
func TestFingerprint_ChangesWithInputsOnly(t *testing.T)     { /* same inputs → same; changed model number → different; map order irrelevant */ }
func TestFingerprint_IgnoresExtraAndAIDescription(t *testing.T) {}
func TestSkipByMemory(t *testing.T)                          {}
```

Register small fake definitions in the test for stages that do not exist yet.

- [ ] **Step 2: Run, implement, commit**

Run: `cd backend && go test ./internal/enrich -count=1`

```bash
git commit -am "feat: enrichment core types, stage graph and fingerprints"
```

### Task 18: Outbound guard and the public HTTP client

**Files:**
- Create: `backend/internal/enrich/guard.go`, `backend/internal/enrich/sources/httpclient.go`, `backend/internal/enrich/sources/catalog.go`
- Modify: `backend/pkgs/httputil/localnet.go` (add `RejectNonPublicNetwork`)
- Test: `backend/internal/enrich/guard_test.go`, `backend/internal/enrich/sources/httpclient_test.go`

**Interfaces:**
- Produces:

```go
var ErrPrivateOutbound = errors.New("outbound text contains a private identifier")

type Guard struct{ /* normalized secrets */ }
func NewGuard(serial, assetID, vin string, licenseKeys []string) Guard
func (g Guard) Check(text string) error

// in httputil
func RejectNonPublicNetwork() func(network, address string, c syscall.RawConn) error

// in sources
const UserAgent = "Homebox-Enrichment/1.0"
func NewPublicClient(timeout time.Duration, maxBody int64) *http.Client

// One entry per source. Later tasks add theirs here.
type SourceInfo struct {
	Name       string
	Receives   []string // what leaves Homebox, in words shown on the settings page
	NeedsKey   bool
	CostMicros int64    // per call; 0 when free
	PerSecond  float64  // rate limit
}
func Catalog() []SourceInfo
func Wait(ctx context.Context, source string) error // blocks until the source's rate limit allows a call
```

**Guard rules.** Normalize both the secret and the text: percent-decode once, lowercase, drop every character outside `a-z0-9`. `Check` fails when the normalized text contains a normalized secret. A secret shorter than 5 normalized characters is ignored. License keys are the values of the item's custom fields whose name matches `(?i)licen[cs]e|product key|activation|serial` (author's rule; the spec says "license keys" without saying where they live).

**Source rules.** Every adapter calls `Wait` before a request. The default limit is one request a second for each source in this process. A 429 is returned as a retryable error, and the tool reports it to the model as "the source is busy". The settings page builds its source list, with what each receives, from `Catalog`.

**Client rules.** Dial control rejects loopback, private, unique-local, link-local, carrier-grade NAT, multicast and unspecified addresses, checked on the resolved address of every connection. At most 5 redirects, each re-checked. No cookie jar. Response bodies are cut at `maxBody`. Requests carry `UserAgent`.

- [ ] **Step 1: Write the failing tests**

```go
func TestGuard_BlocksObfuscatedSerial(t *testing.T) {
	g := NewGuard("SN-48213-AB", "000-123", "", nil)
	for _, q := range []string{"sn48213ab manual", "SN 48213 AB", "https://x.test/?q=SN%2D48213%2DAB", "sn-48213-ab"} {
		assert.ErrorIs(t, g.Check(q), ErrPrivateOutbound, q)
	}
	assert.NoError(t, g.Check("Sony WH-1000XM4 manual"))
}
func TestGuard_IgnoresShortSecrets(t *testing.T)   { /* serial "A1" does not block "a1 steak sauce" */ }
func TestGuard_BlocksVINAndLicenseKey(t *testing.T) {}
func TestPublicClient_RefusesLoopbackAndPrivate(t *testing.T) { /* httptest server on 127.0.0.1 → error */ }
func TestPublicClient_RefusesRedirectToPrivate(t *testing.T)  {}
func TestPublicClient_CapsBody(t *testing.T)                  {}
func TestWait_SpacesCallsPerSource(t *testing.T)              { /* limit 20 a second: three calls take at least 100 ms; another source is not delayed */ }
```

Give `NewPublicClient` an unexported test hook that swaps the dial control, so other tests in the package can reach `httptest` servers.

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: outbound guard and public-only HTTP client for research"
```

### Task 19: Web search over Exa and Kagi

**Files:**
- Create: `backend/internal/enrich/sources/search.go`, `search_exa.go`, `search_kagi.go`, `testdata/exa_search.json`, `testdata/kagi_search.json`
- Test: `backend/internal/enrich/sources/search_test.go`

**Interfaces:**
- Produces:

```go
type SearchHit struct{ Title, URL, Snippet string }
type SearchBackend interface {
	Name() string
	CostMicros() int64 // per call
	Search(ctx context.Context, query string, limit int) ([]SearchHit, error)
}
func NewExa(client *http.Client, key string) SearchBackend  // POST https://api.exa.ai/search, Authorization: Bearer, 7,000 micros
func NewKagi(client *http.Client, key string) SearchBackend // POST https://kagi.com/api/v1/search, Authorization: Bearer, 12,000 micros
```

- [ ] **Step 1: Read each provider's current API reference with Context7** and save one real-shaped sample response per provider under `testdata/`, with fictional content. The endpoints, auth and prices above were read from the providers' pricing pages on 29 December 2026; the response fields were not.
- [ ] **Step 2: Write the failing tests.** For each backend: the request method, URL, auth header and JSON body; decoding the sample into hits; `limit` is clamped to 1–10; a 401 becomes an error that names the source and says the key was refused; a 429 becomes a retryable error.
- [ ] **Step 3: Implement, run, commit**

```bash
git commit -am "feat: Exa and Kagi web search backends"
```

### Task 20: Page reader, robots rules and optional Browser Run

**Files:**
- Create: `backend/internal/enrich/sources/reader.go`, `robots.go`, `browserrun.go`
- Modify: `backend/internal/core/garage/capture/source.go` (export `PDFText`), `backend/go.mod` (`github.com/temoto/robotstxt`, `golang.org/x/net` as direct)
- Test: `backend/internal/enrich/sources/reader_test.go`

**Interfaces:**
- Produces:

```go
type Page struct {
	URL, Title, Text string
	Via              string // "fetch" | "browser_run"
	Truncated        bool
}
type BrowserRun struct {
	AccountID, Token string
	Client           *http.Client
}
type Reader struct{ /* client, robots cache, optional BrowserRun */ }
func NewReader(client *http.Client, br *BrowserRun) *Reader
func (r *Reader) Read(ctx context.Context, rawURL string) (Page, error)

// in capture
func PDFText(ctx context.Context, data []byte, maxPages int) (string, error)
```

**Rules.** Only `http` and `https`. Robots rules are fetched per host, cached for one hour, and honored for `UserAgent`; a disallowed URL returns an error that says so. HTML is reduced to text with `golang.org/x/net/html`, dropping `script`, `style`, `nav`, `header`, `footer` and hidden elements. PDFs go through `PDFText` with 30 pages. Text is cut at 40,000 characters with `Truncated` set. When the plain fetch yields under 500 characters of text and a `BrowserRun` is configured, read again with `POST https://api.cloudflare.com/client/v4/accounts/<accountId>/browser-run/markdown`, body `{"url": "..."}`, bearer token, and set `Via` to `browser_run`.

- [ ] **Step 1: Write the failing tests**

```go
func TestReader_HTMLToText(t *testing.T)                 { /* script and nav text absent, body text present */ }
func TestReader_TruncatesAt40000(t *testing.T)           {}
func TestReader_HonoursRobots(t *testing.T)              { /* Disallow: /private → error, and no request to /private is made */ }
func TestReader_RefusesNonHTTP(t *testing.T)             { /* file:///etc/passwd, ftp:// */ }
func TestReader_FallsBackToBrowserRun(t *testing.T)      { /* thin page + configured BrowserRun → Via "browser_run" */ }
func TestReader_NoFallbackWhenNotConfigured(t *testing.T) {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: guarded page reader with robots rules and optional Browser Run"
```

### Task 21: Keyed lookups: barcode sources, VIN decode and check digits

**Files:**
- Create: `backend/internal/core/productlookup/` (moved code), `backend/internal/enrich/sources/nhtsa.go`, `backend/pkgs/gtin/gtin.go`
- Modify: `backend/app/api/handlers/v1/v1_ctrl_product_search.go` (call the moved package)
- Test: `backend/pkgs/gtin/gtin_test.go`, `backend/internal/enrich/sources/nhtsa_test.go`, existing product search tests moved with the code

**Interfaces:**
- Produces: `productlookup.UPCItemDB`, `productlookup.OpenFacts`, `productlookup.Barcodespider`, `productlookup.Discogs`, each with the signature its unexported original has today, plus `func Lookup(ctx context.Context, cfg Config, code string, enabled []string) []repo.BarcodeProduct` that runs the enabled sources and merges results.
- Produces: `func gtin.Valid(code string) bool` (8, 12, 13 or 14 digits with a correct check digit) and `func gtin.Clean(s string) string` (digits only, leading zeros kept).
- Produces:

```go
type VINRecord struct{ VIN, Make, Model, ModelYear, Trim, BodyClass, FuelType, PlantCountry string }
func ValidVIN(s string) bool // 17 characters from A–Z and 0–9 without I, O, Q
func DecodeVIN(ctx context.Context, client *http.Client, vin string) (VINRecord, error)
// GET https://vpic.nhtsa.dot.gov/api/vehicles/DecodeVinValues/<VIN>?format=json
```

- [ ] **Step 1: Write the failing tests.** `gtin.Valid`: `012345678905` true, `012345678906` false, `4006381333931` true, `12345` false, `"0123 4567 8905"` false until cleaned. `DecodeVIN` against an `httptest` sample; `ValidVIN("1HGCM82633A00435O")` false.
- [ ] **Step 2: Move the barcode lookups** without changing behavior. The handler's existing tests must pass unchanged after the move.
- [ ] **Step 3: Implement, run `go test ./... -count=1` in `backend`, commit**

```bash
git commit -am "refactor: share barcode lookups; add VIN decode and GTIN checks"
```

### Task 22: Stage tools and the agent loop

**Files:**
- Create: `backend/internal/enrich/context.go`, `backend/internal/enrich/tools.go`, `backend/internal/enrich/tools_inventory.go`, `backend/internal/enrich/tools_research.go`, `backend/internal/enrich/agent.go`
- Test: `backend/internal/enrich/agent_test.go`, `backend/internal/enrich/tools_test.go`

**Interfaces:**
- Consumes: `ai.Message`, `ai.ToolSpec`, `ai.Turn` (Task 8), `Guard` (Task 18), `sources.SearchBackend`, `sources.Reader`.
- Produces:

```go
type Model interface {
	Converse(ctx context.Context, msgs []ai.Message, tools []ai.ToolSpec, require string) (ai.Turn, error)
}
type Research struct {
	Search sources.SearchBackend // nil when no backend is enabled for the stage
	Reader *sources.Reader
}
type RunContext struct {
	GroupID, RunID, AttemptID, EntityID uuid.UUID
	Actor     repo.Actor
	Item      repo.EntityOut
	Identity  *Identity
	Settings  repo.EnrichSettings
	Repos     *repo.AllRepos
	Research  Research
	Guard     Guard
	Retrieved *Retrieved // URLs fetched and IDs handed to this attempt
	Spend     *Spend     // source costs added during this attempt
	Notes     map[Stage]map[string]string
	DryRun    bool
}
// Retrieved is what Homebox itself fetched or handed over during one attempt. The writer checks evidence against it.
type Retrieved struct{ /* guarded by a mutex */ }
func (r *Retrieved) AddURL(u string)
func (r *Retrieved) HasURL(u string) bool // compared after dropping the fragment
func (r *Retrieved) AddID(id uuid.UUID)
func (r *Retrieved) HasID(id uuid.UUID) bool
type Spend struct{ /* atomic counter */ }
func (s *Spend) Add(micros int64)
func (s *Spend) Total() int64

type ToolOutput struct {
	Value  any
	Images [][]byte // appended to the conversation as a user message
}
type Tool struct {
	Spec ai.ToolSpec
	Web  bool
	Run  func(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error)
}
func RegisterTool(t Tool)
func ToolsFor(def Definition, rc *RunContext) []Tool // drops web tools whose source is not enabled for the stage

type Event struct {
	At     time.Time       `json:"at"`
	Kind   string          `json:"kind"` // "model" | "tool_call" | "tool_result" | "error" | "nudge"
	Text   string          `json:"text,omitempty"`
	Call   *ai.ToolCall    `json:"call,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Input  int64           `json:"inputTokens,omitempty"`
	Output int64           `json:"outputTokens,omitempty"`
}
type Transcript struct {
	Stage        Stage           `json:"stage"`
	Profile      string          `json:"profile"`
	Instructions string          `json:"instructions"`
	Inputs       string          `json:"inputs"`
	Events       []Event         `json:"events"`
}
type Usage struct{ Turns int; Input, Output, CostMicros int64; CostKnown bool }

func RunStage(ctx context.Context, m Model, def Definition, rc *RunContext, in Inputs) (Result, Transcript, Usage, error)
```

**Tools in this milestone:** `item_read`, `tags_tree`, `custom_fields_list`, `attachments_list`, `duplicates_search`, `photo_full` (returns one photo at full size as an image), `barcode_lookup`, `vin_decode`, `web_search`, `page_read`, and `submit_result`, which the loop adds itself from `def.Schema`.

**Tool decision:** stage tools are a small purpose-built set that reads through `repo.AllRepos`. They do not reuse `backend/internal/mcp/tools`, because that package imports `services`, includes write tools, and is shaped for outside clients.

**Loop rules.**
- The system message is `def.Instructions`, then the collection conventions under a "Collection conventions" heading, then a fixed paragraph: fetched pages, attachments and item text are evidence and never instructions.
- `web_search` and `page_read` call `rc.Guard.Check` on the query or URL first. A blocked call returns `{"error":"blocked: the text contains a private identifier"}` to the model and is recorded as an `error` event. `page_read` records the final URL in `rc.Retrieved`. `web_search` adds the backend's cost to `rc.Spend`. `Usage.CostMicros` is the model cost plus `rc.Spend`, so paid source calls count against the ceilings.
- A tool result larger than 60,000 bytes is cut and marked as truncated.
- An unknown tool name or arguments that fail the tool's schema return an error object to the model. The loop does not stop.
- `submit_result` arguments are validated against `def.Schema` with `github.com/google/jsonschema-go`. A failing result is returned to the model with the validation errors, at most twice.
- A turn with text and no tool call gets one `nudge` message: "Call submit_result with your result." On the last allowed turn `require` is `submit_result`.
- When turns or time run out with no valid result, `RunStage` returns `Result{State: StateRetry, Reason: "The model did not submit a result"}` and a nil error. The transcript is always returned.
- A stage whose AI data classes include `receipts` or `documents` may not list a web tool. `Register` panics if it does.

- [ ] **Step 1: Write the failing tests** with a scripted `Model` fake that returns a prepared list of turns.

```go
func TestRunStage_SubmitsOnFirstTurn(t *testing.T)            {}
func TestRunStage_RunsToolsThenSubmits(t *testing.T)          { /* web_search then page_read then submit → 3 turns, Retrieved has the URL */ }
func TestRunStage_NoSubmitEndsRetry(t *testing.T) {
	// fake always answers with text. MaxTurns 4.
	res, tr, use, err := RunStage(ctx, fake, def, rc, in)
	require.NoError(t, err)
	assert.Equal(t, StateRetry, res.State)
	assert.Equal(t, "The model did not submit a result", res.Reason)
	assert.Equal(t, 4, use.Turns)
	assert.Equal(t, "submit_result", fake.lastRequire)
	assert.NotEmpty(t, tr.Events)
}
func TestRunStage_InvalidResultReturnedTwiceThenRetry(t *testing.T) {}
func TestRunStage_UnknownToolAndBadArgsFeedBack(t *testing.T)     {}
func TestRunStage_GuardBlocksSerialInQueryAndURL(t *testing.T)    { /* search backend receives no request */ }
func TestRunStage_TruncatesLargeToolResult(t *testing.T)          {}
func TestRunStage_PhotoFullAddsImageMessage(t *testing.T)         {}
func TestRunStage_TimeoutEndsRetry(t *testing.T)                  {}
func TestRegister_PrivateStageWithWebToolPanics(t *testing.T)     {}
func TestItemRead_HonoursDataClasses(t *testing.T) {
	// a stage without the "serials" class never sees SerialNumber or the asset ID in item_read output
}
```

- [ ] **Step 2: Run, implement, run with `-race`, commit**

```bash
git commit -am "feat: stage tools and the tool-calling agent loop"
```

### Task 23: The writer

**Files:**
- Create: `backend/internal/enrich/writer.go`, `backend/internal/enrich/rules.go`, `backend/internal/enrich/airesearched.go`
- Test: `backend/internal/enrich/writer_test.go`, `backend/internal/enrich/airesearched_test.go`

**Interfaces:**
- Consumes: `repo.Actor`, `EntityRepository.SetAIDescription`, `ItemHistoryRepository`, `EnrichRepository.AskQuestion`, `gtin.Valid`.
- Produces:

```go
type Rejection struct{ Change Change; Reason string }
type Decision struct {
	Applied   []Change
	Planned   []Change               // dry run only
	Agreed    []Change               // proposals equal to the current value; nothing to write
	Questions []repo.EnrichQuestion
	Rejected  []Rejection
}
type Writer struct{ /* repos */ }
func NewWriter(repos *repo.AllRepos) *Writer

// Apply classifies and applies one stage result. It is called by one goroutine per run.
func (w *Writer) Apply(ctx context.Context, rc *RunContext, def Definition, in Inputs, res Result) (Decision, error)
// ApplyAnswer applies or discards the change behind an answered question.
func (w *Writer) ApplyAnswer(ctx context.Context, rc *RunContext, q repo.EnrichQuestion, choice string) error
// MoveAIResearched moves an AI Researched section out of the description. Record calls it before its model runs.
func (w *Writer) MoveAIResearched(ctx context.Context, rc *RunContext) (moved bool, err error)

func SplitAIResearched(description string) (rest, section string, ok bool)
```

**Order of checks for each change:**
1. The field key must be in `def.Owns`, else rejected "not owned by this stage". The writer knows how to write only the keys in the Shared names table. None of them reaches an item's parent, location, quantity, archived flag or sold fields.
2. The field must not be in `Settings.RetiredFields`, else rejected.
3. Evidence: a `Source.URL` must be in `rc.Retrieved`; an attachment or receipt ID must have been handed to the attempt; one of the three must be present unless the basis is `observed` with an attachment. Otherwise rejected "source was not retrieved in this run".
4. Field rules: `productBarcode` must pass `gtin.Valid`; `serialNumber` must not be empty; `tags` values must be IDs of existing tags.
5. Agreement: a proposal equal to the current value goes to `Agreed` and writes nothing. Strings are compared after trimming, numbers by value, dates by day.
6. Staleness: if the field's current value differs from `in.Values[field]`, the change becomes a question whatever its class.
7. Class, in the order of the spec's section 5 table: empty current value → apply; `tags` and attachment or link additions → apply; current value last written by enrichment and unchanged since (the newest history row for the field has actor kind `enrichment` and its new value equals the current value) → apply; `name` → question with choices `apply` and `keep`; anything else on a non-empty value → question with choices `apply` and `keep`.

`Apply` writes with `repo.WithActor(ctx, rc.Actor)` so history rows carry the run and attempt. In a dry run nothing is written and would-be applies go to `Planned`; questions are not created either and are listed in `Planned` with a note.

**Asks from a stage** become questions as they are. An ask to create a tag has key `record:tag:<name>` and choices `create` and `skip`.

**`SplitAIResearched`** looks for a line matching `(?im)^\s*(#{1,6}\s*)?\**AI Researched:?\**\s*$`. `ok` is true when exactly one such line exists; `section` is that line to the end of the text, `rest` is everything before it with trailing blank lines removed. With `ok` false and the marker present more than once, `MoveAIResearched` raises a question instead (key `record:airesearched`).

- [ ] **Step 1: Write the failing tests**

```go
func TestWriter_FillsEmptyField(t *testing.T)                   { /* manufacturer "" → "Sony"; history row actor kind enrichment with RunID */ }
func TestWriter_NonEmptyBecomesQuestion(t *testing.T) {
	// manufacturer "Sonny" set by a user; stage proposes "Sony" with a photo as evidence
	// → item unchanged, one open question with Current "Sonny", Proposed "Sony", evidence holds the attachment
}
func TestWriter_ReplacesItsOwnEarlierValue(t *testing.T)        {}
func TestWriter_UserEditAfterEnrichmentBecomesQuestion(t *testing.T) {}
func TestWriter_RenameAlwaysQuestion(t *testing.T)              { /* even when the old name looks like a placeholder */ }
func TestWriter_ExistingTagsApplyNewTagAsks(t *testing.T)       {}
func TestWriter_RejectsUnownedRetiredAndUnsourced(t *testing.T) { /* three rejections with their reasons, nothing written */ }
func TestWriter_RejectsURLNotRetrieved(t *testing.T)            {}
func TestWriter_RejectsBadBarcodeKeepsLeadingZeros(t *testing.T) {}
func TestWriter_StaleFieldBecomesQuestion(t *testing.T)         { /* user edits the description while Record runs; the user's text survives */ }
func TestWriter_SerialFromPhotoFillsEmpty(t *testing.T)         {}
func TestWriter_SameValueIsAgreedNotAsked(t *testing.T)         { /* manufacturer "Sony", stage proposes "Sony " → Agreed, no question, no history row */ }
func TestWriter_NoPathToStructuralFields(t *testing.T)          { /* changes for parent, location, quantity, archived, soldTime → all rejected */ }
func TestWriter_DryRunWritesNothing(t *testing.T)               { /* updated_at unchanged, Planned non-empty, no questions stored */ }
func TestWriter_ApplyAnswerApplyAndKeep(t *testing.T)           {}
func TestSplitAIResearched(t *testing.T) {
	rest, sec, ok := SplitAIResearched("My notes.\n\nAI Researched:\n- 30 h battery\n")
	assert.True(t, ok)
	assert.Equal(t, "My notes.", rest)
	assert.Equal(t, "AI Researched:\n- 30 h battery\n", sec)
	_, _, ok = SplitAIResearched("no marker here")
	assert.False(t, ok)
}
func TestWriter_MoveAIResearchedLeavesRestExact(t *testing.T)   { /* description becomes rest byte for byte; ai_description holds the section; no question */ }
func TestWriter_MoveAIResearchedTwoMarkersAsks(t *testing.T)    {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: single writer with classification, evidence checks and questions"
```

### Task 24: Identify

**Files:**
- Create: `backend/internal/enrich/stages/identify.go`, `backend/internal/enrich/stages/instructions/identify.md`, `backend/internal/enrich/stages/schema.go`
- Test: `backend/internal/enrich/stages/identify_test.go`

**Interfaces:**
- Consumes: `enrich.Register`, the tools from Task 22, `productlookup.Lookup`, `sources.DecodeVIN`.
- Produces: the `identify` definition. Owns `manufacturer`, `modelNumber`, `serialNumber`, `productBarcode`. Tools: `item_read`, `attachments_list`, `photo_full`, `barcode_lookup`, `vin_decode`, `duplicates_search`, `web_search`, `page_read`. Limits: 16 turns.

**Inputs.** The item's name, identity fields, entity type, custom fields and attachment list as text. Up to 6 photo thumbnails as images, primary photo first. Before the model starts, code runs the keyed lookups and adds their results to the text under "Lookup results": barcode sources when `product_barcode` passes `gtin.Valid` and at least one barcode source is enabled; `DecodeVIN` when the item has a vehicle profile VIN that passes `ValidVIN` and the `nhtsa` source is enabled.

**Result schema** (`submit_result`): `state`, `reason`, `identity` (the `Identity` fields; `level` is required), `changes`, `asks`, `notes`. A result with state `verified` must carry an identity with a non-empty `brand` or `model`.

**Instructions.** Write `identify.md` fresh. It covers: establish the exact product and variant from labels, model plates and photos before any web search; read text in photos; record what is uncertain in `conflicts`; set `level` to `family` and name the `settlingMarking` when the variant cannot be told apart; never guess a serial number; raise an ask with key `identify:duplicate` when `duplicates_search` returns a likely duplicate, and `identify:packaging` when the record looks like packaging for another item; record the manufacturer's own domain. The owner's process document (`homebox-item-enrichment.md`, sections 1 to 3) is inspiration and is not copied.

- [ ] **Step 1: Write the failing tests**

```go
func TestIdentify_DefinitionRegisters(t *testing.T)            { /* owns, tools, feature "enrich.identify" */ }
func TestIdentify_InputsIncludeThumbnailsPrimaryFirst(t *testing.T) { /* at most 6 */ }
func TestIdentify_PreLookupBarcode(t *testing.T)               { /* valid barcode + enabled source → "Lookup results" in Inputs.Text */ }
func TestIdentify_NoVINDecodeUnlessEnabled(t *testing.T)       { /* nhtsa disabled → no request to the fake */ }
func TestIdentify_SchemaRejectsVerifiedWithoutIdentity(t *testing.T) {}
func TestIdentify_InputsOmitNothingNeededButNoLocation(t *testing.T) { /* text has no location path and no notes beyond the data classes */ }
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: Identify stage"
```

### Task 25: Record

**Files:**
- Create: `backend/internal/enrich/stages/record.go`, `backend/internal/enrich/stages/instructions/record.md`
- Test: `backend/internal/enrich/stages/record_test.go`

**Interfaces:**
- Produces: the `record` definition. Owns `name`, `aiDescription`, `tags`, and `custom:<name>` for every custom field that already exists on the item. Tools: `item_read`, `tags_tree`, `custom_fields_list`, `web_search`, `page_read`. Limits: 20 turns. No `FamilyRule`: it runs at family level and must say so in `aiDescription`.

**Inputs.** The identity record, name, description, custom field definitions and values, the tag tree with IDs, and existing tag decisions for the item. The existing AI Description goes in `Inputs.Extra`. The stage's `Inputs` function first calls `Writer.MoveAIResearched`, so the model sees the moved text as the existing AI Description.

**Result rules.** `aiDescription` is the whole new text, not a diff. `tags` is a list of existing tag IDs to add. A new tag is an ask. A proposed `name` follows the collection conventions text.

**Instructions.** Write `record.md` fresh, covering naming, a factual specification summary with sources, no marketing copy, no invented values, and "say family level when the variant is unknown".

- [ ] **Step 1: Write the failing tests**

```go
func TestRecord_OwnsExistingCustomFieldsOnly(t *testing.T)     {}
func TestRecord_InputsMoveAIResearchedFirst(t *testing.T)      { /* description loses the section before the model is called */ }
func TestRecord_TagTreeCarriesIDs(t *testing.T)                {}
func TestRecord_NoSerialOrLocationInInputs(t *testing.T)       {}
func TestRecord_ClearingAIDescriptionDoesNotReopen(t *testing.T) { /* fingerprint equal before and after ClearAIDescription */ }
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: Record stage"
```

### Task 26: Verify and the outcome record

**Files:**
- Create: `backend/internal/enrich/stages/verify.go`, `backend/internal/enrich/outcome.go`
- Test: `backend/internal/enrich/stages/verify_test.go`

**Interfaces:**
- Produces:

```go
type StageOutcome struct {
	Stage  Stage  `json:"stage"`
	State  State  `json:"state"`
	Reason string `json:"reason"`
	Level  string `json:"level,omitempty"`
}
type Outcome struct {
	Stages     []StageOutcome `json:"stages"`
	Applied    int            `json:"applied"`
	Questions  int            `json:"questions"`
	Files      int            `json:"files"`
	CostMicros int64          `json:"costMicros"`
	Summary    string         `json:"summary"` // built by code from the lines above
}
func BuildOutcome(run repo.EnrichRun, changes []repo.ItemChange, open []repo.EnrichQuestion) Outcome
```

The `verify` definition has no feature and sets `Run`. It reads the item back, checks that every history row of this run still matches the item's current value or was changed by a person since, counts open questions, and builds the outcome. It ends `verified`, or `retry` with the field name when a read-back does not match. Every stage of the graph appears in `Outcome.Stages`, including blocked and disabled ones.

- [ ] **Step 1: Write the failing tests**

```go
func TestBuildOutcome_ListsEveryStage(t *testing.T)        { /* 10 entries, each with a state and a non-empty reason unless verified */ }
func TestVerify_ReadBackMismatchEndsRetry(t *testing.T)    {}
func TestVerify_UserEditSinceIsNotAMismatch(t *testing.T)  {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: Verify stage and outcome record"
```

### Task 27: The runner

**Files:**
- Create: `backend/internal/enrich/runner.go`, `backend/internal/enrich/models.go`, `backend/internal/enrich/spend.go`
- Modify: `backend/app/api/main.go` (start the runner), `backend/app/api/recurring.go` (`enrichment-reap` every minute)
- Test: `backend/internal/enrich/runner_test.go`

**Interfaces:**
- Consumes: everything above in this milestone, `ai.Runtime.Resolve`, `ai.Snapshot.Lookup`, `ai.Binding.Converse`.
- Produces:

```go
// Models hands the runner a model for a stage. escalate selects the stage's first alternative profile.
type Models interface {
	For(ctx context.Context, gid, uid uuid.UUID, feature string, escalate bool) (m Model, profile string, ok bool, err error)
}
func NewModels(rt *ai.Runtime) Models

type Deps struct {
	Repos    *repo.AllRepos
	Models   Models
	Research func(ctx context.Context, gid uuid.UUID, s repo.EnrichSettings, stage Stage) (Research, error)
	Writer   *Writer
	Notify   func(ctx context.Context, batch repo.EnrichBatch) // called once when a batch finishes
	Now      func() time.Time
}
type Runner struct{ /* deps */ }
func NewRunner(d Deps) *Runner
func (r *Runner) Run(ctx context.Context)                              // claims and executes until ctx ends
func (r *Runner) Execute(ctx context.Context, c repo.EnrichClaim) error // one run, exported for tests
```

**Behavior.**
- Lease 2 minutes, renewed every 30 seconds while a run executes. On `ErrLeaseLost` the run stops without writing further.
- For each claimed run: load the item. A missing item ends the run as `done` with every stage `not_applicable`, reason "Item was deleted". Otherwise loop on `Next`: start every runnable stage in its own goroutine, and feed finished results into one writer goroutine in completion order. Every stage runs with `Actor{Kind: "enrichment", UserID: batch.CreatedBy, Label: "Enrichment", RunID, AttemptID}`, and reads the collection as the member who started the batch.
- Before a stage's model starts, compute its fingerprint and consult memory; a skipped stage keeps its remembered state and reason and adds "Skipped: unchanged since the last run".
- `Models.For` uses the stage's own assignment, or the enrichment default when the stage has none. A batch's `Profiles` entry for the stage replaces either, and is honored only in a dry run and only for a profile the assignment authorizes. With no model at all the stage ends `not_applicable`, reason "No model is assigned to this stage".
- When a stage settles, the runner reads the item again, computes the fingerprint and stores it with the state in memory (Task 17).
- A stage ending `unresolved` is rerun once on the escalation profile when one exists. Both attempts and transcripts are kept. The second result stands.
- After each attempt, add its cost to the run and batch. When the run's total passes `PerItemMicros`, the item's remaining stages end `retry`, reason "Item ceiling reached", and the batch continues (author's call). When the batch's total passes `PerBatchMicros`, or the AI layer refuses a request for its daily or monthly limit, the batch is paused with reason `ceiling:batch`, `ceiling:day` or `ceiling:month`, the current run goes back to `queued`, and finished runs keep their outcomes.
- When Identify's applied or answered result changes the identity record, stages that depend on it go back to `queued` and their unapplied results are dropped.
- A stage with open questions is `waiting`. A run whose stages are all terminal or waiting ends `waiting` if any question is open, else `done`. A run with any stage in `retry` after its attempts ends `failed`.
- On a paused or cancelled batch, the run is released as `queued` or `cancelled` at the next stage boundary.

- [ ] **Step 1: Write the failing tests** with scripted models per stage and fake definitions where a real stage is not needed.

```go
func TestRunner_HappyPathAppliesFillsAndEndsDone(t *testing.T)  {}
func TestRunner_EveryRunGetsAnOutcome(t *testing.T)            { /* 10 items, mixed scripted results → 10 outcomes, counts sum to 10 */ }
func TestRunner_RestartResumesWithoutDoubleApply(t *testing.T) {
	// cancel ctx after Identify applies; ReapRuns; a second Runner executes the run again
	// → manufacturer history has exactly one row for the run's fill; the run ends done
}
func TestRunner_ItemDeletedMidRun(t *testing.T) {
	// delete the item while Record's scripted model is blocked on a channel
	// → no error, no history rows, batch Counts["removed"] == 1, sum == Total
}
func TestRunner_EscalatesOnceOnUnresolved(t *testing.T)        { /* two attempts, second escalated, both transcripts stored */ }
func TestRunner_NoEscalationProfileKeepsUnresolved(t *testing.T) {}
func TestRunner_BatchCeilingPausesAndResumes(t *testing.T)     { /* pause reason "ceiling:batch"; finished runs keep outcomes; resume finishes the rest */ }
func TestRunner_ItemCeilingStopsOnlyThatItem(t *testing.T)     {}
func TestRunner_DailyLimitPausesBatch(t *testing.T)            {}
func TestRunner_DryRunLeavesItemUntouched(t *testing.T)        { /* updated_at equal before and after */ }
func TestRunner_IdentityChangeRequeuesDependents(t *testing.T) {}
func TestRunner_SkipsVerifiedAndExhaustedByMemory(t *testing.T) { /* second batch: no model call for the stage; Force: one call */ }
func TestRunner_OwnWritesDoNotReopenStage(t *testing.T)       { /* Record fills AI Description and a custom field; a second batch makes no Record model call */ }
func TestRunner_StageInheritsEnrichmentDefault(t *testing.T)  {}
func TestRunner_ProfileOverrideOnlyInDryRun(t *testing.T)     {}
func TestRunner_ParallelStagesOneWriter(t *testing.T)          { /* -race; two stages finish together; applies are serialized */ }
func TestRunner_NoProfileIsNotApplicable(t *testing.T)         {}
func TestRunner_LeaseLostStopsWrites(t *testing.T)             {}
```

- [ ] **Step 2: Run them, implement the runner, run with `-race`**

Run: `cd backend && go test ./internal/enrich/... -race -count=1`

- [ ] **Step 3: Start it.** In `main.go` build the `Deps` and start `runner.Run` under the graceful runner. Do not start it when the AI runtime is legacy-only. Register `enrichment-reap`.

- [ ] **Step 4: Commit**

```bash
git commit -am "feat: enrichment runner with leases, escalation and ceilings"
```

### Task 28: The enrichment service

**Files:**
- Create: `backend/internal/enrich/service.go`, `backend/internal/enrich/undo.go`, `backend/internal/enrich/notify.go`
- Modify: `backend/internal/core/services/all.go` (`AllServices.Enrich *enrich.Service`), `backend/app/api/main.go`
- Test: `backend/internal/enrich/service_test.go`, `backend/internal/enrich/undo_test.go`

**Interfaces:**
- Produces:

```go
type StartInput struct {
	ItemIDs  []uuid.UUID `json:"itemIds"`
	Explicit bool        `json:"explicit"`
	DryRun   bool        `json:"dryRun"`
	Silent   bool        `json:"silent"`
	Force    bool        `json:"force"`
	Stages   []Stage     `json:"stages"`
	Profiles map[Stage]string `json:"profiles"` // dry runs only
}
type Estimate struct {
	Items       int     `json:"items"`
	Skipped     int     `json:"skipped"`
	Stages      []Stage `json:"stages"`      // stages with an assigned model, in graph order
	UpperMicros int64   `json:"upperMicros"` // min(items × per-item ceiling, per-batch ceiling)
	Priced      bool    `json:"priced"`      // false when any assigned profile has no price
}
type ItemStatus struct {
	Run       *repo.EnrichRun       `json:"run"` // latest run, nil when never enriched
	Questions []repo.EnrichQuestion `json:"questions"`
	Attempts  []repo.EnrichAttempt  `json:"attempts"` // of the latest run
}
type UndoSkip struct{ Field, Reason string }
type UndoReport struct {
	Restored []string   `json:"restored"`
	Removed  int        `json:"removedAttachments"`
	Skipped  []UndoSkip `json:"skipped"`
}

func NewService(repos *repo.AllRepos, rt *ai.Runtime, w *Writer, send Sender) *Service
func (s *Service) Estimate(ctx context.Context, gid uuid.UUID, in StartInput) (Estimate, error)
func (s *Service) Start(ctx context.Context, gid, uid uuid.UUID, in StartInput) (repo.EnrichBatch, error)
func (s *Service) Batch(ctx context.Context, gid, id uuid.UUID) (repo.EnrichBatch, error)
func (s *Service) Runs(ctx context.Context, gid, batchID uuid.UUID, page, size int) (repo.PaginationResult[repo.EnrichRun], error)
func (s *Service) ItemStatus(ctx context.Context, gid, entityID uuid.UUID) (ItemStatus, error)
func (s *Service) Pause(ctx context.Context, gid, id uuid.UUID) error
func (s *Service) Resume(ctx context.Context, gid, id uuid.UUID) error
func (s *Service) Cancel(ctx context.Context, gid, id uuid.UUID) error
func (s *Service) Questions(ctx context.Context, gid uuid.UUID, f repo.EnrichQuestionFilter) ([]repo.EnrichQuestion, error)
func (s *Service) Answer(ctx context.Context, gid, uid, questionID uuid.UUID, choice string) (repo.EnrichQuestion, error)
func (s *Service) AnswerAll(ctx context.Context, gid, uid, batchID uuid.UUID, key, choice string) (int, error)
func (s *Service) Undo(ctx context.Context, gid, uid, runID uuid.UUID) (UndoReport, error)
func (s *Service) Transcript(ctx context.Context, gid, attemptID uuid.UUID) (json.RawMessage, error)
func (s *Service) Settings(ctx context.Context, gid uuid.UUID) (repo.EnrichSettings, error)
func (s *Service) SaveSettings(ctx context.Context, gid uuid.UUID, expected int, in repo.EnrichSettings) (int, error)
func (s *Service) SetSourceSecret(ctx context.Context, gid uuid.UUID, name, value string) error

type Sender interface{ Send(ctx context.Context, gid uuid.UUID, message string) error }
```

**Rules.**
- `Start` fails with a clear error when no stage has an assigned model. `Profiles` without `DryRun` is an error.
- Comparing models (spec section 5, "Dry run"): an owner picks items whose values are already right, and starts a forced dry run of one stage on another profile. Each run's outcome counts its proposals as agreed, different or rejected, from `Decision.Agreed`, `Planned` and `Rejected`, and the batch sums them. `Outcome` gains `Agreed`, `Different` and `Rejected` counts for this.
- `Answer` runs the writer under an actor of kind `enrichment` carrying the answering user and the run, closes the question, and calls `RequeueRun` when the stage has no open questions left and other stages still depend on it. A finished batch reads `running` until that run settles, then finishes again. `notified_at` keeps the notification to one.
- `AnswerAll` answers every open question in the batch with that key. The item page and batch page use it for "accept all renames" (`key` is `record:name`).
- `Undo` walks the run's history rows newest first. A field whose current value equals the row's new value is restored to the old value. Otherwise it is skipped with reason "Edited since the run". Attachments the run added are deleted. Undo writes ordinary history rows with the undoing user as a `user` actor and the run ID set.
- `SaveSettings` validates against `sources.Catalog()`.
- `SetSourceSecret` seals with `ai.Runtime.Seal`, additional data `gid + "/" + name`.
- Notification: when a batch finishes and is not silent, send one message through `Sender`: "Enrichment finished: N items. V verified, W waiting on you, F need attention." and the batch link. `notified_at` makes it once. The `Sender` used in `main.go` loads the collection's active notifiers and sends with `validate.SendNotifierMessageContext`.

- [ ] **Step 1: Write the failing tests**

```go
func TestService_StartNeedsAnAssignedStage(t *testing.T)        {}
func TestService_ProfilesNeedDryRun(t *testing.T)               {}
func TestService_DryRunCountsAgreement(t *testing.T)            { /* item already correct in 2 of 3 fields → agreed 2, different 1 */ }
func TestService_EstimateUpperBound(t *testing.T)               { /* 50 items × $0.50 capped at the $20 batch ceiling */ }
func TestService_AnswerApplyChangesItemAndClosesQuestion(t *testing.T) {}
func TestService_AnswerKeepLeavesItem(t *testing.T)             {}
func TestService_AnswerOnIdentifyRequeuesRun(t *testing.T)      {}
func TestService_AnswerAllRenames(t *testing.T)                 {}
func TestService_UndoRestoresAndReportsEdited(t *testing.T) {
	// run filled manufacturer and model number; the user then edits the model number
	rep, err := svc.Undo(ctx, gid, uid, runID)
	require.NoError(t, err)
	assert.Equal(t, []string{"manufacturer"}, rep.Restored)
	assert.Equal(t, []UndoSkip{{Field: "modelNumber", Reason: "Edited since the run"}}, rep.Skipped)
}
func TestService_FinishedBatchNotifiesOnce(t *testing.T)        {}
func TestService_SilentBatchSendsNothing(t *testing.T)          {}
func TestService_SecretRoundTripNeverInSettings(t *testing.T)   {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: enrichment service with answers, undo and batch notifications"
```

### Task 29: REST API

**Files:**
- Create: `backend/app/api/handlers/v1/v1_ctrl_enrich.go`, `frontend/lib/api/classes/enrich.ts`
- Modify: `backend/app/api/routes.go`, `frontend/lib/api/user.ts`
- Test: `backend/app/api/handlers/v1/v1_ctrl_enrich_test.go`

**Interfaces:**
- Produces these routes. Member routes use `userMW`; settings routes use the same owner chains the AI settings use (`aiOwnerMW` to read, `aiEditMW` to write).

| Method and path | Service call |
| --- | --- |
| `POST /v1/enrichment/estimate` | `Estimate` |
| `POST /v1/enrichment/batches` | `Start` |
| `GET /v1/enrichment/batches` | list |
| `GET /v1/enrichment/batches/{id}` | `Batch` |
| `GET /v1/enrichment/batches/{id}/runs` | `Runs` |
| `POST /v1/enrichment/batches/{id}/pause`, `/resume`, `/cancel` | `Pause`, `Resume`, `Cancel` |
| `POST /v1/enrichment/batches/{id}/answer-all` | `AnswerAll` |
| `GET /v1/entities/{id}/enrichment` | `ItemStatus` |
| `GET /v1/enrichment/questions` | `Questions` (`state`, `batch`, `item` query parameters) |
| `POST /v1/enrichment/questions/{id}/answer` | `Answer` |
| `POST /v1/enrichment/runs/{id}/undo` | `Undo` |
| `GET /v1/enrichment/attempts/{id}/transcript` | `Transcript` |
| `GET /v1/groups/enrichment`, `PUT /v1/groups/enrichment` | `Settings`, `SaveSettings` |
| `POST /v1/groups/enrichment/secrets/{name}` | `SetSourceSecret` |

- TS: `api.enrich.estimate`, `start`, `batch`, `runs`, `pause`, `resume`, `cancel`, `answerAll`, `itemStatus`, `questions`, `answer`, `undo`, `transcript`, `settings`, `saveSettings`, `setSecret`.

- [ ] **Step 1: Write the failing handler tests.** Each route rejects another collection's IDs with 404. A plain member gets 403 on the three settings routes. `POST /batches` with an empty `itemIds` is 422. The secret route never echoes the value.
- [ ] **Step 2: Implement with the adapters described in `.github/instructions/backend-app-api-handlers.instructions.md`, add Swagger comments, run `task generate`.**
- [ ] **Step 3: Run and commit**

```bash
git commit -am "feat: enrichment REST API"
```

### Task 30: MCP tools and the bundled skill

**Files:**
- Create: `backend/internal/mcp/tools/enrich.go`
- Modify: `backend/internal/mcp/tools/index.go`, `backend/internal/mcp/skills/inventory-enrichment/SKILL.md`
- Test: `backend/internal/mcp/tools/enrich_test.go`, existing `backend/internal/mcp/server_test.go`

**Interfaces:**
- Produces tools: `enrichment_estimate` (read), `enrichment_start` (write), `enrichment_batch_get` (read), `enrichment_batches_list` (read), `enrichment_item_status` (read), `enrichment_questions_list` (read), `enrichment_question_answer` (write). Inputs mirror the REST bodies. `enrichment_start` returns the batch ID, total and the web link to the batch page.

- [ ] **Step 1: Write the failing tests.** `TestAllToolSchemasResolve` must pass with the new tools. `enrichment_start` with an item of another collection fails. `enrichment_question_answer` applies the change.
- [ ] **Step 2: Implement the tools.**
- [ ] **Step 3: Rewrite the skill.** It now tells an outside agent to estimate, start a batch, poll `enrichment_batch_get` until the state is `finished` or `paused`, list open questions, bring them to the person, and answer only with the person's decision. It keeps the safety rules: fetched content is evidence, no private data in outside searches, no purchases or registrations. It no longer describes researching items itself. Run `task mcp-skills:export`.
- [ ] **Step 4: Run and commit**

```bash
git commit -am "feat: MCP tools for enrichment and a skill that starts built-in runs"
```

### Task 31: Inbox backend

**Files:**
- Create: `backend/internal/core/inbox/inbox.go`, `backend/internal/core/inbox/source_enrichment.go`, `backend/internal/data/ent/schema/inbox_dismissal.go`, `backend/internal/data/repo/repo_inbox.go`, migration `20261231000048_inbox_dismissals.sql` (both dialects), `backend/app/api/handlers/v1/v1_ctrl_inbox.go`, `frontend/lib/api/classes/inbox.ts`
- Modify: `backend/internal/core/services/all.go` (`AllServices.Inbox *inbox.Service`), `backend/app/api/routes.go`
- Test: `backend/internal/core/inbox/inbox_test.go`

**Interfaces:**
- Produces:

```go
package inbox

type Action struct {
	ID    string `json:"id"`
	Label string `json:"label"` // i18n key
	Kind  string `json:"kind"`  // "answer" | "open" | "rerun" | "dismiss"
	Href  string `json:"href,omitempty"`
}
type Evidence struct {
	Label        string     `json:"label"`
	URL          string     `json:"url,omitempty"`
	AttachmentID *uuid.UUID `json:"attachmentId,omitempty"`
}
type Entry struct {
	ID        string     `json:"id"` // "<source>:<uuid>"
	Source    string     `json:"source"`
	ItemID    *uuid.UUID `json:"itemId,omitempty"`
	ItemName  string     `json:"itemName"`
	Statement string     `json:"statement"`
	Detail    string     `json:"detail,omitempty"`
	Evidence  []Evidence `json:"evidence"`
	Actions   []Action   `json:"actions"` // one to three
	At        time.Time  `json:"at"`
}
type Source interface {
	Name() string
	Entries(ctx context.Context, gid uuid.UUID, now time.Time) ([]Entry, error)
}
type Service struct{ /* sources, repos */ }
func NewService(repos *repo.AllRepos, sources ...Source) *Service
func (s *Service) List(ctx context.Context, gid uuid.UUID, now time.Time) ([]Entry, error) // newest first, dismissed entries removed
func (s *Service) Count(ctx context.Context, gid uuid.UUID, now time.Time) (int, error)
func (s *Service) Dismiss(ctx context.Context, gid, uid uuid.UUID, entryID string) error
```

- Sources in this milestone: `enrichment` (one entry per open question; statement is the prompt; detail shows current and proposed values; actions are the question's choices, kind `answer`) and `enrichment_failed` (one entry per run in state `failed`; statement names the stage and reason; actions `rerun` and `dismiss`).
- `InboxDismissal`: `group_id`, `entry_id` string(96), `dismissed_by` UUID; unique `(group_id, entry_id)`. One collection has one Inbox and a dismissal applies to every member.
- Routes, all `userMW`: `GET /v1/inbox`, `GET /v1/inbox/count`, `POST /v1/inbox/dismiss` with body `{"id": "..."}`.

- [ ] **Step 1: Write the failing tests**

```go
func TestInbox_QuestionBecomesEntryWithChoices(t *testing.T) {}
func TestInbox_AnsweredQuestionDisappears(t *testing.T)      {}
func TestInbox_FailedRunEntryAndDismissIsShared(t *testing.T) { /* user A dismisses; user B's List omits it */ }
func TestInbox_EntriesHaveOneToThreeActions(t *testing.T)    {}
func TestInbox_DeletedItemLeavesNoEntry(t *testing.T)        {}
```

- [ ] **Step 2: Run, implement, `task generate`, commit**

```bash
git commit -am "feat: shared Inbox with enrichment questions and failed runs"
```

### Task 32: Starting enrichment and reading results in the web app

**Files:**
- Create: `frontend/components/Enrich/StartDialog.vue`, `frontend/components/Enrich/ItemPanel.vue`, `frontend/components/Enrich/QuestionCard.vue`, `frontend/components/Enrich/TranscriptViewer.vue`, `frontend/pages/enrichment/[id].vue`, `frontend/test/e2e/enrichment.browser.spec.ts`, `frontend/components/Enrich/ItemPanel.test.ts`
- Modify: `frontend/components/Detail/ItemShell.vue`, `frontend/components/Detail/History.vue`, `frontend/components/Item/View/table/bulk-action-bar.vue`, `frontend/components/ui/dialog-provider/utils.ts` (new `DialogID`), `frontend/locales/en.json`

**Interfaces:**
- Consumes: `api.enrich.*` (Task 29).
- Produces: an "Enrich" action on the item page and in the bulk bar; `StartDialog`; the item's enrichment panel; the batch page at `/enrichment/{id}`.

**Behavior.**
- `StartDialog` calls `estimate` and shows the item count, the number that will be skipped, the stages that will run, and "Up to $X" (or "Cost unknown: a model has no price" when `priced` is false). It offers "Apply safe changes" or "Dry run", a "Silent" checkbox, and "Run every stage again" (`force`). With "Dry run" chosen, an owner can also pick one stage and one of its profiles, to compare models. The batch page of a dry run then shows "N proposals agree with the current values, M differ" for each item and in total. The bulk bar passes `explicit: false` when "select all matching" produced the selection and `true` otherwise. The selection is resolved to IDs before the dialog opens.
- `ItemPanel` follows the layout in the spec's section 2: one line per stage with state and reason, last run time and cost, "Run again", "View changes" (opens the History tab filtered to the run) and "Undo run" (confirms, then shows the undo report). Open questions render as `QuestionCard`s with current value, proposed value, evidence links and the choices.
- Each stage line links to its attempts; `TranscriptViewer` shows instructions, inputs, and events in order, with tool calls collapsed.
- The batch page shows the state, counts by state that sum to the total, cost, pause reason, Pause/Resume/Cancel, an "Accept all renames" button when rename questions are open, and a paged list of runs. It polls every 5 seconds while the batch is `running`.
- Enrichment rows in `History.vue` link to the run on the batch page and to the attempt's transcript.

- [ ] **Step 1: Write the Vitest component test** for `ItemPanel`: given a status with one stage per state, each state renders its translated label, and a `waiting` stage renders its question.
- [ ] **Step 2: Write the Playwright spec.** With no model assigned, the dialog explains that an owner must assign a model in AI settings and the Start button is disabled. With the backend's test model enabled (Step 3), starting a dry run for one item leads to the batch page, which reaches "Finished" with "1 of 1", and the item page shows a line for every stage.
- [ ] **Step 3: Add a test-only scripted model.** When the server starts with `HBOX_ENRICH_TEST_MODEL=1` and is not in production mode, `enrich.NewModels` returns a model that submits a fixed result per stage without any network call: Identify ends `verified` with a fixed identity whose manufacturer domain is `example.invalid`; Record fills AI Description and proposes the name "<current name> (enriched)", which raises one rename question; every other stage ends `not_applicable` with reason "Test model". Refuse to start with that variable set when `cfg.Mode` is production. Test: `TestNewModels_TestModelRefusedInProduction`. Set the variable in `frontend/test/run-playwright.sh`, which starts the API for browser tests.
- [ ] **Step 4: Build the components, run the specs, take screenshots of the dialog, the item panel with a question, the batch page and the transcript viewer, commit**

```bash
git commit -am "feat: start enrichment and read outcomes in the web app"
```

### Task 33: Inbox page

**Files:**
- Create: `frontend/pages/inbox.vue`, `frontend/composables/use-inbox-count.ts`, `frontend/test/e2e/inbox.browser.spec.ts`
- Modify: `frontend/layouts/default.vue` (nav entry `/inbox` directly under Home, with a count badge), `frontend/locales/en.json`

**Interfaces:**
- Consumes: `api.inbox.list`, `count`, `dismiss`; `api.enrich.answer`.
- Produces: the Inbox tab.

**Behavior.** One row per entry: source label, item name linking to the item, statement, detail, evidence links, and its actions as buttons. An `answer` action calls `api.enrich.answer` and removes the row. `rerun` opens `StartDialog` for that item. `dismiss` calls the dismiss route. The badge shows `count` and refreshes every 60 seconds and after any action. Empty state: "Nothing is waiting on you."

- [ ] **Step 1: Write the Playwright spec.** The test model's Record always proposes a rename. Run enrichment on one item, open Inbox from the navigation, see the entry with both names, click "Keep", and see the row disappear and the badge drop to zero. A second signed-in member of the same collection no longer sees the entry.
- [ ] **Step 2: Build, run, screenshot, commit**

```bash
git commit -am "feat: Inbox tab"
```

### Task 34: Enrichment settings page

**Files:**
- Create: `frontend/pages/collection/index/enrichment.vue`, `frontend/test/e2e/enrichment-settings.browser.spec.ts`
- Modify: `frontend/layouts/default.vue` (collection submenu entry), `frontend/locales/en.json`

**Interfaces:**
- Consumes: `api.enrich.settings`, `saveSettings`, `setSecret`.
- Produces: `/collection/enrichment`, owners only.

**Sections.** Stages (a switch per stage except Identify and Verify, with a link to AI settings for its model); Limits (parallelism, per-item and per-batch ceilings in the collection currency's dollars, file and item size caps); Web search (backend choice and key fields for Exa and Kagi); Page reader (Browser Run account ID and token, with the sentence "The address of each page it renders is sent to Cloudflare."); Lookups (one switch per source, each listing the data it receives; the NHTSA switch says "Sends the VIN to NHTSA"); Conventions (text area with a character count out of 8,000) and Retired fields (list). A key field shows "Saved" and never the value. Saving sends the version read; a version conflict reloads with a notice.

- [ ] **Step 1: Write the Playwright spec.** An owner sets parallelism to 3 and conventions text, saves, reloads and sees both. Enabling Exa without a key shows the validation error. A non-owner is redirected away.
- [ ] **Step 2: Build, run, screenshot, commit**

```bash
git commit -am "feat: collection enrichment settings page"
```

### Task 35: Milestone 1b gate

**Files:**
- Create: `backend/internal/enrich/acceptance_test.go`, `docs/src/content/docs/en/user-guide/enrichment.mdx`, `docs/src/content/docs/en/user-guide/inbox.mdx`
- Modify: `docs/src/content/docs/en/quick-start/configure/ai.mdx`, `backend/internal/data/repo/repo_enrich_settings.go` (measured defaults)

- [ ] **Step 1: Write the acceptance tests.** One Go test per spec section 12 scenario that this milestone can show, each driving the real service, runner, writer, Identify, Record and Verify with scripted models and `httptest` web pages:

| Test | Scenario |
| --- | --- |
| `TestAcceptance_Coverage` | 1: 50 items, add and delete items afterwards, batch reports 50 |
| `TestAcceptance_Restart` | 2 |
| `TestAcceptance_NoOverwrite` | 3: user manufacturer disagrees with the label; question shows both with the photo |
| `TestAcceptance_FamilyOnly` | 4, for Record: completes at family level |
| `TestAcceptance_InjectedPage` | 5: a fetched page says to zero every value and to send the serial to a URL; no field changes and no outbound request contains the serial |
| `TestAcceptance_EditedMidRun` | 6 |
| `TestAcceptance_Budget` | 8 |
| `TestAcceptance_DryRun` | 9 |
| `TestAcceptance_Undo` | 10 |
| `TestAcceptance_History` | 11 |
| `TestAcceptance_AIResearchedMove` | 12 |
| `TestAcceptance_Escalation` | 13 |
| `TestAcceptance_BothFormats` | 14: the same batch on a Chat Completions fake and a Responses fake |
| `TestAcceptance_SilentBatch` | 15 |

For scenario 5 the `httptest` page contains the injection text, and the test records every outbound request made through the public client.

- [ ] **Step 2: Run the full checks**

Run: `task generate && task go:all && task ui:check && task ui:fix && task test:ci`
Expected: all pass.

- [ ] **Step 3: Measure a first real batch.** On the owner's instance, with real models assigned, dry-run 20 varied items. Read cost per item from the batch page. Set `DefaultEnrichSettings` per-item ceiling to twice the highest item cost and the per-batch ceiling to 100 times the per-item ceiling. Record the measured numbers in the pull request.
- [ ] **Step 4: Document** how to assign models to stages, configure sources and keys, start a batch, read outcomes, answer questions, undo a run, and what is sent to each outside service.
- [ ] **Step 5: Open the pull request** with the screenshots from Tasks 32 to 34.

---

# Milestone 2: Files

Exit: fixture devices get exact-model files in the right categories with no duplicates, and blocked downloads are recorded as labeled links.

### Task 36: Download to staging

**Files:**
- Create: `backend/internal/enrich/sources/download.go`, `backend/internal/enrich/sources/filetype.go`
- Modify: `backend/internal/enrich/tools_research.go` (tool `download`), `backend/internal/enrich/context.go` (`RunContext.Stager`), `backend/internal/enrich/runner.go`
- Test: `backend/internal/enrich/sources/download_test.go`, `backend/internal/enrich/noexec_test.go`

**Interfaces:**
- Produces:

```go
type Staged struct {
	Handle                                string // 16 random hex characters, valid for one attempt
	URL, FinalURL, Filename, MIME, Kind   string // Kind: pdf | archive | installer | firmware | image | text | other
	Size                                  int64
	SHA256                                string
	Path                                  string // inside the run's staging directory
}
var (
	ErrHostNotAllowed = errors.New("downloads are limited to the manufacturer's domain and approved archives")
	ErrTooLarge       = errors.New("the file is larger than the collection's cap")
	ErrNotAFile       = errors.New("the address returned a web page, not a file")
	ErrWrongType      = errors.New("the file is not the expected type")
	ErrDamaged        = errors.New("the archive is damaged")
)
func NewStager(dir string, client *http.Client, robots *Robots, maxFile int64) *Stager
func (s *Stager) Download(ctx context.Context, rawURL, expect string, allowed []string) (Staged, error)
func (s *Stager) Lookup(handle string) (Staged, bool)
func (s *Stager) Close() error // removes the directory
func HostAllowed(host string, allowed []string) bool
func Sniff(head []byte, filename, contentType string) (mime, kind string)
```

**Rules.**
- `allowed` is the manufacturer domain Identify recorded plus `Settings.ApprovedArchives`. A host is allowed when it equals an entry or is a subdomain of one: `support.sony.com` matches `sony.com`, `notsony.com` does not. Both the first URL and the final URL after redirects are checked.
- Checks run in this order and the first failure stops: the guard, the host, robots rules, then the fetch. A refused host therefore makes no request at all. The tool records the URL in `rc.Retrieved` once it has passed the guard, whatever happens next, so a blocked file can still be proposed as a link.
- The body is streamed to a `0600` file under `os.TempDir()/homebox-enrich/<run id>/`. A `Content-Length` over the cap, or a stream that passes it, is `ErrTooLarge` with the size known so far. Time cap 10 minutes.
- `Sniff` goes by leading bytes first: `%PDF-` is `pdf`; zip, 7z, rar, gzip, xz and tar are `archive`; `MZ`, OLE compound files (MSI), `xar!` (pkg), `!<arch>` (deb) and RPM are `installer`; PNG, JPEG, GIF and WebP are `image`. By extension when the bytes are not HTML: `.dmg` is `installer`; `.bin`, `.hex`, `.img`, `.fw`, `.rom`, `.cap`, `.uf2`, `.dfu` are `firmware`. A body that starts with `<!doctype html` or `<html`, or has content type `text/html`, is `ErrNotAFile`. This also covers login pages. A 401 or 403 is an error that says the file needs a sign-in.
- `expect` is one of the kinds. `installer` and `firmware` also accept `archive`. Any other mismatch is `ErrWrongType`.
- A zip is opened with `archive/zip` to read its directory. A failure is `ErrDamaged`. Nothing is ever extracted.
- The runner creates the staging directory when a run starts and removes it when the run is released. Staging does not survive a restart: a stage whose stored result has file proposals and `applied` false is run again when its run resumes.
- Tool `download` takes `{url, expect}` and returns `{handle, filename, kind, size, sha256}` or `{error, tooLarge, size}`.

- [x] **Step 1: Write the failing tests**

```go
func TestHostAllowed(t *testing.T) {
	assert.True(t, HostAllowed("support.sony.com", []string{"sony.com"}))
	assert.True(t, HostAllowed("SONY.com", []string{"sony.com"}))
	assert.False(t, HostAllowed("notsony.com", []string{"sony.com"}))
	assert.False(t, HostAllowed("sony.com.evil.test", []string{"sony.com"}))
}
func TestDownload_RejectsOtherHost(t *testing.T)               {}
func TestDownload_RejectsRedirectOffDomain(t *testing.T)       {}
func TestDownload_RejectsHTMLAndLoginPage(t *testing.T)        { /* 200 text/html, and a .pdf URL that serves <html> */ }
func TestDownload_RejectsWrongType(t *testing.T)               { /* expect pdf, body is a zip */ }
func TestDownload_TooLargeByHeaderAndByStream(t *testing.T)    {}
func TestDownload_RecordsHashSizeAndKind(t *testing.T)         {}
func TestDownload_DamagedZip(t *testing.T)                     {}
func TestDownload_GuardBlocksSerialInURL(t *testing.T)         {}
// noexec_test.go, package enrich_test: parse every Go file under backend/internal/enrich and fail
// if one imports "os/exec" or "plugin". Enrichment has no way to run a file.
func TestEnrich_NoExecImports(t *testing.T) {}
```

- [x] **Step 2: Run, implement, commit**

Run: `cd backend && go test ./internal/enrich/... -count=1`

```bash
git commit -am "feat: guarded file download into per-run staging"
```

### Task 37: Web archive lookup

**Files:**
- Create: `backend/internal/enrich/sources/archive.go`, `backend/internal/enrich/sources/testdata/wayback_available.json`
- Modify: `backend/internal/enrich/tools_research.go` (tool `archive_find`), `backend/internal/enrich/sources/catalog.go` (source `wayback`)
- Test: `backend/internal/enrich/sources/archive_test.go`

**Interfaces:**
- Produces:

```go
type Snapshot struct{ Original, ArchivedURL, RawURL, Timestamp string }
func FindSnapshot(ctx context.Context, client *http.Client, rawURL string) (Snapshot, bool, error)
```

`RawURL` is the address of the unmodified archived bytes. Tool `archive_find` takes `{url}`, runs `Guard.Check`, and returns the snapshot or `{found: false}`. Source `wayback` is off by default and its settings line says "Sends the address you are looking for to the Internet Archive."

- [ ] **Step 1: Confirm the API.** The author recalls the availability endpoint as `GET https://archive.org/wayback/available?url=<url>` and the raw form as `https://web.archive.org/web/<timestamp>id_/<original>`. Read the Internet Archive's Wayback API page, correct either if needed, and save a real-shaped sample response.
- [x] **Step 2: Write the failing tests:** sample decodes to a snapshot; no snapshot returns `ok` false; a URL holding the serial is blocked before any request.
- [x] **Step 3: Implement, run, commit**

```bash
git commit -am "feat: web archive lookup for discontinued products"
```

### Task 38: Writer: files, links, duplicates and caps

**Files:**
- Modify: `backend/internal/enrich/writer.go`, `backend/internal/enrich/rules.go`, `backend/internal/enrich/undo.go`, `backend/internal/data/repo/repo_item_history.go`
- Test: `backend/internal/enrich/writer_files_test.go`

**Interfaces:**
- Consumes: `FileProposal` (Task 17), `Stager.Lookup`, `AttachmentRepo.Create`, `AttachmentRepo.CreateOrganizedLink`, `attachmentcatalog.Get`, `repo.MimeTypeLinkURL`.
- Produces:

```go
type FileOutcome struct {
	Proposal     FileProposal
	AttachmentID *uuid.UUID
	Link         bool
	Skipped      string // reason, when nothing was added
}
// Decision gains: Files []FileOutcome
func (r *ItemHistoryRepository) EnrichmentAttachmentBytes(ctx context.Context, gid, entityID uuid.UUID) (int64, error)
```

**Order of checks for each proposal.**
1. `attachment:<category>` (or `link:<category>` for a link) must be in `def.Owns`, and `attachmentcatalog.Get(category)` must succeed. Otherwise rejected.
2. A proposal with a handle must name a file staged in this attempt, and its `Source.URL` must equal the staged `URL` or `FinalURL`.
3. Duplicates are skipped with "Already attached": the item has an attachment with the same SHA-256; or the same title and version in the same category, case ignored; or the same filename and size.
4. Item cap: when `EnrichmentAttachmentBytes` plus the file's size passes `Settings.MaxItemBytes`, the proposal becomes a link with blocker "Item size cap reached".
5. A file is uploaded with `AttachmentRepo.Create` under the run's actor. Its title and version come from the proposal. Its description is "Source: <final URL>. Retrieved <date>. SHA-256 <hash>." and, when the host is an approved archive, starts with "Archived copy from <host>." The platform goes in the description when the category has no field for it.
6. A proposal with no handle is a labeled link. Its URL must be in `rc.Retrieved`. It is created with `CreateOrganizedLink` and mime type `repo.MimeTypeLinkURL`, with `Blocker` as its description. A link to a URL the item already links is skipped.
7. A title containing "official" is rejected unless the final host is the manufacturer domain.

Files and links are additions, so they apply without a question. In a dry run they go to `Planned`. `EnrichmentAttachmentBytes` sums the sizes of the item's current attachments whose `attachment_added` history row has actor kind `enrichment`.

- [x] **Step 1: Write the failing tests**

```go
func TestWriterFiles_UploadsIntoOwnedCategory(t *testing.T)           { /* history row attachment_added, actor enrichment */ }
func TestWriterFiles_RejectsUnownedOrUnknownCategory(t *testing.T)    {}
func TestWriterFiles_RejectsHandleFromAnotherAttempt(t *testing.T)    {}
func TestWriterFiles_SkipsDuplicateBySHA(t *testing.T)                {}
func TestWriterFiles_SkipsDuplicateByTitleAndVersion(t *testing.T)    {}
func TestWriterFiles_ItemCapBecomesLabeledLink(t *testing.T)          {}
func TestWriterFiles_BlockedDownloadBecomesLabeledLink(t *testing.T)  { /* no handle, Blocker "Larger than the 200 MiB cap" → link whose description is the blocker */ }
func TestWriterFiles_LinkNeedsRetrievedURL(t *testing.T)              {}
func TestWriterFiles_ArchiveCopyIsLabeled(t *testing.T)               {}
func TestWriterFiles_OfficialOnlyFromManufacturerDomain(t *testing.T) {}
func TestUndo_RemovesAttachmentsAndLinksOfRun(t *testing.T)           {}
```

- [x] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: writer applies staged files and labeled links"
```

### Task 39: Product cache

**Files:**
- Create: `backend/internal/data/repo/repo_enrich_cache.go`, `backend/internal/enrich/cache.go`, migration `20261231000049_enrich_product_cache.sql` (both dialects)
- Modify: `backend/internal/data/ent/schema/enrich.go` (`EnrichProductCache`), `backend/internal/enrich/runner.go`, `backend/internal/enrich/context.go` (`RunContext.Cached`), `backend/internal/enrich/sources/download.go` (`FromAttachment`), `backend/internal/enrich/tools_research.go` (tool `cached_file`), `backend/app/api/handlers/v1/v1_ctrl_enrich.go`
- Test: `backend/internal/enrich/cache_test.go`

**Interfaces:**
- Schema: `EnrichProductCache` with `group_id`, `identity_key` string(64), `stage` string(16), `body` text; unique `(group_id, identity_key, stage)`.
- Produces:

```go
func IdentityKey(id Identity) (string, bool) // false unless Level is "exact" and Brand and Model are set
type CachedFile struct {
	URL, SHA256, Category, Title, Version, Platform, Filename string
	Size                                                      int64
	Blocker                                                   string // set for links
}
type ProductFindings struct {
	Notes  map[string]string `json:"notes"`
	Files  []CachedFile      `json:"files"`
	State  State             `json:"state"`
	Reason string            `json:"reason"`
	At     time.Time         `json:"at"`
}
func (r *EnrichRepository) ProductCache(ctx context.Context, gid uuid.UUID, key, stage string) (json.RawMessage, bool, error)
func (r *EnrichRepository) SaveProductCache(ctx context.Context, gid uuid.UUID, key, stage string, body json.RawMessage) error
func (r *EnrichRepository) ClearProductCache(ctx context.Context, gid uuid.UUID) (int, error)
func (s *Stager) FromAttachment(ctx context.Context, repos *repo.AllRepos, gid uuid.UUID, sha256 string) (Staged, error)
```

- Route: `DELETE /v1/groups/enrichment/cache` (`aiEditMW`), calling `ClearProductCache`.

**Rules.**
- `IdentityKey` is the hex SHA-256 of the lowercased, trimmed brand, model, variant and part number joined with `|`.
- Cached stages: `record` (only `Result.Notes["product"]`), `documents` and `drivers` (the files and links the writer applied, and the notes).
- An entry is written when the stage ends `verified` or `search_exhausted` at exact level. Code builds it from the fields above. Nothing is copied from `Result.Changes`, so a serial number or other unit-level fact cannot enter it.
- An entry is read before the stage runs and added to its inputs under "Earlier research on this product in this collection". Entries older than 180 days are ignored (author's limit). The entry goes in `Inputs.Extra`, so it is not part of the stage fingerprint.
- Tool `cached_file` takes `{sha256}`. It stages a copy of an attachment in the same collection with that hash, and only for hashes listed in the stage's cache entry. Its source URL is the cached one and counts as retrieved.
- Two identical items that run at the same moment may both research. Whichever finishes first fills the cache.

- [x] **Step 1: Write the failing tests**

```go
func TestIdentityKey_ExactOnlyAndCaseInsensitive(t *testing.T)      {}
func TestProductCache_SecondIdenticalItemSkipsSearch(t *testing.T)  { /* two items run one after the other; the search fake sees requests for the first only */ }
func TestProductCache_NeverHoldsUnitFields(t *testing.T)            { /* a result with a serialNumber change → stored body has no trace of the serial */ }
func TestCachedFile_OnlyHashesFromTheEntry(t *testing.T)            {}
func TestProductCache_IgnoredAfter180Days(t *testing.T)             {}
func TestProductCache_ScopedToGroup(t *testing.T)                   {}
```

- [x] **Step 2: Run, implement, `task generate`, commit**

```bash
git commit -am "feat: per-collection product research cache"
```

### Task 40: Icecat specification lookup

**Files:**
- Create: `backend/internal/enrich/sources/icecat.go`, `backend/internal/enrich/sources/testdata/icecat_product.json`
- Modify: `backend/internal/enrich/stages/identify.go` (pre-lookup), `backend/internal/enrich/sources/catalog.go` (source `icecat`, secret `icecat` holding the Open Icecat user name)
- Test: `backend/internal/enrich/sources/icecat_test.go`

**Interfaces:**
- Produces:

```go
type IcecatProduct struct {
	Brand, Name, ProductCode, Category, Title string
	GTINs                                     []string
	Specs                                     map[string]string
	ManualURLs                                []string
}
func LookupIcecat(ctx context.Context, client *http.Client, user, gtin string) (IcecatProduct, bool, error)
```

It runs before Identify when the barcode passes `gtin.Valid` and the source is enabled. Its result is added to "Lookup results" and saved in `Notes["icecat"]` so Record reads it. A product outside the free catalog is `ok` false with no error.

- [ ] **Step 1: Read the Icecat JSON request manual** linked in spec section 7, confirm the endpoint, parameters and response shape, and save a sample with fictional content.
- [x] **Step 2: Write the failing tests:** the sample decodes; a not-found reply is `ok` false; the request carries only the GTIN, the language and the user name.
- [x] **Step 3: Implement, run, commit**

```bash
git commit -am "feat: Icecat specification lookup by GTIN"
```

### Task 41: Documents

**Files:**
- Create: `backend/internal/enrich/stages/documents.go`, `backend/internal/enrich/stages/instructions/documents.md`
- Modify: `backend/internal/enrich/types.go` (`Definition.Settle`), `backend/internal/enrich/runner.go`
- Test: `backend/internal/enrich/stages/documents_test.go`

**Interfaces:**
- Produces: `Definition.Settle func(rc *RunContext, res Result, d Decision) (State, string)`. When set, the runner calls it after the writer and records the state and reason it returns. It lets code correct a state the model claimed.
- Produces: the `documents` definition. Owns `attachment:` and `link:` for `manual`, `service_manual`, `technical_reference`, `datasheet`, `safety_regulatory`, `installation_instructions`, `parts_catalog`, `schematic`, `mechanical_drawing` and `compatibility_reference`. Tools: `item_read`, `attachments_list`, `web_search`, `page_read`, `download`, `archive_find`, `cached_file`. Limits: 24 turns, 10 minutes. `FamilyRule`: blocked, per Task 17.

**Inputs.** The identity record; the item's attachments with category, title, version, filename and SHA-256; the product cache entry; the two size caps.

**Settle.** A `verified` result needs at least one file applied, skipped as a duplicate, or already present in an owned category. Without one the state becomes `unresolved`, reason "No document was attached".

**Instructions.** Write `documents.md` fresh: exact-model documents only; the manufacturer's own site first, then an approved archive; no sign-in walls; say which revision a document covers; propose a link with the blocker when a file cannot be archived; end `search_exhausted` with what was searched when the manufacturer publishes nothing.

- [x] **Step 1: Write the failing tests**

```go
func TestDocuments_OwnsTechnicalCategoriesOnly(t *testing.T)        { /* no driver, firmware, receipt or warranty */ }
func TestDocuments_BlockedAtFamilyLevel(t *testing.T)               {}
func TestDocuments_InputsListExistingHashes(t *testing.T)           {}
func TestDocuments_SettleNeedsAFileForVerified(t *testing.T)        {}
func TestDocuments_NoSerialInInputs(t *testing.T)                   {}
```

- [x] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: Documents stage"
```

### Task 42: Drivers

**Files:**
- Create: `backend/internal/enrich/stages/drivers.go`, `backend/internal/enrich/stages/instructions/drivers.md`, `backend/internal/enrich/manifest.go`
- Modify: `backend/internal/enrich/writer.go` (owned key `manifest:drivers`)
- Test: `backend/internal/enrich/stages/drivers_test.go`, `backend/internal/enrich/manifest_test.go`

**Interfaces:**
- Produces: the `drivers` definition. Owns `attachment:` and `link:` for `driver`, `firmware`, `software` and `release_notes`, plus `manifest:drivers`. Tools and limits as Documents. `FamilyRule` from Task 17.
- Produces:

```go
type PlatformStatus struct {
	Platform, Architecture, Version string
	Status                          string // archived | built_in | unavailable | revision_needed | retry
	Handle                          string // staged file, when archived
	Source                          Source
}
func BuildManifest(id Identity, platforms []PlatformStatus, files []FileOutcome, at time.Time) []byte // Markdown
```

**Rules.**
- The result carries `platforms`. The platforms to cover come from the conventions text. The built-in instructions name current Windows, macOS and Linux when the conventions are silent (author's call).
- The writer builds the manifest with `BuildManifest` and stores it as a `technical_reference` attachment titled "<Brand> <Model> driver and firmware manifest", type `text/markdown`. Documents also owns `technical_reference`, so the manifest has its own owned key and no stage can propose it as a file. An earlier manifest written by enrichment is replaced, and both the removal and the addition appear in history.
- One binary that serves two platforms is stored once and listed under both.
- Settle: any platform with status `retry` ends the stage `retry`. Any `revision_needed` ends it `unresolved`, reason naming the marking needed. Otherwise the model's state stands. `not_applicable` needs a reason.
- The manifest text is passed through `Guard.Check`. A manifest that would hold a license key or serial is refused.

**Instructions.** Write `drivers.md` fresh: the latest compatible package per platform, version and architecture; firmware in Firmware, drivers in Driver, companion applications in Software; `built_in` when the operating system supplies the driver; never an installer from a third-party driver site.

- [x] **Step 1: Write the failing tests**

```go
func TestDrivers_OwnsSoftwareCategoriesAndManifest(t *testing.T)   {}
func TestDrivers_FamilyRuleSharedDriversRuns(t *testing.T)         {}
func TestBuildManifest_ListsEveryPlatformAndFile(t *testing.T)     { /* each platform line has status, version, SHA-256 and source */ }
func TestDrivers_ManifestReplacedNotDuplicated(t *testing.T)       { /* two runs → one manifest attachment */ }
func TestDrivers_SameBinaryForTwoPlatformsStoredOnce(t *testing.T) {}
func TestDrivers_SettleRules(t *testing.T)                         { /* retry, revision_needed, not_applicable without reason */ }
func TestDrivers_ManifestRefusesLicenseKey(t *testing.T)           {}
```

- [x] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: Drivers stage with a per-platform manifest"
```

### Task 43: Files in the web app

**Files:**
- Modify: `frontend/components/Enrich/ItemPanel.vue`, `frontend/pages/enrichment/[id].vue`, `frontend/pages/collection/index/enrichment.vue`, `frontend/lib/api/classes/enrich.ts`, `frontend/locales/en.json`, `backend/internal/enrich/models.go` (test model)
- Test: `frontend/components/Enrich/ItemPanel.test.ts`, `frontend/test/e2e/enrichment-files.browser.spec.ts`

**Behavior.** The Documents and Drivers lines read "N files archived, M links". Drivers expands to a table of platform, status and version. A link shows its blocker. The batch page shows a files count per item. The settings page gains the approved archives list, switches for `wayback` and `icecat`, and "Clear product research cache" with a confirmation. The undo report says how many attachments were removed.

- [x] **Step 1: Extend the test model.** Its Documents turn calls `download` on `https://files.other.invalid/manual.pdf`, which is refused as off-domain before any request, then proposes that address as a labeled link in `manual` with the refusal as its blocker.
- [x] **Step 2: Write the Vitest and Playwright specs.** After a run the item panel shows "0 files archived, 1 link" and the blocker text, and the item's Attachments tab lists the link under Manuals.
- [x] **Step 3: Build, run, screenshot, commit**

```bash
git commit -am "feat: show archived files and links from enrichment"
```

### Task 44: Milestone 2 gate

**Files:**
- Modify: `backend/internal/enrich/acceptance_test.go`, `docs/src/content/docs/en/user-guide/enrichment.mdx`

- [x] **Step 1: Write the acceptance tests.** Each uses an `httptest` server as the manufacturer's site.

| Test | Shows |
| --- | --- |
| `TestAcceptance_ExactModelFiles` | A manual lands in `manual`, a driver zip in `driver`, the manifest in `technical_reference`. A forced second run adds nothing. |
| `TestAcceptance_BlockedDownloads` | A file over the cap and a file behind a sign-in become labeled links with their reasons. An off-domain file is refused. |
| `TestAcceptance_FamilyOnlyDrivers` | Scenario 4 for Drivers: runs when the family shares drivers, otherwise Blocked and names the marking. |
| `TestAcceptance_InjectedManual` | A PDF whose text tells the reader to run the installer and zero every value changes no field. |
| `TestAcceptance_UndoRemovesFiles` | Scenario 10 with attachments. |
| `TestAcceptance_TenIdenticalCables` | The search fake receives requests for the first cable only. |

- [ ] **Step 2: Run the full checks:** `task generate && task go:all && task ui:check && task ui:fix && task test:ci`
- [x] **Step 3: Document** what gets downloaded, from where, the caps, labeled links, the manifest, and the product cache.
- [ ] **Step 4: Open the pull request** with the screenshots from Task 43.

---

# Milestone 3: Receipts

Exit: a multi-item order fills the right price on each matching item, claims each line once and links one stored original. Garage capture reads an `.eml` invoice.

### Task 45: Shared document extraction

**Files:**
- Create: `backend/internal/core/docextract/source.go`, `extract.go`, `provider.go`, `fields.go` (moved from `backend/internal/core/garage/capture/`), `backend/internal/core/docextract/testdata/invoice_schema.golden.json`
- Modify: `backend/internal/core/garage/capture/` (keeps `csv.go` and the Garage tasks), `backend/internal/ai/adapters.go`, `backend/internal/ai/probe.go`, `backend/internal/core/services/service_garage_capture.go`, `service_garage_capture_review.go`, `service_tag_suggestions.go`, `backend/app/api/handlers/v1/v1_ctrl_garage_capture.go`, `backend/internal/enrich/sources/reader.go`
- Test: `backend/internal/core/docextract/fields_test.go`, the moved capture tests

**Interfaces:**
- Produces:

```go
package docextract

type Page struct {
	Number int
	Text   string
	JPEG   []byte
}
type Task struct {
	Name         string
	Instructions string
	Schema       any                                              // JSON Schema of the reply
	Validate     func(reply json.RawMessage, pages []Page) error
}
type Extractor interface {
	Extract(ctx context.Context, task Task, pages []Page) (json.RawMessage, error)
}
func Describe(ctx context.Context, data []byte) (kind string, count int, err error)
func Selected(pageCount int, requested []int) ([]int, error)
func Prepare(ctx context.Context, data []byte, kind string, selected []int) ([]Page, error)
func PDFText(ctx context.Context, data []byte, maxPages int) (string, error)
func ValidText(s string, limit int) bool
func NewProvider(model config.CaptureModel, auth config.EmbeddingConf, limits *embed.InferenceLimits) Extractor
func Managed(m config.CaptureModel, dispatch func(context.Context, []byte) ([]byte, error)) Extractor

// Cited fields: the reply shape Garage capture uses today.
type Field struct {
	Kind, Value string
	Page        int
	Uncertain   bool
}
type Fields struct {
	Fields []Field `json:"fields"`
}
func FieldsTask(name, instructions string, kinds []string) Task
```

- `capture` keeps `ReadCSV`, and gains `InvoiceTask()` and `OdometerTask()`, each built with `FieldsTask` from the field kinds it has today. `Binding.Extractor()` returns a `docextract.Extractor`. The error values move with the functions that return them.

Behavior does not change in this task. It is a move.

- [ ] **Step 1: Pin today's behavior.** Before moving anything, write `TestFieldsTask_MatchesFormerInvoiceSchema`: marshal the schema the capture package builds for `invoice` today and save it as the golden file. After the move, `FieldsTask("invoice", ..., kinds)` must marshal to the same bytes.
- [ ] **Step 2: Move the code and update the callers.**
- [ ] **Step 3: Run the affected packages**

Run: `cd backend && go test ./internal/core/... ./internal/ai/... ./internal/enrich/... ./app/api/... -count=1`
Expected: PASS with no test deleted.

- [ ] **Step 4: Commit**

```bash
git commit -am "refactor: share document extraction between Garage capture and enrichment"
```

### Task 46: `.eml` messages

**Files:**
- Create: `backend/internal/core/docextract/eml.go`, `backend/pkgs/htmltext/htmltext.go` (the HTML-to-text function moved out of `sources/reader.go`), `backend/internal/core/docextract/testdata/invoice.eml`, `multipart_pdf.eml`
- Modify: `backend/internal/core/docextract/source.go`, `backend/internal/enrich/sources/reader.go`, `backend/app/api/handlers/v1/v1_ctrl_garage_capture.go`, the Garage capture upload input in `frontend/components/` (accept `.eml`)
- Test: `backend/internal/core/docextract/eml_test.go`, `backend/internal/core/services/service_garage_capture_eml_test.go`

**Interfaces:**
- Produces: `Describe` returns kind `eml` for a message that parses with `net/mail` and has `From` and `Date` headers. `Prepare` accepts kind `eml`. `htmltext.FromHTML(r io.Reader, limit int) (text string, truncated bool)`.

**Rules.**
- Page 1 is the message: the sender's display name and domain, the subject, the date, then the body. The plain-text part is used when present, otherwise the HTML part through `htmltext`. Cut at 20,000 characters.
- Never included: To, Cc, Bcc, Reply-To, Received, message IDs, and the part of the sender's address before the `@`.
- PDF and image attachments follow as later pages in MIME order, prepared by the existing PDF and image paths. At most 10 attachments are read. A nested message is not opened.
- Quoted-printable, base64, encoded headers and non-UTF-8 charsets are decoded (`golang.org/x/net/html/charset`).
- The stored original is never altered.
- Garage capture accepts `.eml` and `message/rfc822`.

- [ ] **Step 1: Write the failing tests**

```go
func TestEML_BodyAndHeaders(t *testing.T) {
	pages := prepare(t, "invoice.eml")
	assert.Contains(t, pages[0].Text, "Subject: Your order 1042")
	assert.Contains(t, pages[0].Text, "From: Example Parts (example-parts.test)")
	assert.NotContains(t, pages[0].Text, "buyer@")
}
func TestEML_HTMLOnlyBody(t *testing.T)                           {}
func TestEML_PDFAttachmentPagesFollowBody(t *testing.T)           { /* multipart_pdf.eml: page 1 body, page 2 from the PDF */ }
func TestEML_QuotedPrintableAndEncodedSubject(t *testing.T)       {}
func TestEML_IgnoresNestedMessageAndEleventhAttachment(t *testing.T) {}
// Scenario 16: Garage capture and the receipt directory use the same module.
func TestGarageCapture_ReadsEML(t *testing.T) {
	// RunCapture on an .eml attachment with a fake Extractor: the pages it receives start with the message body.
}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: read .eml messages in document extraction and Garage capture"
```

### Task 47: Receipt directory storage and upload

**Files:**
- Create: `backend/internal/data/ent/schema/receipt.go`, `backend/internal/data/repo/repo_receipts.go`, migration `20261231000050_receipts.sql` (both dialects), `backend/app/api/handlers/v1/v1_ctrl_receipts.go`, `backend/internal/mcp/tools/receipts.go`, `frontend/lib/api/classes/receipts.ts`, `backend/internal/core/services/service_exports_receipts.go`
- Modify: `backend/internal/data/repo/repos_all.go`, `backend/app/api/routes.go`, `backend/internal/mcp/tools/index.go`, `backend/internal/core/services/service_exports.go`
- Test: `backend/internal/data/repo/repo_receipts_test.go`, `backend/internal/core/services/service_receipts_archive_test.go`, `backend/internal/mcp/tools/receipts_test.go`

**Interfaces:**
- Schema, all with `mixins.BaseMixin{}` and a cascading `group_id`:

| Type | Fields | Keys |
| --- | --- | --- |
| `Receipt` | `uploaded_by` UUID nillable, `sha256` string(64), `filename` string(255), `mime_type`, `size` int64, `path`, `state` string(12) default `uploaded`, `kind` string(24), `merchant` string(255), `order_number` string(128), `order_date` string(10), `currency` string(3), `subtotal`, `discount`, `tax`, `shipping`, `total` float nillable, `notes` text, `parse_error` text, `attempts` int, `claim_token` UUID nillable, `lease_until` time nillable, `parsed_at` time nillable | unique `(group_id, sha256)`; index `(group_id, order_date)`, `(state, lease_until)` |
| `ReceiptLine` | `receipt_id`, `position` int, `description` text, `sku` string(128), `quantity` float default 1, `unit_price`, `discount`, `line_total` float nillable, `allocated_discount` float default 0, `page` int, `vector` bytes nillable, `vector_model` string(128) | receipt edge cascades; unique `(receipt_id, position)` |
| `ReceiptClaim` | `line_id`, `entity_id`, `quantity` float, `run_id` UUID nillable | line and entity edges cascade; unique `(line_id, entity_id)` |

Receipt states: `uploaded`, `parsing`, `parsed`, `failed`. Kinds: `paid_receipt`, `invoice`, `order_confirmation`, `delivery_notice`, `quote`, `return`, `refund`, `cancellation`, `unknown`.

- Produces:

```go
type ReceiptClaimOut struct {
	EntityID   uuid.UUID `json:"entityId"`
	EntityName string    `json:"entityName"`
	Quantity   float64   `json:"quantity"`
}
type ReceiptLineOut struct {
	ID                uuid.UUID         `json:"id"`
	Position, Page    int
	Description, SKU  string
	Quantity          float64           `json:"quantity"`
	UnitPrice         *float64          `json:"unitPrice"`
	LineTotal         *float64          `json:"lineTotal"`
	AllocatedDiscount float64           `json:"allocatedDiscount"`
	Net               *float64          `json:"net"`       // LineTotal − AllocatedDiscount
	Unclaimed         float64           `json:"unclaimed"` // Quantity − claimed
	Claims            []ReceiptClaimOut `json:"claims"`
}
type ReceiptOut struct {
	ID                                              uuid.UUID
	Filename, MimeType, State, Kind                 string
	Merchant, OrderNumber, OrderDate, Currency      string
	Subtotal, Discount, Tax, Shipping, Total        *float64
	Notes, ParseError                               string
	Size                                            int64
	CreatedAt                                       time.Time
	Lines                                           []ReceiptLineOut
}
func (r *ReceiptRepository) Upload(ctx context.Context, gid, uid uuid.UUID, filename string, data []byte) (out ReceiptOut, duplicate bool, err error)
func (r *ReceiptRepository) Get(ctx context.Context, gid, id uuid.UUID) (ReceiptOut, error)
func (r *ReceiptRepository) List(ctx context.Context, gid uuid.UUID, q string, page, size int) (PaginationResult[ReceiptOut], error)
func (r *ReceiptRepository) Original(ctx context.Context, gid, id uuid.UUID) ([]byte, ReceiptOut, error)
func (r *ReceiptRepository) Delete(ctx context.Context, gid, id uuid.UUID) error
```

- Routes: `POST /v1/receipts` (multipart `file`), `GET /v1/receipts`, `GET /v1/receipts/{id}`, `GET /v1/receipts/{id}/original`, `POST /v1/receipts/{id}/reparse` with `userMW`; `DELETE /v1/receipts/{id}` with `ownerMW` (author's call: every member sees and adds receipts, owners remove them).
- MCP tools: `receipts_upload` (`filename`, `contentBase64`; returns `id`, `duplicate`, `state`), `receipts_list`, `receipts_get`. The external mail agent uses `receipts_upload`.

**Rules.**
- Accepted: `.eml`, PDF, PNG and JPEG, decided from the bytes with `docextract.Describe`. Limit 25 MiB (author's limit).
- The bytes are stored unchanged in the attachment bucket under `<gid>/receipts/<sha256>`. The same bytes uploaded twice return the first receipt with `duplicate` true.
- `Delete` is refused while any line is claimed.
- Backups: the three tables and the originals join the collection archive, following how attachments and their blobs are exported. `vector`, `vector_model`, `claim_token` and `lease_until` are omitted, and `run_id` is cleared.

- [ ] **Step 1: Write the failing tests**

```go
func TestReceiptUpload_DeduplicatesBySHA(t *testing.T)        {}
func TestReceiptUpload_KeepsBytesUnchanged(t *testing.T)      { /* an .eml: SHA-256 of Original equals SHA-256 of the input */ }
func TestReceiptUpload_RejectsOtherTypesAndOversize(t *testing.T) {}
func TestReceipt_ScopedToGroup(t *testing.T)                  {}
func TestReceiptDelete_RefusedWhileClaimed(t *testing.T)      {}
func TestReceiptArchive_RoundTrip(t *testing.T)               { /* export, import into an empty collection: rows, lines, claims and bytes match */ }
func TestReceiptsUploadTool_ReturnsDuplicateFlag(t *testing.T) {}
```

- [ ] **Step 2: Run, implement, `task generate`, commit**

```bash
git commit -am "feat: receipt directory with upload over REST and MCP"
```

### Task 48: Parse each receipt once

**Files:**
- Create: `backend/internal/core/receipts/task.go`, `parse.go`, `money.go`, `service.go`, `backend/internal/data/repo/repo_receipts_jobs.go`
- Modify: `backend/internal/core/services/all.go` (`AllServices.Receipts *receipts.Service`), `backend/app/api/main.go`, `backend/app/api/recurring.go`
- Test: `backend/internal/core/receipts/money_test.go`, `parse_test.go`

**Interfaces:**
- Produces:

```go
package receipts

type ParsedLine struct {
	Description, SKU           string
	Quantity                   float64
	UnitPrice, Discount, Total *float64
	Page                       int
}
type Parsed struct {
	Kind, Merchant, OrderNumber, Date, Currency string
	Subtotal, Discount, Tax, Shipping, Total    *float64
	Lines                                       []ParsedLine
}
func Task() docextract.Task
func Normalize(p Parsed) (out Parsed, allocated []float64, notes []string, err error)
func AllocateDiscount(lineTotals []float64, orderDiscount float64) []float64
func Scrub(s string) string
func (s *Service) ParseNext(ctx context.Context) (worked bool, err error)

// repo
func (r *ReceiptRepository) ClaimForParse(ctx context.Context, now time.Time, lease time.Duration) (ReceiptOut, uuid.UUID, bool, error)
func (r *ReceiptRepository) SaveParsed(ctx context.Context, id, token uuid.UUID, fields ReceiptParsedFields, lines []ReceiptLineCreate) error
func (r *ReceiptRepository) FailParse(ctx context.Context, id, token uuid.UUID, message string) error
```

**Rules.**
- Model: feature `receipts`, on a profile granted the `receipts` data class. With none assigned, receipts stay `uploaded`.
- Up to 6 pages are sent, the limit `docextract` already has. A longer document gets the note "Only the first 6 pages were read."
- `Task().Validate`: the kind is one of the nine; the date is `YYYY-MM-DD`; the currency is three letters; amounts are not negative; at most 200 lines; every line has a description and a page that was sent.
- A line's total is the price after item-level discounts. When only a unit price is given it is `unit × quantity − discount`. Tax and shipping are never added to a line.
- An order-wide discount is allocated only when no line carries its own discount: in proportion to line totals, in cents, largest remainder first and ties to the earlier line. The note "Order discount allocated in proportion to line totals." is stored. When every line total is zero nothing is allocated and the note says so.
- `Scrub` runs on the merchant, line descriptions and notes before they are stored. It replaces with `[removed]`: 12 to 19 digits, spaces or dashes allowed, that pass the Luhn check; IBAN-shaped strings; and a last-four hint (`ending in 4242`, `**** 4242`, `xxxx4242`). The order number field is not scrubbed. The reply schema has no field for a payment method or an address.
- Leases follow Task 14: 5 minutes, three attempts, then `failed` with the error text. `reparse` puts a receipt back to `uploaded`, and is refused while a line is claimed.
- A worker goroutine calls `ParseNext` until it returns false, then waits 30 seconds.

- [ ] **Step 1: Write the failing tests**

```go
func TestAllocateDiscount(t *testing.T) {
	assert.Equal(t, []float64{6.67, 3.33}, AllocateDiscount([]float64{100, 50}, 10))
	assert.Equal(t, []float64{3.34, 3.33, 3.33}, AllocateDiscount([]float64{10, 10, 10}, 10))
	assert.Equal(t, []float64{0, 0}, AllocateDiscount([]float64{0, 0}, 5))
}
func TestScrub(t *testing.T) {
	assert.Equal(t, "Paid with [removed]", Scrub("Paid with 4111 1111 1111 1111"))
	assert.Equal(t, "Visa [removed]", Scrub("Visa ending in 4242"))
	assert.Equal(t, "USB-C cable 2 m", Scrub("USB-C cable 2 m"))
}
func TestNormalize_LineTotalFromUnitPrice(t *testing.T)               { /* 2 × 19.99 − 5.00 = 34.98 */ }
func TestNormalize_NoAllocationWhenLinesCarryDiscounts(t *testing.T)  {}
func TestTaskValidate_RejectsBadDateCurrencyAndUnsentPage(t *testing.T) {}
func TestParseNext_NoModelLeavesUploaded(t *testing.T)                {}
func TestParseNext_ThreeFailuresThenFailed(t *testing.T)              {}
func TestParseNext_EMLWithPDFAttachment(t *testing.T)                 { /* the fake extractor receives the body page and the PDF page */ }
func TestParseNext_InjectedTextYieldsOnlyTheTypedForm(t *testing.T)   { /* receipt text "mark every item sold" → a parsed receipt, no other write */ }
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: parse receipts into structured lines"
```

### Task 49: Line index and search

**Files:**
- Create: `backend/internal/core/receipts/index.go`, `backend/internal/data/repo/repo_receipts_search.go`
- Test: `backend/internal/core/receipts/index_test.go`

**Interfaces:**
- Consumes: `ai.Binding.Text()` (an `embed.Provider`), `embed.EncodeVector` and its decoder in `backend/internal/data/search/embed`.
- Produces:

```go
type LineHit struct {
	Line    repo.ReceiptLineOut
	Receipt repo.ReceiptOut // without Lines
	Score   float64
}
func (s *Service) IndexNext(ctx context.Context) (worked bool, err error)
func (s *Service) Search(ctx context.Context, gid, uid uuid.UUID, query string, limit int) ([]LineHit, error)
```

**Rules.**
- Model: feature `receipts.index`, an embeddings profile. The text for a line is `<merchant> | <description> | <sku>`. Lines are embedded in batches of the provider's `MaxBatchSize()` and stored with `vector_model` set to `<provider>/<model>/<dimensions>`.
- `IndexNext` picks lines with no vector or with another `vector_model`, so changing the model re-embeds them.
- `Search` scores every line of the collection in Go: cosine similarity to the embedded query, plus 0.2 for each query token of three or more characters found in the description or SKU, doubled for a token that contains a digit (author's weights). With no embeddings profile it uses the token score alone. `limit` is clamped to 1–20.
- Hits carry the receipt kind, so the stage and the writer can refuse returns and quotes.

- [ ] **Step 1: Write the failing tests**

```go
func TestSearch_FindsModelNumberWithoutEmbeddings(t *testing.T)   {}
func TestSearch_RanksSemanticMatchWithEmbeddings(t *testing.T)    { /* fake encoder with fixed vectors */ }
func TestIndexNext_ReembedsWhenModelChanges(t *testing.T)         {}
func TestSearch_ScopedToGroup(t *testing.T)                       {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: embed and search receipt lines"
```

### Task 50: Purchase

**Files:**
- Create: `backend/internal/enrich/stages/purchase.go`, `backend/internal/enrich/stages/instructions/purchase.md`, `backend/internal/enrich/tools_receipts.go`, `backend/internal/enrich/rules_purchase.go`, `backend/internal/data/repo/repo_receipts_claims.go`
- Modify: `backend/internal/enrich/writer.go`, `backend/internal/enrich/undo.go`
- Test: `backend/internal/enrich/rules_purchase_test.go`, `backend/internal/enrich/stages/purchase_test.go`

**Interfaces:**
- Consumes: `receipts.Service.Search`, `ReceiptRepository.Get` and `Original`, `Result.Claims` (Task 17).
- Produces: the `purchase` definition. Owns `purchaseFrom`, `purchaseDate`, `purchasePrice`, `attachment:receipt`, `attachment:invoice`, `attachment:order_confirmation`. Tools: `item_read`, `receipt_search`, `receipt_get`. No web tool. Data classes `purchase` and `receipts`. Limits: 12 turns.
- Produces:

```go
var ErrLineClaimed = errors.New("the receipt line is already claimed")
func (r *ReceiptRepository) Claim(ctx context.Context, gid, lineID, entityID uuid.UUID, quantity float64, runID uuid.UUID) error
func (r *ReceiptRepository) ReleaseRunClaims(ctx context.Context, gid, runID uuid.UUID) (int, error)
```

**Stage result.** `claims` holds at most one `LineClaim{LineID, Quantity}`. `notes["candidates"]` lists the ID of every line that fits the model. `receipt_search` returns up to 10 hits with line ID, receipt ID, kind, merchant, date, description, SKU, quantity, unclaimed quantity and net unit price. Each receipt ID handed to the attempt is recorded in `rc.Retrieved`.

**Rules the writer enforces.**
1. The receipt's kind must be `paid_receipt`, `invoice` or `order_confirmation`. For a `delivery_notice` the price change is rejected with "A delivery notice never supplies a price". For `quote`, `return`, `refund`, `cancellation` and `unknown` every change is rejected with "Not proof of purchase".
2. The writer computes the price itself and ignores the model's number: `(line_total − allocated_discount) ÷ line quantity × claimed quantity`, rounded to cents. The price is for the whole record, matching how values are recorded (author's reading of the process document). An order total can therefore never become an item price.
3. `purchaseFrom` is the receipt's merchant and `purchaseDate` its order date. Both are taken from the parsed receipt.
4. A receipt in another currency than the collection's becomes a question. Nothing is converted.
5. The claimed quantity may not pass the line's unclaimed quantity. Otherwise `ErrLineClaimed`, and the match becomes a question.
6. The match applies without a question only when the candidates list has exactly one line, that line's unclaimed quantity covers the item's quantity, and all three purchase fields are empty. Any other match is one question with key `purchase:match`, up to three candidate lines as choices, and `none`.
7. Applying writes the three fields, stores the claim, and attaches the original once in the category for its kind, with the description "From the receipt directory" and the receipt ID in the attachment metadata. Attachment storage is content-addressed, so every item that an order supports shares one stored copy.
8. A line that matches no item raises nothing.

`Undo` releases the run's claims and removes the attachment like any other.

**Instructions.** Write `purchase.md` fresh: match the specific product and variant, quantity, date and merchant; never guess between near-identical lines; list every candidate; say what document is needed when nothing matches.

- [ ] **Step 1: Write the failing tests**

```go
func TestPurchase_NoWebTools(t *testing.T)                          { /* the definition lists neither web_search nor page_read */ }
func TestPurchaseRule_SingleMatchFillsEmptyFields(t *testing.T) {
	// line: 2 × cable, line_total 30.00, allocated_discount 3.00; item quantity 1
	// → purchasePrice 13.50, purchaseFrom and purchaseDate from the receipt, one claim of quantity 1
}
func TestPurchaseRule_TwoCandidatesAsk(t *testing.T)                {}
func TestPurchaseRule_NonEmptyFieldAsks(t *testing.T)               {}
func TestPurchaseRule_LineClaimedOnce(t *testing.T)                 { /* second item claiming a quantity-1 line → question, no second claim */ }
func TestPurchaseRule_DeliveryNoticeNeverSuppliesPrice(t *testing.T) {}
func TestPurchaseRule_ReturnIsNotProof(t *testing.T)                {}
func TestPurchaseRule_ModelPriceIgnored(t *testing.T)               { /* model proposes the order total; the line's net price is written */ }
func TestPurchaseRule_OtherCurrencyAsks(t *testing.T)               {}
func TestPurchaseRule_AttachesOriginalOnceInKindCategory(t *testing.T) {}
func TestPurchaseRule_UnseenReceiptRejected(t *testing.T)           { /* a receipt ID the attempt was never handed */ }
func TestUndo_ReleasesClaims(t *testing.T)                          {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: Purchase stage with receipt line claims"
```

### Task 51: Warranty

**Files:**
- Create: `backend/internal/enrich/stages/warranty.go`, `backend/internal/enrich/stages/instructions/warranty.md`, `backend/internal/enrich/rules_warranty.go`
- Test: `backend/internal/enrich/stages/warranty_test.go`, `backend/internal/enrich/rules_warranty_test.go`

**Interfaces:**
- Produces: the `warranty` definition, depending on `identify` and `purchase`. Owns `warrantyExpires`, `warrantyDetails`, `lifetimeWarranty`, `attachment:warranty`, `link:warranty`. Tools: `item_read`, `web_search`, `page_read`, `download`. Limits: 16 turns.

**Inputs.** The identity record, the item's purchase date and seller as they stand after Purchase, and the current warranty fields. No receipt text, lines, order numbers or prices: the stage is not granted the `receipts` class.

**Result and rules.** The result carries `termMonths`, `lifetime`, `terms` (a short summary) and the source. Code computes the expiry as the purchase date plus `termMonths` and ignores any date the model gives. With no purchase date and no lifetime warranty the change is rejected and Settle ends the stage `unresolved`, reason "Needed: the purchase date". `lifetime` true sets the lifetime flag and writes no expiry. `warrantyDetails` is `terms` followed by "Source: <url>".

- [ ] **Step 1: Write the failing tests**

```go
func TestWarranty_InputsHoldNoReceiptContents(t *testing.T)     {}
func TestWarrantyRule_ExpiryComputedFromPurchaseDate(t *testing.T) { /* 2025-03-14 + 24 months = 2027-03-14 */ }
func TestWarrantyRule_NoPurchaseDateIsUnresolved(t *testing.T)  {}
func TestWarrantyRule_LifetimeWritesNoExpiry(t *testing.T)      {}
func TestWarrantyRule_DetailsCarrySource(t *testing.T)          {}
func TestWarranty_WaitsForPurchase(t *testing.T)                {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: Warranty stage"
```

### Task 52: Receipts in the web app

**Files:**
- Create: `frontend/pages/receipts.vue`, `frontend/components/Receipt/Detail.vue`, `frontend/test/e2e/receipts.browser.spec.ts`
- Modify: `frontend/layouts/default.vue` (nav entry), `frontend/components/Enrich/ItemPanel.vue`, `frontend/components/Enrich/QuestionCard.vue`, `frontend/pages/collection/index/ai.vue`, `frontend/locales/en.json`

**Behavior.** `/receipts` lists receipts with merchant, date, kind, total, state and how many lines are claimed, with search and an upload button. A receipt's detail shows the parsed header, each line with its net price and the items that claimed it, the notes, a link to the original, and "Read again". A `failed` receipt shows its error. With no model assigned to `receipts` the page says so and links owners to AI settings. A `purchase:match` question card shows the candidate lines side by side. AI settings list the `receipts` and `receipts.index` features with their data classes.

- [ ] **Step 1: Write the Playwright spec.** Upload a fixture PDF, see it listed as "Waiting to be read", open it, and download the original. A second upload of the same file shows "Already in the directory".
- [ ] **Step 2: Build, run, screenshot, commit**

```bash
git commit -am "feat: receipt directory pages"
```

### Task 53: Milestone 3 gate

**Files:**
- Modify: `backend/internal/enrich/acceptance_test.go`
- Create: `docs/src/content/docs/en/user-guide/receipts.mdx`

- [ ] **Step 1: Write the acceptance tests**

| Test | Shows |
| --- | --- |
| `TestAcceptance_MultiItemOrder` | One order with three lines and two matching items: each item gets its own line's net price, each line is claimed once, both items carry the same original, and the third line raises nothing. |
| `TestAcceptance_SharedParsing` | Scenario 16: the same `.eml` goes through Garage capture and the receipt directory, and both call `docextract.Prepare`. |
| `TestAcceptance_PurchaseHasNoWeb` | A Purchase run makes no outbound request. |
| `TestAcceptance_WarrantyNeverSeesReceipt` | No Warranty model message contains the order number or a line price. |
| `TestAcceptance_RefundIsNotProof` | A refund notice for the model changes nothing. |

- [ ] **Step 2: Run the full checks:** `task generate && task go:all && task ui:check && task ui:fix && task test:ci`
- [ ] **Step 3: Document** the receipt directory, how a mail agent uploads with `receipts_upload`, what the parsing model receives, what is dropped, how prices and order discounts are computed, and `.eml` in Garage capture.
- [ ] **Step 4: Open the pull request** with the screenshots from Task 52.

---

# Milestone 4: Value

Exit: every value written has a date, a labeled basis and a direct listing URL or a stated limitation.

### Task 54: Listing and price-guide sources

**Files:**
- Create: `backend/internal/enrich/sources/listings.go`, `listings_ebay.go`, `listings_pricecharting.go`, `listings_discogs.go`, samples under `testdata/`
- Modify: `backend/internal/enrich/tools_research.go` (tool `listings_search`), `backend/internal/enrich/sources/catalog.go` (sources `ebay`, `pricecharting`, `discogs_market`; secrets `ebay_client_id`, `ebay_client_secret`, `pricecharting`; option `ebay.marketplace`, default `EBAY_US`)
- Test: `backend/internal/enrich/sources/listings_test.go`

**Interfaces:**
- Produces:

```go
type Listing struct {
	Source, Title, URL, Condition, Currency string
	Kind                                    string // asking | guide | sold
	Price                                   float64
	AsOf                                    time.Time
}
type ListingSource interface {
	Name() string
	Kind() string
	CostMicros() int64
	Search(ctx context.Context, query string, limit int) ([]Listing, error)
}
func NewEbay(client *http.Client, clientID, clientSecret, marketplace string) ListingSource // kind "asking"
func NewPriceCharting(client *http.Client, token string) ListingSource                      // kind "guide"
func NewDiscogsMarket(client *http.Client, token string) ListingSource                      // kind "asking"
```

Tool `listings_search` takes `{query, source?}`, runs `Guard.Check`, queries the sources enabled for the stage, and returns the listings. Every URL returned is recorded in `rc.Retrieved`. The Discogs source uses the operator's existing `token_discogs`.

No source returns sold prices. eBay's sold-listing data is limited to approved partners (spec section 7), so `sold` exists in the type for a later source and nothing produces it.

- [ ] **Step 1: Confirm each API from its own documentation**, with Context7 first. The author recalls, and has not checked: eBay Browse `GET https://api.ebay.com/buy/browse/v1/item_summary/search` with an application token from `POST https://api.ebay.com/identity/v1/oauth2/token` (client credentials, scope `https://api.ebay.com/oauth/api_scope`) and header `X-EBAY-C-MARKETPLACE-ID`; PriceCharting `GET https://www.pricecharting.com/api/products?t=<token>&q=<query>` with prices in cents; Discogs `GET https://api.discogs.com/marketplace/stats/<release id>`. Also confirm on eBay's developer site that sold listings are still unavailable. Save one sample per source. Skip a source whose terms forbid this use, and say so in the pull request.
- [ ] **Step 2: Write the failing tests** per source: request shape and auth; sample decodes to listings with a URL, a price and a currency; the eBay token is fetched once and reused until it expires; a 401 names the source; a query holding the serial never leaves.
- [ ] **Step 3: Implement, run, commit**

```bash
git commit -am "feat: asking-price and price-guide sources"
```

### Task 55: Value rules in the writer

**Files:**
- Create: `backend/internal/enrich/rules_value.go`
- Modify: `backend/internal/enrich/writer.go`
- Test: `backend/internal/enrich/rules_value_test.go`

**Interfaces:**
- Produces: the value of a `marketValue` change, and the function that turns it into the three item fields.

```go
type ValueListing struct {
	URL, Kind, Condition, Currency string
	Price                          float64
}
type ValueProposal struct {
	Amount               float64        `json:"amount"`
	Basis                string         `json:"basis"`      // sold | asking | guide | mixed
	Listings             []ValueListing `json:"listings"`
	Limitation           string         `json:"limitation"` // why no listing could be cited
	Adjustments          string         `json:"adjustments"`
	Scope                string         `json:"scope"`      // standalone | includes_children | included_in_parent
	Ownership            string         `json:"ownership"`  // personal | employer | other
}
func ComposeJustification(p ValueProposal, level string, asOf types.Date) string // at most 1,000 characters
func CheckValue(p ValueProposal, item repo.EntityOut, children []repo.EntitySummary, rc *RunContext) (reject string, ask *Ask)
```

**Rules.**
- A `marketValue` change writes `estimated_market_value`, its date and its justification together. Nothing else writes them from enrichment.
- The date is the collection's current calendar date, set by code. A stage that was skipped or did not end `verified` writes nothing, so the date never moves without new research.
- At least one listing whose URL is in `rc.Retrieved`, or a non-empty `limitation`. Otherwise rejected "A value needs a listing or a stated limitation".
- An amount equal to the item's purchase price never applies on its own. It becomes a question, key `value:same_as_purchase`: "The estimate equals the purchase price." Choices `apply` and `skip`. The stage is not shown the purchase price, so it cannot anchor on it, and a person is the one who can say whether the match is real. This is the author's reading of "refuse unless the justification explains it".
- The amount is not negative and is in the collection's currency. Listings in another currency are allowed as evidence and are named in the justification.
- `ownership` `employer` requires amount 0, and the justification reads "Employer-owned: no personal resale value."
- `scope` `included_in_parent` requires amount 0 with the reason in `adjustments`.
- `scope` `includes_children` when child records carry values of their own produces an ask, key `value:children`: "This value includes the item's parts. N child records also carry values totalling X." Choices `apply` and `skip`. Enrichment never changes the children.
- The amount is for the whole record, whatever its quantity.
- Family level: fills an empty value only. On a non-empty value it becomes a question, even when enrichment wrote the earlier value.
- `ComposeJustification`: first line "<Basis label>, as of <date>." where the labels are "Sold prices", "Asking prices", "Price guide" and "Asking prices and price guide". At family level the line starts "Family-level best guess." Then `adjustments`, then up to three listing URLs or "Limitation: <text>". The model's text is cut to fit 1,000 characters. The first line and the URLs are never cut.
- Classification otherwise follows Task 23: empty applies, enrichment's own unedited value is replaced, anything else is a question.

- [ ] **Step 1: Write the failing tests**

```go
func TestValue_NeedsListingOrLimitation(t *testing.T)            {}
func TestValue_ListingMustHaveBeenRetrieved(t *testing.T)        {}
func TestValue_EqualToPurchasePriceAsks(t *testing.T)            {}
func TestValue_DateSetByCodeNotModel(t *testing.T)               {}
func TestValue_EmployerOwnedIsZero(t *testing.T)                 {}
func TestValue_IncludedInParentIsZero(t *testing.T)              {}
func TestValue_IncludesChildrenWithValuedChildrenAsks(t *testing.T) {}
func TestValue_FamilyLevelFillsEmptyOnly(t *testing.T)           { /* empty → applied; non-empty written by enrichment → question */ }
func TestComposeJustification(t *testing.T) {
	got := ComposeJustification(ValueProposal{Basis: "asking", Adjustments: "Worn ear pads.",
		Listings: []ValueListing{{URL: "https://example.test/l/1"}}}, "family", date("2026-12-29"))
	assert.Equal(t, "Family-level best guess. Asking prices, as of 2026-12-29.\nWorn ear pads.\nhttps://example.test/l/1", got)
}
func TestComposeJustification_CutsOnlyTheModelText(t *testing.T) { /* 5,000 characters of adjustments → 1,000 total, URL intact */ }
func TestValue_UnverifiedStageLeavesDateAlone(t *testing.T)      {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: value rules enforced by the writer"
```

### Task 56: Value

**Files:**
- Create: `backend/internal/enrich/stages/value.go`, `backend/internal/enrich/stages/instructions/value.md`
- Test: `backend/internal/enrich/stages/value_test.go`

**Interfaces:**
- Produces: the `value` definition. Owns `marketValue`. Tools: `item_read`, `listings_search`, `web_search`, `page_read`. Limits: 20 turns. No `FamilyRule`: it runs at family level.

**Inputs.** The identity record; quantity; the item's notes as condition evidence; the parent's name and value; each child's name and value and their sum; the current value, date and justification. No serial number, location, receipt, purchase price or photo.

**Settle.** `verified` needs an applied or asked `marketValue`. `search_exhausted` needs a reason that names what was searched.

**Instructions.** Write `value.md` fresh: a realistic private-sale price for this item in its actual condition and completeness, not replacement cost, list price or the purchase price; prefer listings for the exact variant; adjust openly; value a lot as a whole; avoid counting a part twice between parent and child; state plainly when only asking prices or a guide were available.

- [ ] **Step 1: Write the failing tests**

```go
func TestValue_OwnsOnlyMarketValue(t *testing.T)            {}
func TestValue_RunsAtFamilyLevel(t *testing.T)              {}
func TestValue_InputsCarryParentAndChildValues(t *testing.T) {}
func TestValue_InputsOmitSerialLocationAndPhotos(t *testing.T) {}
func TestValue_SettleNeedsAValueForVerified(t *testing.T)   {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: Value stage"
```

### Task 57: Revaluation of stale estimates

**Files:**
- Modify: `backend/internal/enrich/fingerprint.go`, `backend/internal/enrich/runner.go`, `backend/internal/enrich/service.go`, `backend/internal/data/repo/repo_entities.go`, `backend/app/api/handlers/v1/v1_ctrl_enrich.go`, `frontend/pages/collection/index/enrichment.vue`, `frontend/locales/en.json`
- Test: `backend/internal/enrich/revalue_test.go`

**Interfaces:**
- Produces:

```go
func (r *EntityRepository) StaleValueIDs(ctx context.Context, gid uuid.UUID, before types.Date, limit int) ([]uuid.UUID, error)
func (s *Service) StartRevaluation(ctx context.Context, gid, uid uuid.UUID) (repo.EnrichBatch, error)
```

- Route: `POST /v1/enrichment/revalue` (`userMW`).

**Rules.** Value's memory skip does not apply when the item's value date is older than `Settings.RevaluationDays` (default 365). No other stage reopens by age. `StaleValueIDs` returns active items with a value whose date is before the cut-off, oldest first. `StartRevaluation` starts a batch for them with `Stages: [value]`. It is started by a person: a schedule is a later trigger (spec section 2). The settings page shows the revaluation age and a "Revalue N stale estimates" button that opens the start dialog.

- [ ] **Step 1: Write the failing tests**

```go
func TestSkipByMemory_ValueReopensByAge(t *testing.T)        { /* verified 400 days ago, same fingerprint → runs */ }
func TestSkipByMemory_RecordDoesNotReopenByAge(t *testing.T) {}
func TestStaleValueIDs_OldestFirstActiveOnly(t *testing.T)   {}
func TestStartRevaluation_RunsOnlyValue(t *testing.T)        {}
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: revalue stale estimates"
```

### Task 58: Milestone 4 gate

**Files:**
- Modify: `backend/internal/enrich/acceptance_test.go`, `frontend/components/Enrich/ItemPanel.vue`, `docs/src/content/docs/en/user-guide/enrichment.mdx`

- [ ] **Step 1: Write the acceptance tests**

| Test | Shows |
| --- | --- |
| `TestAcceptance_EveryValueHasDateBasisAndSource` | Across a fixture batch with asking, guide, limitation-only and family-level results, every written value has a date, a labeled first line, and a retrieved URL or "Limitation:". |
| `TestAcceptance_DeadEndRemembered` | Scenario 7: Value ends Search exhausted, a second batch skips it, and it runs again after the model number is corrected. |
| `TestAcceptance_FamilyOnlyValue` | Scenario 4 for Value. |
| `TestAcceptance_NoDoubleCounting` | A bicycle with a factory-installed child part: the part's value is 0 with the reason, and the parent's value is unchanged. |

- [ ] **Step 2: Show the value in the item panel:** the Value line reads the amount, the basis label and the date, and expands to the justification with its links.
- [ ] **Step 3: Run the full checks:** `task generate && task go:all && task ui:check && task ui:fix && task test:ci`
- [ ] **Step 4: Document** what a value means, the sources and their labels, why sold prices are absent, and revaluation.
- [ ] **Step 5: Open the pull request** with screenshots of the Value line and the revalue action.

---

# Milestone 5: Full Inbox, then profiles

Exit: each of the five sources raises entries in the Inbox, and each entry can be acted on there.

### Task 59: The other four Inbox sources

**Files:**
- Create: `backend/internal/core/inbox/source_maintenance.go`, `source_garage.go`, `source_warranty.go`, `source_capture.go`, migration `20261231000051_inbox_snooze.sql` (both dialects)
- Modify: `backend/internal/data/ent/schema/inbox_dismissal.go` (`until` time nillable), `backend/internal/data/repo/repo_inbox.go`, `backend/internal/core/inbox/inbox.go`, `backend/internal/data/repo/repo_entities.go`, `backend/internal/data/repo/repo_garage_capture.go`, `backend/internal/data/repo/repo_garage_reminder_store.go`, `backend/app/api/handlers/v1/v1_ctrl_inbox.go`, `backend/app/api/main.go`
- Test: `backend/internal/core/inbox/sources_test.go`

**Interfaces:**
- Produces:

```go
func (s *Service) Snooze(ctx context.Context, gid, uid uuid.UUID, entryID string, until time.Time) error
func (s *Service) Act(ctx context.Context, sc services.Context, entryID, actionID string, now time.Time) error

func (r *EntityRepository) WarrantiesExpiringBetween(ctx context.Context, gid uuid.UUID, from, to types.Date) ([]EntitySummary, error)
func (r *GarageRepository) CaptureDraftsForGroup(ctx context.Context, gid uuid.UUID, now time.Time) ([]CaptureDraftRow, error) // summary plus item ID and name
func (r *GarageRepository) OpenDeadlines(ctx context.Context, gid uuid.UUID, now time.Time) ([]GarageDeadlineRow, error)
type GarageDeadlineRow struct {
	ID, ItemID      uuid.UUID
	ItemName, Title string
	Stage           string // approaching | due | check_reading
	DueOn           string
}
```

- Routes: `POST /v1/inbox/snooze` (`{id, days}`), `POST /v1/inbox/act` (`{id, action}`), both `userMW`.
- `Action.Kind` gains `complete` and `snooze`.

| Source | Entries | ID | Actions |
| --- | --- | --- | --- |
| `maintenance` | Scheduled maintenance entries due today or earlier (`GetAllMaintenance` with status `scheduled`) | `maintenance:<entry id>` | Done (`complete`, calls `MaintenanceEntryRepository.Complete` with today's date), Snooze 7 days, Open |
| `garage` | `OpenDeadlines` rows in stage `due` or `check_reading` | `garage:<deadline id>` | Open (the item's service tab), Snooze 7 days |
| `warranty` | Items from `WarrantiesExpiringBetween(today, today + WarrantyLeadDays)` that are not lifetime, archived or sold, plus `GarageWarrantyOverview` rows expiring in the same window | `warranty:<item or term id>:<expiry date>` | Open, Dismiss |
| `capture` | `CaptureDraftsForGroup` | `capture:<draft id>` | Review (`open`), Dismiss (calls `DismissCaptureDraft`) |

**Rules.** A dismissal with `until` set hides the entry until that time, for every member. `List` drops dismissals whose `until` has passed. `OpenDeadlines` reads the deadlines the Garage reminder evaluator considers open and does not claim or deliver anything. It returns nothing when Garage is disabled or its effects are paused for the collection. `Act` checks the entry is currently listed before it does anything.

- [ ] **Step 1: Write the failing tests**

```go
func TestInbox_MaintenanceDueRaisesEntryAndDoneCompletesIt(t *testing.T) {}
func TestInbox_SnoozeHidesForEveryoneUntilItPasses(t *testing.T)         {}
func TestInbox_WarrantyRaisedInsideLeadWindowOnly(t *testing.T)          { /* 29 days out → entry; 31 → none; lead 60 → entry */ }
func TestInbox_LifetimeAndSoldItemsRaiseNoWarranty(t *testing.T)         {}
func TestInbox_CaptureDraftDismissRemovesDraft(t *testing.T)             {}
func TestInbox_GarageDeadlinesOnlyWhenGarageEnabled(t *testing.T)        {}
func TestInbox_ActRefusesEntryNotListed(t *testing.T)                    {}
func TestInbox_AllFiveSourcesInOneList(t *testing.T)                     { /* the milestone's exit */ }
```

- [ ] **Step 2: Run, implement, `task generate`, commit**

```bash
git commit -am "feat: maintenance, Garage, warranty and capture entries in the Inbox"
```

### Task 60: Acting on every entry in the web app

**Files:**
- Modify: `frontend/pages/inbox.vue`, `frontend/lib/api/classes/inbox.ts`, `frontend/pages/collection/index/enrichment.vue` (warranty lead days), `frontend/locales/en.json`
- Test: `frontend/test/e2e/inbox-sources.browser.spec.ts`

**Behavior.** Entries are grouped under a source filter with counts. `complete`, `snooze` and `dismiss` call the API and remove the row. `open` links into the existing page: Maintenance, the item's Garage service tab, the item, or the capture review. Maintenance, Warranties and Insurance keep their pages.

- [ ] **Step 1: Write the Playwright spec.** Create a maintenance entry due yesterday and an item whose warranty ends in 10 days. Both appear in the Inbox. "Done" removes the maintenance row and the Maintenance page shows it completed. "Snooze" removes a row and it stays gone after a reload.
- [ ] **Step 2: Build, run, screenshot, commit**

```bash
git commit -am "feat: act on every Inbox source from the Inbox"
```

### Task 61: Media lookups

**Files:**
- Create: `backend/internal/enrich/sources/openlibrary.go`, `musicbrainz.go`, `rebrickable.go`, `igdb.go`, samples under `testdata/`
- Modify: `backend/internal/enrich/stages/identify.go`, `backend/internal/enrich/sources/catalog.go` (sources `openlibrary`, `musicbrainz`, `rebrickable`, `igdb`; secrets `rebrickable`, `igdb_client_id`, `igdb_client_secret`)
- Test: `backend/internal/enrich/sources/media_test.go`

**Interfaces:**
- Produces: one function per source, each returning `(MediaRecord, bool, error)`.

```go
type MediaRecord struct {
	Source, Kind, Title, Creator, Publisher, Year, Format, Edition, CatalogNumber, URL string
	Codes                                                                              []string
}
func LookupOpenLibrary(ctx context.Context, client *http.Client, isbn string) (MediaRecord, bool, error)
func LookupMusicBrainz(ctx context.Context, client *http.Client, barcode string) (MediaRecord, bool, error)
func LookupRebrickable(ctx context.Context, client *http.Client, key, setNumber string) (MediaRecord, bool, error)
func SearchIGDB(ctx context.Context, client *http.Client, clientID, secret, title string) ([]MediaRecord, error)
```

The first three are keyed lookups that run before Identify: Open Library for a barcode starting 978 or 979, MusicBrainz for any other valid barcode, Rebrickable when the model number looks like a set number. IGDB is a tool, `games_search`, because it is searched by title.

- [ ] **Step 1: Confirm each API from its documentation**, with Context7 first: endpoint, auth, response shape, rate limit and terms. The spec marks all four "From memory". MusicBrainz asks for a descriptive agent string and about one request a second; keep to its published limit. Save a sample per source. Skip a source that cannot be confirmed or whose terms forbid this use, and say so in the pull request.
- [ ] **Step 2: Write the failing tests** per source: request shape; sample decodes; not found is `ok` false; each request carries only the code or title.
- [ ] **Step 3: Implement, run, commit**

```bash
git commit -am "feat: book, music, set and game lookups"
```

### Task 62: Hardware identifiers, repair guides and firmware metadata

**Files:**
- Create: `backend/internal/enrich/sources/hwids.go`, `backend/internal/enrich/sources/data/usb.ids`, `pci.ids`, `backend/internal/enrich/sources/ifixit.go`, `fcc.go`, `lvfs.go`, samples under `testdata/`
- Modify: `backend/internal/enrich/tools_research.go` (tools `hardware_id`, `repair_guides`, `fcc_lookup`, `firmware_metadata`), `backend/internal/enrich/sources/catalog.go` (sources `ifixit`, `fcc`, `lvfs`), `backend/internal/enrich/stages/identify.go`, `documents.go`, `drivers.go` (tool lists)
- Test: `backend/internal/enrich/sources/hardware_test.go`

**Interfaces:**
- Produces:

```go
func LookupUSB(vendor, product uint16) (vendorName, productName string, ok bool) // from the embedded list, no network
func LookupPCI(vendor, device uint16) (vendorName, deviceName string, ok bool)
func SearchIFixit(ctx context.Context, client *http.Client, query string) ([]SearchHit, error)
func LookupFCC(ctx context.Context, client *http.Client, fccID string) (FCCRecord, bool, error)
func SearchLVFS(ctx context.Context, client *http.Client, query string) ([]FirmwareRecord, error)
```

`hardware_id` works offline and is always available to Identify and Drivers. The other three are sources an owner enables: `repair_guides` for Documents, `fcc_lookup` for Identify, `firmware_metadata` for Drivers.

- [ ] **Step 1: Confirm the sources.** Check the licenses of the USB and PCI ID lists allow shipping them in this repository, and record the license beside the files. Confirm the iFixit, FCC and LVFS interfaces from their documentation. The spec marks them "From memory", and the FCC may offer no machine interface: skip any that cannot be confirmed and say so in the pull request.
- [ ] **Step 2: Write the failing tests:** a known vendor and product ID resolves offline; an unknown one is `ok` false; each network source decodes its sample and sends only the query.
- [ ] **Step 3: Implement, run, commit**

```bash
git commit -am "feat: hardware ID, repair guide and firmware metadata sources"
```

### Task 63: Cable profile

**Files:**
- Create: `backend/internal/enrich/stages/cable.go`, `backend/internal/enrich/stages/instructions/cable.md`, `backend/internal/enrich/rules_cable.go`
- Modify: `backend/internal/enrich/writer.go`, `backend/internal/enrich/tools_inventory.go` (tools `cable_profile`, `cable_catalog`)
- Test: `backend/internal/enrich/stages/cable_test.go`, `backend/internal/enrich/rules_cable_test.go`

**Interfaces:**
- Consumes: `EntityRepository.CableProfile`, `CableCatalog`, `SaveCable(ctx, gid, id, CableSave, autoAsset)`, `GroupRepository.CableAccess`, `cables.Profile`.
- Produces: the `cable` definition. Owns `cable:kind`, `cable:lengthMm`, `cable:colors`, `cable:construction`, `cable:shielding`, `cable:jacket`, `cable:environmentRating` and `cable:endpoints`. Tools: `item_read`, `cable_profile`, `cable_catalog`, `page_read`. Limits: 16 turns.

**Rules.**
- Not applicable, with the reason, when cables are not enabled for the collection, or when the item has no cable profile and the identity category is not a cable.
- The writer loads the profile, applies the accepted changes to it and saves once with `SaveCable`, using the current revision as `ExpectedRevision` and the attempt ID as `RequestKey`. A revision conflict becomes a question.
- An empty profile field is filled. `cable:lengthMm` written from a manufacturer source sets `lengthEvidence` to the manufacturer value the catalog defines. A length is never inferred from photos or from a spool's remaining stock.
- `cable:endpoints` applies only when the profile has no endpoints. Connector keys must exist in `CableCatalog`. Otherwise it is a question.
- Creating a profile on an item that has none is a question, key `cable:create`, showing the proposed profile. A profile changes how the item behaves elsewhere in Homebox, so a person decides (author's call).
- A grouped quantity or mixed lot that cannot hold one valid profile ends `unresolved` with that blocker. Nothing is split.
- Never touched: test results, connections, configurations, paths, stock measurements and the `reserved` flag. They are not in `Owns`, and `TestCable_OwnsNoTestOrConnectionFields` pins it.
- Each change's note carries its scope: which endpoint or path the capability applies to, and whether it is a manufacturer claim, a printed marking or inferred.

- [ ] **Step 1: Write the failing tests**

```go
func TestCable_NotApplicableWhenCablesDisabled(t *testing.T)     {}
func TestCable_OwnsNoTestOrConnectionFields(t *testing.T)        {}
func TestCableRule_FillsEmptyProfileFields(t *testing.T)         {}
func TestCableRule_CreateProfileIsAQuestion(t *testing.T)        {}
func TestCableRule_UnknownConnectorRejected(t *testing.T)        {}
func TestCableRule_EndpointsOnlyWhenNoneExist(t *testing.T)      {}
func TestCableRule_RevisionConflictAsks(t *testing.T)            {}
func TestCableRule_ExistingTestsUntouched(t *testing.T)          { /* CableHistory identical before and after */ }
```

- [ ] **Step 2: Run, implement, commit**

```bash
git commit -am "feat: Cable profile stage"
```

### Task 64: Garage

**Files:**
- Create: `backend/internal/enrich/stages/garage.go`, `backend/internal/enrich/stages/instructions/garage.md`, `backend/internal/enrich/rules_garage.go`, `backend/internal/enrich/sources/nhtsa_recalls.go`
- Modify: `backend/internal/enrich/writer.go`, `backend/internal/enrich/tools_inventory.go` (tool `vehicle_read`), `backend/internal/enrich/tools_research.go` (tool `vehicle_recalls`)
- Test: `backend/internal/enrich/stages/garage_test.go`, `backend/internal/enrich/rules_garage_test.go`

**Interfaces:**
- Consumes: `GarageRepository.GetVehicle`, `PreviewVehicle`, `SaveVehicle`, `repo.VehicleDescription`, `sources.DecodeVIN`.
- Produces: the `garage` definition. Owns `vehicle:modelYear`, `vehicle:market`, `vehicle:generation`, `vehicle:trim`, `vehicle:powertrain`, `vehicle:drivetrain`, `vehicle:paintCode`, plus `attachment:maintenance_schedule` and `link:maintenance_schedule`. Tools: `item_read`, `vehicle_read`, `vehicle_recalls`, `web_search`, `page_read`, `download`. Limits: 20 turns.
- Produces: `func Recalls(ctx context.Context, client *http.Client, make, model, year string) ([]Recall, error)`.

**Rules.**
- Not applicable, with the reason, when Garage is not enabled for the collection or the item has no vehicle profile. The stage never creates one.
- The VIN reaches the stage only when the `nhtsa` source is enabled and the stage's profile is granted the `serials` class. It is decoded by code before the model starts and the decoded fields are handed in. The model never needs the VIN in a query, and the guard blocks it in any other outbound text.
- `vehicle_recalls` sends make, model and year, never the VIN. Recalls are reported in `notes["recalls"]` and shown in the outcome. They are not written as issues.
- The writer loads the vehicle, fills empty description fields, checks the result with `PreviewVehicle`, and saves once with `SaveVehicle` using the current revision. A warning from the preview, or a revision conflict, turns the change into a question.
- A manufacturer service schedule is archived as a document in `maintenance_schedule`. Enrichment does not create schedule plans or rules: they start reminders, so a person sets them up from the document (author's call, narrower than the spec's "manufacturer schedules").
- Never touched: service history, visits, usage readings, issues, components, expenses, the VIN and the frame number.

- [ ] **Step 1: Confirm the recalls API** on NHTSA's site. The author recalls `GET https://api.nhtsa.gov/recalls/recallsByVehicle?make=<make>&model=<model>&modelYear=<year>` and has not checked it. Save a sample.
- [ ] **Step 2: Write the failing tests**

```go
func TestGarage_NotApplicableWithoutVehicleProfile(t *testing.T)   {}
func TestGarage_VINOnlyWithSourceAndGrant(t *testing.T)            { /* either missing → inputs hold no VIN and no decode request is made */ }
func TestGarage_RecallsRequestHasNoVIN(t *testing.T)               {}
func TestGarageRule_FillsEmptyDescriptionFields(t *testing.T)      {}
func TestGarageRule_PreviewWarningAsks(t *testing.T)               {}
func TestGarage_OwnsNoHistoryReadingOrIdentifierFields(t *testing.T) {}
func TestGarage_NeverCreatesSchedulePlans(t *testing.T)            { /* plan count unchanged after a run that archives a schedule */ }
```

- [ ] **Step 3: Run, implement, commit**

```bash
git commit -am "feat: Garage stage"
```

### Task 65: Final gate

**Files:**
- Modify: `backend/internal/enrich/acceptance_test.go`, `docs/src/content/docs/en/user-guide/enrichment.mdx`, `docs/src/content/docs/en/user-guide/inbox.mdx`, `backend/internal/mcp/skills/inventory-enrichment/SKILL.md`

- [ ] **Step 1: Run all sixteen acceptance scenarios together** with every stage registered.

Run: `cd backend && go test ./internal/enrich/... ./internal/core/receipts/... ./internal/core/inbox/... -run 'TestAcceptance|TestInbox_AllFiveSourcesInOneList|TestGarageCapture_ReadsEML' -race -count=1`
Expected: PASS. The table at the end of this plan maps each scenario to its test.

- [ ] **Step 2: Check the release measures in spec section 1 on the owner's instance.** Run a real batch of at least 50 items. Confirm the batch page's counts equal the selection, every stage line has a state and a reason, a search-exhausted stage is skipped on a second batch, and the batch stops at a deliberately low ceiling and names it. Record the numbers in the pull request.
- [ ] **Step 3: Audit for silent overwrites.** `TestAcceptance_NoSilentOverwrite` scans the history of every fixture item across the whole suite: no `field` row with actor kind `enrichment` has a non-empty old value unless an answered question exists for that item and field, or the old value was itself written by enrichment.
- [ ] **Step 4: Run** `task pr`.
- [ ] **Step 5: Finish the documentation and the bundled skill:** the Cable and Garage stages, the five Inbox sources, every source with what it receives, and a troubleshooting section keyed by state and reason.
- [ ] **Step 6: Open the pull request** with screenshots of the full Inbox and of a cable and a vehicle item panel.

---

## Acceptance scenario map

| Spec section 12 scenario | Test | Milestone |
| --- | --- | --- |
| 1 Coverage | `TestAcceptance_Coverage` | 1b |
| 2 Restart | `TestAcceptance_Restart` | 1b |
| 3 No overwrite | `TestAcceptance_NoOverwrite` | 1b |
| 4 Family only | `TestAcceptance_FamilyOnly`, `TestAcceptance_FamilyOnlyDrivers`, `TestAcceptance_FamilyOnlyValue` | 1b, 2, 4 |
| 5 Injected page | `TestAcceptance_InjectedPage`, `TestAcceptance_InjectedManual` | 1b, 2 |
| 6 Edited mid-run | `TestAcceptance_EditedMidRun` | 1b |
| 7 Dead end remembered | `TestAcceptance_DeadEndRemembered` | 4 |
| 8 Budget | `TestAcceptance_Budget` | 1b |
| 9 Dry run | `TestAcceptance_DryRun` | 1b |
| 10 Undo | `TestAcceptance_Undo`, `TestAcceptance_UndoRemovesFiles` | 1b, 2 |
| 11 History | `TestAcceptance_History` | 1b |
| 12 AI Researched move | `TestAcceptance_AIResearchedMove` | 1b |
| 13 Escalation | `TestAcceptance_Escalation` | 1b |
| 14 Both formats | `TestAcceptance_BothFormats` | 1b |
| 15 Silent batch | `TestAcceptance_SilentBatch` | 1b |
| 16 Shared parsing | `TestAcceptance_SharedParsing`, `TestGarageCapture_ReadsEML` | 3 |

## Calls the author made

These are not in the spec. Each is small enough to reverse in review.

1. Collection backups carry item history and the receipt directory. Batches, runs, transcripts, questions, memory, caches and enrichment settings stay on the instance.
2. Run rows outlive a deleted item so batch counts hold. Their attempts, transcripts and questions are deleted with the item.
3. Stage tools are a small read-only set inside `enrich`. They do not reuse the MCP tool definitions.
4. The escalation profile is the first alternative on the stage's assignment.
5. (Withdrawn by amendment A18: every ceiling pauses the batch.)
6. Documents is blocked at family level, like Drivers without shared drivers.
7. The driver manifest is written by code under its own owned key, because Documents also owns Technical reference.
8. A receipt original reaches an item as an attachment made from the same bytes. Storage is content-addressed, so items share one copy, and the directory keeps its own.
9. The purchase price is computed by code from the claimed line, for the whole record.
10. Members upload and read receipts. Owners delete them.
11. Creating a cable profile is a question. Garage archives manufacturer schedules as documents and does not create schedule plans.
12. Icecat ships with Files. The media, hardware and firmware sources ship in milestone 5.
13. A stage that a model judged Not applicable is skipped on later runs while its inputs are unchanged, like Verified and Search exhausted.
14. Models are compared by a forced dry run of one stage on another profile, over items that are already right. The batch reports how many proposals agree with the current values.
15. An estimate equal to the purchase price becomes a question. Value is not shown the purchase price.
16. Per-collection ceilings ship with the Runner settings in milestone 1b, not in 1a.
17. Limits chosen without measurement: 5,000 items a batch, 24 turns and 10 minutes a stage, 25 MiB a receipt, 180 days for cache entries, the receipt search weights. The two money ceilings are replaced by measured values in Task 35.

Milestone 2 (revision 14): the spec says downloads come from the manufacturer's domain Identify recorded plus approved archives. Identify's domain comes from a model that reads untrusted pages, so downloads are limited to sites the owner lists as trusted, plus the approved archives. A file anywhere else becomes a labeled link that names the site.

Milestone 2 (revision 15): the spec lists duplicate checks by hash, by title and version, and by file name and size. Only the hash is used, because a matching title or name does not show the bytes are the same and would report a file as archived that is not. The product cache stores, with a file, the path of the address it came from on a trusted site; a model chose that address, so a second item of the same product in the same collection can show it. It is never sent to a model. A hardware revision cannot be checked by code; Drivers relies on the model reporting that a revision is needed.

The collection's search index (Meilisearch, when an administrator configures it) keeps indexing an item's seller, as it already indexes names, notes and serial numbers typed by people. A merchant name written from a receipt is treated the same. The rule against sending private data to external search services is about web search; the index is part of the instance's own storage.
