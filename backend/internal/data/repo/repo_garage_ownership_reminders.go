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

type ownershipReminderTerms struct {
	renewals map[uuid.UUID][]*ent.GarageRenewalTerm
	coverage map[uuid.UUID][]*ent.GarageCoverageTerm
}

func loadOwnershipReminderTerms(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID) (ownershipReminderTerms, error) {
	renewals, err := db.GarageRenewalTerm.Query().Where(garagerenewalterm.EntityIDIn(ids...),
		garagerenewalterm.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).
		Order(ent.Desc(garagerenewalterm.FieldEffectiveOn), ent.Asc(garagerenewalterm.FieldID)).All(ctx)
	if err != nil {
		return ownershipReminderTerms{}, err
	}
	coverage, err := db.GarageCoverageTerm.Query().Where(garagecoverageterm.EntityIDIn(ids...),
		garagecoverageterm.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).All(ctx)
	if err != nil {
		return ownershipReminderTerms{}, err
	}
	out := ownershipReminderTerms{renewals: make(map[uuid.UUID][]*ent.GarageRenewalTerm), coverage: make(map[uuid.UUID][]*ent.GarageCoverageTerm)}
	for _, term := range renewals {
		out.renewals[term.EntityID] = append(out.renewals[term.EntityID], term)
	}
	for _, term := range coverage {
		out.coverage[term.EntityID] = append(out.coverage[term.EntityID], term)
	}
	return out, nil
}

func (terms ownershipReminderTerms) notices(ctx context.Context, db *ent.Client, gid uuid.UUID, item *ent.Entity, today string) ([]reminders.Notice, error) {
	out := garageRenewalNotices(terms.renewals[item.ID], today)
	coverage := terms.coverage[item.ID]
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
	if itemLifecycle(item) != garage.Active {
		return uuid.Nil, fmt.Errorf("%w: enroll the warranty on an active item", ErrOwnershipConflict)
	}
	group, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return uuid.Nil, err
	}
	zone, err := time.LoadLocation(group.GarageTimeZone)
	if err != nil {
		return uuid.Nil, err
	}
	review, err := legacyWarrantyReview(item, now.In(zone))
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
