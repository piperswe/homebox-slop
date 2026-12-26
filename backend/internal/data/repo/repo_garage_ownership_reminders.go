package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerenewalterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

func hasOwnershipReminderTerms() predicate.Entity {
	return entity.Or(
		entity.HasGarageRenewalTermsWith(garagerenewalterm.Remind(true)),
		entity.HasGarageCoverageTermsWith(garagecoverageterm.Or(garagecoverageterm.Remind(true), garagecoverageterm.LegacyLinked(true))),
	)
}

func reminderCollectionItems(ctx context.Context, db *ent.Client, gid, cursor uuid.UUID, limit int) ([]*ent.Entity, error) {
	query := db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), vehicleActivePredicate(),
		entity.QuantityEQ(1), entity.HasEntityTypeWith(entitytype.IsLocation(false)),
		entity.Or(hasEnabledSchedulePlan, hasOwnershipReminderTerms(), hasOpenIssueFollowup))
	if cursor != uuid.Nil {
		query.Where(entity.IDGT(cursor))
	}
	return query.Order(ent.Asc(entity.FieldID)).Limit(limit).All(ctx)
}

func garageOwnershipNotices(ctx context.Context, db *ent.Client, gid uuid.UUID, item *ent.Entity, today string) ([]reminders.Notice, error) {
	renewals, err := renewalTermsForItem(db, gid, item.ID).
		Order(ent.Desc(garagerenewalterm.FieldEffectiveOn), ent.Asc(garagerenewalterm.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	coverage, err := coverageTermsForItem(db, gid, item.ID).All(ctx)
	if err != nil {
		return nil, err
	}
	out := garageRenewalNotices(renewals, today)
	successors := coverageSuccessors(coverage)
	histories := make(map[uuid.UUID]garage.UsageHistory)
	for _, row := range coverage {
		fields := garageCoverageFields(row, item)
		if !fields.Remind || fields.Lifetime || coverageSuccessorEffective(successors[row.ID], today) ||
			(fields.StartsOn != "" && fields.StartsOn > today) {
			continue
		}
		expiry, err := fields.Expiry()
		if err != nil {
			return nil, err
		}
		if !garage.WarrantyReminderEligible(today, expiry, garage.WarrantyReminderLeadDays) {
			continue
		}
		status, err := garageWarrantyStatus(ctx, db, gid, item.ID, today, fields, histories)
		if err != nil {
			return nil, err
		}
		if status.State == garage.CoverageExpired {
			continue
		}
		out = append(out, reminders.Notice{Selector: reminders.Selector{CoverageID: row.ID}, Sources: []reminders.Source{{
			Key: reminders.Key{CoverageID: row.ID, Stage: reminders.Approaching}, Name: "Warranty expiry", Day: expiry,
		}}})
	}
	return out, nil
}

func garageRenewalNotices(rows []*ent.GarageRenewalTerm, today string) []reminders.Notice {
	earliestNotice := ""
	if day, err := time.Parse(time.DateOnly, today); err == nil {
		earliestNotice = day.AddDate(0, 0, garage.WarrantyReminderLeadDays).Format(time.DateOnly)
	}
	successors := make(map[uuid.UUID]*ent.GarageRenewalTerm)
	for _, row := range rows {
		if row.PreviousID != nil {
			successors[*row.PreviousID] = row
		}
	}
	latest := make(map[string]bool)
	names := map[string]string{garageRegistrationKind: "Registration renewal", "inspection": "Inspection renewal", "emissions": "Emissions renewal"}
	var out []reminders.Notice
	for _, row := range rows {
		if row.EffectiveOn > today || latest[row.Kind] {
			continue
		}
		latest[row.Kind] = true
		if !row.Remind || row.ExpiresOn == "" || row.ExpiresOn > earliestNotice {
			continue
		}
		if next := successors[row.ID]; next != nil && next.EffectiveOn <= row.ExpiresOn {
			continue
		}
		out = append(out, reminders.Notice{Selector: reminders.Selector{RenewalID: row.ID}, Sources: []reminders.Source{{
			Key: reminders.Key{RenewalID: row.ID, Stage: reminders.Approaching}, Name: names[row.Kind], Day: row.ExpiresOn,
		}}})
	}
	return out
}

func (r *GarageRepository) EnrollGarageLegacy(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, in GarageLegacyEnrollment, now time.Time) (uuid.UUID, error) {
	item, err := checkedOwnershipItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	if garage.ItemLifecycle(item.Archived, item.SoldDate) != garage.Active {
		return uuid.Nil, fmt.Errorf("%w: enroll the warranty on an active item", ErrOwnershipConflict)
	}
	review, err := legacyWarrantyReview(item, now)
	if err != nil {
		return uuid.Nil, err
	}
	if review.ReviewKey != in.ReviewKey {
		return uuid.Nil, ErrOwnershipRevision
	}
	if !review.Available {
		return uuid.Nil, fmt.Errorf("%w: there is no existing item warranty to link", garage.ErrOwnershipInput)
	}
	id, err := createGarageCoverage(ctx, tx, itemID, GarageCoverageUpdate{GarageCoverageFields: GarageCoverageFields{
		Kind: legacyCoverageKind, Name: "Item warranty",
	}}, true, nil, now)
	if err != nil {
		return uuid.Nil, err
	}
	if review.Quiet {
		deadline, err := ensureReminderDeadline(ctx, tx, gid, itemID, reminders.Key{CoverageID: id}, now)
		if err != nil {
			return uuid.Nil, err
		}
		if err := tx.GarageDeadline.UpdateOne(deadline).SetQuietThroughStage(string(reminders.Approaching)).SetUpdatedAt(now).Exec(ctx); err != nil {
			return uuid.Nil, err
		}
	}
	return id, nil
}

func markLinkedWarrantyRemindersDirty(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID) error {
	query := tx.GarageCoverageTerm.Query().Where(garagecoverageterm.LegacyLinked(true),
		garagecoverageterm.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
	if itemID != uuid.Nil {
		query.Where(garagecoverageterm.EntityID(itemID))
	}
	hasLinked, err := query.Exist(ctx)
	if err != nil || !hasLinked {
		return err
	}
	return markGarageRemindersDirty(ctx, tx, gid)
}
