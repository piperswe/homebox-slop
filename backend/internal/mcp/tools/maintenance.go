package tools

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

const keyPageSize = "pageSize"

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
			Name:        "items_maintenance_complete",
			Description: "Mark a maintenance entry complete without changing its schedule, cost or notes. Fails on any existing completion date, including future dates.",
			Write:       true,
			Annotations: &ToolAnnotations{},
			InputSchema: schemaObj(map[string]any{
				"id":            propSafeID("Maintenance entry UUID, not the item UUID"),
				"completedDate": propStr("Actual completion date (YYYY-MM-DD), no later than today in UTC"),
			}, "id", "completedDate"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				raw, _ := getString(args, "completedDate")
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
				result := map[string]any{"id": id, "completedDate": actual}
				if !changed {
					return nil, NewStructuredError(errCodeConflict, "maintenance entry already has a completion date", result)
				}
				return result, nil
			},
		},
	}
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
