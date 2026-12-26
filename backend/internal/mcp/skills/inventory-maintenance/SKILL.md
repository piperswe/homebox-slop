---
name: inventory-maintenance
description: Review Homebox service history, due maintenance and warranty expirations, research service intervals, schedule work or mark an existing maintenance entry complete.
---

# Review service and warranty dates

Use the [Homebox conventions](references/conventions.md) for scope and writes. Establish the as-of date, time zone and requested horizon.

For Garage plans, use `vehicles_component_status` for one item or `vehicles_upcoming_maintenance` for the active collection. Follow the item cursor through the requested scope. Keep each plan's measured trigger, missing baseline, forecast, and snooze or skip decision distinct from dated Maintenance entries. Read the current operation and its exact equipment role before changing rules. Preview with `vehicles_service_rule_preview`, then capture the owner's confirmation when writing a revision. Use the occurrence key for `vehicles_service_decision_apply` and link qualifying event or storage work with `vehicles_service_checklist_complete`.

Use `vehicles_service_appointments` to list Garage bookings, or pass the appointment UUID as `recordId` to read one. Book work together with `vehicles_service_appointment_save` using the current occurrence keys, or use the appointment's ID and revision to reschedule it. Record the actual visit with `vehicles_service_appointment_preview` and `vehicles_service_appointment_complete`. For each performed target, select the qualifying line in the visit. Omitted targets return to the schedule. Confirm with the owner before using `vehicles_service_appointment_cancel`.

1. For group service use `maintenance_query` with `status` of `scheduled`, `completed` or `both`. Increment `page` while `hasMore` and collect all pages before writing. Restart at page 1 after changes. Join `itemID` to `items_batch_get` and check archived and sold status. For one item or older clients use `items_maintenance_list` per item, enumerating the requested inventory first.
2. Compare `scheduledDate` to the horizon. Separate undated work and entries with a future `completedDate`. The latter appear as scheduled but already have a completion date. Review `inventory_query` in full view for `warrantyExpires`, lifetime flags and terms. Distinguish unknown dates from expired coverage. Check receipts or warranty attachments if needed.
3. Derive suggested intervals from the exact model's manufacturer schedule and the last documented service. Cite edition, page and assumptions. Leave usage-based work unresolved if meter readings are missing. Report overdue, upcoming, uncertain and warranty items separately, with item and entry IDs.
4. For requested changes re-read the history and avoid duplicate schedules. Use `items_maintenance_create` with the item ID, name and a scheduled or completed date for ordinary Maintenance. To close an ordinary entry, use `items_maintenance_complete` with the **entry** ID and actual `completedDate` in YYYY-MM-DD, no later than today UTC. Never substitute a different day. On conflict check the recorded date. Verify the log after writing.
5. If completion is unavailable, report the open entry. A separately authorized completed record leaves the original scheduled row open and reminders may continue. Never silently delete it.

For a group-wide list of scheduled work, start at the first page.

```json
{"name":"maintenance_query","arguments":{"status":"scheduled","page":1,"pageSize":50}}
```
