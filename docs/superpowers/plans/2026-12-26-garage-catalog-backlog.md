# Garage catalog research backlog

**Decision, 26 December 2026.** Freeze research at r1 plus r2. Additional source gathering, expansion and independent review of the remaining candidates are deferred. The [M16 implementation](2026-12-25-garage.md) can ship a smaller verified subset. Keep unsupported vehicles usable with manual maintenance and editable personal plans.

## What the current data covers

The [family and model-year gap list](2026-12-26-garage-catalog-gaps.csv) records the curated US shortlist across 98 makes. It is a research index. It does not establish which vehicles were sold in a particular year.

| Kind | Shortlisted families | Partial schedule evidence | Schedule needed | US identity needed |
| --- | ---: | ---: | ---: | ---: |
| Automobile | 424 | 135 | 182 | 107 |
| Motorcycle | 152 | 31 | 27 | 94 |
| Bicycle | 258 | 19 | 58 | 181 |
| Total | 834 | 185 | 267 | 382 |

Partial evidence means at least one configuration has some model-specific service evidence. It does not cover every operation, engine, trim, market or year. The year column lists only observed US identity years lacking model schedule evidence. A blank means no dated gap was recorded, which can also happen when dates are unknown. For example, a family with a blank year column and “US identity needed” still needs a dated US listing.

The original archive has 31,115 candidate rules and 3,473 profiles. The second pass added 1,193 new corroborations of existing rules, 172 independently checked additions and 86 checked corrections. These are different kinds of evidence. Do not add the totals together as a count of ready-to-ship recommendations. Neither snapshot grants production approval.

## Current release boundary

- Use the frozen evidence, correction records and exclusions together. Keep all 98 excluded original rule IDs blocked, even if a separate review supported one. A correction needs its own identity, selector and evidence.
- Ship only facts with independent source support, appropriate redistribution terms, exact applicability and a supported trigger and operation. Match the confirmed installed part for component guidance. Preserve source references, original units and user overrides. Leave ambiguous results out of automatic suggestions.
- Validate the offline catalog and publish coverage for what actually ships. Missing evidence can be reported without blocking the rest of Garage. Do not fetch more data to satisfy an example in the plan.

## Deferred research, in priority order

1. **Fill identity gaps.** Start with the 382 families lacking an exact US identity source. Prioritize motorcycles and bicycles, especially older years. Resolve aliases, rebadges, model codes, chassis families and non-US imports. Cross-check year assignments against manufacturer editions. Keep undated records undated and investigate the 35 malformed make labels excluded from r2.
2. **Find missing schedules.** For the 267 identified families without model-specific evidence, locate US maintenance booklets and owner manuals. Then address missing years and variants in the 185 partially supported families. Cover 2000 onward where documented. Include severe use, first service, drivetrains and electric variants. Revisit the 2023 Sierra HD, later Mitsubishi models and gaps in Porsche, Jaguar and Land Rover coverage.
3. **Reconcile exceptions.** Resolve the conflicting Polestar 4 first-service guidance and Laredo coolant evidence. Check the Dodge Journey and related engine-specific tables, Ram diesel hour limits and KLR650 ABS selectors against the correct editions. Keep 12 corrections requiring an alert or reset baseline and two requiring configuration evidence on hold. A response window after an alert must not become a recurring mileage interval.
4. **Verify fitted equipment.** Expand component codes, revisions, interfaces and service evidence. Preserve separate sources for original builds and component instructions. The six independently checked bicycle component records span three families. Require owner confirmation of the installed part, especially after fork, brake or drivetrain swaps.
5. **Continue classic coverage.** Revisit unresolved entries among the 200 car and 458 motorcycle, bicycle and component hints, including the 72 later identity updates. Distinguish evidence of existence from service guidance. Keep original-market applicability for imports. See the [classic vehicles plan](2026-12-26-garage-classics.md).
6. **Review and publish a later revision.** Prioritize remaining unreviewed candidates by family coverage. Recheck original units, edition, page, operating conditions, exclusions and service effects. Review source terms and attribution separately for each dataset. Keep restricted materials and manual scans out of releases. Test conflicting selectors and superseded corrections, then report coverage changes by family and year.

## Reproducibility

The following SHA-256 digests identify the internal research handoffs. The working datasets are separate from the shipped catalog. Preserve these inputs and generate a new revision for later work.

| Artifact | SHA-256 |
| --- | --- |
| r1 compressed candidate archive | `7323928d9eca9d62e86c3dd88d68e93c57de239cdef0263dac09c3c93f1150b5` |
| r1 handoff manifest | `ad5cedbbcab06ea0f4259fb6cf2a916744f10181eb17a7d261a6a73da0fd1af8` |
| r2 handoff manifest | `bb4e330cfedaa1a907dee36a008b2a382bca9ed8ee6fe7d28ec39c8135517970` |
| r2 priority coverage used to derive the CSV | `7506d1a54f39832184fed1e451324d2fcc7d79809a967897c99ba44be7ad83de` |
