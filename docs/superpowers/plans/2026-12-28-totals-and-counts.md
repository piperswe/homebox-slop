# Totals and counts agree (epic #1424: #1440–#1445)

User decision: **total value has one definition on Home, Value and Insurance: the estimated market value, else the purchase price**, for the whole record (never × quantity).

## Cause of the $1,100 gap (reproduced)

`StatsGroup` (Home) excludes a sale only when the item has a Garage vehicle profile:
`Or(Not(HasVehicleProfile()), Not(vehicleDispositionPredicate()))`. A normal item with a sold date that was not archived still counts on Home. `Coverage` (Insurance) and `ValueRepository.inventory` (Value) leave out every sold or disposed item. The value rule is the same; the **item set** differs.

Seeded run on `ecd2d0bbf` with one bike bought for $1,100, sold, not archived:

| | items | total |
|---|---|---|
| Home `/groups/statistics` | 16 | 25,759.99 |
| Insurance `/coverage` | 15 | 24,659.99 |
| Value `/value` (estimates only) | 15 | 19,860.00 |

Gap: exactly 1,100 and one item, the audit's pattern (28,918.74 − 27,818.74 = 1,100; 60 v 59). The audit database is not available here, so the match to that particular record is inferred from the pattern.

Same family, also wrong: `StatsLocationsByPurchasePrice`, `StatsTagsByPurchasePrice` and `StatsPurchasePrice` only check `archived = false`, so they count sold items **and disposed Garage vehicles** (value over time ended at 28,759.99).

## Definitions (one file: `backend/internal/data/repo/repo_owned_items.go`)

- **Owned item**: type is not a location, not archived, not sold, no Garage disposition. `ownedItems(gid) predicate.Entity`, built on `vehicleActivePredicate()`.
- **Item value**: `itemValue(estimate *float64, price float64, priceKnown bool) (value *float64, fromPrice bool)`: the estimate (0 included), else the purchase price when it is non-zero **or `garage_purchase_price_known`** (an explicit 0), else unknown (nil). An unmarked stored 0 means "free or unrecorded", so it is unknown and adds 0 either way. Tests: known zero, unknown zero, zero estimate over a positive price.
- **Sums**: every total is the exact sum of the stored amounts, rounded once to the nearest float64 at the end, and to the currency's decimals only when formatted. That makes it independent of order and identical in Go and TypeScript, and keeps amounts such as 0.00000001 BTC. No fixed-decimal rounding, no rounding per item. Go: one `sumValues` accumulator on `math/big.Float` with enough precision to be exact for any float64. TypeScript: `exactSum` in `lib/value`, the standard error-free (Shewchuk, as Python's `fsum`) summation. The SQL `SUM`s are replaced: the queries return rows (location or tag, estimate, price, known) and Go adds them with `sumValues`, so no SQL form of the value rule is needed. Regressions in both languages, both orders, formatted: 100.02 + 45.03 + 12.345; 100.02 + 45.03 + 12.3449995; a single 0.00000001 BTC; and the same cases give the same float in Go and TypeScript (shared fixture file).

Used by: StatsGroup, StatsLocations…, StatsTags…, StatsPurchasePrice, Coverage, Value report and snapshots, `entitySubtreeValue`, `GET /entities` `totalPrice`, and the new location counts. Raw SQL statistics become ent queries (or take the ent predicate) so there is no second copy of the scope. `TestStatsSQLiteDefaultTimeFormat` and the timezone tests guard the date handling.

`GET /entities totalPrice` stays "value of the listed items", archived ones only if the caller asked for them, but it uses the shared lifecycle test (a sold year below 100 is "no date", a disposition counts as gone) and the shared value, summed without rounding each item. So it equals `entitySubtreeValue` for a flat location in any currency, including three-decimal ones. The agreement fixture checks it over HTTP.

## #1440 Value

