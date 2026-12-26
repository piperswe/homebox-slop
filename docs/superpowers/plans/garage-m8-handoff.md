# Garage M8 integration contract

M8 reserves Goose migration `20261231000013` and collection archive version 11 after M7. The inventory item remains the owner of document, provenance, renewal and coverage records. A vehicle profile is optional for ordinary items and physical parts with coverage.

## Documents and evidence

- `garage_documents.id` identifies an index entry for an existing Homebox attachment on an owning item. The original can be stored on another item in the same collection. The index stores metadata and references the original attachment ID. Use the attachment's actual owning item and the existing authenticated attachment route for previews and downloads.
- `repo.ResolveGarageDocument(ctx, db, gid, itemID, documentID)` returns the scoped Ent document with its original and owning item loaded. Pass `tx.Client()` when creating a link. Use both the issue or project item and its collection in the lookup. The resolver verifies that the original is accessible through the collection and is an original attachment.
- M3 `service_evidences` remains the authority for attachment links to visits, historical events and shared invoices. The document index projects these links. M8 owns additional typed links for component observations, provenance, statutory terms and warranties.
- `repo.LinkGarageDocument(ctx, tx, gid, itemID, documentID, target, now)` takes a `repo.GarageDocumentTarget` and returns the link UUID. A capture draft can reference its source attachment. Create or resolve the index entry and link the accepted evidence in the same transaction as the approved observation or visit.
- M9 owns typed issue and project joins to `garage_documents.id`. Restore remaps these links after the M8 document rows. Remove M9-owned links before deleting an item with M8 records. An original referenced by a document on a surviving item cannot be deleted, replaced or moved through an inventory merge.

## Coverage and costs

- `garage_renewal_terms.id` identifies one registration, inspection or emissions term. Edits keep its identity. An explicit renewal adds a successor and retains the predecessor's dates and evidence. Plate history has its own effective dates.
- `garage_coverage_terms.id` identifies one warranty term. For an enrolled legacy term the existing item owns the live expiration, lifetime flag, details and notification preference. Ordinary edits correct the current occurrence. Explicit renewal preserves the previous values and attaches the live fields to a new occurrence. M5 owns delivery for enrolled terms. Pausing reminders, disabling Garage or using the emergency stop suspends their delivery. Garage retains the link and its history.
- M7 mounted-period replay supplies evidence for tire distance. Use the term start as the lower bound when recorded, keep unknown starts visible and use the last confirmed observation for the measured-through date. M7 retains the originally recorded warranty fields as read-only evidence, including notes-only promises. Explicit adoption creates at most one term per M7 wheel record and asks the owner to confirm known contract facts. Purchase and manufacture dates do not establish when a warranty begins.
- Store the contract's boundary on each usage-limited term. The default ends coverage on reaching the limit. When the contract covers that exact measurement, mark the limit inclusive.
- M10 can use typed foreign keys to link a registration expense to `garage_renewal_terms.id` and a warranty claim or reimbursement to `garage_coverage_terms.id`. Resolve the term's item and collection independently when the financial event belongs to another item in the same collection. Terms, evidence and claims without payment contain no financial event. The expense, invoice allocation or credit remains the source of the amount, and one reimbursement can link to the relevant claim and expense without creating a second credit.
- Buyer history can include selected provenance classifications, confidence and date precision. Original identifiers, attachment metadata, previous owner details, source notes and claim contacts require explicit selection and a redaction preview.

## Reminder delivery and privacy

- A warranty can send one reminder per destination from its trigger date through its inclusive expiry. An effective successor or an explicit warranty renewal with an unknown start closes the prior reminder window. Renewals recorded before an overlapping expiry can suppress the prior prompt while the prior term still supplies current registration details. Only the latest effective term of a statutory kind can produce an overdue prompt.
- The former notifier leaves no per-term receipts. Enrollment during or after its 30-day trigger quiets that occurrence if the warranty had opted in. Show this in the enrollment review, including early enrollment on the trigger day. A corrected date never resets a quieted or delivered occurrence.
- Date normalization takes the same storage lock as renewal and reloads the legacy item facts inside that transaction.
- M8 previews and downloads include the existing `garageEvidence` marker on the authenticated attachment URL. Both the active service worker and the cache migration recognize the marker. Private ownership routes bypass offline caching.
