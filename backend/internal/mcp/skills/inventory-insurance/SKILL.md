---
name: inventory-insurance
description: Prepare a read-only Homebox evidence inventory for insurance, loss documentation or replacement-cost review. Identify receipts, missing proof and gaps in replacement estimates.
---

# Prepare an evidence inventory

Read the [Homebox conventions](references/conventions.md). Keep the report private. Do not send it to an insurer or alter inventory.

1. Establish the relevant date, locations, exclusions and whether the user needs today's inventory or evidence of ownership at a past date. Use `inventory_query` in full view, checking acquisition, sale and archive dates. Current records alone cannot reconstruct a past inventory. Flag uncertain ownership and avoid counting both an inclusive bundle and its components.
2. Create one line per UUID with asset ID, description, model, serial when appropriate, quantity, physical location, purchase details and insured flag. The flag alone cannot establish policy coverage. Index evidence using `attachments_list` and inspect relevant receipts, warranties and identifying photos with `attachments_get`. Distinguish linked, accessible, verified and missing documents. Use IDs instead of access tokens or private links.
3. Keep purchase total, used-market estimate and replacement cost in separate columns. For replacement use dated new-equivalent quotes for the correct market and quantity. Cite sources, currency, tax and shipping assumptions, and explain substitutes. Use `group_get` only if available. Otherwise ask or mark currency unknown. Never combine currencies or count unknowns as zero.
4. Cross-check matching scopes against `reporting_valuation_summary` overall totals. By default it leaves out archived items and items sold or otherwise disposed of. Its `valueTotal` takes the market estimate, or else the purchase price, and matches the total on the Insurance page. For a past reporting date, set `excludeSold` to false, reconcile the result against the item list and exclude what was no longer owned on that date, explaining any difference. Provide subtotals by currency, a document index, evidence gaps and high-impact follow-ups. Redact sensitive identifiers in any shareable summary. State what files were actually included and what is only indexed.

To check stored totals across owned inventory without summing overlapping tag groups, request the aggregate.

```json
{"name":"reporting_valuation_summary","arguments":{"excludeArchived":true,"excludeSold":true,"rollupTags":false}}
```
