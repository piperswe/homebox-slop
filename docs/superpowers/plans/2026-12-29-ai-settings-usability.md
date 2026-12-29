# AI settings: make the owner page understandable

A hands-on tour of **Collection → Tools → Manage AI** (`frontend/pages/collection/index/ai.vue`, read on `9d17fd619`) found that every flow works but that feedback, wording and a few guards make the page hard to use. This plan fixes all 22 findings. Nothing in the security model changes: the destination binding of a saved connection stays exactly as it is (item 9 explains it and adds a copy action instead of relaxing it).

## Findings and fixes

### 1. Error messages say what is wrong and where

Today every rejection is one of two sentinels (`invalid AI settings`, `AI operation is unavailable for these settings`), sometimes with an index path.

Backend (`backend/internal/ai`):

- New `problem.go`: `type Problem struct{ Code, Path string; Params map[string]string; base error }` with `Error()` (a full English sentence), `Unwrap()` returning the existing sentinel, and a constructor `invalid(base, code, path, params...)`. Because it unwraps to `ErrInvalid` / `ErrPolicy` / `ErrConflict` / `ErrMissing`, every `errors.Is`, `failureCode`, audit code and HTTP status stays as it is.
- Return a `Problem` from each validation site a user can reach from the page:
  - `validateConnection` / `validateConnections` / `Options.target`: `connection.name`, `connection.timeout|attempts|concurrency` (with `min`, `max`), `connection.models` (allow/deny entry), `connection.endpoint.{scheme,trailing_slash,query,host,local_address,public_address}`, `connection.account`, `connection.local_unavailable`, `connection.price`, `connection.destination_locked`, `connection.key_changed`, `limits.negative`, `limits.warning_above_cap` (new check, only when the cap is non-zero).
  - `checkDependencies`: `connection.in_use` (today a misleading 409 "someone changed these settings").
  - `validateProfiles` / `validateOptions` / `copyOptions` / `generationOptions`: `profile.name`, `profile.connection`, `profile.model` (empty) and `profile.model_not_allowed`, `profile.operation`, `profile.daily` (with `max`), `profile.<option>` with range for each numeric option, `profile.unknown_option`.
  - `validateAssignment`: `assignment.profile` (none chosen), `assignment.duplicate_model`, `assignment.alternatives`, `assignment.operation`, `assignment.data`.
  - `SetOverride`: `override.reason`, `override.value` (with `expects`: `number`, `date`, `capability`).
  - `SetCredential`: `credential.format`.
  - `UsageRange` / `Usage` / controller: `usage.date`, `usage.range` (from after to), `usage.span` (90 days), `usage.member`.
  - Paths are `connections[i].field`, `profiles[i].field`, `assignments.<feature>.field`.
- `mid.ErrorResponse` gains optional `code`, `field`, `params`. The interface `interface{ ProblemCode() string; ProblemPath() string; ProblemParams() map[string]string }` is defined in `validate`, so `mid` does not import `ai`. No existing response changes.
- Transport, end to end: `aiError` today replaces conflict, policy and missing errors with the bare sentinel, and `validate.RequestError` has no `Unwrap()`. `aiError` first does `errors.As(err, *ai.Problem)` and, when it matches, returns `validate.NewRequestError(problem, status)` with the status chosen from `errors.Is` as today; everything else keeps the current sentinel replacement. The middleware reads the interface from `requestError.Err` directly (no `Unwrap()` is added to `RequestError`, so no other handler changes behaviour). HTTP-level tests in `backend/app/api/ai_test.go` cover a structured 403, 404, 409 and 422 and an unstructured one of each.
- Redaction contract. A `Problem` carries only: a code from a fixed list in `problem.go`; a path built from generated indices, fixed field names and a feature name that has been checked against `Requirements()` (an unknown assignment key yields `assignment.unknown_feature` with no path); and params from a fixed list of names (`min`, `max`, `expects`, `days`) whose values are numbers or fixed words produced by the server. `Error()` is a fixed sentence per code. Submitted values, URLs, model IDs, parser errors and provider errors are never interpolated. A test feeds credential-bearing input (key-like strings in the name, endpoint userinfo and query, model ID, assignment key, override value) through every validation site and asserts the marker appears in none of `error`, `code`, `field`, `params`, nor in the captured log output.

