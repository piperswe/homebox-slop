---
name: inventory-intake
description: Catalog new possessions in Homebox from photos, barcodes, receipts or product links. Use for individual acquisitions or a photographed collection.
---

# Catalog new items

Apply the [Homebox conventions](references/conventions.md) before matching or writing.

1. Group photos of the same physical object. Separate multiple units, packaging, accessories and receipt lines. Record what the evidence establishes about quantity, variant, serial, vendor, purchase date and total. A listing describes a product and does not establish ownership or price paid.
2. Resolve scanned codes with `entities_resolve` using the known kind. Check `inventory_query` for model and serial matches including archived records. Compare `items_get` details and photos before treating an exact product match as the same unit. Set aside possible duplicates with the distinguishing question.
3. Reuse `locations_tree`, `tags_tree` and `entity_types_list`. Inspect `entity_templates_get` for the chosen type's default template if available. Map supported fields explicitly. Keep separately serialized units distinct. For a receipt covering several items, use line totals and disclose any allocation of discounts or tax.
4. For authorized intake preview `items_batch_create` with a stable `importRef` per object where available. For photos alone persist a mapping from the intake session and assigned object ID to the evidence before retrying. Never use the shared product barcode as a unit key. Check every returned ID before attaching anything. Use `items_custom_fields_set` for typed identifiers and `attachments_upload` for supplied bytes or `attachments_add_link` for a verified public URL. Keep `deduplicate` enabled on uploads. If upload fails, retry the attachment on the existing item.

Return created IDs, matches reused, deferred items and missing evidence. For a box with three views and a single barcode, start with one candidate and resolve the printed code.

```json
{"name":"entities_resolve","arguments":{"identifier":"00885911456789","kind":"barcode","isLocation":false}}
```
