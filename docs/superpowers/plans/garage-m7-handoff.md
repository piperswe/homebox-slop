# Garage M7 integration contract

## Mounted distance

Call `(*repo.GarageRepository).ComponentUsageWithOptions` with the collection ID, physical inventory item ID, `garage.Distance`, an optional exact meter name, a display unit, the cutoff instant and `garage.MountedUsageOptions`. Use an empty meter name to select the primary distance meter or the only distance meter on each host. M7 recognizes registered wheel assemblies in the existing replay and follows the host chain.

`MountedUsageOptions.From` optionally supplies a lower `garage.UsagePoint` for a warranty term. Its order refers to the installation timeline. At a physical fit or rotation boundary, existing linked evidence remains available. For other same-day cutoffs, a timed reading and a timed cutoff can establish the boundary. An ambiguous or straddling delta contributes no distance and leaves a gap. Supply the end of the local calendar day as the upper cutoff for a term defined by dates.

- `KnownNormalized` is the confirmed amount as an exact rational in `NormalizedUnit`, which is `km` for distance. An empty amount means no measured delta was found. The string `0` is a confirmed zero. `Known` is the display amount rounded in the requested `Unit`.
- `MeasuredThrough` is the collection-local calendar date of the last observation contributing to the amount. `Through` is the query cutoff. An empty `MeasuredThrough` means the window has no confirmed delta.
- `GapPeriods` identifies uncertain portions of the requested mounted window. `StoredPeriods` identifies confirmed detached intervals on passive assemblies. Gaps and missing quantities must remain visible when evaluating a limit.
- `Prior` describes recorded starting use before the tracked fitments. It remains independent of the measured window. Never add it to a term unless the contract and its evidence explicitly require it.

## Legacy terms for M8 adoption

`garage_wheel_items.id` identifies a source record. The corresponding `item_id` is the physical inventory item that owns it. Both are typed identities remapped by the collection archive. Adoption should record the source once through the coverage write path and keep the association to the same physical item after transfers, rotations or storage.

The optional `warranty_distance` and `warranty_unit` fields are a paired exact decimal and `mi` or `km`. `warranty_months` records a relative duration in months, with zero representing absence. `warranty_notes` preserves reported terms or exclusions, including notes-only records. A source may contain either limit, both limits, notes alone, or any combination. An omitted term makes no eligibility claim. Require confirmation for the issuer, effective date, mileage basis, baseline, inclusive expiry and claim evidence. Purchase and manufacture fields describe separate events.
