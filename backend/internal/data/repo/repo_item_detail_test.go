package repo

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

func TestDetailWorkPriority(t *testing.T) {
	progress := func(name string, state garage.ScheduleState) garage.ServicePlanProgress {
		return garage.ServicePlanProgress{RuleName: name, ServiceIntervalProgress: garage.ServiceIntervalProgress{
			RuleID: uuid.New(), State: state, Target: garage.ServiceTarget{Operation: name},
			Usage: &garage.ServiceUsageProgress{Remaining: "180", Unit: "mi"},
		}}
	}
	future := progress("inspection", garage.ScheduleUpcoming)
	future.Usage.ProjectedDueDate = "2026-12-28"
	overdue := progress("brakes", garage.ScheduleOverdue)
	overdue.Usage = &garage.ServiceUsageProgress{Threshold: "5000", Elapsed: "5500", Unit: "mi", LowerBound: true}
	overdue.Reasons = []string{"usage_threshold_exceeded"}
	groups := garage.UpcomingService([]garage.ServicePlanProgress{overdue, future})
	require.Len(t, groups, 2)
	groups[0].Reasons[0].Decision = &garage.ServiceOccurrenceDecision{Kind: garage.ServiceSnooze}
	var mixed, deferred ItemDetailContext
	mixed.SetUpcoming(ServiceScheduleSnapshot{Upcoming: groups})
	require.Len(t, mixed.NextWork, 1)
	require.Equal(t, "inspection", mixed.NextWork[0].Name)
	deferred.SetUpcoming(ServiceScheduleSnapshot{Upcoming: groups[:1]})
	require.Empty(t, deferred.NextWork)
	require.True(t, deferred.WorkDeferred)
	rows := []garage.ServicePlanProgress{future, overdue, progress("tires", garage.ScheduleOverdue)}
	var result ItemDetailContext
	result.SetUpcoming(ServiceScheduleSnapshot{Upcoming: garage.UpcomingService(rows)})
	require.Len(t, result.NextWork, 2)
	require.Equal(t, "brakes", result.NextWork[0].Name)
	require.Equal(t, overdue.Usage, result.NextWork[0].Usage)
	require.Equal(t, overdue.Reasons, result.NextWork[0].Reasons)
	require.Empty(t, result.NextWork[0].Remaining)
	require.Equal(t, "180", result.NextWork[1].Remaining)
	require.Equal(t, "180", result.NextWork[1].Usage.Remaining)
	require.False(t, result.WorkLimited)
	rows = append(rows, progress("oil", garage.ScheduleOverdue), progress("belts", garage.ScheduleOverdue))
	result = ItemDetailContext{}
	result.SetUpcoming(ServiceScheduleSnapshot{Upcoming: garage.UpcomingService(rows)})
	require.Len(t, result.NextWork, 3)
	require.True(t, result.WorkLimited)
}
