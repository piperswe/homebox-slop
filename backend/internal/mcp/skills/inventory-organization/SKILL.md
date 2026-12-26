---
name: inventory-organization
description: Plan or apply Homebox location, tag, entity type and parent-child changes. Use for reorganizing rooms, boxes, kits or classification across existing items.
---

# Organize inventory

Use the [Homebox conventions](references/conventions.md) to scope the change and protect existing relationships.

1. Load `locations_tree` with metadata when supported, `tags_tree` and `entity_types_list`. Match canonical paths and IDs because sibling branches may reuse names. Use `inventory_query` to enumerate the requested subtree and `items_children_list` to check downstream effects.
2. Distinguish membership from storage. A remote can belong to a television while stored in a drawer. Inspect `items_get_path` for both paths when possible and verify explicit location overrides with `items_get`. Never turn an inherited location into a fixed override merely because the summary includes a resolved location.
3. Present an ID-based before/after map for parent, physical location, type and tag deltas. Reuse existing taxonomy. Flag cycles, ambiguous destinations, children that would move unintentionally and changes to template meaning. Require specific scope for creating new locations, types or tags.
4. Preview requested moves via `items_batch_move` or per-record `items_batch_update` for mixed destinations and conflict checks. Use `addTagIds` and `removeTagIds` instead of replacing all tags. Verify paths and tag sets after each batch and report partial results. If only read access is available, supply the map.

To store an accessory in a drawer while retaining its existing kit parent, preview an explicit location override alone.

```json
{"name":"items_batch_move","arguments":{"ids":["11111111-1111-4111-8111-111111111111"],"locationId":"22222222-2222-4222-8222-222222222222","dryRun":true}}
```
