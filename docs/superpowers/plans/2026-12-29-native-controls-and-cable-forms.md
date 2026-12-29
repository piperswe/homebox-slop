# Replace native form controls and tidy cable forms (epic #1429: #1482, #1483, #1484)

## What is wrong (read on `02a20a81f`)

- **#1482**: about 230 native `<select>` in 56 files and 95 native checkboxes in 41 files. They carry at least nine different class strings (`p-2`, `h-9 px-2`, `min-h-10`, `px-3 py-2` …), a `border` that is not the shared input border, and the browser's own focus ring, next to shared `Select`, `Checkbox` and `Input`.
- **#1483**: `CablePanel` prints `kind`, `termination`, `role`, `direction`, `path kind` and `lengthEvidence` as stored. The connector is a text input with a `datalist`, so the user sees and types `usb.c`. The same raw values appear in `CablePorts` (`{{ p.connector }}`, termination and role options, the "Connected endpoint" options, the "Record an existing connection" legend), `CableTests` (source, support, outcome, marker state, property), `CableBatchForm` ("Common specification · patch_lead") and `Detail/CableFacts` (a bare "unknown" for construction and shielding, and the raw UUID of a tip interface).
- **#1484**: `[data-cable-editor] label { justify-content: space-between }`, in `CablePanel` and `CableTests`, pushes label and control to opposite edges.

## Shared pieces

### `components/Form/Select.vue` (`FormSelect`)

A thin wrapper over the shared `ui/select`, because three things would otherwise be repeated 230 times and got wrong:

```vue
<FormSelect v-model="draft.meterId" :options="[{ value: null, label: $t('garage.missing') }, ...meters.map(m => ({ value: m.id, label: m.name }))]" />
```

