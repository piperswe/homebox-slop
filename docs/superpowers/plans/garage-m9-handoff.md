# Garage M9 integration contract

M9 reserves Goose migration `20261231000014` and archive version 12 after M8. The underlying Garage item remains the owner and a vehicle profile is optional for recording defects, inspections, and restoration work. Former and archived items retain read-only history. The timeline sorts by event date and then by a per-issue sequence that survives archive restore. Both read views use the same date and event ID cursor.

Visit corrections update the repair attempt on every linked issue. Deleting a visit leaves its last recorded title and date on the issue timeline. If a correction moves the event anchoring the current page, restart the timeline from its first page.

## M10 reporting

- Issue-to-visit and restoration-task-to-visit links refer to existing M3 visit IDs. Multiple issues and project tasks can point to a single visit. Group by invoice allocation ID for shared invoices and by visit ID for standalone work. A link, inspection, observation, project, or planned task never creates a Maintenance entry or changes a paid amount.
- Project budgets, task estimates, and commitments are separate planning values with saved currency. Use the existing M3 allocations and any M10 expenses for actuals. A stored or refitted original is a reference to existing inventory, with no acquired cost on the task.
- Use an explicit field selection for buyer or warranty outputs. M9 exposes a customer evidence view with an allowlist of structured facts. Free text, diagnostic codes, identifiers, private notes, storage labels, sourcing references, and linked files require explicit selection and preview in M10. The collection backup remains a private, lossless recovery artifact.

## M15 diagnostic ingestion

- A reviewed issue observation is append-only. It retains the observation date, source, symptom or technician finding, optional diagnostic codes, and an optional reference to a confirmed M2 reading on the same item. It can point to a particular inspection result through the issue that was confirmed from it.
- Keep raw telemetry and unreviewed codes in the adapter or review draft. The diagnostic grant needs its own vehicle-bound permission. On human confirmation, resolve the target issue and every linked record in the M9 write transaction, recording the approved observation through the same service path used by manual entry. Submitting a code never resolves, reopens, or creates an issue by itself.

## M8 indexed documents and M5 deadlines

- M8 owns statutory terms and renewal reminders. M9 owns inspection checklist results, confirmed issues, and performed repairs. M9 links issues and restoration projects to `garage_documents.id`. The document and original attachment must both be accessible in the owning collection. Keep one canonical attachment and preserve the link on archive remap.
- M9 follow-ups use a durable UUID as the M5 occurrence source. Editing a due date preserves identity. Closing a follow-up removes it from evaluation and retains delivery history. Reopening an issue requires a separate decision to schedule another follow-up.