Frontend:

- `frontend/lib/ai-settings.ts` (pure, unit tested): `describeProblem(body, draft, setup, t)` returns `{ message, section, anchor }`. It looks up `ai.problems.<code>` with the params (`ai.errors` is already a string used by the usage table), resolves the path to the connection/profile/feature **name**, and falls back to the server's sentence, then to a per-status generic line. `perform` handles a response with a `code` before its generic 409 branch, so `connection.in_use` and `connection.destination_locked` are shown as themselves; only a 409 without a code means "someone else changed these settings".
- The page switches to the right tab, scrolls to the card, marks the input `aria-invalid` and shows the message next to it as well as in the status bar. Number inputs already carry `min`/`max`; add `required` and length limits so the browser hints agree with the server.

### 2. Save, review and status are always in view

A sticky action bar (`components/AI/ActionBar.vue`) at the bottom of the viewport holds the status line (`role="status"`, errors `role="alert"`), **Save draft**, **Review changes** and **Roll back**. It sits above the phone tab bar and respects the safe-area inset. The header card keeps the summary figures and **Reload**.

### 3. "Saved" never contradicts "Unsaved changes"

One computed state drives the bar: `unsaved` → `saving` → `saved, not published` → `waiting for the search index` → `published`. It is derived only from reloaded server state (`state.version`, `state.activeRevision`, `state.pendingRevision`, `Administration.unpublished` from item 8), never from a mutation's response: applying may stage a revision that a later job activates, and activation advances the draft version again. The transient notice is cleared by the existing deep watcher on `draft`.

### 4. Leaving with unsaved edits asks first

`onBeforeRouteLeave` with `useConfirm` (tone destructive, "Discard changes") and a `beforeunload` listener, as in `label-templates/[id]/edit.vue`. **Reload** asks the same question when the draft is dirty. Switching collection cannot be vetoed (the tenant watcher runs after the fact); out of scope, noted in the PR.

### 5. "Disable immediately" confirms and leaves a visible state

`useConfirm` (destructive) names the connection and says the stored key and rollback keys are deleted and affected builds cancelled. A connection in `state.disabled` shows a "Disabled" badge and a line on how to use it again (tick Enabled, store a new key, publish). **Refresh models** is disabled for it with that reason. The guidance covers keyless connections too (tick Enabled, test the profiles again, review and publish, which asks for the data flows again).

Every confirmation on this page (`useConfirm` queues dialogs and is asynchronous) captures what it is about before opening — collection client, draft version, connection or feature, selected profile IDs, destinations — and after the answer does nothing if any of those changed.

### 6. The override form belongs to one profile

New `components/AI/ProfileOverrides.vue` with its own `field`, `value`, `reason`, cleared after success. The value control follows the field: capability fields get a select (Supported / Not supported / Unknown), numeric fields a number input, `effectiveDate` a date input. Field names get labels. A line says an override records what you know about the model and cannot stand in for a passed test. Reset is audited as `override_reset` so history can tell it from a set.

### 7. Review explains what blocks publishing

`lib/ai-settings.ts: describeBlocker(code, draft, t)` turns `tags/<profile id>/probe`, `<feature>/driver`, `pending_build`, `regions/crops`, `index/unavailable`, `index/headroom` into sentences with the feature and profile **names** and a button to the tab that fixes it. `impact()` also separates two causes that are both `access` today, without removing or reordering any existing check: after `ready()` returns `ErrPolicy`, the blocker suffix is refined to `key` when the target is secret-backed and the existing `secret()` lookup returns `ErrPolicy` (database errors from that lookup are returned unchanged, as today), and to `data` when `validData` is what fails; otherwise it stays `access`.

