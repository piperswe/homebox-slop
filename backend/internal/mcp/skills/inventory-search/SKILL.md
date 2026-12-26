---
name: inventory-search
description: Find possessions in Homebox by identifier, description, custom field or location and explain where they are stored. Use for ownership and retrieval questions.
---

# Find an item

Use read-only tools and the [Homebox conventions](references/conventions.md) for identity, paging and scope.

1. Use `entities_resolve` with explicit `kind` for UUID, asset ID, barcode or exact name. If ambiguous, compare serial, variant, photo and location. Return multiple candidates when necessary. A barcode is usually a product identifier.
2. For text, use `inventory_query`. Choose `searchMode` of `lexical` for literal fragments or `relevance` for descriptions when available. If unsupported, omit the option and try distinctive terms separately. Confirm likely hits in `items_get`. Use `fieldFilters` for typed custom fields, and `locations_tree` or `tags_tree` for subtree scope. Verify exact identifiers against returned values.
3. For a negative or weak result, relax one filter at a time within scope, check synonyms, and distinguish archived or sold matches from current possessions. Relevance can miss unindexed photos. Use a paginated structured scan for exhaustive requests.
4. For “where”, call `items_get_path` with `pathType` set to `location`. Use `parent` for kit membership and `items_children_list` for accessories. On older servers use the returned `locationPath` or verify location via item details and the location tree. Label uncertain locations.

Return the best matches with asset ID, distinguishing evidence, quantity and physical path. Mention a different logical parent when useful. For a description like “the little blue meter”, start broad.

```json
{"name":"inventory_query","arguments":{"isLocation":false,"q":"blue meter","searchMode":"relevance"}}
```
