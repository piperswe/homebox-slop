# One vocabulary and one format

Epic #1427, sub-issues #1457 to #1469. Every finding was checked against main at `401ebb93c`. All of them still hold,
except where a section says otherwise.

## Rules that apply throughout

- Display only. No API field, column, CSV header, URL, tab ID or stored value is renamed. No migration.
- `frontend/locales/en.json` holds the copy. For the other languages, in this order:
  1. An action moves to the shared key it now means (`global.add`, `global.save`, `items.attachments`,
     `menu.maintenance`, `garage.tabs.ownership`), which is translated already, and the old key goes from every file.
     So "Create", "Submit" and "Update" become one verb in every language.
  2. A key is deleted from the other locales, and falls back to English, when its old English said group, entity,
     container, asset (but not asset ID), item record, "Collection options" or "Manage collection", when it named a tab
     that is renamed, when it was developer wording that is rewritten, or when its placeholders change. So `Gruppe` and
     `Entitätstypen` do not survive.
  3. A key keeps its translation only when the English changes in case, spelling, punctuation or to a synonym of the
     same action in a title ("Create tag" to "Add tag").
  A script applies the lists. A test compares placeholders and checks that no locale has a key that English lacks.
  The strict fallback check in `test/playwright.ts` stays; one browser test covers the fallback, and it is separate from
  the tests of number formats.
- Shared code first: one date formatter, one money formatter, one path separator, one title helper. Guard tests stop
  new exceptions, as `lib/native-controls.test.ts` does for native controls.

## Copy

**#1457 Collection.** "Collection" replaces "group" on the login page, in the profile, in the tools and in the server
messages that reach a user (`service_group.go`, the group controller, the wipe and import errors). "Group" stays where
it means something else: OIDC group membership, a group of layers, a service group. The page is called "Collection
settings" in the menu, in its header and in its title; "Manage Collection" and "Collection Options" go. The tab in it
that was "Settings" becomes "General".

Deleting an account says what it does: every collection in which the user is the only member is deleted with all that is in
it, and a collection with other members needs another owner first.

**#1458 Search.** The page is "Search" in the phone tab bar and the browser title too. The route is `/search` already, and `/items`
keeps redirecting to it.

**#1459 Item tabs.** One name and one order for every kind of item:

Overview, Attachments, Maintenance, Issues, Ownership, Equipment, Contents, and then what only that kind has: Usage and
More for a vehicle; Specifications, Testing, Compatibility and Stock for a cable.

- "Attachments" is what the edit page, the location page and search call them. "Maintenance" is the name of the page in
  the sidebar. The IDs `files` and `service` stay in vehicle URLs, and all present aliases keep working.
- "Financial" and "Ownership" become one tab, "Ownership", with the ID `ownership`. A vehicle already works like this and
  keeps its own panel and financial slot. For other items four conditions stay apart:
  - `financialShown`: today's condition, `asked.has("financial") || financialGroups.some(group => group.shown)`. So it
    includes "Show empty", which shows every group. It needs no live context.
  - `recordsShown`: today's `ownershipShown` (live context, a single item, records present or Garage on and asked for).
  - The tab shows when either is true. Its first part is `FinancialDetails`, rendered whether or not the tab was
    "opened", so snapshots, lots and items with Garage off keep it. The missing-field links are in it. Its second part is
    `OwnershipPanel`, only with `recordsShown` and after the tab was opened, as now.
  - The setup choice "Ownership records" is offered on `!recordsShown`, not on the tab. The missing financial fields
    move to Overview on `!financialShown` for items without the tab.
  - `?tab=financial` resolves to `ownership`, section `financial`; `#purchase-details` and `#market-value-details` to
    their sections, `#garage-ownership` to `warranties`. `requestedSections` still tells them apart, and reads the
    canonical `tab=ownership&section=financial` as asking for the money details, so that a refresh shows the same.
    `purchase`, `valuation` and `warranties` do too, and `OwnershipPanel` takes the section as well as the hash, because the
    canonical link has dropped the hash.
  - Tests: an unpriced ordinary item with Garage off, with "Show empty" switched and the page reloaded; refresh and
    browser Back for each of the three sections; lots, Garage off, a cached snapshot, empty groups, setup, return from editing, refresh of the canonical link,
    and one tab panel with unique anchors.
- Text that names a tab follows ("Open Service to review" and so on).

**#1460 Verbs.** "Add" creates and "Save" saves: buttons, menus, dialog titles, and the messages that confirm them.
"Submit", "Update", "Create" and "Save changes" go. Domain verbs stay (record a reading, book an appointment, generate a
report, join a collection), and "New" stays as an adjective (new password, new owner, new file). The time stamp
"Created" stays. "Create backup" becomes "Back up now".

