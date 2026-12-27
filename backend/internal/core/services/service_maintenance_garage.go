package services

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func (s *GarageService) decimalExponent(currency string) (int, error) {
	if currency == "" {
		return 0, nil
	}
	if s.currencies != nil {
		if decimals, ok := s.currencies.Decimals(currency); ok {
			return decimals, nil
		}
	}
	return 0, fmt.Errorf("%w: currency %q is not configured", garage.ErrServiceInput, currency)
}

func (s *GarageService) ServiceProviders(ctx Context) ([]repo.ServiceProvider, error) {
	return s.repos.Garage.ServiceProviders(ctx, ctx.GID)
}

func (s *GarageService) SaveProvider(ctx Context, id uuid.UUID, in repo.ProviderUpdate, now time.Time) (repo.ServiceProvider, error) {
	id, err := s.usageCommand(ctx, now, "service_provider_save", in.RequestKey, struct {
		ID     uuid.UUID
		Update repo.ProviderUpdate
	}{id, in}, func(tx *ent.Tx) (uuid.UUID, error) { return s.repos.Garage.SaveProvider(ctx, tx, ctx.GID, id, in) })
	if err != nil {
		return repo.ServiceProvider{}, err
	}
	return s.repos.Garage.ServiceProvider(ctx, ctx.GID, id)
}

func (s *GarageService) EquipmentRoles(ctx Context, itemID uuid.UUID) ([]repo.ServiceRole, error) {
	return s.repos.Garage.EquipmentRoles(ctx, ctx.GID, itemID)
}

func (s *GarageService) SaveEquipmentRole(ctx Context, itemID, id uuid.UUID, in repo.EquipmentRoleUpdate, now time.Time) (repo.ServiceRole, error) {
	id, err := s.usageCommand(ctx, now, "equipment_role_save", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Update     repo.EquipmentRoleUpdate
	}{itemID, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveEquipmentRole(ctx, tx, ctx.GID, itemID, id, in)
	})
	if err != nil {
		return repo.ServiceRole{}, err
	}
	return s.repos.Garage.EquipmentRole(ctx, ctx.GID, itemID, id)
}

func (s *GarageService) ServiceOperations(ctx Context, itemID uuid.UUID) ([]repo.ServiceOperation, error) {
	return s.repos.Garage.ServiceOperations(ctx, ctx.GID, itemID, "")
}

func (s *GarageService) SaveServiceOperation(ctx Context, in repo.OperationUpdate, now time.Time) (repo.ServiceOperation, error) {
	id, err := s.usageCommand(ctx, now, "service_operation_save", in.RequestKey, in,
		func(tx *ent.Tx) (uuid.UUID, error) { return s.repos.Garage.SaveServiceOperation(ctx, tx, ctx.GID, in) })
	if err != nil {
		return repo.ServiceOperation{}, err
	}
	return s.repos.Garage.CustomServiceOperation(ctx, ctx.GID, id)
}

func (s *GarageService) ServiceHistory(ctx Context, itemID, visitCursor, historyCursor uuid.UUID, limit int, now time.Time) (repo.ServiceHistoryPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.ServiceHistoryPage{}, err
	}
	page, err := s.repos.Garage.ServiceHistory(ctx, ctx.GID, itemID, visitCursor, historyCursor, size, s.emergencyStop, now)
	if err != nil {
		return page, err
	}
	page.CurrencyExponent, err = s.decimalExponent(page.Currency)
	return page, err
}

func (s *GarageService) ServiceVisit(ctx Context, itemID, id uuid.UUID) (repo.ServiceVisit, error) {
	return s.repos.Garage.ServiceVisit(ctx, ctx.GID, itemID, id)
}

func (s *GarageService) SaveServiceVisit(ctx Context, itemID, id uuid.UUID, in repo.ServiceVisitInput, preview bool, now time.Time) (repo.ServiceVisit, error) {
	normalizeServiceCurrency(&in.ServiceCost)
	exponent, err := s.decimalExponent(in.Currency)
	if err != nil {
		return repo.ServiceVisit{}, err
	}
	settings := repo.ServicePartSettings{Actor: installationActor(ctx), AutoIncrementAssetID: s.autoIncrementAssetID}
	if preview {
		if s.emergencyStop {
			return repo.ServiceVisit{}, repo.ErrGarageEmergencyStop
		}
		return s.repos.Garage.PreviewServiceVisit(ctx, ctx.GID, itemID, id, in, exponent, settings, now)
	}
	id, err = s.usageCommand(ctx, now, "service_visit_save", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Update     repo.ServiceVisitInput
		EditFields map[string]bool `json:",omitempty"`
	}{itemID, id, in, in.EditFields}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.ApplyServiceVisit(ctx, tx, ctx.GID, itemID, id, in, exponent, settings, now)
	})
	if err != nil {
		return repo.ServiceVisit{}, err
	}
	return s.ServiceVisit(ctx, itemID, id)
}

func (s *GarageService) DeleteServiceVisit(ctx Context, itemID, id uuid.UUID, in repo.ServiceCommand, now time.Time) error {
	_, err := s.usageCommand(ctx, now, "service_visit_delete", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Revision   int
	}{itemID, id, in.ExpectedRevision}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.DeleteServiceVisit(ctx, tx, ctx.GID, itemID, id, in.ExpectedRevision, now)
	})
	return err
}

func (s *GarageService) HistoricalService(ctx Context, itemID, id uuid.UUID) (repo.HistoricalService, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.HistoricalService{}, err
	}
	return s.repos.Garage.HistoricalService(ctx, ctx.GID, itemID, id)
}

