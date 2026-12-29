# Navigation and page headers (epic #1428, sub-issues #1470 to #1481)

Baseline: `02a20a81f`, implemented on `7346a916a` (#1572, collection AI page). Reproduced in the real app (demo data, long user and collection names, Garage and Cable
Library on and off) at 1440x900 and 390x844. File paths are relative to `frontend/`.

## What the baseline shows

| Issue | Evidence |
|---|---|
| #1470 | 15 rows of 48px plus a 96px logo. At 1440x900 Insurance, Profile, Collection and Sign out are below the fold. |
| #1471 | No sidebar entry is active on item, location, tag and template pages, the label generator, the search index report, attachment search. |
| #1472 | Quick Add is in the sidebar and in Create. "Attachment categories" is a tab but not in the submenu. Label tools sit under Profile and in Collection Tools. |
| #1473 | The greeting wraps to two lines. The collection name truncates, and its `title` says only "Select Collection". |
| #1474 | `group-data-[collapsible=icon]:bg-destructive` on Sign out. |
| #1475 | `/search` has two search boxes, and on phone a full-width Search and Product UPC button. |
| #1476 | `--header-height-mobile: 7rem` (112px). |
| #1477 | `h1` at 24px/600 on grey, 24px/400 in a card (collection, item, location, tag, template), 20px (queue, batch), hidden (Home, Search). Left edge at 272, 280, 284, 296, 340. |
| #1478 | Back is an icon (queue, batch, label editor), "Back to tools", "Back to HomeBox", or absent (label generator, attachment search, all records). Box Finder and Diagnostics have no shell. |
| #1479 | Missing item: "Failed to load item / Try again". Missing tag or location (and their edit pages): blank plus a toast. Missing template or asset: toast and a silent redirect. Unknown address: crash screen, no shell, leads with "Try again". |
| #1480 | Notifiers: small dark button bottom left, dialog says "Submit". Invites: icon-only +. Locations, Tags, Maintenance: none. |
| #1481 | Cable Library off: only "Cable Library is unavailable in this collection." The same text is shown for *any* failure, including a 500. |

## Design

### 1. One navigation model: `lib/navigation.ts` (pure, unit tested)

- `navigationGroups`: groups of `{ id, to, label, match[] , feature? }`.
  - (no label) Home, Search
  - Inventory: Locations, Tags, Templates, Garage*, Cable Library*
  - Reports: Maintenance, Warranties, Insurance, Value
  - Tools: Box Finder, Label Templates (and the scanner button with the legacy header, as today)
  - bottom: Collection (submenu), Profile, Sign out
- `collectionTabs`: the seven tabs. Used by the Collection page's tab bar **and** the sidebar submenu, so they cannot drift.
- `sectionFor(path)`: segment-aware prefix match (`/tag/x` must not match `/tags`, `/template/x` not `/templates-foo`).
  Item, asset and attachment search pages -> Search. Label generator -> Label Templates. Search index report -> Collection.
- An item that is a vehicle or cable belongs to Garage or Cable Library (when that feature is on). `ItemShell` knows the profile,
  so it publishes it through a small scoped composable `useNavigationSection(() => id | null)`. The item's back link uses the same section.