- `ValueItem.value` becomes the shared value; new `valueSource`: `"estimate" | "purchase_price" | ""`. `ValueSubItemTotal` gets `includesPurchasePrices`. `asOf` stays the estimate date and is empty for a fallback.
- Page: table column "Value" with a "Purchase price" marker on fallback rows; the filtered line says how much comes from purchase prices and for how many items; the intro and total card state the rule. Strings whose meaning changes, including the inclusive-row hint, get new text in `en.json` and `nb-NO.json`. CSV: header "Value", plus a last column "Value source".
- Home: `StatCard` hint under Total Value ("Market estimate, or purchase price") and Total Items ("Excludes archived, sold and disposed items"). Insurance: new Total value card with the rule. `use-coverage` waits for the currency metadata before it formats, as Home and Value do, so a three-decimal currency is right on a cold first visit (test with delayed `/currencies`). No layout work beyond that on Home and Value (epic 3 edits those layouts).

- **Location breakdown.** Unfiltered, it groups at depth two, so a root's row ("Home") holds only items placed directly in the root, while the hint says totals include every sublocation. Such a row gets the existing "{name} · direct items" label when the root has child locations; it stays selectable, which drills down to the full location. `ValueGroup` therefore separates "direct" (label) from "selectable". Rows for deeper places and for roots without children are already recursive. Vitest: the existing fixture (Home: 1 record, 100, labelled direct, selectable) and a childless root.
- Every displayed total is summed from the individual items, never from other totals: Insurance's Total value comes from the item list, not from insured + uninsured. Same for Value's cards, breakdown rows and `withSubItems`. Regression with 45.03 + 12.345 in one group and 100.02 in the other (insured and uninsured; nested items), which adding subtotals gets wrong.

### Stored valuation history

Old automatic points hold estimates only and counted Garage vehicles as household. They are **not rewritten**.

- Migration (sqlite3 + postgres) on `value_snapshots`: `estimated` nullable float (the part of `total` from market estimates) and `includes_purchase_prices` bool not null default false. Backfill `estimated = total` only for `automatic` rows, which is what those rows are by construction. Imported points keep `estimated` NULL: their basis is unknown. `total`, `household` and `item_count` are untouched.
- `RecordMonthly` writes new points with both fields. It normally updates the month's automatic point in place; it must **not** overwrite one recorded under the old rule. So it only updates automatic points with `includes_purchase_prices = true`, and otherwise adds a new point. If an old-rule point already has today's date (unique index), it is left alone and the next day's run adds the new one. The changeover month then has two points: last old, first new.
- API `ValueSnapshot` adds `estimated` (nullable) and `basis`: `"value"` (new rule: `includes_purchase_prices`), `"estimates"` (old automatic point: `estimated` set), or `"imported"` (basis unknown). UI history gets a "From estimates" column, comparable across the change ("–" when unknown), and a marker on each point that is not `"value"`: "Estimates only" or "Imported". A note beside the chart is shown **whenever the history has any point that is not `"value"`**, imported ones included, so also on upgrade day, before the first new-rule point exists: the live cards already use the new split. It describes each kind, not a cut-off date, since a merged backup can add an old-rule point after a new-rule one: unmarked points include purchase prices for items without an estimate and count every Garage vehicle as a vehicle; "Estimates only" points were recorded before that and are kept as they were; "Imported" points may use another basis.
- The new-rule flag records the rule, not the data: it is set even when every item has an estimate.
- The exact-date lookup in `RecordMonthly` stays unrestricted, so an imported or old point on today's date is never replaced and never hits the unique index.
- Backups: `exportTables` copies all columns. An archive from before the change has no `estimated`; the existing `beforeMerge` hook sets `estimated = total` for automatic rows that lack it, before a possible demotion to a fixed point. A missing `includes_purchase_prices` is normalised to false first. `demoteSecondAutomaticPoint` keeps one automatic point per month **and rule**, since the daily task updates only the new-rule one.

