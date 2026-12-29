# Adaptive item delivery log

## M0 · Baseline and contracts

Claude Fable 5.2 approved implementation plan SHA-256 `04ad920ede1169f7d592219e6e52931de583c3439cb14b186efccc2d1f21d602` against PRD revision 2. Commit the PRD, review record and plan together. GPT authors the implementation and Claude Opus 5.6 reviews it.

- Keep all private summaries, activity and work projections below the network-only detail-context endpoint. Purge previously cached entries on activation. Test every path in offline.browser.spec.ts including nested paths. When offline, keep the ordinary read-only inventory view from the existing cache. Do not persist detail-context, rely on stale presentation permissions, or enqueue edits.
- Apply both startup flags in config and the authenticated group GET/PUT response. Omit these flags from archives and group mutations. Legacy mode uses existing saves, never detail-edit. Reject the new command when legacy is forced. Remove upload-triggered form autosave only for adaptive drafts. Limit passive serial redaction to adaptive reads. Explicit reveal, printing and editing retain authorized access. Use a purpose-specific key derived from the API key pepper for draft tokens. Rotation leads to a reviewable conflict.
- Run the story manifest check in the Playwright workflow before launching shards. Keep test-only helpers under frontend/test. Test the server mode independently in each shard and use distinct report filenames.
- Starting point b0b0e09fe. Existing detail-tabs, garage and garage-settings suites passed 96/96. Remaining ten garage suites passed 233/234 without retries. WebKit timed out waiting for Record disposition with the costs panel collapsed. Three isolated repetitions passed. Preserve this as a baseline flake pending further investigation. Frontend typecheck and 83 Garage/cable unit cases passed. SQLite and PostgreSQL 17.12 passed TestVehicleLifecycleDatabaseParity, TestCableFoundation, TestDisabledCableLifecycle and TestCableConcurrentInventory.
- Next evidence required includes matched timings and screenshots, scoped projection and permission tests, both mode runs and coverage manifest. No baseline test proves new behavior.

### Context and rollout evidence

- The four configuration cases and 28 Garage unit tests passed. Production mode, cache-upgrade and offline checks passed on Chromium, Firefox and WebKit in legacy, adaptive and forced rollback configurations (27 checks). Rerun against the live projection after generation.
- TestItemDetailContext and TestCableDetailAccess passed on SQLite and PostgreSQL 17.12 with the four baseline database suites. The tests exercise actual membership, denied scope, historical reads, redacted JSON, foreign item access and candidate exclusion. Remaining work includes conflicting profiles, concurrency, bounded summaries and the atomic editor.

## M1 · Navigation and identity

Use frontend/lib/item-detail.ts, use-item-detail.ts, use-detail-tabs.ts, the item and Garage detail routes and the existing Garage and inventory panels. Start from the M0 context response. Run item-detail.test.ts and both production modes of detail-tabs, garage, garage-settings and offline. Verify A01, A02 and A14 including repeated query keys, membership changes, cancellation, history traversal and scoped record selection. Keep legacy paths available. Measure request counts and capture mobile and desktop screenshots before closing the milestone.

### M1 shell increment

- Live context and settings passed 57 cases per mode across Chromium, Firefox and WebKit. After extraction, 57 legacy detail/Garage cases passed, plus 21 resolver cases and 12 adaptive browser cases. The first retry run exposed normalization of literal spaces in QR context. Retained the raw query on equivalent detail navigation and verified both QR redirects and scoped retry. Database checks now include a primary distance reading on both engines and a bounded tie/overdue unit test.
- These checks cover specific routes, setup cancellation, deferred panels, reveal and failure behavior. Further work remains on list restoration, full A01/A02/A14 fixtures, adaptive parity for legacy tests, deferred profile editing and the remaining tab workflows. The initial setup form still uses the profile API until M2.

## M2 · Atomic edits

Use repo_item_detail.go, paired migrations, transaction-aware Garage and Cable helpers, services, v1 handlers and the item edit page. Exercise receipt expiry, permissions, lost responses, attachment-only changes, profile revisions, partial updates, rollback, restore and wipe with SQLite and PostgreSQL. Run adaptive editing, setup and disposition browser cases. Keep direct legacy commands intact and ensure rollback can disable the new write endpoint.

