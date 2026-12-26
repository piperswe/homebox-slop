# Garage M5 integration contract

M5 reserves Goose migration `20261231000010` and archive version 8 after M16. An appointment owns one Maintenance entry, and completing it creates one M3 visit against that entry. Every target retains the immutable M4 revision and occurrence coordinates. Performed targets link to the qualifying visit line. Deferred targets return to the derived schedule. A lost baseline or a removed session makes a pending target unavailable and preserves it for review.

## M6 installations and stock

- `reminders.Work` identifies work for an item and its whole-item service or equipment role. An equipment role remains the host position through replacements. Event context, phase, session and date window distinguish work that coincides on the same day.
- Appointment targets and delivered notices stay with the host on which they were recorded. When adding physical component schedules, evaluate the affected hosts and part in the transfer preview. Review any bookings whose targets would move or become unavailable. Keep older visits, outcomes and delivered occurrences attached to their original sources.
- Installation and stock mutations can extend the M3 transaction through `writePlannedVisit`. Both standalone service and booked completion use that path. The completion preview runs the same `ApplyAppointmentCompletion` transaction and rolls back, so side effects must follow a committed write. An appointment entry is resolved through its scoped appointment before reuse. Legacy conversion cannot acquire it.
- Apply the installation and disposable-stock eligibility rules to `checkedScheduleItem` for booking and schedule creation and to `ApplyAppointmentCompletion` for physical work on an existing booking. Validate every scoped physical reference inside the transaction. Hard deletion removes appointment records before schedule plans and service history. Deleting a schedule plan with appointment history requires retaining its revisions through a pause.
- Successful `GarageRepository.Command` writes increment the reminder evaluation generation in the same transaction. A transfer performed through that boundary refreshes the whole collection, including both hosts. `Claim` reprojects the matching item and current notifier under the write lock before committing the delivery claim.

## Additional reminder sources

- M8 and M9 can add typed source edges to `GarageDeadline` and extend the exactly-one-source constraint. Give a renewal or follow-up its own stable occurrence identity. Editing a date keeps the existing occurrence.
- M8 should scope deadlines to the registration, inspection, or coverage term and its owning item and collection. When a legacy warranty is explicitly enrolled, exclude that record from the legacy warranty notifier in the same change. Use the term's date-only semantics and preserve the old term when renewing.
- M9 should attach a follow-up deadline to the durable follow-up record for the issue. Recheck that the follow-up remains open immediately before claiming. Resolving the follow-up leaves its delivery history intact. Booked-work coalescing applies only when the follow-up explicitly identifies the same work and window.
- Per-destination delivery state uses the deadline, stage and destination as its unique key. Coalesced messages retain each source claim. A recorded failure can retry with backoff. A claim whose external outcome is unknown remains visible and receives no automatic replay.
- Creating or activating a destination queues the owning collection for reevaluation on the next worker pass. Previously delivered stages retain their delivery records when a destination is disabled and reenabled.
- Inventory updates and patches share `prepareGarageResume` for reactivation inside the write transaction. Downstream reminder sources can extend its eligibility predicate to keep one collection generation bump when an item has several reminder sources.
- A full evaluation records the next local date change across the collection and its pending track events. Retry sweeps use that recorded time without scanning events between full evaluations.
- Archives include booking and target facts. Restore remaps these references and pauses outbound effects. Local deadlines, delivery attempts and destination credentials stay outside the archive. Resuming after review acknowledges the currently actionable stages and leaves future stages eligible.
- Catalog applicability review leaves appointment targets and occurrence decisions in place while suppressing their dates and delivery claims. Reconfirming all covered replacement lines restores the same occurrence and its delivery history. If a linked replacement is corrected, the archive preserves the link and restored schedules derive review again.
- A projection-limited item keeps pending appointments visible and cancellable. An intact pending appointment can still deliver its booked-date notice. It contributes no projected schedule work until recovery. Creating, editing or completing a booking requires projected status, and recovery re-evaluates the original occurrence keys.
- Track and pre-ride phases use their context's local day for reminder calendar wakeups and date-snooze expiry. Standalone appointment dates follow the collection calendar.

## First-release verification

The phone browser fixture adopts bundled BMW M3, Honda Rebel 500 and Velotric Fold 1 rules, runs manufacturer, preventive and track plans on the BMW, and records partial work from the Maintenance page. It restricts page requests to the test server. The service fixture uses the same three models, drives a stub reminder through the booking, completes one visit, restores both archive versions and completes an ordinary Maintenance entry. The REST and MCP fixture checks the same appointment state on both interfaces. The loopback sender fixture tests acknowledgment, explicit failure and a disconnected response.

## M11 capture

- A capture draft has no reminder identity and contributes no service evidence. When a person confirms a draft, apply the same owning collection, revision, occurrence and qualifying-line checks as manual reading or visit entry. If the draft completes an appointment, route the accepted work through `ApplyAppointmentCompletion` with explicit performed targets. The command increments the evaluation generation only when the accepted transaction commits.