## #1441 / #1442 Vehicles

- `ValueItem.isVehicle`, decided on the server: the item has a Garage vehicle profile, **or** a tag (or an ancestor tag) that counts as a vehicle. The frontend stops computing it. Garage being hidden does not change what the item is, so profiles count then too.
- Keep the tag flag. Removing it would drop vehicles people track without Garage (boats, trailers), and Garage's "suggested vehicles" list reads the same flag. So: offer it in **both** dialogs through one shared field component, with a hint that Garage vehicles always count. `TagCreate.isVehicle` in the API; `isVehicle` in MCP `tags_create` / `tags_update`. No stored flag changes.

## #1443 Location page

Header badge: "Value, including sub-locations". The second figure appears only when it differs from the first, as "Directly in this location". Both use the owned-item rule already. The tag page's unlabelled figure gets the "Value" label.

## #1444 Location counts

- One server-side count, `ownedItemCounts(ctx, gid) map[locationID]int`: owned item **records** whose effective location is the location or any location under it. Same unit as Home's Total Items.
- Exposed as `containedItemCount` on location `EntitySummary` (list with `isLocation=true`, and child locations of an entity) and on location `TreeItem`s. Existing `itemCount` (direct, sum of quantities) stays as it is: label templates and API clients use it. Its docs say what it is.
- Home cards, child-location cards and the Locations page all show `containedItemCount`. Today the Locations page also counts archived and sold items, which is why its sum could not match Home's Total Items. "Hide empty" keeps testing the tree itself, so a place holding only archived items is not hidden as empty.
- `Location/Card.vue`: icon does not shrink, name left-aligned and wrapping, 0 shown as 0.

- `containedItemCount` is nullable (`x-omitempty`): absent means "not available", 0 means none. The card and tree show no badge when it is absent.
- One query groups owned items by effective location; Go rolls the direct counts up the location parents once, with a visited set, so no location triggers its own query. The Tree and the location list share it.

**The tree must show what the badge counts.** Today an item nested in an *overridden* item is drawn under the override's location, while its effective location (its own item page, location value, listings, statistics) is found up the parent chain; and the tree stops at depth 10 while the location rule goes to 64. Change `Tree(withItems)` to agree with the one location rule:
- `Tree` loads the collection's rows once and builds the tree in Go, with each entity's effective location from the shared CTE. Locations hang under their parent location with **no depth cap**; a visited set covers legacy loops, whose members have no root and stay out as today. The 64 bound stays only where it belongs, in the item-to-nearest-location lookup.
- An item is drawn under the item it is nested in when both have the same effective location, else directly under its own. With none, it is left out, as other items without a location already are.
- The count roll-up walks the same location parents, also without a cap.
- The existing tests (overridden child, stale override) stay as they are and must pass. New tests: child of an overridden item, 12-level item nesting, an item in the last of 66 nested locations, a location loop, and "owned descendants shown = badge" for every location in the agreement fixture. 
- MCP `isUnder` takes a location or an item as root. For a **location** root it follows the tree: the entity's effective location, then the location parents. For an **item** root (`inventory_query` `parentIds`) its matching stays exactly as it is, so Cable is still found under Inner in `mcp_exact_location_test.go`, with descendants on and off. Test both modes for both kinds of root.
- The tree still lists archived, sold and disposed items, so people can reach them, but the badge counts owned records only. The Locations page says so next to the tree: "Counts are items you own, including sub-locations. Archived, sold and disposed items are listed but not counted." Test with a location that holds one gifted vehicle.


**Two numbers in the frontend tree.** `prepareTree` uses `countTreeItems` both for sorting and for "hide empty". Split them: sort by `containedItemCount`, test emptiness on the tree's own nodes as today. Vitest covers Show items on and off, archived-only places, and that the tag tree is unchanged.

