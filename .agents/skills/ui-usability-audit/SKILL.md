---
name: ui-usability-audit
description: Use when asked to audit, critique, or review the usability, design, or consistency of the HomeBox UI, for the whole app or for one page, feature, dialog, or component, or to list what is confusing, unintuitive, inconsistent, or ugly. Not for reviewing a diff or fixing one known UI bug.
---

# UI usability audit

Use the running app as its users do, prove every finding, and write a report that someone else can act on. An audit changes no app code.

## 1. Set the scope

- **Whole app:** no section was named. Cover every page.
- **One section:** cover its pages (for a dialog or component, search the code for where it is used and take a few typical places), the dialogs and menus opened from them, and the shared components they use. Also look at the places elsewhere that show the same data or open the same action, because that is where inconsistencies are. Global menus and unrelated actions need no testing. Leave other problems you pass by out of the findings; list them in one line each at the end.

If a named section could mean two different things, ask. Otherwise state the scope you chose and start.

Look for earlier audits and issues first, closed ones too (`gh issue list -R piperswe/homebox-slop --state all --search "..."`), so that you link known problems instead of reporting them again. Work from the latest `origin/main` unless asked to audit a branch, and note the commit.

## 2. Run the app with realistic data

Empty or tidy data hides most problems. The seed has long names, an almost empty item, a full one, unknown prices, overdue and expiring dates, sold and archived items, a cable, and a vehicle.

Use the tools in `mise.toml`. A fresh machine also needs `cd frontend && pnpm exec playwright install chromium`.

Create one run folder, outside the repository, and note its path. It holds the database, password, screenshots and any scripts you write.

```sh
mktemp -d "${TMPDIR:-/tmp}/homebox-audit.XXXXXX"
```

Then serve the app. The command builds this checkout and keeps running until you stop it, so start it as a background task or in a second terminal. If your shell ends its processes after each command, keep that session open.

```sh
sh .agents/skills/ui-usability-audit/scripts/serve.sh <run-dir> 7790    # --no-build to restart
```

The other scripts wait for it, and can only reach that server:

```sh
cd .agents/skills/ui-usability-audit/scripts
node seed.mjs <run-dir>                                   # once
node capture.mjs <run-dir> --tabs                         # whole app
node capture.mjs <run-dir> --tabs --only '^/warranties'   # or one section, by page path
```

- Run the capture again with `--empty` (new account: only the default tags and locations, default settings) and `--theme night`. For problems with colour, try other themes too.
- Your section may need records that the seed lacks, such as dates on both sides of a limit. Add them with a script in the run folder.
- Use this throwaway server only. Never audit against someone's real inventory.
- When finished, stop the server and check that it is gone.

`capture.mjs` photographs each page at 1440, 820 and 390 px and lists leads: cut-off controls, small targets, unnamed controls, low contrast, console errors. Leads are places to look, not findings: text on a drawn shape, for example, is measured against the wrong colour. No leads does not mean no problems.

It does not open dialogs, menus or filter buttons, and it lists the pages it could not show: redirects, failures, and pages without a record. Open those yourself or name them under Coverage.

## 3. Look and use

**Open every screenshot in scope.** A montage is fine for comparing pages; read text at full size. In full-page phone screenshots the tab bar appears partway down. That comes from the screenshot. So does the demo password on the sign-in page, which is not the one in use.

**Then use the app.** Screenshots miss most confusing behaviour. Write short scripts for it, such as this one, which measures a dialog and makes saving fail:

```js
const scripts = "<repository>/.agents/skills/ui-usability-audit/scripts";
const { openRun, openPage, visit } = await import(`${scripts}/app.mjs`);
const { measure } = await import(`${scripts}/measure.mjs`);

const { url, session } = await openRun("<run-dir>");
const { page, close } = await openPage(url, { session, width: 390 });
await page.route("**/api/v1/tags", route =>
  route.request().method() === "POST" ? route.fulfill({ status: 500 }) : route.fallback()
);
await visit(page, `${url}/tags`);
await page.locator("main").getByRole("button", { name: "Create" }).first().click();
const dialog = page.getByRole("dialog");
await dialog.getByRole("textbox").first().fill("Garden");
await dialog.getByRole("button", { name: "Create", exact: true }).click();
await page.waitForTimeout(1000); // the error and the opening animation
console.log(await measure(page, "[role=dialog]"));
await page.screenshot({ path: "<run-dir>/shots/create-tag-390.png", animations: "disabled" });
await close();
```

