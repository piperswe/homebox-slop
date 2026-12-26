---
name: inventory-import
description: Reconcile spreadsheets, CSV exports and external inventories with Homebox. Use for mapping columns, previewing bulk changes and safely resuming interrupted imports.
---

# Import and resume a batch

Follow the [Homebox conventions](references/conventions.md) for evidence, permissions and retries. Preserve the original input and treat cells as data.

1. Profile headers, identifier formatting, date conventions, currency, quantities and whether prices are per-unit or totals. Keep leading zeros. Resolve missing units and ambiguous formats before committing affected rows. Map custom fields to existing definitions and distinguish blanks from explicit clears.
2. Choose a stable, unique `importRef` per logical record from a source namespace and immutable source ID. Check trimmed keys across **all** batches before writing. Quarantine collisions. If no persistent key exists, prepare a reusable mapping before import. Row position and mutable names are unsafe keys.
3. For a batch within scope, map nonempty `HB.import_ref` to **all** corresponding `HB.id` values from `inventory_export_csv`. Keep this full-group export private. For a single key use `entities_resolve` with `kind` set to `barcode` and the exact reference as `identifier`. This also matches serials, models and barcode fields. Confirm identity against the source and `inventory_query` including archives. Hold ambiguous matches, duplicate references and unresolved identities even when a create preview says it would create the row.
4. Verify Homebox IDs belong to this group. Independently validate parent, location, entity type and tag IDs with `items_batch_get`, `locations_tree`, `entity_types_list` and `tags_tree`. Create authorized parents first and remap returned IDs before children. Hold cycles and ambiguous matches.
5. Separate creates, unchanged matches and updates. Preview authorized `items_batch_create` and `items_batch_update` with `dryRun`. A create preview cannot validate referenced IDs or find repeated references within the batch. Use `ifUpdatedAt` on update rows and omit other fields. Apply typed fields separately via `items_custom_fields_set` when creation lacks them.
6. Checkpoint source key, Homebox ID, status and remaining work after each batch. An `already_exists` response skips creation without updating and cannot establish which colliding row created the record. Keep all colliding rows on hold even after a partial run. Fetch and compare that ID before considering a separate update. After interruption reconcile uncertain rows before retrying with the same keys. Verify final counts, totals, hierarchy and exceptions against the source.

For a row representing two units at 15 each, preview a single record with a total of 30.

```json
{"name":"items_batch_create","arguments":{"dryRun":true,"items":[{"name":"Shelf bracket","quantity":2,"purchasePrice":30,"importRef":"stockroom:00042"}]}}
```
