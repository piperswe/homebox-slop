# AI settings usability

Screenshots of Collection → Tools → AI settings before and after the usability fixes, taken with Chromium against the same local database. `before-*` uses the page as it was on `main`; `after-*` uses this branch. Each file name ends with the viewport width in CSS pixels (1440 or 390). Files ending in `-night` use the Night theme.

| View | Before | After |
| --- | --- | --- |
| Entry point on Tools | `before-tools-*.png` | `after-tools-*.png` |
| Overview | `before-overview-*.png` | `after-overview-*.png` |
| Connections | `before-connections-*.png` | `after-connections-*.png` |
| Model profiles | `before-profiles-*.png` | `after-profiles-*.png` |
| Assignments | `before-assignments-*.png` | `after-assignments-*.png` |
| Usage and costs | `before-usage-*.png` | `after-usage-*.png` |
| Search index | `before-search-index-*.png` | `after-search-index-*.png` |
| Review changes | `before-review-*.png` | `after-review-*.png` |

Notes:

- The viewport was made as tall as the page so that one image shows a whole tab. The bar with **Save draft**, **Review changes** and **Roll back** is fixed to the bottom of the window in normal use.
- The `before-*` images show a "29 warnings" pill at the bottom right. That is the development server's overlay, not part of the app.
- The database changed between the two sets (revision 15 before, revision 49 after) because an independent audit published test revisions in between.