### M2 editor increment

- Added the scoped GET and PUT detail-edit command, paired receipt migrations and the shared item and vehicle form. Successful setup redirects to Overview. Opening Edit from Usage restores that tab. The request excludes attachment rows, preserves hidden serial, VIN and frame values, and retains the confirmed payload in memory for uncertain retries.
- TestAtomicDetailEdit, TestAtomicCableDetailEdit, TestAtomicDetailFaults and TestAtomicDetailConcurrentEditors passed on SQLite and PostgreSQL 17.12. The tests include post-write ORM errors through receipt insertion, pending recovery, downgrade and re-upgrade, competing renames, scoped cable permission checks and timestamp-only changes. All 18 adaptive browser cases passed across Chromium, Firefox and WebKit, including the lost-response retry with byte-identical requests.
- Remaining checks include real upload and concurrent field edits, rollback of tag and custom field changes, restore and wipe, revocation during save, lifecycle review and full A09/A10/A12 fixtures. Cable form integration follows in M8.

## M3 · Equipment and Usage

Use VehiclePanels, MeterPanel, EnergyPanel, WheelsPanel and PartsPanel. Reconcile linked observations by ID. Check same-day order, page boundaries, streams, gaps and correction refresh. Verify transfers and host history with A04 and A07.

### M2 review fixes and M3–M4 integration

- Opus identified disconnect, uncertain response, validation and non-text edit problems. Added scope-bound editor retention, retry with the accepted payload, a saved-version check, explicit quantity validation and normalized discard checks. The handler test passed. All three browsers passed 18 focused cases including reconnection and non-text controls. The next nine checks included real negative quantity correction and an injected 503, reconnect and the full appointment workflow.
- Six database parity suites for parts, wheels, meter precision, usage, overrides and energy passed on both engines. The joined log uses linked IDs for the selected meter and loaded energy pages. The combined log and prior energy controls passed 30 adaptive browser cases. The shared meter loader lives only for the current detail scope.
- The Service workspace defaults to both completed and scheduled entries, shares exact links and retries transient appointment lookup failures. The expanded Chromium run passed 51/54 cases, with the three failures fixed and retested across the three engines. The review run had 82 Vitest cases, clean Go lint and frontend typecheck. Remaining verification includes cross-page ordering, full A03–A07 fixtures, and all three engines for the full suite.

## M5–M7 · Files, More and Ownership

Move indexed evidence to Files, retain one review queue and distinguish empty Contents from failures. Verify paginated activity, evidence protections and private exports. Recheck disabled history, scopes, capture limits, duplicate review and transient credentials.

### M0–M4 follow-up checks

- Kept a resolved presentation mounted through reconnects, separated the initial detail read from queued writes, and retained the editor's queue barrier. Adaptive reads prime a redacted inventory snapshot only under the current owner and tenant. A background refresh failure preserves the active draft.
- Usage merges complete days across the two cursors. Only a scope change cancels shared meter requests. Completion and enrichment wait for the editor. A failed service preparation keeps the record link and offers Retry.
- Three-engine runs of tabs, mobile bulk actions, offline and energy plus adaptive cases passed 77 adaptive and 44 legacy checks, with Firefox mobile emulation skipped in each. The additional wheel journey covering a failed refresh and editor preparation retry passed on all three engines. 155 focused unit checks passed. Rerun the full matrix after remaining integration.

### M5 integration and second review follow-up

- More has addressable sections with retained imports and connections, child retry and a paged activity feed. Tied dates and cross-collection denial passed on SQLite and PostgreSQL. History uses recording time when the underlying date is imprecise.
- Indexed documents are in Files. Where used queries resolve each original under collection scope and paginate by relationship source and ID. Cable authorization and revocation, page boundaries and mismatched owner tests passed on both engines.
- Rechecked the Opus findings on returning to queued work, Garage redirect retries, navigation to cached child items, meter changes on ordinary items and schedule invalidation. Three-engine runs covered reconnect and navigation, imported readings, warranty edits and indexing on both widths, corrected meters, Garage enrollment, schedule retry and More paging. The full matrix, lifecycle rehearsals and reference protection checks remain.

