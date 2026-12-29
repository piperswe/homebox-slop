---
name: ui-usability-audit
description: Use when asked to audit, critique, or review the usability, design, or consistency of the HomeBox UI, for the whole app or for one page, feature, dialog, or component, or to list what is confusing, unintuitive, inconsistent, or ugly. Not for reviewing a diff or fixing one known UI bug.
---

# UI usability audit

Use the running app as its users do, prove every finding, and write a report that someone else can act on. An audit changes no app code.

## 1. Set the scope

- **Whole app:** no section was named. Cover every page.
- **One section:** cover its pages, the dialogs and menus opened from them, and the shared components they use. Also look at the places elsewhere that show the same data or open the same action, because that is where inconsistencies are. Leave other problems you pass by out of the findings; list them in one line each at the end.

If a named section could mean two different things, ask. Otherwise state the scope you chose and start.

Look for earlier audits and open issues first (`gh issue list --search`), so that you link known problems instead of reporting them again. Work from the latest `origin/main` unless asked to audit a branch, and note the commit.

## 2. Run the app with realistic data

Empty or tidy data hides most problems. The seed has long names, an almost empty item, a full one, unknown prices, overdue and expiring dates, sold and archived items, a cable, and a vehicle. Use a folder outside the repository for `$OUT`.

```sh
A=.agents/skills/ui-usability-audit/scripts
sh $A/serve.sh start "$OUT" 7790          # builds this checkout; own database; --no-build to restart
node $A/seed.mjs http://127.0.0.1:7790 "$OUT/ids.json"          # once per database
node $A/capture.mjs http://127.0.0.1:7790 "$OUT/ids.json" "$OUT/shots" --tabs
sh $A/serve.sh stop "$OUT"                # when finished
```

- For one section, add `--only '<regex>'`, matched against page paths. Items are `/item/<id>`.
- Run again with `--empty` (new account) and `--dark`. For problems with colour, also check other themes, chosen in Profile.
- Add data to the seed that your section needs and the seed lacks.
- Use this throwaway server only. Never audit against someone's real inventory.

`capture.mjs` photographs each page at 1440, 820 and 390 px and lists leads: cut-off controls, small targets, unnamed controls, low contrast, console errors. Leads are places to look, not findings.

## 3. Look and use

**Open every screenshot in scope.** A montage is fine for comparing pages; read text at full size. In full-page phone screenshots the tab bar appears partway down. That comes from the screenshot.

**Then use the app.** Screenshots miss most confusing behaviour. Import `openPage` and `visit` from `scripts/app.mjs` to write short scripts. In scope, cover:

- The two or three things people come to do, from start to end. Count the steps and note where you had to guess.
- Every menu, dialog and form: open it, submit it empty, submit it wrong, cancel it with changes made, and save it.
- States: empty, one, many, loading, failed, offline, not found, and no permission.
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
| Text is hard to read | The measured ratio: below 4.5:1, or 3:1 for large text. |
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

Severity follows the repository's labels: `p1` blocks a main task or risks data, `p2` misleads or disrupts, `p3` is minor or cosmetic. `p0` is for data loss.

**Screenshots** may contain only seeded data.

## 6. Issues, only if asked

The repository is public, so filing issues is the user's decision. When asked: one epic for each step of the order of fixes (label `epic`) and one sub-issue for each finding (a severity label). Put Where, Problem, Fix and "Done when" in each. Do a dry run first, and search for duplicates. Fixing is separate work, with the `plan-review-pr-fix-merge` skill.