- Links get `aria-current="page"` on the exact page and `"true"` for the current section, so the state is not colour only.
- Quick Add leaves the sidebar list. It stays in both Create menus (sidebar, phone tab bar) and in the Ctrl+` quick menu.
  Both Create triggers are write-guarded, and Quick Add also holds unsent photos and reports that must be reachable offline. So while
  `readOnly`, the navigation lists Quick Add as a plain link (Tools group, desktop and More sheet, whatever the center action is). It goes away again once Create works.
- `/collection/ai` is an owner-only page opened from Collection Tools, not a tab (#1572). It belongs to Collection, with Tools as the active submenu entry; its "Tools" link becomes the shared `BackLink`.
- The whole Labels card (label templates, batch print) and the Asset ID Labels action in the Reports card leave Collection Tools; Bill of Materials stays. Templates and batch print are already on the Label Templates page; the label generator link is added to its header actions, so label tools have one home.
- The Collection submenu starts closed (it repeats the page's tabs, and 7 more rows would push Sign out below the fold).

### 2. Sidebar (`layouts/default.vue`)

- Rows 32px on desktop, 44px in the phone sheet. No logo (the header has the wordmark, which links home).
- Greeting is one truncated line with a tooltip holding the full text. Collection button: truncated, tooltip with the full name, accessible
  name still "Select Collection", described by the full name; names wrap in the picker so similar names can be told apart, also on touch.
- Collapsed: group labels become separators, every icon keeps its tooltip, collection icon tooltip shows the name, Sign out is neutral.
- The whole nav still scrolls as one on short screens.

### 3. Header

- Phone: one 56px row. The search icon opens the box in the same row (focus moves in; Escape or the close button returns focus to the icon). Scan stays.
- `/search`: no header search at any width. The page's own box, a Search icon button on phone, and Product UPC in the page header.
- `--header-height-mobile` becomes 3.5rem. Item edit, location edit and the alphabet rail already read it.

### 4. `components/App/PageHeader.vue` and `components/App/BackLink.vue`

`PageHeader`: props `title`, `level` (1 or 2), `back { to, label }`; slots `leading`, `eyebrow`, default (badges, placed beside the heading and outside its accessible name), `description`, `actions`.
One size, weight and margin; actions top right, wrapping below the title on phone. All pages use `BaseContainer` (Garage, Cables drop their own `<main>`, which was nested in the layout's `<main>`).

`BackLink`: arrow and "Back to {page}". A plain click goes back in history when the previous entry is that page, so list filters and tree state survive; otherwise it follows the link. Search scrolls to the top on every mount (`search.vue` `onMounted`), which defeats this; it will do so only when it was not reached through history, and restore the saved position after the results render.

Used on: every list, report, label, collection, profile page, and on item, location, tag and template records, where the title block leaves the card (the description keeps its card). Children get a back link: queue, batch, label editor, label generator -> Label Templates; search index -> Collection tools; attachment search -> Search; records -> their list; item and location edit -> the record. Top-level pages have none.

Collection page: title "Manage Collection", collection name as description. Members ... Tools: level 2 header per tab with its own create button.

### 5. Create buttons (#1480)

`actions` slot, primary, top right: Templates, Entity Types, Label Templates (already), Notifiers ("Create", dialog "Create"/"Save" instead of "Submit"), Invites (labelled), Locations, Tags. Tree controls on Locations and Tags move to the list toolbar.
Maintenance: an entry needs an item, so the shared dialog accepts no item for `create` and then shows the existing item picker. Attachment categories keeps its inline form. Verbs stay as they are (#1460).

### 6. Missing and failed records (#1479)

- `lib/record-state.ts`: `recordFailure(response, validId)` -> `"missing"` for 404, or when the id cannot be valid; otherwise `"failed"` (network, 401/403, 5xx, malformed body). 403 is not reported as missing, so a permission problem is not hidden.
  - Entities, tags, templates: valid means a UUID (the API answers 400 to others).
  - Assets have their own check, the same as `ParseAssetID` (digits, optionally one hyphen between digits). `GET /assets/{id}` answers **200 with no items** for an unknown asset, so an empty list is `missing`; network failures and 5xx on a valid asset ID are `failed` with "Try again" (and automatic retry when offline).
- `components/Detail/Status.vue` grows from `failed: boolean` to `state: "loading" | "missing" | "failed"` plus `record` kind. Missing: heading "Item not found", "It may have been deleted, or it may be in another collection.", link to the list (primary) and Home. Failed: message and "Try again". Offline keeps its automatic retry.
- Used by item (and its edit and maintenance routes), old Garage links, location, location edit, tag, template, label template, asset lookup. No more silent redirects from template and asset.
- Later refresh of a record that is on screen: a network failure or 5xx leaves it there. A 401/403/404 takes it away, as `ItemShell.readItem` does today (it clears the context, sets `denied`, and so also blocks the saved offline snapshot). That code stays; only the reason (status, network) is kept next to `failed` for the message.
- Status must survive to the page. `useLabelTemplate` and the item edit page's `loadDraft` throw a generic `Error` before anything can classify or recover: both will throw/return the response's `status` and `networkError` (a small `RecordError`). Item edit then also gets the offline retry (`unavailable(result)`) it currently cannot reach.
- A manual "Try again" must end the automatic one. `useUnavailableOffline` keeps its reachability listener after a manual retry succeeds, so a later probe would fetch again and replace a form the user is already editing. The check it returns will drop the listener whenever a load result is not a network failure; the edit pages pass every result to it, and in addition never refetch over a loaded form from it.
- Unknown addresses: a catch-all page `pages/[...slug].vue` in the shell. `error.vue` drops "Try again" for a 404. `lib/oidc-return.ts` accepts only known routes as return targets, so it excludes the catch-all (tested).

### 7. Shell on Box Finder and Diagnostics (#1478)

- Box Finder: default layout, filling the space between header and tab bar (page meta `fullHeight` hides the build footer). `data-no-pull-refresh`. Back link only when opened for an item or location.
  The shell brings the Scanner dialog onto a page with its own camera. Box Finder registers with the existing `quickAddScannerCamera` handoff (`pause` stops and awaits any `getUserMedia` in progress, `resume` starts), so `useBoxCamera.stop()` returns that pending promise. The handoff is renamed `scannerCamera`, since it is no longer Quick Add's alone. Leaving through the Scanner (scan result, "Box Finder", AR) goes through the same `runNavigation`.
- Diagnostics: the page deliberately has no shell, because the shell calls the API and redirects on failure, and it is the page linked from the crash screen. So: shell when a signed-in user reaches it from inside the running app; bare page (with its link back) on a cold load or when signed out. Done in route middleware with `setPageLayout`, so the mounted layout is reused.
- AR scanner stays full screen (not in the issue; it is opened from, and returns to, the scanner).

### 8. Feature off (#1481)

`components/App/FeatureOff.vue` for Garage and Cable Library: "{feature} is off for this collection." Owners: "Turn it on in Collection Settings" with a link. Members: "Only an owner of this collection can turn it on." Role from `group.getMembers`; if that request fails, both facts without claiming a role.
Role and flags come from live answers only: `getMembers` / `group.get(tenant, true, signal)` with `fromCache` ignored, as `pages/collection/index.vue` does.
Cables page: on a 403, `group.get` says whether it is off or the user lacks access (own message). Anything else is a load failure with "Try again".

## Tests

- Vitest: `lib/navigation.test.ts` (matching, groups, tabs complete against the files in `pages/collection/index`, every former destination still present), `lib/record-state.test.ts`.
- Playwright `test/e2e/navigation.browser.spec.ts`: 900px fit with both features on; highlight per route incl. vehicle; collapsed state (Sign out colour, tooltips); long names (one line, tooltip); phone More sheet reaches each destination; phone header height, search and scan at 390 and 320; no second search box on `/search`; headers share position and style over all pages; back links incl. history return with filters; not-found per record, 500 -> Try again -> recovers; unknown address; feature off for owner, member, no access and 500.
- Manual retry succeeds, the user edits, a delayed probe succeeds: no second fetch and the edit is intact (item and location edit, plus a unit test of the helper).
- Also: one live camera stream when the Scanner opens, closes and navigates on Box Finder (counted by a fake `getUserMedia`); Quick Add reachable offline from the sidebar and from More with Scan as center action; revoked access (403/404 on refresh) clears an open item while a 500 does not; label template and item edit 404 / 500 / offline recovery; unknown, malformed and failing asset lookups; search scroll restored under the root and a sub-path; installed-app header at 320px with both history buttons; legacy header; keyboard focus on opening and closing the phone search; Maintenance create through list refresh and an uncertain write.
- Update existing specs where behaviour changed on purpose: search-filters (header search), box-finder (back button), garage ("Failed to load item" on collection switch), dialog-state (notifier Submit), garage-settings line 83 (old cable message -> the new "off" message, still proving that the late search result does not land in the new collection) and lines 243-255 (collection name read from the new header, "Tools" clicked by its link role in the tab bar, since "Tools" is now also a group label). The collection-safety assertions stay.
- Real app before/after at 1440 and 390, collapsed, dark theme, features on/off.

## Docs

`user-guide/label-templates.mdx` (label generator's new home). Evidence in `docs/superpowers/evidence/navigation-and-page-headers/`.

## Not included

Wording (#1458, #1460), browser titles (#1469), clipping on batch print, profile, members and value (#1423), native controls (#1429).
