# Classic vehicles and component service history

This extends the [Garage delivery plan](2026-12-25-garage.md). Use the same milestone PRs and release gates. Apply these capabilities to any suitable item regardless of age. A rider who just wants to log a ride or replace a chain should never need to inventory an entire bike.

## A bike with a mixed build

A rider adds a used mountain bike, knows the frame model, and has no reliable year or original build sheet. They choose **Add component**, select **Fork**, and enter the model code from the fork. The owner can also record a generic suspension fork when the markings are missing. Only a confirmed matching revision can suggest a model-specific schedule. The rider can always create a personal one.

The rider adds a wheelset already in Homebox, records a chain replacement without creating a stock item, and saves a photo of the fork label. The build view shows the fork, wheelset, and chain. Selecting the fork shows service and usage across its entire life. Selecting the bicycle shows work while that fork was fitted. A fork transfer keeps the old bike's invoice on the old bike. A reminder opens against the fork in its new location.

## Records and boundaries

| Record | Purpose | First milestone |
| --- | --- | --- |
| Equipment target | A named role and optional position on an item, such as fork, rear hub, or front brake. A stable collection-owned ID distinguishes recurring work on that role. | M3 |
| Component model revision | A versioned catalog definition with manufacturer, model code, era, version, specifications, interfaces and source. Allow a local custom definition. | M16 |
| Build specification | A sourced factory equipment suggestion for a variant, position, size and market. Keep multiple options when builds varied. Store the owner's observed specification separately, with effective dates and confidence. | M16 |
| Physical component | An existing single-unit Homebox item with optional model link, serial, purchase, prior usage and documents. Create or link only on request. | M6 |
| Installation | A dated relationship from a physical component to its host and position. It records service lines, start and end readings and any adapter. The open relationship determines the current host. | M6 |
| Compatibility evidence | A directional substitute or interface match with specific revisions, constraints, adapter requirements, evidence and review state. | M6 |
| Restoration project | An ordered set of tasks scoped to an item, linking issues, visits, parts, evidence and estimates. | M9 |

Use typed foreign keys. In M3 and M4 let service lines and rules target either the whole item or a role belonging to it. M16 adds observed model revisions to roles. M6 adds an optional physical identity via Installation. Retain the applicable target and revision on completed work. Permit several lines to point to one part and one invoice without copying the visit. Adopted revisions survive catalog updates and offline restore. Keep the existing collection checks, audit, deletion guards, UI, REST, MCP, export and migration requirements for each increment.

## Milestone changes

### M1 and M2 — Identity and counters

- [ ] Accept unknown model year, uncertain generation, custom builds and missing or short identifiers. Support a bike known only by its frame. Preserve original spelling and leading zeroes. Record the original market separately from where the vehicle is now used. A chassis, engine and frame can have different numbers. Add numbered removable parts in M6.
- [ ] Test five-digit counter rollover, replacement and unknown prior rollovers. Ask which happened. Show observed and known accumulated usage separately. Never infer lifetime mileage from age. Track riding hours, distance, engine hours and cycles independently. A rebuild creates a new service baseline without zeroing chassis, engine or component lifetime readings.

### M3 and M4 — Service and inspection

- [ ] Use a quick role picker. Only offer relevant operations. Include carburetor synchronization, ignition points, valve clearance, grease points, compression tests, rotary engine observations, shared and separate fluid circuits, final drives, internal gear hubs, bearing service, wheel truing, cables, chain wear, suspension and e-bike systems. Support grouped major services with independently satisfied lines. One shared fluid change must not produce two charges.
- [ ] Record condition, measurements, method and units separately from action. An inspection can request follow-up. It cannot count as a replacement. Preserve unknown baselines on used equipment. A service on one fork leg, brake position or engine must not reset another. Treat separate rebuild and routine service counters independently.
- [ ] Support repeatable seasonal storage and return-to-use checklists, including user-defined tasks. Record storage dates. Suppress riding prompts during storage, retain elapsed calendar deadlines and show outstanding work on return. Preserve completed tasks when a season changes. Keep storage distinct from sale, archive and the emergency stop.

### M16 — Catalog and matching