Two failures abort the preview today instead of becoming blockers: a profile on a disabled connection and an invalid native model, both raised in `Probe`/`impact()` before `ready()`. They become `Problem`s (`profile.connection_disabled`, `profile.model_unsupported`, with the profile path) so the page names the profile and what to do. `Compare`'s preflight keeps such a profile-specific problem instead of flattening it, with its HTTP status and the duplicate-ID rejection unchanged.

### 8. Review shows what changed

`Impact` gains `Changes []Change` (`Section` connection|profile|assignment|limits, `Kind` added|removed|changed, `ID`, `Name`, `Fields []string`) and `From` (the active revision, 0 if none) and `To` (`st.Version+1`, matching what `Apply` recomputes against the pre-edit version), computed by `changes(active, target)` in a new `changes.go`.

- Determinism: sections in fixed order, entries sorted by name then ID, `Fields` sorted; pointer values compared by what they point to; generated data (approvals, destinations, spaces, revision and reactivation metadata) is excluded. Key replacement appears as the field `credential`, never a value. Tests: planning twice gives the same digest, duplicate names, overrides, key rotation, rollback.
- **Review changes is never disabled because the list is empty.** An empty list does not mean there is nothing to publish: re-enabling a disabled keyless connection, a first publication that only stops deployment defaults, and a rebuild made necessary by a changed deployment configuration (`indexChange`) are all real publications with no field change. The button keeps today's conditions only (a saved draft with version > 0, no unsaved edits). The panel says "No settings have changed since revision N" when the list is empty and lists reactivations (derived from the reviewed flows, draft profiles and `state.disabled`), rebuilds, purges and "deployment defaults stop applying" from the existing `Impact` fields as their own lines. No predicate for "worth publishing" is added. `Administration` gains `Unpublished int` (the length of the same list for the saved draft), used only for the wording of the status line, never to gate an action.
- The panel says that publishing **may** refresh an out-of-date model list of an enabled connection, which can be a charged request (the tour was surprised by this).
- `Impact.Rollback` stays the boolean it is. A new numeric `RollbackRevision` (from `st.PreviousRevision`, set before the digest is computed) tells the panel which revision is being restored.

### 9. The address lock is announced, explained and has a way out

Today `validateConnections` rejects any change of provider, endpoint, account, source or local flag once a draft is saved, and the page shows the fields as "· Fixed" with no warning beforehand. That binding protects stored keys, test evidence and model lists from being reused for a new address, and it stays **unchanged** (the review of this plan found that relaxing it needs ID-reuse checks inside the save transaction and browser-state invalidation; that is a separate change).

- Before the first save, a line under the address and sign-in fields says they cannot be changed once the connection is saved.
- After it, the fixed fields carry a sentence saying why, and **Copy to a new connection** adds an unsaved connection (new ID, name "… copy", same provider, limits, prices and model filters, no key) whose address and sign-in fields are editable. The copy shares no state with the original: catalog, key input and evidence are keyed by the new ID.
- **Remove** on a connection no profile uses, so the mistyped one can be dropped; when a profile uses it the button is disabled with that reason (`connection.in_use` if the server disagrees).
- A rejected change reports `connection.destination_locked` on the field, not a generic conflict.

### 10. Entry point

On Tools, **AI settings** gets its own card ("AI", owners only) above the search index card, which keeps its heading and its one action.

### 11. Plain words instead of internal names

`en.json` gains label maps, each with the raw name kept in small print where an owner may need it to match provider documentation:

