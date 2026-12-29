package tools

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

const (
	keyPageSize              = "pageSize"
	maintenanceCompletedDate = "completedDate"
	maintenanceEstimatedCost = "estimatedCost"
	maintenanceActualCost    = "actualCost"
)

func maintenanceTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "maintenance_query",
			Description: "List group maintenance including archived items, ordered by scheduled date (undated last), then entry ID. Scheduled includes future completedDate values. Collect all pages before changing entries.",
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"status":    propEnum("Filter by completion status (default both)", "scheduled", "completed", "both"),
				"page":      propInt("Page number (default 1)", intPtr(1), nil),
				keyPageSize: propInt("Entries per page (default 50)", intPtr(1), intPtr(500)),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				page, size, offset, err := inventoryPage(args, 500)
				if err != nil {
					return nil, err
				}
				status, _ := getString(args, "status")
				entries, err := env.Repos.MaintEntry.GetAllMaintenance(ctx, sc.GID, repo.MaintenanceFilters{Status: repo.MaintenanceFilterStatus(status)})
				if err != nil {
					return nil, err
				}
				slices.SortFunc(entries, compareScheduled)
				start := min(offset, len(entries))
				end := start + min(size, len(entries)-start)
				return map[string]any{
					"page": page, keyPageSize: size, keyTotal: len(entries),
					"entries": entries[start:end], "hasMore": end < len(entries),
				}, nil
			},
		},
		{
			Name:        "items_maintenance_update",
			Description: "Edit an existing maintenance entry by UUID. Only supplied fields change. Set a date to null to clear it; leave at least one date. Cost is in the collection currency.",
			Write:       true,
			StrictNulls: true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"id":                     propSafeID("Maintenance entry UUID, not the item UUID"),
				"name":                   propStr("New name; nonblank and at most 255 UTF-8 bytes"),
				keyDescription:           propStr("New notes; empty text clears the notes"),
				"cost":                   propNum("Legacy amount in the collection currency"),
				maintenanceEstimatedCost: propNullableNum("Planned estimate in the collection currency, or null to clear"),
				maintenanceActualCost:    propNullableNum("Actual expense in the collection currency, including zero, or null to clear"),
				"scheduledDate":          propNullableStr("Scheduled date (YYYY-MM-DD), or null to clear"),
				maintenanceCompletedDate: propNullableStr("Completion date (YYYY-MM-DD), or null to clear"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				patch, err := maintenancePatch(args)
				if err != nil {
					return nil, err
				}
				entry, err := env.Repos.MaintEntry.Patch(ctx, sc.GID, id, patch)
				if ent.IsNotFound(err) {
					return nil, NewStructuredError(errCodeNotFound, "maintenance entry not found")
				}
				if errors.Is(err, repo.ErrBookedMaintenance) || errors.Is(err, repo.ErrStructuredMaintenance) {
					return nil, NewStructuredError(errCodeConflict, err.Error())
				}
				var requestError *validate.RequestError
				if errors.As(err, &requestError) && requestError.Status == http.StatusBadRequest {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				return entry, err
			},
		},
		{
			Name:        "items_maintenance_complete",
			Description: "Mark a maintenance entry complete without changing its schedule, cost or notes. Fails on any existing completion date, including future dates.",
			Write:       true,
			Annotations: &ToolAnnotations{},
			InputSchema: schemaObj(map[string]any{
				"id":                     propSafeID("Maintenance entry UUID, not the item UUID"),
				maintenanceCompletedDate: propStr("Actual completion date (YYYY-MM-DD), no later than today in UTC"),
			}, "id", maintenanceCompletedDate),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				raw, _ := getString(args, maintenanceCompletedDate)
				if !garage.ValidServiceDay(raw) || raw > time.Now().UTC().Format(time.DateOnly) {
					return nil, NewStructuredError(errCodeValidation, "completedDate must be YYYY-MM-DD from year 0100 through today in UTC")
				}
				date, _ := time.Parse(time.DateOnly, raw)
				actual, changed, err := env.Repos.MaintEntry.Complete(ctx, sc.GID, id, types.DateFromTime(date))
				if ent.IsNotFound(err) {
					return nil, NewStructuredError(errCodeNotFound, "maintenance entry not found")
				}
				if errors.Is(err, repo.ErrBookedMaintenance) || errors.Is(err, repo.ErrStructuredMaintenance) {
					return nil, NewStructuredError(errCodeConflict, err.Error())
				}
				if err != nil {
					return nil, err
				}
				result := map[string]any{"id": id, maintenanceCompletedDate: actual}
				if !changed {
					return nil, NewStructuredError(errCodeConflict, "maintenance entry already has a completion date", result)
				}
				return result, nil
			},
		},
	}
}

func maintenancePatch(args map[string]any) (repo.MaintenanceEntryPatch, error) {
	var out repo.MaintenanceEntryPatch
	if name, ok := getString(args, "name"); ok {
		out.Name = &name
	}
	if text, ok := getString(args, keyDescription); ok {
		out.Description = &text
	}
	if amount, ok := getFloat(args, "cost"); ok {
		out.Cost = &amount
	}
	for key, destination := range map[string]*repo.OptionalMaintenanceCost{
		maintenanceEstimatedCost: &out.EstimatedCost, maintenanceActualCost: &out.ActualCost,
	} {
		value, included := args[key]
		if !included {
			continue
		}
		destination.Present = true
		if value != nil {
			amount, ok := getFloat(args, key)
			if !ok {
				return out, NewStructuredError(errCodeValidation, key+" must be a number or null")
			}
			destination.Value = &amount
		}
	}
	for field, destination := range map[string]**types.Date{
		"scheduledDate": &out.ScheduledDate, maintenanceCompletedDate: &out.CompletedDate,
	} {
		value, included := args[field]
		if !included {
			continue
		}
		date := types.Date{}
		if value != nil {
			raw, ok := value.(string)
			if !ok || !garage.ValidServiceDay(raw) {
				return out, NewStructuredError(errCodeValidation, field+" must be YYYY-MM-DD or null")
			}
			date = types.DateFromString(raw)
		}
		*destination = &date
	}
	return out, nil
}

func compareScheduled(a, b repo.MaintenanceEntryWithDetails) int {
	left, right := a.ScheduledDate.Time(), b.ScheduledDate.Time()
	if left.IsZero() != right.IsZero() {
		if left.IsZero() {
			return 1
		}
		return -1
	}
	if order := left.Compare(right); order != 0 {
		return order
	}
	return bytes.Compare(a.ID[:], b.ID[:])
}
