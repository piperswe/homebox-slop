# Garage M4 integration contract

M4 adds the paired `20261231000008_service_schedules.sql` migration and collection archive version 6. The immediate prerequisite is M3 migration 07 and archive version 5. M4 does not change service visit identity, allocation, cost, or meter history.

## Ownership and transaction seams

- `garageHistoryCount` counts `schedule_plans`, `schedule_contexts`, and `schedule_condition_reports` owned by the item. `schedule_rules`, immutable `schedule_rule_revisions`, `schedule_rule_limits`, `schedule_decisions` and `schedule_completions` are owned transitively. These are equipment records even when the item has no vehicle profile.
- Direct item-level creation paths are `GarageRepository.SaveSchedulePlan`, `CloneSchedulePlan`, `SaveScheduleContext`, and `SaveScheduleCondition`. Rule revision, decision, and completion writes require a scoped existing plan or context. Each command runs within `GarageService.Command` and resolves a single-unit non-location item with `checkedScheduleItem`. M6 can extend that shared guard and `ValidateRestoredSchedules` with mutual exclusion against disposable supply history.
- Schedule revisions reference an optional M3 `equipment_roles.id` on the same host. The role anchors a position even when the hardware changes. Whole-item rules have no role. M6 can add an installation-specific qualifier without treating an equipment role as a physical item or assigning a new identity to prior service lines.
- A linked event or checklist completion references the M3 service line, immutable rule revision, context ID and session. It reads the current line's target, effect, and effective date within the accepted completion window. The FK removes the link if M3 deletes the line. M3 reconciliation preserves the line ID, and magnitude corrections keep the reading identity. An unrelated edit or invoice allocation correction creates no new completion.
- Deletion of an item removes its M4 plans, contexts and condition reports before M3 service history, equipment roles and meters. A service-only wipe invalidates removed line associations while keeping schedules on surviving items. The archive registry includes every M4 table and replays/remaps every FK before validating the restored scope.

## Status consumers

- `GarageService.ServiceSchedules` returns item plans, their revisions, equipment status and occurrence keys in a collection snapshot. `GarageService.ServiceUpcoming` pages active collection items with batched evidence reads and excludes paused, disabled and former work from live prompts. The same services back REST and MCP.
- Status includes separate actual conditions, calendar and usage triggers, measurement age, forecast and owner decisions. A snooze or skip applies to one occurrence and revision. Rule revisions and corrected service history are replayed on demand. M5 can consume occurrence identity, reasons and decisions without inventing completion or adding derived entries to Maintenance totals.