- `ai.operations.*` (`embeddings` → "Text embeddings — search", `decisions` → "Tag decisions — tag suggestions", `chat/completions`, `responses` → "… — invoice and odometer reading", `rerank`, `image`, `regions`).
- `ai.signals.*` (`vision` → "reads photos", `extraction`, `binary`, `query`, `document`, `scores`, `image`, `cross-modal`, `joint`, `regions`).
- `ai.status.*` for probe, catalog and job states (`supported` → "Passed", `unsupported` → "Failed: the answer was not in the expected form", `unknown` → "Not tested", `authentication`, `access`, `quota`, `timeout`, `protocol`, `unavailable`, `complete`, …).
- `ai.reasons.*` for `unverified_transport`, `specialized_credentials`.
- Provider support shows the usable providers with what each can do, and one line listing the unsupported ones by reason.
- Assignment cards replace "decisions · binary" with "Needs a profile that uses …".

### 12. Test results

A small table per run: profile, result (status label and reason), what was checked, time, requests, tokens, estimated cost. Dimensions only when non-zero. Per-profile history rows use the same labels; an untested feature reads "Not tested yet".

### 13. Model profiles tab order

Profiles first, with **Add profile** as the primary action at the top; the test panel after them. A new card is titled "New profile". The test panel's feature picker lists unavailable features as disabled, defaults to the first feature that has a candidate profile, and says which operation a profile needs when none qualifies. With unsaved changes it says to save first.

### 14. Profile fields

Reasoning shows "Provider default" when unset. Hints under Daily request limit (0 = no limit of its own), Model revision (your own note of which version this is; changing it requires a new test and can require rebuilding the search index), Output format, Temperature.

### 15. Assignments

- The profile list says why it is empty (no tested profile; untick/tick hint) and labels untested and failed profiles in words; a failed default shows a warning under the control.
- Required data depends on the chosen model and its options (`validData`: `query` plus at least one document field for search and rerank; `query`/`name` for photos only with cross-modal or joint models; `name` for Workers AI regions; regions also need photo crops), and the page edits unsaved selections, so the server's saved state cannot drive ticking. No auto-ticking and no new API: each assignment card shows a fixed sentence per feature describing the rule in words (written from `validData`, with a Go test asserting each documented rule against `validData`), and a missing field is reported at review by the `…/data` blocker of item 7, which links to that assignment. The existing rules that tag photos need a vision model and that regions need photo crops are unchanged and each gets its disabled-reason or blocker sentence.
- Each disabled field says why (choose a profile first; the provider does not accept it; turn on "Allow photo input").
- "Paths" is labelled per feature ("Location path" where the feature sends locations, "Tag path" where it sends tags), following `search/generation.go`.

### 16. Keys

The card states "A key is stored" or "No key stored yet". The Credential source row no longer repeats "API key". Storing reports "Key stored".

### 17. Model list

States in sentences: not loaded yet, loading, "N models · updated … · up to date / out of date", failure with the status label and next attempt. Plurals through vue-i18n. The queued notice becomes "Model list updated" only when the refresh is no longer running and the catalog's status is successful with a last-success time not older than the one seen before the request (server values only, no browser clock, and not a strict comparison because timestamps have one-second precision; this also covers finishing before the first poll); otherwise the failure label is shown. **Show saved models** toggles.

### 18. Overview