### Ownership and import increment
- Files links to shared import review. Scoped invoice comparison, explicit rejection and transactionally linking another original without a new payment or overwriting provenance. SQLite and PostgreSQL TestGarageCaptureDatabaseParity passed. Capture and Ownership Playwright on all three browsers passed 30/30 (synthetic provider response in browser, real confirmation service in Go). Regeneration, Go lint, UI fix, typecheck and production build passed.
- Review of d80e003d5 accepted prior fixes, requested six further fixes (private access, paging, removed energy, activity freshness, nonvehicle links and nested Maintenance). Follow up before integration. Broader M6 lifecycle and M7 adapter checks still due.

### Review corrections after 8a287a7c2
- Private activity/references guards, normalized SQLite order and cursor, skip removed fuel and absorbed readings, reload on return, nested Maintenance exclusivity and ordinary service evidence aliases. Cable kind is scoped with the revision for the next tab integration.
- Match revalidation for visits and appointment completion, explicit dismissed revisions across all pages, reject reuse as new work by attachment even with blank number, transaction currency, stale review refresh, lost acknowledgement retry.
- TestGaragePrivateAccessMatchesRESTAndMCP passed. Both databases passed TestGarageCaptureDatabaseParity, TestItemDetailContext, TestCableDetailAccess and TestEnergyPersistenceDatabaseParity (last three with TZ=America/Chicago). Three engines passed nested Maintenance, live activity return and corrected invoice A08 fixture (9 checks). Go lint, UI fix, regeneration and production build passed.

### Cable increment and reviewed transaction follow-up
- M8–M10 scope now drives cable Overview, Specifications, Testing, Compatibility, Stock, Issues, Files and inventory tabs. Atomic Edit with template setup and topology confirmation. Filtered finder requires the actual unit before the collection bound. Batch results, stock and device ports reuse existing commands.
- M7 recheck found missing checks for paid historical decisions and identical bytes. All invoice work is now checked, reviewed number is supplied for history, and a visit can retain multiple originals via migration 34. Duplicate source keys stay unique. Application rollback retains migrations. A database downgrade fails safely when multiple originals would be lost.
- Both databases passed capture multi-original export/restore, identical bytes and ownership totals, migration round trip for compatible rows, Cable suites, Garage parity, multi-year fixture generation/operator restore and smoke performance. 50 focused Vitest, 30 Cable browser checks passed. Chromium sweep passed 128/130 then former and gift label fixes passed in capture/ownership 45/45 across engines. New A03, A13 and A12 upload journeys passed Chromium. A04 and A05 examples passed Go. Regeneration, lints, typecheck and production build run. Full integration, rollback and remaining review pending.

### M7–M10 review follow-up and M11 integration

- The second Opus pass accepted the earlier scan fixes and identified four more blockers. CheckNewInvoice now checks manually linked historical events and shared invoices as well as visits. TestGarageCaptureDatabaseParity exercises manually indexed paid evidence and the incompatible down migration on SQLite and PostgreSQL. Both passed.
- Approved readers get device ports and Finder without port commands. Keep same-scope cable drafts mounted through failed refreshes. Refresh stock on revision changes, invalidate old cut previews and require users to review the replacement balance. Cable Overview requests assessed facts, installed snapshots and last balance instead of downloading inactive timelines. TestCableConnections now exercises the constrained finder with 502 profiles, a reserved lead and a foreign ID on both engines.
- Repaired a refresh race where a new upload replaced the item object and caused a different inventory field to remain stale. Adaptive and legacy media fixtures now intercept the active API. The focused production run passed 38/39, with Firefox offline navigation under investigation. The six force-legacy checks passed in all three engines.
- The coverage manifest in frontend/test/e2e/adaptive-coverage.json and the Vitest check resolve all 38 story IDs and 18 scenario IDs to registered tests. The manifest checks traceability. It does not count as executing those workflows.

### Integration recheck after 9b14da143