**#1461 Item.** "Item type", never "entity type"; "item", never "entity", "asset" or "item record"; "location" for a
location type, never "container". The box finder says "No contents recorded", because an item can hold others too. "Asset ID" stays: it is the name of the number printed on labels, in the CSV and in the docs. An item type
that a user named "Container" is their data and stays.

**#1465 Case.** Sentence case everywhere. Names keep their capitals: HomeBox, Garage, the names of products and
standards, languages and currencies. "Cable library", "Box finder" and "Quick add" are ordinary words.
The app's name is written "HomeBox" in the interface.

**#1466 Developer wording.**

- Rewritten: the printing hint that names `HBOX_LABEL_MAKER_PRINT_COMMAND` (it says to ask whoever runs the server, and
  the docs keep the setting), `asset_id`, `import_ref`, `created_at`, GitHub links, "(IANA)", "Vector embedding
  progress", "Zero Item Date Times", "Ensure Import Refs", "Bill of Materials" for a CSV, "Indexed documents", "artifact",
  "provenance", "dry run".
  The CSV column name `HB.import_ref` stays where the import dialog explains it, because the file has it.
- Build details and the API link move from the footers of the app and the login page to Diagnostics, which is linked
  from both. It takes the version from the present sanitized status probe, so it opens without a session and with the
  server down, and shows a dash then. The footer, then empty, goes.
- Leads: (a) the three causes of the 409 (stock movements of a spool, test results, recorded connections) become three
  errors that wrap `ErrCableHistory`, so status 409 and `errors.Is` stay. The response has a stable code, and both the
  cable panel and the item editor say what cannot change and why. MCP says the same and no longer advises a retry. (b) see "Indexed documents". (c) the form already finds a service rule with no interval before it sends anything. That case gets its own
  message, apart from malformed numbers; modes without an interval are untouched. (d) the maintenance dialog shows one
  message for both date fields, tied to both inputs, because either date is enough.
- Splitting a cable writes "Split from <name> (asset ID …). The price was shared equally." into the new item's notes, with
  the name escaped for Markdown and the asset ID when there is one, read before the original is renamed. Existing notes stay.
- Panels that print the server's own error text show a translated message instead. Where the server's reason helps, it
  maps from a code or status, not from text.

**#1467 Small errors.** "Created 1 minute ago", "cannot", "Recorded Dec 28", no emoji in labels, "Maintenance entries",
"occurred", the sidebar tooltip from the locale, and hard-coded English in `scanner-ar.vue` and
`search.vue` moved to the locale. The cable forms (`CablePanel`, `CablePorts`, `CableTests`, `CableBatchForm`, `WireStock`) hold
some 150 English strings that never had keys. Their wording is corrected in place; translating them is reported, not
done here. The shortcut names Ctrl or ⌘ as the shortcut really is.

## Formats

**#1462 Dates.** `fmtDate` becomes the only way to print a date.

- One style: the user's date format, or else the locale's medium date ("Dec 20, 2026"). The `long` and `short` styles go.
  Relative dates are "1 minute ago (Dec 28, 2026)".
- It takes a precision (day, month, year) for partial dates, and a time zone for instants the collection's zone decides.
  A day (`YYYY-MM-DD`) never passes through UTC. For an instant in a zone, `Intl` gives the calendar parts and the
  same formatter prints them, so the setting still applies. Years before 1000 print the ISO day. An absent date (empty,
  or the zero year) prints nothing, or the caller's dash.
- The caller says whether a value is a day or an instant; the formatter never guesses from its shape. For Garage
  activity one function maps an event: `purchased`, `maintenance`, and `sold` or `disposition` with day precision hold a
  calendar day in `at`. Every other `at` is an instant, shown in the collection's zone, including `sold` and `disposition`
  with month, year or unknown precision, where `at` is when it was recorded. `dateFrom` and `dateTo` print with the
  event's precision beside it. The Chicago test in `lib/garage.test.ts` moves to the new function and grows these cases.
  The activity on a vehicle's Overview drops the precision (`service_vehicles.go`), so that response gains `precision`,
  `dateFrom` and `dateTo`, as the activity list has. Both lists are tested west of UTC with an exact and a partial sale.
- `energyInstants` keeps its `Intl` use. It resolves saved local times and prints nothing.
- Every other formatter goes: `usageDate`, `formatVehicleDate`, the other `Intl.DateTimeFormat` and `toLocale*String`
  calls, and the places that print a raw ISO day.
- Native date fields show the browser's own format, which a page cannot change. They stay, and the PR says so.

**#1463 Money.** A new `lib/money.ts` holds the only formatter: amount (number or exact decimal string), currency,
locale and the number of decimals. It keeps exact strings exact, and keeps the present handling of codes that `Intl`
does not know. `formatGarageTotal`, `formatGarageInventoryAmount`, `formatEnergyAmount`, `formatCableAmount` and
`fmtCurrency` become calls to it or go. Values put into form fields stay plain numbers (`decimalAmount`).

