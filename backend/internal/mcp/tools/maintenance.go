package tools

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"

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
				status, _ := getString(args, "status")
				entries, err := env.Repos.MaintEntry.GetAllMaintenance(ctx, sc.GID, repo.MaintenanceFilters{Status: repo.MaintenanceFilterStatus(status)})
				if err != nil {
					return nil, err
				}
				slices.SortFunc(entries, compareScheduled)
				page, _ := getInt(args, "page")
				page = max(1, page)
				size, ok := getInt(args, keyPageSize)
				if !ok || size < 1 || size > 500 {
					size = 50
				}
				// Bound the page before multiplying to avoid integer overflow.
				start := len(entries)
				if page-1 <= len(entries)/size {
					start = (page - 1) * size
				}
				end := min(start+size, len(entries))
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
				date, err := time.Parse(time.DateOnly, raw)
				if err != nil || date.Year() < 1 || date.IsZero() || date.After(time.Now()) {
					return nil, NewStructuredError(errCodeValidation, "completedDate must be a nonzero YYYY-MM-DD no later than today in UTC")
				}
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
