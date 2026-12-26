---
name: inventory-audit
description: Audit Homebox inventory quality and prioritize cleanup of incomplete records, naming inconsistencies, likely duplicates and placement errors. Use for a read-only report.
---

# Audit inventory quality

Keep this pass read-only. Follow the [Homebox conventions](references/conventions.md) for scope, paging and missing data.

1. Establish a distinct item denominator with `inventory_query`. Use `locations_tree` and `tags_tree` to identify the requested branches. Compare active and archived records separately. Apply serial, warranty and model expectations only to relevant item types.
2. Query each required gap separately and union by UUID for “missing any”. Retain the set of reasons per item. Check `attachments_list` for document categories. A file count cannot establish that a receipt or photo is present. Review zero purchase prices for gifts and free items before flagging.
3. Group normalized manufacturer/model and serial candidates, preserving original strings. Check discrepancies with `items_batch_get`. Shared product codes alone provide weak duplicate evidence. Compare naming to existing conventions and check `items_get_path` for logical versus physical placement before flagging an exception.
4. Rank by impact and confidence. Return scope, coverage, counts per issue, unique affected count, representative IDs, evidence and the smallest corrective action. Separate confirmed gaps from candidates needing inspection. Avoid adding overlapping counts.

For “missing a photo or serial number”, run this first query, repeat with `serialNumber` alone, then union the two result sets.

```json
{"name":"inventory_query","arguments":{"isLocation":false,"missingFields":["photo"],"selectFields":["id","name","assetId"]}}
```