- [ ] Use the existing classic automobile, motorcycle, scooter, moped, bicycle and component research. Defer additional source collection to the [catalog backlog](2026-12-26-garage-catalog-backlog.md). Track each research hint as resolved, alias, partial, conflicting or unsupported. Classify engine families, technologies and individual models separately. Preserve distinct non-US editions for imports. Do not require a VIN lookup.
- [ ] Reconcile research inventories for cars, two-wheelers and components into versioned, redistributable records. Count a repeated hint such as Trek 970 only once across segments. Report per-year identity coverage separately from sourced factory builds, verified component guidance and verified vehicle schedules. Include an explicit unknown-year category. Keep the 2000–2009, 2010–2019, 2020–present and pre-2000 cohorts visible. Include manual-only listings when identity is supported but schedules are unavailable.
- [ ] Let the owner compare factory, as acquired and current builds. Ask for model markings or other missing details. Never assume every part of a named groupset is still fitted. Mixed drivetrains, frame-only sales, aftermarket forks and engine swaps keep the vehicle identity. Show applicable frame guidance once, then add confirmed equipment guidance. Explain conflicts and obtain a choice before adopting alternatives covering the same task. Never silently combine conflicting intervals.
- [ ] Cover bicycle wheel and tire bead seat diameter, axle and spacing, brake mounts, freehub, cassette, chain and shifting systems, bottom bracket shell and spindle, steerer and headset, suspension and e-bike system revisions. Preserve original units and standards. A matching dimension alone cannot establish interchangeability. Archive confirmed evidence and custom settings without bundling third-party manuals.

### M5 through M7 — Reminders, parts and wheels

- [ ] Distinguish tasks that stay with the host or position from tasks following a physical part. M5 handles the former. M6 makes transfer and replacement show a preview of affected tasks, appointments and reminders. Keep delivered occurrences stable. Re-evaluate future prompts for both hosts, including any proposed template that no longer fits.
- [ ] Promote a simple observed part to inventory without inventing its install date. Ask which earlier events belong to it. Record previously accumulated use, unknown gaps and original equipment status. Permit a retired original to be stored and refitted, or a replacement to move to another vehicle. A different physical part starts its own history even if it has the same model code.
- [ ] Use non-overlapping installation periods and confirmed host deltas. Calendar aging continues on the shelf when specified by the rule. Support nested assemblies such as a hub on a wheel on a bike, including independent replacement. Prevent cycles, multiple active hosts and counting the same ride twice. M7 reuses these records for alternate wheelsets, tubes, tires and sealant.
- [ ] Show documented substitutes, known incompatibilities, conditional fits and unknowns. Keep owner observations distinct from published evidence. Do not infer reverse compatibility or transitive matches. Allow a custom installation to be recorded without presenting it as approved.

### M8 through M11 — Ownership and restoration

- [ ] M8 links service literature, receipts, build sheets and photos to the relevant model revision, physical item or event. Preserve photos of original paint, identification plates and removed parts. Record previous-owner claims, matching-number claims and originality with source, date precision and confidence. Separate original, restored, period-correct, modified and unknown. Do not infer authenticity from identical strings.
- [ ] M9 adds restoration projects to the existing issue and visit workflow. Track teardown, labeled storage locations, parts wanted, sourcing, work in progress, reassembly and verification. Include before/after evidence, partial completion, blocked tasks and reversible changes. Permit a project without a fault. Avoid generating maintenance history until work is performed.
- [ ] M10 rolls up project budgets, commitments and actuals separately. Count each paid allocation once. A transfer, refit or use of a previously purchased spare does not create a second expense. Include optional build history, provenance and retained originals in the buyer report. Default to hiding personal details, full identifiers, private notes and attachments. Preview redaction.
- [ ] M11 may propose component codes and historical events from owner-supplied photos or invoices through the existing opt-in review flow. Require confirmation before changing a build, matching a part or adopting a schedule. Manual use remains complete offline.

## M13 acceptance scenarios

1. Confirm a five-digit counter moving from 99,980 to 00025 represents 45 miles after one rollover. Record an engine swap. Preserve chassis mileage, engine identity, prior owner uncertainty and the old engine's shelf location.
2. On a motorcycle, record a valve inspection, carburetor work and a rebuild in one visit. Retain separate effects and a single paid total. Store the bike for winter, let a calendar deadline pass and return it to use without duplicate alerts.
3. Transfer a fork after 30 confirmed hours on one bike. Log 12 hours on another. Show 42 known hours and 8 remaining on a user-defined 50-hour interval. Missing prior usage must stay visible. Service it once and verify the old host receives no new service credit or cost.
4. Swap a wheelset, replace only its rear hub and refit the original wheelset. Keep each tire, wheel and hub's history independent. Reject an overlapping installation and undo a mistaken transfer. A conflicting standard stays unresolved.
5. Restore a mixed-build bicycle with unknown year and a project involving stored originals on both databases. Verify source revisions, role and part references, catalog overrides, usage gaps, costs, redacted buyer report and collection isolation without network access.
