package repo

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageprovider"
)

// ProviderPatch preserves omitted fields. Empty strings explicitly clear
// optional contact information; lifecycle changes require an explicit value.
type ProviderPatch struct {
	ServiceCommand
	Name     *string `json:"name,omitempty"`
	Contact  *string `json:"contact,omitempty"`
	Location *string `json:"location,omitempty"`
	Notes    *string `json:"notes,omitempty"`
	DIY      *bool   `json:"diy,omitempty"`
	Retired  *bool   `json:"retired,omitempty"`
}

type ServiceProviderPage struct {
	Providers  []ServiceProvider `json:"providers"`
	NextOffset *int              `json:"nextOffset,omitempty"`
}

type ServiceProviderLink struct {
	ServiceCommand
	ProviderID *uuid.UUID `json:"providerId"`
}

func (r *GarageRepository) SearchServiceProviders(ctx context.Context, gid uuid.UUID, search string, includeRetired bool, offset, limit int) (ServiceProviderPage, error) {
	page := ServiceProviderPage{Providers: []ServiceProvider{}}
	q := providerQuery(r.db, gid)
	if !includeRetired {
		q.Where(garageprovider.Retired(false))
	}
	if search = strings.TrimSpace(search); search != "" {
		q.Where(garageprovider.Or(garageprovider.NameContainsFold(search), garageprovider.LocationContainsFold(search)))
	}
	rows, err := q.Order(ent.Asc(garageprovider.FieldName, garageprovider.FieldID)).Offset(offset).Limit(limit + 1).All(ctx)
	if err != nil {
		return page, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		next := offset + limit
		page.NextOffset = &next
	}
	for _, row := range rows {
		page.Providers = append(page.Providers, mapServiceProvider(row))
	}
	return page, nil
}

func normalizedProviderName(name string) string {
	return strings.Join(strings.Fields(name), " ")
}

func providerNameMatches(ctx context.Context, db *ent.Client, gid uuid.UUID, name string, except uuid.UUID) ([]*ent.GarageProvider, error) {
	rows, err := providerQuery(db, gid).All(ctx)
	if err != nil {
		return nil, err
	}
	name = normalizedProviderName(name)
	matches := make([]*ent.GarageProvider, 0, 1)
	for _, row := range rows {
		if row.ID != except && strings.EqualFold(normalizedProviderName(row.Name), name) {
			matches = append(matches, row)
		}
	}
	return matches, nil
}

func providerPatchMatches(p ProviderPatch, row *ent.GarageProvider) bool {
	return (p.Contact == nil || *p.Contact == row.Contact) &&
		(p.Location == nil || *p.Location == row.Location) &&
		(p.Notes == nil || *p.Notes == row.Notes) &&
		(p.DIY == nil || *p.DIY == row.Diy) &&
		(p.Retired == nil || *p.Retired == row.Retired)
}

