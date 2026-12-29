---
name: inventory-valuation
description: Estimate current used-market values for Homebox items from comparable sales, refresh stale estimates or summarize valuation coverage. Use for resale value rather than replacement cost.
---

# Value owned items

Read the [Homebox conventions](references/conventions.md) before interpreting prices. Confirm currency via `group_get` when allowed or ask before writing. Label unknown currency explicitly.

1. Use `reporting_valuation_summary` for overall totals and coverage. Sold and archived items are left out by default. `marketValueTotal` holds estimates only; `valueTotal` also takes the purchase price of items without an estimate, and is the total shown on the Home, Value and Insurance pages. Use `inventory_query` with separate `valuationStatus` filters for missing, zero and stale as requested. State the cutoff for stale estimates. Inspect `items_batch_get` and available evidence for condition, variant, included accessories and lot size.
2. If research is available, seek dated completed sales of the same variant in the relevant market. Record source URLs, dates, currency, condition and shipping treatment. Distinguish asking prices and outliers. Explain adjustments, exchange rates and any sparse evidence. Without defensible comparables, report the gap and leave the estimate alone.
3. Give a range and a justified point estimate for the whole record. Check each record's `quantity`. Three units at 40 each give 120 on a single quantity-three record, or 40 on each of three separate records. Do not add accessories priced into a bundle twice. Keep purchase price, used value and replacement quotes separate.
4. For requested updates only, preview `items_batch_set_valuation` using `entries` with ID, `ifUpdatedAt`, `estimatedMarketValue`, `estimatedMarketValueDate` and concise `estimatedMarketValueJustification`. A null clears an estimate. Preserve existing zeroes unless explicitly in scope. Verify the affected rows and report evidence and changes.

To find estimates older than a requested year, including undated estimates, query the stale population.

```json
{"name":"inventory_query","arguments":{"isLocation":false,"valuationStatus":"stale","maxValuationAgeDays":365}}
```
