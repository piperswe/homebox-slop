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
	overdue.Usage.LowerBound = true
	rows := []garage.ServicePlanProgress{future, overdue, progress("tires", garage.ScheduleOverdue)}
	var result ItemDetailContext
	result.SetUpcoming(ServiceScheduleSnapshot{Upcoming: garage.UpcomingService(rows)})
	require.Len(t, result.NextWork, 2)
	require.Equal(t, "brakes", result.NextWork[0].Name)
	require.Empty(t, result.NextWork[0].Remaining)
	require.Equal(t, "180", result.NextWork[1].Remaining)
	require.False(t, result.WorkLimited)
	rows = append(rows, progress("oil", garage.ScheduleOverdue), progress("belts", garage.ScheduleOverdue))
	result = ItemDetailContext{}
	result.SetUpcoming(ServiceScheduleSnapshot{Upcoming: garage.UpcomingService(rows)})
	require.Len(t, result.NextWork, 3)
	require.True(t, result.WorkLimited)
}
