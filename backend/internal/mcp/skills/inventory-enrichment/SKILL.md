---
name: inventory-enrichment
description: Fill gaps in existing Homebox records using labels, photos, manufacturer specifications and manuals. Use for targeted metadata research or documentation backfills.
---

# Enrich existing records

Apply the [Homebox conventions](references/conventions.md) for evidence, permissions and conflict handling.

1. Bound the set with `inventory_query` or explicit IDs. Fetch current details with `items_batch_get` and field definitions via `items_custom_fields_list`. Start a field-by-field change list with old value, proposed value, evidence and uncertainty.
2. Check `attachments_list` first. Use `attachments_get` in thumbnail mode to select relevant images, then original mode for small print. Distinguish model, serial, regulatory and part numbers. Leave unclear characters unresolved. Prefer a photo of the nameplate over a visual resemblance.
3. When research is available, verify model suffix, region, revision and voltage against a manufacturer page or manual. Cite exact pages and URLs. Keep plausible family-level identifications separate from verified unit details. Without research access, report which facts still need verification.
4. Preview authorized changes via `items_batch_update` with per-row `ifUpdatedAt`. Use `items_custom_fields_set` for additional typed fields. Preserve contrary or manually entered data for review. Check existing URLs and filenames before adding documents with `attachments_add_link` or `attachments_upload`. Withhold mismatched variants unless the user explicitly accepts the discrepancy, then label it. Use `service_manual` only when offered, otherwise use `manual` and a descriptive title.

Return changes and evidence per item, including unresolved conflicts and inaccessible files. To inspect a potentially useful label before fetching the full original, request its thumbnail.

```json
{"name":"attachments_get","arguments":{"id":"11111111-1111-4111-8111-111111111111","mode":"thumbnail"}}
```