func (s *GarageService) SaveHistoricalService(ctx Context, itemID, id uuid.UUID, in repo.HistoricalServiceInput, now time.Time) (repo.HistoricalService, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.HistoricalService{}, err
	}
	in.Currency = strings.ToLower(in.Currency)
	exponent, err := s.decimalExponent(in.Currency)
	if err != nil {
		return repo.HistoricalService{}, err
	}
	id, err = s.usageCommand(ctx, now, "service_history_save", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Update     repo.HistoricalServiceInput
	}{itemID, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveHistoricalService(ctx, tx, ctx.GID, itemID, id, in, exponent, now)
	})
	if err != nil {
		return repo.HistoricalService{}, err
	}
	return s.HistoricalService(ctx, itemID, id)
}

func (s *GarageService) ReconcileHistoricalService(ctx Context, itemID, id uuid.UUID, in repo.ReconcileServiceInput, now time.Time) (repo.ServiceVisit, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.ServiceVisit{}, err
	}
	visit, err := s.usageCommand(ctx, now, "service_history_reconcile", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Update     repo.ReconcileServiceInput
	}{itemID, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.ReconcileHistoricalService(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	if err != nil {
		return repo.ServiceVisit{}, err
	}
	return s.ServiceVisit(ctx, itemID, visit)
}

func (s *GarageService) UndoServiceReconciliation(ctx Context, itemID, id uuid.UUID, in repo.ServiceCommand, now time.Time) (repo.HistoricalService, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.HistoricalService{}, err
	}
	_, err := s.usageCommand(ctx, now, "service_history_reconcile_undo", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Revision   int
	}{itemID, id, in.ExpectedRevision}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.UndoServiceReconciliation(ctx, tx, ctx.GID, itemID, id, in.ExpectedRevision)
	})
	if err != nil {
		return repo.HistoricalService{}, err
	}
	return s.HistoricalService(ctx, itemID, id)
}

func (s *GarageService) DeleteHistoricalService(ctx Context, itemID, id uuid.UUID, in repo.ServiceCommand, now time.Time) error {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return err
	}
	_, err := s.usageCommand(ctx, now, "service_history_delete", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Revision   int
	}{itemID, id, in.ExpectedRevision}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.DeleteHistoricalService(ctx, tx, ctx.GID, itemID, id, in.ExpectedRevision, now)
	})
	return err
}

func (s *GarageService) ServiceInvoice(ctx Context, id uuid.UUID) (repo.ServiceInvoiceView, error) {
	return s.repos.Garage.ServiceInvoice(ctx, ctx.GID, id)
}

func (s *GarageService) SaveServiceInvoice(ctx Context, id uuid.UUID, in repo.ServiceInvoiceInput, now time.Time) (repo.ServiceInvoiceView, error) {
	in.Currency = strings.ToLower(in.Currency)
	for i := range in.Items {
		normalizeServiceCurrency(&in.Items[i].Visit.ServiceCost)
	}
	exponent, err := s.decimalExponent(in.Currency)
	if err != nil {
		return repo.ServiceInvoiceView{}, err
	}
	id, err = s.usageCommand(ctx, now, "service_invoice_save", in.RequestKey, struct {
		ID     uuid.UUID
		Update repo.ServiceInvoiceInput
	}{id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		settings := repo.ServicePartSettings{Actor: installationActor(ctx), AutoIncrementAssetID: s.autoIncrementAssetID}
		return s.repos.Garage.SaveServiceInvoice(ctx, tx, ctx.GID, id, in, exponent, settings, now)
	})
	if err != nil {
		return repo.ServiceInvoiceView{}, err
	}
	return s.ServiceInvoice(ctx, id)
}

func normalizeServiceCurrency(cost *garage.ServiceCost) {
	cost.Currency = strings.ToLower(cost.Currency)
	if cost.Converted != nil {
		converted := *cost.Converted
		converted.Currency = strings.ToLower(converted.Currency)
		cost.Converted = &converted
	}
}

func (s *GarageService) DeleteServiceInvoice(ctx Context, id uuid.UUID, in repo.ServiceCommand, now time.Time) error {
	_, err := s.usageCommand(ctx, now, "service_invoice_delete", in.RequestKey, struct {
		ID       uuid.UUID
		Revision int
	}{id, in.ExpectedRevision}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.DeleteServiceInvoice(ctx, tx, ctx.GID, id, in.ExpectedRevision, now)
	})
	return err
}

func (s *GarageService) ServiceAnswerSuggestion(ctx Context, itemID uuid.UUID, operation string, revision int, roleID uuid.UUID) (repo.ServiceAnswerSuggestion, error) {
	return s.repos.Garage.ServiceAnswerSuggestion(ctx, ctx.GID, itemID, operation, revision, roleID)
}

func (s *GarageService) ServicePackages(ctx Context) ([]repo.ServicePackageView, error) {
	return s.repos.Garage.ServicePackages(ctx, ctx.GID)
}

func (s *GarageService) SaveServicePackage(ctx Context, id uuid.UUID, in repo.ServicePackageInput, now time.Time) (repo.ServicePackageView, error) {
	id, err := s.usageCommand(ctx, now, "service_package_save", in.RequestKey, struct {
		ID     uuid.UUID
		Update repo.ServicePackageInput
	}{id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveServicePackage(ctx, tx, ctx.GID, id, in)
	})
	if err != nil {
		return repo.ServicePackageView{}, err
	}
	return s.repos.Garage.ServicePackage(ctx, ctx.GID, id)
}
