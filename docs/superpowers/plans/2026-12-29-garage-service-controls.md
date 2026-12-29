# Finish #1482: the last native controls in the Garage forms

Follows [native-controls-and-cable-forms](2026-12-29-native-controls-and-cable-forms.md), which left out five files because #1568 was changing them. #1568 has merged. Read on `c77036b72`.

## What is left

| File | Native selects | Native checkboxes |
| --- | --- | --- |
| `Garage/ServiceEditor.vue` | 12 | 3 |
| `Garage/ServiceInvoiceForm.vue` | 7 | 1 |
| `Garage/SchedulePanel.vue` | 6 | 2 |
| `Garage/CatalogPanel.vue` | 4 | 1 |
| `Garage/AppointmentsPanel.vue` | 0 | 1 |

#1568 added no native control in another file: the guard test already lists everything there is. The one native `<select>` that stays is the unseen one in `Form/Select.vue`, which takes part in form validation.

## Changes

`FormSelect` and the shared `Checkbox`, by the rules of the first plan. Neither emits when it is mounted, so opening a form still sends nothing and marks nothing as edited. That matters here: `ServiceInvoiceForm` decides from `detailsEdited` whether it sends the invoice details at all, and both forms make a new request key on each change.

What needs more than a replacement:

- **`changeCostKind` and `changeItem`** ask before they clear prices or operations. They take the value instead of the `<select>`. The line that puts the old option back into the DOM goes, because the control shows the model. Every other guard stays as it is: `current`, `busy`, the row still being there, the item not having changed meanwhile.
- **Booked work** (`appointmentSelection[target.id]`): the "not performed" option is `undefined`, which `FormSelect` keeps apart from `""`. Choosing a line removes the select, because the row then shows the linked work. So a control is unmounted by its own choice while its list closes. Tested: the page stays usable (no leftover `pointer-events` or `aria-hidden`) and the saved completion has the chosen line.
- **Receipt details**: changing the kind still drops the answers and the stated amount, now in `@change`, which `FormSelect` emits only for a real change. Enum answers keep "Unknown" as `""`.
- **Disabled placeholder options** ("Select a meter", "Select work") stay disabled, and both selects stay `required`.
- **Occurrence action**: the snooze, skip and clear options depend on the state, "link work" on the context. The options become one computed list. A decision that is not offered shows blank, as now.
- **`basisFilter` and `planDraft.basis`**: the three enum options become one computed list. Both filters put "All plans" (`""`) before it; the plan editor does not offer it. Both sets are asserted.
- **Catalog confirmations**: `answers[key]` is absent until the user answers, and the control shows nothing then, as now. The absent value stays, and is not turned into `""`: choosing "Choose" for the first time assigns `""`, which clears the drafts, and `FormSelect` would not report a choice that is already shown.
- **Booking and catalog checkboxes** (`:checked` with `@change`) become `:model-value` with `@update:model-value`. `toggle` and `choose` keep refusing what they refuse now.
- **Text inputs in the same rows** get the `form-field` class, as in the other converted files. Only classes change.

One likely defect from #1575 and #1568 meeting, read from the code and to be reproduced before it is fixed: `ServicePanel.focusEditor` focuses the first `input, select, textarea` of the form it opens. In "Edit providers and components" the first field is now a `FormSelect`, and reka puts an unseen `<select aria-hidden>` next to it, which takes the focus. It gets the selector that `SchedulePanel.openInSetup` already has: `:is(input, select, textarea, [role='combobox']):not([aria-hidden])`. With a test.

The guard test loses its five exceptions, and also reads `app.vue` and `error.vue`, the only `.vue` files outside its three folders.

## The Firefox failure of `garage-service:820`

The test saves a visit and clicks "Service details" at once. In the trace of the failure the click landed 11 ms after the save, no request for the visit followed, and the dialog never opened. Before #1568 the button stayed enabled while the form was saving and was disabled a moment later, when the list was read again. Playwright found it enabled and clicked it in the moment it was disabled. #1575 changed neither `ServicePanel` nor `ListView`, nor anything they use for this.

#1568 closed the gap: `ready` is now false while a form is saving, so the button is disabled from before the request until the panel has read its history again. The rows come from `VehicleService`, which reads them separately and may still be doing so, but a row keeps its button meanwhile, and the click names the visit, not the row. This explains the trace; the numbers have to confirm it. Method: the unchanged test, and `garage-settings:1272`, repeated on three builds (before #1575, with #1575, current `main`), interleaved so that all three see the same load, each with the spec of its own revision, chosen by title, and with `--retries=0`. If the current build still loses a click, it gets fixed. If not, no code changes for it.

## Tests

- Existing Garage specs: `selectOption` becomes `choose`, with assertions as strict as before. `choose` expects the new value at once, so choices that ask first, or that remove their own control, use a new helper `pick`, which only clicks the option. Where a spec counts `<option>` elements it reads the offered list. The draft and concurrency tests in `garage-service-history.browser.spec.ts` are not changed.
- New, in `garage-service-controls.browser.spec.ts`, each comparing the stored record after a save and showing it again after a reload:
  - a visit saved with only its title changed, which must leave every other stored value as it was and send the ID of its linked reading; then with payer, cost kind, provider and evidence changed and the linked reading dropped; then with a new reading on a chosen meter, with `confirmSameDay`;
  - an existing entry enriched, with `confirmLegacyDate`;
  - historical evidence: precision, source, confidence, payer, reading unit, provider set and then removed (absent, not `""`);
  - cost kind: cancel keeps kind, prices and the request key (a repeated save sends the same one), accept clears the prices and makes a new key; keyboard and mouse; the page is usable afterwards;
  - shared invoice: changing an item with operations, cancel and accept; items that the search no longer finds keep their name and operations and are submitted; an empty item stops the save, opens the closed section, and says so; an unchanged invoice sends no details; receipt detail kind and enum;
  - completing a booking with two matching lines: the chosen one is linked;
  - plan basis and both checkboxes; snooze until a reading on a meter; the required placeholder stops the form;
  - catalog duty, answers, plan and rule checkboxes (existing catalog spec); choosing "Choose" for an unanswered question still clears the drafts;
  - a list left open while its form saves changes nothing.
- Full Garage specs in Chromium, then Firefox and WebKit. Unit tests, typecheck, eslint.
- Every converted form looked at in the running app at 1440 and 390 pixels, and one in a dark theme; before and after pictures in the pull request.

## Not touched

Files of #1576 (item page) and of the navigation work. Wording and formats belong to #1427. Datalists stay: they suggest values for free text.
