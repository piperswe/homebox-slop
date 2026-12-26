# Garage M7 integration contract

## Mounted distance

Call `(*repo.GarageRepository).ComponentUsageWithOptions` with the collection ID, physical inventory item ID, `garage.Distance`, an optional exact meter name, a display unit, the cutoff instant and `garage.MountedUsageOptions`. Use an empty meter name to select the primary distance meter or the only distance meter on each host. M7 recognizes registered wheel assemblies in the existing replay and follows the host chain.

`MountedUsageOptions.From` optionally supplies a lower `garage.UsagePoint` for a warranty term. Its order refers to the installation timeline. At a physical fit or rotation boundary, existing linked evidence remains available. For other same-day cutoffs, a timed reading and a timed cutoff can establish the boundary. An ambiguous or straddling delta contributes no distance and leaves a gap. Supply the end of the local calendar day as the upper cutoff for a term defined by dates.

- `KnownNormalized` is the confirmed amount as an exact rational in `NormalizedUnit`, which is `km` for distance. An empty amount means no measured delta was found. The string `0` is a confirmed zero. `Known` is the display amount rounded in the requested `Unit`.
- `MeasuredThrough` is the collection-local calendar date of the last observation contributing to the amount. `Through` is the query cutoff. An empty `MeasuredThrough` means the window has no confirmed delta.
- `GapPeriods` identifies uncertain portions of the requested mounted window. `StoredPeriods` identifies confirmed detached intervals on passive assemblies. Gaps and missing quantities must remain visible when evaluating a limit.
- `Prior` describes recorded starting use before the tracked fitments. It remains independent of the measured window. Never add it to a term unless the contract and its evidence explicitly require it.

## Legacy terms for M8 adoption

`garage_wheel_items.id` identifies a source record. The corresponding `item_id` is the physical inventory item that owns it. Both are typed identities remapped by the collection archive. Adoption should record the source once through the coverage write path and keep the association to the same physical item after transfers, rotations or storage.

The optional `warranty_distance` and `warranty_unit` fields are a paired exact decimal and `mi` or `km`. `warranty_months` records a relative duration in months, with zero representing absence. `warranty_notes` preserves reported terms or exclusions, including notes-only records. A source may contain either limit, both limits, notes alone, or any combination. An omitted term makes no eligibility claim. Require confirmation for the issuer, effective date, mileage basis, baseline, inclusive expiry and claim evidence. Purchase and manufacture fields describe separate events.

## Schedule and reminder source columns for M8 and M9

Migration `20261231000012` adds `garage_deadlines.wheel_measurement_id`, a nullable UUID referencing `garage_wheel_measurements(id)` with `ON DELETE CASCADE`. It is valid only on a schedule deadline with `phase = 'condition'`, an existing `schedule_revision_id`, and null `context_id` and `condition_report_id`. Retain `garagedeadline_wheel_measurement_id` when rebuilding the table. The schedule revision remains the deadline's source and the measurement supplies the condition occurrence context.

`schedule_decisions.wheel_measurement_id` uses `ON DELETE CASCADE` and `scheduledecision_wheel_measurement_id`. `service_appointment_targets.wheel_measurement_id` uses `ON DELETE SET NULL` and `serviceappointmenttarget_wheel_measurement_id` so booking history remains readable after loss of the associated observation. Both columns require `phase = 'condition'` and null `context_id` and `condition_report_id` when populated. Collection archive version 10 remaps those two references to the restored measurement. Restore wheel measurements before their dependent decisions and appointment targets.

Corrections preserve the measurement ID in historical decisions and bookings. Current conditions recalculate from the corrected basis, tire and position. A position-only observation can update the corner's condition even when a tracked tire is mounted. It stays out of the physical tire's history and expires at the next recorded fitment change at that corner, including a fit and dismount inside an assembly. Fitment previews include affected schedules and bookings on ancestor hosts.

A dated service line may target a nested tire on the day its fitment closes. Target validation checks the same side of each boundary throughout the assembly's host chain. The selected installation stays fixed when service is recorded before or after dismount.

Wheel correction snapshots record the observation, measurement ID, position, role, tire and service line as they were at the time. Archive import remaps the correction's owning item and the live measurement references. The historical snapshots preserve the original identifiers as audit text, including references to records that have since been removed.

Schedule projection and catalog preview share the per-item budget of 500 native condition reports and eligible wheel observations. Wheel evidence consists of tread and cold pressure measurements matching active rules, including currently fitted tires' history from previous hosts. A position-only reading stops contributing to the budget once a later fitment invalidates it. Pausing a plan that uses wheel history removes its evidence from ordinary projection and keeps its booking history. A catalog preview binds bounded evidence for the selected existing and proposed rules so the user can still carry or clear a live decision on a paused plan. If an item exceeds the budget, `projectionLimited` marks its schedule and fitment preview. Fitment previews still list affected bookings.

Keep every existing deadline UUID, lookup key, typed source, and `quiet_through_stage` during a SQLite table rebuild. Include `wheel_measurement_id` in the explicit column copy. Preserve delivery IDs, deadline and destination FKs, stages, states, claim tokens, attempt counts, and `next_at`. The unique delivery key stays `(deadline_id, destination_id, stage)`. Deadlines and deliveries remain local and are excluded from archives. Deleting a wheel measurement removes its local deadlines and associated deliveries through the existing cascade, while an archive restore retains the historical appointment target with its remapped source.

## Private reads in the offline worker

Add each new private Garage API path to `homeboxGarageRequest` in `frontend/public/garage-cache-upgrade.js`. The activation cleanup and the Workbox `NetworkOnly` rule in `frontend/lib/offline/garage.ts` call this same predicate. Routes under `/api/v1/garage` already match. Add new entity subresources to the entity branch and keep the segment boundary so ordinary inventory routes still use their existing cache policy.

Run the built-worker tests in `frontend/test/e2e/offline.browser.spec.ts`. The upgrade test seeds the earlier `hb-api-v1` cache before registering the current worker. It verifies private entries are removed, an ordinary inventory entry survives, online reads stay out of caches, and stale entries remain unreadable during an outage. The account-switch test separately checks that one account's Garage reads stay private.
