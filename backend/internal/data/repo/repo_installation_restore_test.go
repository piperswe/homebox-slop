package repo

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

func TestRestoredInstallationRevisionChecks(t *testing.T) {
	for _, check := range []struct {
		name   string
		change func([]*ent.GarageInstallationRevision)
		want   error
	}{
		{"valid", func([]*ent.GarageInstallationRevision) {}, nil},
		{"superseded invalid day", func(rows []*ent.GarageInstallationRevision) { rows[0].StartDate = "2025-02-30" }, garage.ErrUsageInput},
		{"superseded incomplete removal", func(rows []*ent.GarageInstallationRevision) { rows[0].EndTime = "10:00" }, garage.ErrInstallationInput},
		{"undo changed start", func(rows []*ent.GarageInstallationRevision) { rows[1].StartOrder = 2 }, garage.ErrInstallationConflict},
		{"undo changed adapter", func(rows []*ent.GarageInstallationRevision) { rows[1].AdapterID = new(uuid.New()) }, garage.ErrInstallationConflict},
		{"undo targets a different change", func(rows []*ent.GarageInstallationRevision) {
			rows[1].Edges.Action.UndoOfID = new(uuid.New())
		}, garage.ErrInstallationConflict},
	} {
		t.Run(check.name, func(t *testing.T) {
			first := &ent.GarageInstallationRevision{
				Revision: 1, StartDate: "2025-02-01", StartOrder: 1, ActionID: uuid.New(),
			}
			first.Edges.Action = &ent.GarageInstallationAction{ID: first.ActionID}
			undo := *first
			undo.Revision, undo.Voided, undo.ActionID = 2, true, uuid.New()
			undo.Edges.Action = &ent.GarageInstallationAction{ID: undo.ActionID, UndoOfID: &first.ActionID}
			row := &ent.GarageInstallation{ID: uuid.New(), PartID: uuid.New(), HostID: uuid.New()}
			row.Edges.Revisions = []*ent.GarageInstallationRevision{first, &undo}
			check.change(row.Edges.Revisions)

			members := make(map[uuid.UUID]int)
			targets := make(map[uuid.UUID]uuid.UUID)
			points := make(map[uuid.UUID][]garage.UsagePoint)
			err := validateRestoredInstallationRevisions(row, members, targets, points)
			require.ErrorIs(t, err, check.want)
		})
	}
}