- Merged origin/main at 2a011a2e8, kept attachment file metadata in Edit and rebuilt preview assets. Documentation build passed (476 pages). The full frontend unit and live API run passed 1,346 cases before the last recovery changes. A full services race run hit Go’s ten-minute package timeout. The targeted race run for atomic edits, permissions, capture, cable tests and stock dependencies passed.
- A cached group response now selects inventory for new offline routes while mounted adaptive forms retain their presentation. The Firefox cached child and Back journey passed three consecutive repetitions. A temporary cache-busting experiment did not fix the problem and was removed.
- Further Opus review found expense originals, stale balances at mount and after conflict, testing recovery and rollback record links. Added scoped expense provenance checks and charge regression on both databases. Newer ledgers notify their parent, preserve form values, invalidate previews and require review. Testing retries unavailable history and explicitly rebinds a draft to the reviewed revision. All 15 focused cross-browser tests passed, including a separate API writer, 503 history load and retained stock and test drafts.
- Scenario entries now point directly to test titles, including both repair journeys. The updated manifest and route suite passed 88 cases. The production browser scripts also exercise the credentialed inventory, Garage and cable paths independently of the static mapping.

### Legacy profile protection and final pilot

- Opus identified that a newer stock or test response in legacy mode advanced the revision of old editable fields. Replace the entire profile before enabling Edit and bind the write token to the profile at Edit time. Test the race with a concurrent color change, a 409, a failed profile refresh, retry and a length edit that preserves color. All twelve focused legacy browser checks passed. The adaptive stock editor now waits for the full profile after its own save. Cached settings and live rollback are distinct.
- A local production UI served below /homebox on the same disposable SQLite database started legacy, enabled adaptive and saved vehicle and cable edits, then restarted with force-legacy and opt-in both true. Both edits persisted. Saved Usage and Testing links opened the expected Garage and Equipment tabs. No live inventory was used.
- Earlier broad dual-mode checks ran 600 cases per mode, with 569 adaptive passes, 30 skips, one failure and 521 legacy passes, 78 skips, one failure. The WebKit invoice test could reopen while the previous save was still settling. It now waits for the updated amount and editor dismissal, and passed four repetitions. The legacy WebKit catalog timeout passed three isolated repetitions. The full Go suite passed on rerun after a password timing threshold failed under concurrent load.

### Final review and release boundary

Claude Opus 5.6 approved the implementation through 533507293 after a static recheck of the final changes and earlier integrated reviews. The legacy stock save still unmounts a separate unsaved test form as on main. Overlapping adaptive reloads could show an unnecessary stock review prompt. Writes remain revision checked. Treat the timing misses in the [pilot evidence](../evidence/adaptive-item/README.md) as a reason to hold wider rollout. The opt-in remains off by default.

The final focused runs passed 48 adaptive and 12 legacy browser checks across Chromium, Firefox and WebKit. One earlier 132-case run timed out on Chromium branching conversion. That journey passed again in both layouts. All 1,366 frontend tests passed, as did Go lint, UI formatting and lint, type checking and generated contract checks. The targeted service race suite passed after the broad run hit the service package timeout. Browser viewport checks do not establish physical hardware, screen reader or live deployment acceptance.

## Integration with main after #1415

The merge with f08d7744e moves the two unpublished migrations to 39 (edit receipts) and 40 (multiple capture sources) in both dialects. The earlier numbering above describes the original development branch. The approved plan is unchanged. Application rollback still uses the presentation flags and retains the database schema.

The merged page keeps the collection and session guards, known zero prices, attachment reconciliation and field identities from main. Adaptive edits hold navigation during a pending save and allow an exact retry if the response is lost. Legacy saves can still complete during navigation. Vehicle Service refreshes mounted panels after a visit and preserves lazy loading for unopened sections.

Local verification included generated API contracts, Go lint against origin/main, the full Go suite, focused SQLite and PostgreSQL parity tests, 1,432 frontend tests, 50 legacy Chromium checks and cross-browser checks of service refresh, route safety and recovery. The broad adaptive Chromium run found a Scheduled filter assumption and a routing race in the simulated Garage refresh responses. The tests now select Scheduled explicitly and isolate the intercepted network requests. A tag chooser timeout also passed on rerun without a change to that test.

Opus identified two integration regressions. The queued reload now checks the captured page generation before calling refresh, and both presentations refresh parts after a wheel change. The held-write navigation, seasonal wheel swap and template picker scenarios passed in both presentations across Chromium, Firefox and WebKit (18 cases). The template picker had timed out in the broad run, as had the tag chooser. Both passed unchanged in focused reruns. A separate 60-case adaptive run covering the editor, route safety, service, refresh and retry behavior passed in all three browsers before the final two fixes.
