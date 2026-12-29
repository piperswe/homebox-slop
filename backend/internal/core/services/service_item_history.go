package services

import (
	"errors"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// History returns one page of an item's recorded changes as the caller may
// see them, newest first. An item in another collection is not found.
//
// Cable rows are for a caller who may read cable profiles. The serial number
// of an item with a vehicle profile is an identifier: its values are returned
// only when identifiers is set, and never to a workload identity, which gets
// ErrVehicleIdentifiers for asking.
func (svc *EntityService) History(ctx Context, id uuid.UUID, cursor string, limit int, identifiers bool) (repo.ItemHistoryPage, error) {
	if identifiers && IsWorkloadIdentityAuth(ctx) {
		return repo.ItemHistoryPage{}, ErrVehicleIdentifiers
	}
	if _, err := svc.repo.Entities.GetOneByGroup(ctx, ctx.GID, id); err != nil {
		return repo.ItemHistoryPage{}, err
	}
	group, err := svc.repo.Groups.GroupByID(ctx, ctx.GID)
	if err != nil {
		return repo.ItemHistoryPage{}, err
	}
	view := repo.ItemHistoryView{Identifiers: identifiers}
	if group.CablesEnabled {
		err := svc.repo.Groups.CableAccess(ctx, ctx.GID, false)
		if err != nil && !errors.Is(err, repo.ErrCableAccess) {
			return repo.ItemHistoryPage{}, err
		}
		view.Cables = err == nil
	}
	return svc.repo.ItemHistory.ListVisible(ctx, ctx.GID, id, cursor, limit, view)
}
