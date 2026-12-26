---
name: inventory-reconciliation
description: Review likely duplicate Homebox items, consolidate records or split quantities into distinct units. Use when deciding whether records describe the same physical object.
---

# Reconcile physical units and records

Use the [Homebox conventions](references/conventions.md). A request to find duplicates authorizes analysis only.

1. Compare `items_batch_get` records, `attachments_list`, `items_children_list` and `items_maintenance_list` for each candidate. Match serials, provenance, dates, locations and photos. Identical model and barcode can describe separate purchases. Distinguish a duplicate entry, a lot of interchangeable units and distinct serialized possessions. Keep ambiguous cases separate.
2. For a duplicate choose a target and propose how each conflicting field, child, document and history will survive. A merge does not transfer maintenance history. Preserve the source when history matters. List outstanding schedules in the preview because they stay on the source even after archival. Avoid merging an ancestor into its descendant. For the same physical unit explicitly disable both `combineQuantity` and `combineValues`. For a real combined lot reconcile totals and missing estimates first.
3. For a requested preview or merge, use `items_merge` with `dryRun` first. Specify attachment handling, custom-field policy, child movement and source disposition. Prefer reversible preservation. Never delete without explicit source-specific permission and `confirmDeleteSource`. If the tool or required switches are absent, deliver a proposal.
4. For `items_split`, preview a positive `splitQuantity` smaller than the current quantity. Use proportional allocation unless the evidence supports another allocation. Check unit-specific fields and attachments before copying. Verify both resulting records, quantities, monetary totals, paths and remaining evidence. On partial failure inspect both IDs before retrying.

For a confirmed duplicate with authorization to preview archival, avoid summing either quantity or money.

```json
{"name":"items_merge","arguments":{"sourceId":"11111111-1111-4111-8111-111111111111","targetId":"22222222-2222-4222-8222-222222222222","combineQuantity":false,"combineValues":false,"attachmentMode":"copy","mergeCustomFields":"keep_target","moveChildren":false,"sourceDisposition":"archive","dryRun":true}}
```