- Unknown prints "—", and a known 0 prints $0.00, everywhere the difference is known. The API says it with added fields;
  every present number stays as it is:
  - `purchasePriceKnown` moves from `EntityOut` to `EntitySummary` (one field, not a shadow) and stays the raw stored
    flag, so edit payloads do not change. A price is known when the flag is set or it is not 0.
  - `totalPriceKnown` beside `totalPrice` on an item or location and on a list result: whether anything in the sum has a
    known value (`ValueSum`, the same precedence as now). `OwnedValue` keeps its result.
  - `valueKnown` on the coverage rows.
  - A response cached from an older server has none of these. Then a 0 counts as unknown.
  - The totals of a group (`totalItemPrice` on Home, the Value cards, filtered total, breakdowns and Insurance summaries)
    stay numbers, with a count of the valued records beside them. A group that has records but no valued one prints a
    dash. A group without records prints $0.00, because nothing is worth nothing.
- Cable splits and cuts: `CableBatchForm` and `WireStock` get the item's known flags from the page, because the
  allocation only has minor units. An unknown price, market value or sale stays a dash in the preview.
- MCP: the spend dashboard and its report carry the known flag; the explorer prints a dash for an unknown value.
- Consumers: the value badge of an item, location and tag hides when unknown. The "directly here" line of a location shows
  a dash when what is directly in it is unpriced and the total below is known. The item table, the money details with "Show
  empty" on (purchase, sale, estimate), the cable setup summary and cable split and cut previews (with the currency),
  Insurance (which now also shows a real 0), and the AR overlay card (likewise).
- Tests: groups with only unpriced items, with a recorded 0, and mixed; an unpriced location with and without priced descendants, a recorded price of 0, an estimate of 0.
- Energy records keep their own currency.

**#1464 Paths.** One separator, " > ", from one constant and one join function. It is what cards, tag paths, printed
labels and the typed cable search use. The Value page's names for a location change from "/" on screen only: its model
keeps the parts, the page joins them for display, and the CSV keeps " / ", which a test asserts. The breadcrumb separator prints the
same character in place of a chevron icon, hidden from screen readers as now. CSV files, the MCP server and stored
label text stay as they are, because other programs read them.

**#1468 Counters.** A counter shows from 90% of the limit, and when over it. A minimum, or a value over the limit, is a
message under the field, shown once the field was changed and while it is wrong, so that a form whose button waits for
a valid value still explains itself. The input gets `aria-invalid` and `aria-describedby` for the message and the
counter. Custom validity stays. `TextField`, `TextArea` and `MarkdownEditor` share this; passwords still count characters
and other fields bytes.

**#1469 Titles.** `usePageTitle(title)` prints "HomeBox | <title>", or the record's name once it is loaded, or the "not
found" text. It replaces every `useHead({ title })` and
`<Title>`, among them the two that compete on the collection page: the nested page sets the title there. "Not found" and "could
not load" keep their own titles. Every page uses it, including the attachment categories, cable library, attachment search, item, tag,
location and template pages, their edit pages and the missing states.

## Guard tests

- `lib/copy.test.ts` on `en.json`: sentence case with a list of names; no "entity", no "asset" without "ID", no "group"
  outside its three meanings, no "container"; no Submit, Update or Create as an action; no `snake_case` or
  `HBOX_` names, no emoji, no "can not"; no key in another locale that English lacks. Exceptions are listed by key: real
  syntax such as `{{asset_id}}` and `HB.import_ref`, and "digital assets".
- `lib/formats.test.ts` on the sources: no date or money formatting outside the shared modules, no path joined by hand.
- `lib/page-titles.test.ts`: every page with content sets its title through the helper.
- Unit tests of the formatters: German (decimal comma), JPY (no decimals), a currency code `Intl` does not know, exact
  long decimals, and `TZ=America/Los_Angeles` for days and instants, with every date setting.

## Order of commits

1. Dates. 2. Money, with the API field, Go tests, Swagger and types. 3. Paths and titles. 4. Counters. 5. Item tabs.
6. Copy: vocabulary, verbs, case, developer wording, small errors, with the server messages. 7. Docs, browser tests,
pictures.

## Checks

- Unit, type, lint and Go tests, then the full Chromium suite on this branch; each failure is run on main too.
- Browser tests for: tab names and order per kind and every old `?tab=` link; an unknown and a zero price on the item
  page, table and location page; dates after changing the setting, west of UTC; opening and saving an item in a German
  locale leaves the record unchanged; the counter; the four leads; `document.title` for each page after moving between them,
  nested, missing and failed pages included.
- The app itself at 1440 and 390 px, before and after, with the demo data.

## Not done here

Epic 10 (#1430) is left alone. No change to how totals are computed.