- **Values keep their type.** `generic="T extends string | number | boolean | null | undefined"`. Each option gets a typed string key (`string:`, `number:0`, `boolean:true`, `null`, `undefined`), which is what reka sees, so `""`, `null` and `undefined` options are legal (reka's `SelectItem` throws on `""`). The emitted value is the option's own `value`, looked up by key. Pure functions in `lib/form-select.ts` with unit tests. TypeScript checks option values against the model.
- **Untouched forms do not change.** The component never emits on mount and is always controlled. A model value with no matching option shows blank, like a native select, and is left alone. Choosing the option that is already selected emits nothing (reka does emit), so `@change` side effects such as `applyDefaults` or `resetPath` run only on a real change, as with a native select. `change` is emitted after `update:modelValue`, with the new value.
- **`required` still blocks submission.** Reka puts its own hidden select (`BubbleSelect`) in every form. Its options would not be mounted yet, so `required` and `name` never reach the reka root. The trigger gets `aria-required` explicitly, and `FormSelect` renders one visually hidden `<select required>` as the only validation control, whose value is a literal `""` when the model is `""`, `null`, `undefined` or matches no option, and a constant otherwise. On `invalid` it cancels the browser bubble (it would point at an invisible 1px box), shows the browser's own localized `validationMessage` under the field, and sets `aria-invalid` and `aria-describedby` on the trigger. It focuses the trigger if it is the first invalid control in the form. Focus sent to the hidden select is passed to the trigger, so `lib/service-form.ts` (which finds `select:invalid`, opens its `<details>` and focuses it) works unchanged. The message clears when the value becomes valid.
- **Disabled.** Reka only checks its own `disabled` prop on pointer events, and the option list is portalled outside any `<fieldset>`. So `open` is controlled: opening and committing both check the prop, `trigger.matches(":disabled")` and `trigger.closest("[inert]")` (the item editor and tabs go inert when offline). The check is one helper that the connector picker uses too. A list that was open when its form became disabled or inert commits nothing. Tested with mouse, touch, and a list that is open while its fieldset is disabled or the connection drops.
- **Labels.** `inheritAttrs: false`; `id`, `aria-*` and `class` go to the trigger. The trigger comes first in the DOM, so an enclosing `<label>` or `for=` names it and clicking the label focuses it. The message is `aria-hidden` (still read through `aria-describedby`), so it does not become part of the label's name. Exact accessible names are asserted in the specs.
- **Typeahead on a closed select.** Handled in `FormSelect` over the enabled option labels, with repeated-character cycling, because unopened options are not mounted for reka to search. As in a native select it changes the value. Tested before first open, after closing, and in a dialog, along with Escape closing the list only and returning focus to the trigger.
- **Long lists.** Options are mounted on first open only. Parts and inventory lists can hold every item in a collection, and reka would mount every item of every closed select. The trigger text comes from `options`, not from mounted items.
- `group` on an option renders `SelectGroup` / `SelectLabel` (used by the attachment category picker's favourites and groups).
- `data-value` on the trigger and the options, for tests.

### Checkboxes

Shared `ui/checkbox` directly, inside the existing `<label>`. **Every `@change` handler moves to `@update:model-value`**, because reka emits no `change`: the value is assigned first, then the side effect runs, and `checked === true` normalizes the payload. There are 17 (`EnergyForm` end charge, `IssuePanel` reload, `CatalogRuleEditor`, `ServiceOperationEditor` ×2, `AppointmentsPanel`, `CatalogPanel`, `BuyerHistoryPanel`, `PartsPanel`, `OwnershipRenewals`, `WheelMeasurements`, `TextToolbar`, `pages/cables`, `AI/ConnectionFields`, `AI/ProfileFields`, `ai.vue` profile comparison); a test checks the resulting request for the ones that change a payload or reload a list. Array models (`v-model="list" :value`) become `:model-value="list.includes(v)"` plus a small `toggled(list, v, checked)` helper. Reka only enforces `required` when the checkbox has a `name`, so the one required checkbox (`OwnershipTransactionForm` sale review) gets one, with a test.

### Neighbouring text inputs

Converted selects are `h-10` with the shared border and focus ring. In files I convert, the ad-hoc classes on native text inputs and textareas in the same rows are replaced by one class, `form-field`, in `main.css`, equal to `ui/input`. Textareas share the border, type and focus styles but keep their own height and rows. Only classes change, not elements, so `v-model` modifiers, `:value`/`@input` handlers and refs behave as before. The Cable Library keeps its darker border (`border-foreground/70`): it is a deliberate 3:1 contrast rule with its own browser test. `.cable-field` therefore stays as it is, and the selects and pickers there get the same border, as its buttons already do. The checkbox row selector in `main.css` also matches the shared checkbox.

### Connector picker

`components/Item/CableConnectorPicker.vue`: Popover + Command, the pattern `Location/Selector` uses. There are 77 built-in connectors plus custom ones, and the current `datalist` matches aliases ("RJ45" finds 8P8C); a plain select would lose that. It shows the label only, searches label, aliases and key, and saves the key. A stored key that is not in the catalog stays selected and is saved unchanged; it reads "Unavailable connector" with the key after it, since the key is then the only thing that identifies it. An optional empty choice ("Any") is separate from the connector `unknown`. Picking Apple Watch or Qi still sets the termination to contactless, which the server requires. Used in the profile editor and in `CablePorts`, `CableFinder` and the library filters, which today use 77-entry selects.

## Work order

1. `FormSelect`, `toggled`, `form-field`, connector picker, unit tests.
2. **#1483 + #1484** `CablePanel`, `CableTests`, `CablePorts`, `CableBatchForm`, `CableFacts`:
   - every stored value goes through `optionLabel` / `propertyLabel` / connector label. `marker.state` and `power.polarity` get their labelled known choices plus "Other", which opens a text field, because the server accepts and searches any text for them. Both the library filter and the polarity value in the test form use this one component; the test form's marker reading keeps its fixed list, as now. Tested: a custom polarity saved, reloaded and searched; a manufacturer claim `marker.state = "partial"` found by a fresh search and after reload. `CableComponentPicker` shows a stored UUID when there is no snapshot: it looks the name up, remembers labels by ID, and falls back to "Unavailable". New locale keys only where one is missing (`forward`, `reverse`, `both`), in `en` and `nb-NO`, the two languages that have the `cables` block.
   - `construction` and `shielding` are free text whose default is the stored word `unknown`. The field shows it as empty with the placeholder "Unknown". It is a small component with its own text buffer, so typing "unknown braid" does not blank itself halfway. Untouched, `unknown` stays `unknown` and `""` stays `""`. From the first edit on, the text is saved verbatim, so clearing it saves `""`, as today. Tests: untouched, edited, and edited then cleared, each through save and reload. `CableFacts` leaves an `unknown` construction or shielding out of its unlabelled list.
   - **connection history**: the stored snapshot embeds connector keys (`Lead · A (usb.c) ↔ Dock · Rear (usb.c) notes`). Snapshots are not rewritten. When it returns them (connections, overview, deletion preview) the server replaces the two connector positions with labels, using the collection's catalog, so custom connectors work too. Labels and notes are not escaped in the stored text, so it does this only when the text has exactly one possible reading: one parenthesized token that looks like a connector key (`unknown`, or dotted like `usb.c` or `custom.x`) before ` ↔ `, and one after it. Key-like tokens are counted whether or not the catalog knows them, so a retired or restored key can never make a note look like the connector. Then only known keys are replaced. Anything ambiguous is returned as stored, not guessed. Names, notes and the confirmation token are untouched. Go tests: active and disconnected links, a custom connector, a note with other parentheses, an unavailable port key followed by a known key in the notes (whole text kept), both readings of `Rear (usb.a) spare (usb.c) ok` left as stored, and a port edited after disconnecting.
   - CSV export keeps the stored keys (machine-readable, may be re-read by scripts); printed labels already use connector labels and a readable family.
   - fields are stacked (label above control) in a grid: one column at phone width, two or more from `sm`. Checkboxes sit directly left of their label. The scoped `space-between` styles go away; buttons become the shared `Button`, except "Record cable test", which stays a native button with `buttonVariants` because focus returns to it through its ref.
   - "Add a collection connector (owners)" gets a plain title ("Connector not in the list?"), one sentence on what it does and who can do it, and its fields.
3. **#1482 outside Garage**: `CableBatchForm`, `CableComponentPicker`, `CableFinder`, `CableSelection`, `WireStock`, `pages/cables`, `AttachmentCategoryPicker`, `AttachmentFilters`, `AttachmentMetadataEditor`, `DecodedAttachment`, `CableScopeSelect`, `OfflineData`, `attachment-search`, `attachment-categories`, collection settings, the AI administration that landed in #1572 (`AI/ConnectionFields`, `AI/ProfileFields`, `collection/index/ai`), label editor (`LabelSettings`, `TextToolbar`, `label-templates/[id]/edit`), `pages/garage/index`.
4. **#1482 in Garage**, except files changed by #1425 (PR #1568).
5. Files PR #1568 changes (`AppointmentsPanel`, `CatalogPanel`, `SchedulePanel`, `ServiceEditor`, `ServiceInvoiceForm`): only if it has merged by then. Otherwise they are listed in the PR and #1482 stays open.

## Kept native, on purpose

- **Radio buttons** (`Home/ServerStatus`, `CableBatchForm` "keep original asset"): there is no shared radio, and two uses do not justify one. They get the shared size and focus ring.
- File, date, number and text inputs: not part of the finding, and the native ones are better on phones.

## Behaviour to preserve, checked per file

- `@change` handlers that read `$event.target` get the value instead; handlers passed by name (`@change="load"`) must not receive the value as an unintended argument.
- `changeCostKind` and `changeItem` ask for confirmation and clear dependent data. They stay, and take the candidate value instead of the DOM element; only their "put the old option back in the DOM" lines go, since the control is controlled. Tests: cancel and accept.
- `<option>` without `value` uses its text as the value: made explicit.
- Disabled placeholder options stay disabled.
- `CableTests` focuses the first `select:enabled, input:enabled` in the editor; the query must find the trigger instead.
- Numeric models: `intermediates`, `days`, `retention`, `section`, photo assignments (number or `undefined`), the AI credential index (zero-based number; tested). Comparing other AI profiles still clears consent (tested). Boolean: `stock`, `boolValue`.

## Tests

- Vitest: key round trip for every value type, including `""`, `null`, `undefined`, `0`, `false`, and that `"0"`/`0`, `"null"`/`null` stay distinct; `toggled`; the display mapping for `unknown`; a guard that fails when a `.vue` file outside an explicit list contains a native `<select>` or `type="checkbox"`, so they do not come back.
- Browser, `form-controls.browser.spec.ts` and `cable-forms.browser.spec.ts`:
  - cable profile: seed over the API with every enum set, connector, tip, converter and `unknown` text; open the editor, change only the colour, save, and compare the stored JSON field by field; then change each converted control, save, reload, compare. No raw stored value is visible in the editor or the views.
  - label and control geometry: label directly above its control and left-aligned with it, at 1440 and 390; no horizontal page overflow.
  - `required` select blocks submission, focuses and explains itself; keyboard-only selection; disabled fieldset; `none` options saved as `null`/`""` and reloaded.
  - save and reload for the converted Garage forms, comparing the stored records.
  - photo assignment to unit 0 versus "keep with original", a boolean `false`, checkbox arrays, choosing the current option again (no side effect), and the required sale review with its submit button's own disabling bypassed.
- Existing specs use `selectOption`. A helper `choose(locator, value)` replaces it for converted controls; assertions stay as strict as before. Specs that assert an option is absent first open the list (found through `aria-controls`), assert a known option and the count, then the absence.
- Full local Chromium suite on port 7809, then the changed specs in Firefox and WebKit. Screenshots before and after at 1440 and 390 and in one dark theme for every converted form.