MCP `locations_list` and `locations_tree` (metadata) keep `itemCount`, `directCount` and `subtreeCount` with descriptions that say what they count, and also return `containedItemCount`.

## #1445 Search

- With no type chosen, `/search` stops sending every type ID and the server default (items only) applies. Picking a location type in the Types filter still lists locations.
- Exception: a GET lookup whose text parses as a valid `#asset-id`, with no type chosen, keeps all types, or a scanned location's ID would stop resolving. Text such as `#shelf`, and an image search made after an asset lookup, get the item default. An explicit type choice always wins.
- One function builds the options, so A–Z jump, select-all, paging and refresh after an event use the same ones. Saved searches: explicit types are kept, mixed and location-only ones too; if a saved type no longer exists, whether the types failed to load or loaded without it, the page says so and does not widen the search. Test both.
- With a text query and no type chosen, a line offers "Locations are not included. Search locations", which selects the location types. No extra request (semantic search calls a paid provider).
- Location cards show their type as a badge instead of a quantity, so a chosen mix is clear.
- Sold but unarchived items stay findable, so search can still list more than Home counts. Home's hint explains that.

## Other consumers checked

- MCP `group_statistics*`: fixed through the repo; descriptions state the scope. `tags_update` keeps "omitted" and "false" apart. MCP `reporting_valuation_summary` keeps separate purchase and market totals but includes sold items: add `excludeSold` (default true) and `valueTotal` using the shared rule, so the default equals the pages. `reporting_spend_*` is spend, unchanged.
- Bill of materials / CSV exports: per-row values over all records, no totals. Unchanged; the row value uses the shared function.
- Docs: value, locations, entity API, MCP; MCP valuation skill; the insurance skill's example and step 4 (sold items are now excluded by default).
- Value's loaded graph keeps inactive ancestors, so nesting under archived or sold parents still rolls up.
- Garage ownership costs have their own definition. Unchanged.

## Offline cache

The service worker can answer from a cache filled before the upgrade, which would put old estimate-only figures under the new labels. On its first activation with this change the worker deletes the cached `/value` and `/groups/statistics*` answers, once (marker in the config cache), beside the existing Garage clean-up. Other cached answers stay, so ordinary offline items are not lost: an old location list or tree has no `containedItemCount` and shows no badge, and `/coverage` is never cached. Cached entity listings keep their rows but have `totalPrice` removed in place (same headers, so their age is kept), and a page without a `totalPrice` shows no listing figure. The page itself treats a `/value` answer without the new fields as unavailable, so a race cannot mislabel one. Test: warmed cache (value, statistics and a listing with a legacy-dated item), activation, network failure, no old total shown; a second activation keeps the new answers.

## Tests

- Backend: one fixture (estimate only, price only, both, zero estimate with a price, neither, archived, sold, legacy "no date" sold, disposed Garage vehicle, active Garage vehicle, items nested in items including under archived and sold parents, location override, another collection) asserting Home = Insurance = Value = value-over-time end = root location subtrees + unplaced, and equal item counts. Plus: vehicle split, history changeover (old point untouched, same-day case, month rollover), seeded upgrade on both dialects (pattern: `merge_values_upgrade_test.go`), archive round trip and archives lacking the two columns (both merge orders, fixed-date and month-end collisions, sqlite to postgres booleans), counts (nesting, override, cycle), tag create, search `#id`, MCP.
- Frontend: vitest for value model, search options, counts; Playwright specs for Home/Value/Insurance agreement, search default, tag dialogs, location cards.
- Real app before/after at 1440 and 390 px on port 7804.

`service_vehicles_test.go:86` compares whole Value reports before and after enabling a profile; `isVehicle` now changes there on purpose, so it is updated to expect exactly that change.

## Commits

1. shared scope and value + statistics; 2. value report, vehicle split, history + migration; 3. counts; 4. tag flag; 5. MCP; 6. generated API; 7. frontend; 8. docs and evidence.