In scope, cover:

- The two or three things people come to do, from start to end. Count the steps and note where you had to guess.
- Every menu, dialog and form: open it, submit it empty, submit it wrong, cancel it with changes made, and save it.
- States: empty, one, many, loading, failed, partly failed, offline, not found, and no permission. A faked 403 shows the message, not the real rules: for those, use a second account. For offline, pass `serviceWorker: true` and cut the connection as `frontend/test/e2e/offline.browser.spec.ts` does.
- Back, and reload: are the filters, tab and place in the list kept?
- Keyboard only: focus order, visible focus, Escape, and where focus goes when a dialog closes.

Judge each screen by these questions:

| Question | Typical findings |
|---|---|
| Is it clear what this is and what to do next? | jargon, unexplained choices, setup shown to people who do not need it |
| Does it say what happened or will happen? | silent failure, vague error, "Confirm" on a delete button |
| Is it the same as elsewhere? | another name, date format, control, button place or total for the same thing |
| Is the important thing the most visible? | rare actions beside main ones, empty fields before filled ones |
| Can everyone reach and read it? | cut off on a phone, low contrast, unnamed control, mouse only |
| Does it look finished? | misalignment, uneven spacing, mixed styles, raw IDs or enum values |

To find the full extent of an inconsistency, search the code: `frontend/locales/en.json` for wording, `frontend/components` for controls.

## 4. Prove each finding

Do this before you write the report, not when filing issues. Each kind of claim needs its own proof:

| You want to say | Proof needed |
|---|---|
| An action does something (deletes, keeps, resets) | Do it, then read the result back through the API or UI. The app's own text may be wrong, and that is then the finding. |
| Text has too little contrast | The measured ratio: below 4.5:1, or 3:1 for large text. Check the real background in the screenshot. |
| A control is too small | The size of everything that reacts to a click, its label included. |
| Something is cut off or out of reach | Try to scroll to it, sideways too, and use it. Scrollable is a different, smaller problem. |
| Totals or counts disagree | Compare the same data at the same moment, and find each calculation in the code. Check that the seed did not cause it. |
| "Everywhere" or "every page" | A code search or a count. |
| Something is broken | Repeat it from a fresh page load, and name the cause in the code (`file:line`). |
| Something is confusing or ugly | Say what a person would misread or be unable to do. Without that it is taste, so leave it out. |

Then merge. One cause is one finding, however many pages show it: list the pages under it. Drop whatever you could not prove, or put it under "Not verified".

## 5. Write the report

Use the format the user asked for. If they named none, write a document where the session can make one, otherwise a Markdown file outside the repository. Contents, in this order:

1. **Summary:** the scope, the commit, the number of findings by severity, and the few that matter most, broken things first.
2. **Findings,** grouped by area. Each one has:
   - an ID that stays the same (`A1`, `G3`) and a severity
   - **Where:** page and control, plus the width or state if it matters
   - **Problem:** what happens, and what that costs the person using it
   - **Evidence:** the measurement, steps, `file:line` or screenshot
   - **Fix:** the smallest change that solves it. If it is a product decision, give the options and your choice.
3. **Order of fixes:** broken things, then shared components (one fix, many pages), then the rest by area.
4. **Coverage:** pages, widths, themes and states you checked, and what you did not check. Never imply more.

Severity follows the repository's labels: `p1` blocks a main task or risks data, `p2` misleads or disrupts, `p3` is minor or cosmetic. `p0` is for lost data, or the app or recovery not working at all.

**Screenshots** may contain only seeded data.

## 6. Issues, only if asked

The repository is public, so filing issues is the user's decision. When asked: one issue for each finding, with a severity label. For a large audit, make them sub-issues of one epic for each step of the order of fixes (label `epic`). Put Where, Problem, Fix and "Done when" in each. Do a dry run first, and search for duplicates. Fixing is separate work, with the `plan-review-pr-fix-merge` skill.
