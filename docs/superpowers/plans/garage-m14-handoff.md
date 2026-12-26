# Garage fuel and charging

Open a vehicle in Garage and select **Record fuel stop** or **Record charge session**. Enter the time in the collection’s time zone. To link an odometer observation, first record the distance on a vehicle meter at the stop or session. The counter readings at the endpoints determine the supported travel.

Create an expense while recording energy or select an existing expense for the same vehicle, date and energy category. Enter zero for an explicitly free fill or charge and leave the amount blank for an unknown price. Ownership costs use that same expense. Correct prices in ownership costs. To correct a timestamp to a different collection date, link a matching expense for the corrected date. Removing an observation preserves its expense and leaves a gap. A retained expense can be linked to a new observation later.

Fuel economy uses the distance between two confirmed full tanks and the sum of the purchases after the first full tank through the final refill. Select US miles and gallons, imperial miles and gallons, or kilometers and liters to change the display. Mark known missing purchases before the next recorded stop. Meter discontinuities, unchecked boundaries and partial reporting periods appear in the trend history.

Charging uses equivalent ending battery levels to estimate energy usage over the measured travel. A session’s entered energy is measured at the wall or at the battery. Intervals with both measurement bases still show supported spending per distance when all prices are known. Vehicle distance is total distance on a plug-in hybrid. Fuel and charging have separate histories and spending totals. Amounts and cost rates are grouped by their recorded currencies.

Observation pages remain available when trend calculations reach their history limit. Select a narrower period to reduce the number of observations in the calculation. A long linked odometer history can still exceed the limit. The editor shows up to 100 matching readings and 100 available expenses for the selected time.

Station names are optional. **Show private station names** reveals them in the vehicle history. Collection backups preserve entered station names and remap expense and reading references. History retrieved through MCP includes redacted measurements, trends and costs.

## Maintainer integration

Goose migration 20261231000017 creates the energy event table on SQLite and PostgreSQL. Its unique restrictive expense foreign key covers both streams. Garage commands serialize linking, expense changes and deletion during the same database transaction. Expense identity checks use the owning vehicle, collection, category, kind and local date. Expense amounts retain their M10 currency precision.

Archive version 15 restores energy events after expenses and usage readings. Restore validates vehicle ownership and both remapped references and writes timestamps using the database driver's format. The export of an older collection remains importable. Deleting an item removes its energy observations before their expense, meter and reading parents.

History uses a timestamp and ID cursor with collection-local date filters. Each stream can use up to 1,000 observations around the selected dates, up to 64 additional contextual observations on either side, and 4,000 readings from its referenced meters. When older charging context is unavailable, equivalent targets still support usage estimates, and the report labels any change in how intervals are grouped. The selected period determines spending totals. If meter or observation limits prevent a trend calculation, the observation page and available spending totals remain visible, with `trendLimited` set.