Badges read On / Off / Deployment default, taken from the **published** settings. A published feature whose connection ID is in `state.disabled` (which fences the live connection, not the draft) reads "Stopped — connection disabled" (for invoice and odometer reading, where published alternatives keep working, it says the default profile's connection is disabled instead). Nothing is inferred from draft test evidence, which describes the draft and not what is published. Published features show profile, model and address. History: member names (from `/groups/members`, falling back to "Former member"), action labels, changes in words, rejected attempts worded as such, and an empty state. The limits sentence is rewritten. "Active revision" becomes "Published", "Draft version" becomes "Draft", each with a one-line state.

### 19. Usage and costs

Amounts are entered in **dollars** (converted to micro-USD in `lib/ai-settings.ts`, exact for six decimals) with units in every label. The table names the profile or connection, labels features (`catalog` → "Model list refresh"), and renames Reserved → "Requests reserved" and keeps attempted requests as their own column (the server counts them separately), Total ms → Total time, Unknown cost → Requests without a price. Price inputs keep blank distinct from 0 (blank = no price known) and editing the per-request price leaves token rates untouched. The filter starts with the current month in both date fields, offers members by name, clears the rows when it fails and shows the specific problem.

### 20. Publishing

Distinct notices: "Draft saved", "Key stored", "Published as revision N", "Rolled back to the settings of revision M (now revision N)", "Connection disabled". The rollback panel is titled with the revision it restores and its button says **Roll back**. A short line explains that each save, key and override advances the draft number.

### 21. Search index tab

When both buttons are disabled the tab says why: unsaved changes, no published search feature, or (as the fallback, since `CanRebuild` folds several causes together) that rebuilding is currently unavailable, without guessing the cause. The member-facing progress page `reports/search-index.vue` is not touched.

### 22. Test consent

The standing checkbox goes. **Run test** opens a confirmation listing each destination that will receive the synthetic example and the charge warning; confirming sends `consent: true` for exactly the feature and profile IDs shown (captured before the dialog; a changed selection or draft version cancels the run). Comparison stays limited to five profiles. Consent is still explicit for every run.

## Structure

`ai.vue` is 1,150 lines. It keeps loading, the draft and the tabs; the panels move to `components/AI/` (`ActionBar`, `ReviewPanel`, `ConnectionCard`, `ProfileCard` with `ProfileOverrides`, `TestPanel`, `AssignmentCard`, `UsagePanel`, `HistoryList`). Pure logic moves to `lib/ai-settings.ts`.

## Compatibility

- API: only additions (`code`, `field`, `params` on errors; `changes`, `from`, `to` on `Impact`). `rollbackRevision` on `Impact`; `unpublished` on `Administration`. Blocker strings gain `key` and `data`. Swagger and TypeScript types are regenerated.
- Behaviour: `limits.warning_above_cap` rejects a draft that was accepted before (an existing saved draft with that shape keeps loading; it is rejected on the next save with a clear message).
- Translations: `ai.*` exists only in `en.json`; other locales keep falling back.

## Verification

- Go: tests for each `Problem` code and path, the redaction test, HTTP-level and middleware tests for the structured response, `changes()` and digest stability, review staying available for reactivation, first publication and a deployment-configuration rebuild with an unchanged draft, `RollbackRevision`, the unchanged destination lock reporting `connection.destination_locked` (through the real `Options.target`, since test targets bypass submitted destinations), `override_reset`, usage range, the documented data rules against `validData`, the new blocker codes and the two preview errors; existing suites unchanged, on SQLite and on the PostgreSQL fixture where the package already runs both. `task go:lint`, `go test ./internal/ai/... ./internal/web/... ./app/api/...`.
- Frontend: vitest for `lib/ai-settings.ts`, run explicitly (`pnpm exec vitest run lib/ai-settings.test.ts`; `task ui:check` only formats and typechecks); `task ui:fix`, `task ui:check`.
- E2E: `ai-settings.browser.spec.ts` updated — the assertions on "Fixed" endpoints and accounts, integer micro-USD prices, "Saved" and "Paths" are rewritten for the new behaviour, not just relabelled — and extended: a named error on the right field, the leave guard, the disable confirmation, two profiles keeping separate override forms, the change list in review, the consent dialog.
- Screenshots at 1440 and 390 px, light and Night, before and after, in `docs/superpowers/evidence/ai-settings-usability/`.
- Before the PR: a fresh sub-agent repeats the original tour on a running instance and reports whether each of the 22 findings is resolved.
- Docs: `docs/src/content/docs/en/quick-start/configure/ai.mdx` updated for renamed controls, dollar amounts and the copy action.
