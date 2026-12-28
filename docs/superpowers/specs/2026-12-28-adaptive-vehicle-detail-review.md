# Adaptive item detail — review record

## Revision 2 · Inventory, Garage and Cable Library

**Approved for implementation planning** by `claudeAgent/claude-fable-5-2` with no blocking findings. The reviewer confirmed that the [revision 2 PRD](2026-12-28-adaptive-vehicle-detail-prd.md) incorporates all six product decisions and the six recommendations from revision 1. The review covered the vehicle and cable workflows, story assignments, milestone dependencies, acceptance figures and repository references at `b0b0e09fe`.

Reviewed PRD SHA-256 `9a263f15da36284eaa24dbf3430a91726ad5af0e0fc5e81ead8477c505748506`

| Confirmed decision | Implementation and acceptance references |
| --- | --- |
| One header Edit action | §2 and §4, US04 and US29, M1–M2 |
| Readable vehicle history and ordinary inventory edits when Garage is disabled | §3, A11 and A14 |
| Atomic item and profile Save | §5, US04 and US32, M2 and A12. Supersedes the earlier partial-save proposal. |
| Issues and inspections on eligible ordinary items | US13–14 and US30, M6 and A13. Supersedes the earlier menu-only entry. |
| Detect likely invoice duplicates and require confirmation | US27, M7 and A08 |
| One capability-based shell with both vehicle and cable layouts | US29 and US31–38, M1, M8–M11 and A14–A18 |

### Revision 2 follow-up notes

The reviewer raised the following nonblocking suggestions. These are implementation planning notes, separate from the approved PRD and the six confirmed product decisions.

| Milestone | Follow-up |
| --- | --- |
| M0 · Eligibility | Ensure setup eligibility and errors cannot disclose a hidden cable profile. Define ordinary-item issue eligibility for quantity and supply-tracked stock independently of vehicle setup. Specify a safe fallback layout for conflicting legacy profiles. |
| M1 · Navigation | Specify where a bare legacy Garage link lands for items without profiles, how the sidebar remembers list origin, where cable setup appears and how ordinary items handle `?tab=files`. |
| M1–M2 · Enrollment and Save | Clarify when setup uses the atomic editor command. Distinguish M2 cable rollback and replay tests at the API level from the editor workflow delivered in M8. |
| M7 · Invoices | Define the minimum matching rule and candidate limit so A08 can exercise both likely duplicates and false matches deterministically. |
| M8 · Phone layout | Evaluate grouping secondary inventory sections under More on cables with many applicable tabs. Keep every section reachable by keyboard and direct link. |
| M11 · Retirement | Name the post-acceptance exit check for removing the legacy renderers and rollout control while retaining redirects. |

## Revision 1 · Vehicle-only baseline

**Approved for implementation planning** on 28 December 2026 by `claudeAgent/claude-fable-5-2`. This verdict applied only to the original vehicle PRD checked against the mockup, Garage documentation and code at `b0b0e09fe`.

Reviewed PRD SHA-256 `d56562c5d63a1463689da6afa05d7ec3f1561c891f7c32af8744913d7edb9cd4`

### Disposition of nonblocking recommendations in revision 2

| Recommendation | Resolution in the updated plan |
| --- | --- |
| Customer-safe issue history | US13 and A03 retain the [allowlisted facts](../../../backend/internal/data/repo/repo_issue_views.go) and [pagination](../../../frontend/components/Garage/IssuePanel.vue). |
| Legacy page retirement | M11 keeps the [legacy renderer](../../../frontend/pages/garage/[id].vue) and original cable panel available for rollback until verification, then retains permanent route compatibility. |
| Ordinary item issue URL | §4 uses `/item/{id}?tab=issues` and US30 makes it a first-class tab. |
| Sidebar behavior | §4 retains [sidebar](../../../frontend/layouts/default.vue) selection for in-app Garage and Library origins and uses inventory context for fresh direct links. |
| Candidate API changes | §5 and M0 identify capability, permission, activity, summary, revision and atomic edit contracts. |
| Product decisions | The user resolved all five original questions and expanded the architecture to include cable delivery. Performance baselines remain an engineering check in M0. |