func applyProviderPatch(in ProviderUpdate, patch ProviderPatch) ProviderUpdate {
	if patch.Name != nil {
		in.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Contact != nil {
		in.Contact = *patch.Contact
	}
	if patch.Location != nil {
		in.Location = *patch.Location
	}
	if patch.Notes != nil {
		in.Notes = *patch.Notes
	}
	if patch.DIY != nil {
		in.DIY = *patch.DIY
	}
	if patch.Retired != nil {
		in.Retired = *patch.Retired
	}
	return in
}

// SaveProviderPatch runs inside the same storage transaction as the command
// receipt. A name-only ensure reuses one active normalized match, never silently
// picks between duplicates, revives a retired entry, or overwrites details.
func (r *GarageRepository) SaveProviderPatch(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, patch ProviderPatch) (uuid.UUID, error) {
	in := ProviderUpdate{ServiceCommand: patch.ServiceCommand}
	db := tx.Client()
	if id == uuid.Nil {
		if err := checkServiceRevision(0, patch.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		in = applyProviderPatch(in, patch)
		if !garage.ServiceText(in.Name, 200, true) || in.Retired {
			return uuid.Nil, fmt.Errorf("%w: provide a name for an active provider", garage.ErrServiceInput)
		}
		matches, err := providerNameMatches(ctx, db, gid, in.Name, uuid.Nil)
		if err != nil {
			return uuid.Nil, err
		}
		if len(matches) == 1 && !matches[0].Retired && providerPatchMatches(patch, matches[0]) {
			return matches[0].ID, nil
		}
		if len(matches) != 0 {
			return uuid.Nil, fmt.Errorf("%w: provider name already exists; review the matching entries before editing or choose a distinct name", ErrServiceRevision)
		}
		return r.SaveProvider(ctx, tx, gid, id, in)
	}

	row, err := providerQuery(db, gid).Where(garageprovider.ID(id)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, patch.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	in.Name, in.Contact, in.Location, in.Notes, in.DIY, in.Retired = row.Name, row.Contact, row.Location, row.Notes, row.Diy, row.Retired
	in = applyProviderPatch(in, patch)
	if !strings.EqualFold(normalizedProviderName(row.Name), normalizedProviderName(in.Name)) {
		matches, err := providerNameMatches(ctx, db, gid, in.Name, id)
		if err != nil {
			return uuid.Nil, err
		}
		if len(matches) != 0 {
			return uuid.Nil, fmt.Errorf("%w: another provider already uses that name", ErrServiceRevision)
		}
	}
	if in.Name == row.Name && providerPatchMatches(patch, row) {
		return id, nil
	}
	return r.SaveProvider(ctx, tx, gid, id, in)
}

// Linking a provider is strictly a metadata mutation: there is no replay of
// service lines, evidence, stock, installation, reading or monetary effects.
func (r *GarageRepository) SetServiceVisitProvider(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ServiceProviderLink) (uuid.UUID, error) {
	db := tx.Client()
	if _, err := serviceItem(ctx, db, gid, itemID); err != nil {
		return uuid.Nil, err
	}
	row, err := visitByID(db, gid, itemID, id).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkVisitMutation(ctx, db, row, false); err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	name, err := serviceProviderName(ctx, db, gid, in.ProviderID, row.ProviderID, row.ProviderName)
	if err != nil {
		return uuid.Nil, err
	}
	if equalProviderID(in.ProviderID, row.ProviderID) && name == row.ProviderName {
		return id, nil
	}
	write := tx.ServiceVisit.UpdateOneID(id).SetProviderName(name).AddRevision(1)
	if in.ProviderID == nil {
		write.ClearProviderID()
	} else {
		write.SetProviderID(*in.ProviderID)
	}
	return id, write.Exec(ctx)
}

func (r *GarageRepository) SetHistoricalServiceProvider(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ServiceProviderLink) (uuid.UUID, error) {
	db := tx.Client()
	if _, err := serviceItem(ctx, db, gid, itemID); err != nil {
		return uuid.Nil, err
	}
	row, err := existingHistorical(ctx, db, gid, itemID, id, in.ExpectedRevision)
	if err != nil {
		return uuid.Nil, err
	}
	if row == nil {
		return uuid.Nil, garage.ErrServiceInput
	}
	name, err := serviceProviderName(ctx, db, gid, in.ProviderID, row.ProviderID, row.ProviderName)
	if err != nil {
		return uuid.Nil, err
	}
	if equalProviderID(in.ProviderID, row.ProviderID) && name == row.ProviderName {
		return id, nil
	}
	write := tx.HistoricalEvent.UpdateOneID(id).SetProviderName(name).AddRevision(1)
	if in.ProviderID == nil {
		write.ClearProviderID()
	} else {
		write.SetProviderID(*in.ProviderID)
	}
	return id, write.Exec(ctx)
}

func equalProviderID(a, b *uuid.UUID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
