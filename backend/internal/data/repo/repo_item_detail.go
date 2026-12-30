package repo

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableport"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageplateperiod"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

// DetailInventory shadows the required legacy serial field so a passive
// vehicle read omits the key altogether, even for an empty serial.
type DetailInventory struct {
	EntityOut
	SerialNumber *string `json:"serialNumber,omitempty" extensions:"x-nullable,x-omitempty"`
}

// ItemDetailContext combines inventory with permitted profile and navigation details.
type ItemDetailContext struct {
	ActivityUnavailable bool            `json:"activityUnavailable"`
	Latest              *ReadingView    `json:"latest,omitempty"        extensions:"x-nullable,x-omitempty"`
	ReadingStale        bool            `json:"readingStale"`
	ReadingUnavailable  bool            `json:"readingUnavailable"`
	NextWork            []DetailWork    `json:"nextWork"`
	WorkDeferred        bool            `json:"workDeferred"`
	WorkLimited         bool            `json:"workLimited"`
	WorkUnavailable     bool            `json:"workUnavailable"`
	Item                DetailInventory `json:"item"`
	Profile             string          `json:"profile"                 enums:"ordinary,vehicle,cable,conflict"`
	Garage              VehicleDetail   `json:"garage"`
	CableAccess         string          `json:"cableAccess"             enums:"disabled,denied,read,write"`
	CableKind           string          `json:"cableKind,omitempty"     extensions:"x-nullable,x-omitempty"`
	CableRevision       int64           `json:"cableRevision,omitempty" extensions:"x-nullable,x-omitempty"`
	CanSetupCable       bool            `json:"canSetupCable"`
	CanCreateIssue      bool            `json:"canCreateIssue"`
	IdentityLocked      bool            `json:"identityLocked"`
	// SuppliedParts is true when services used this item as a supply. Garage then
	// refuses to keep records of it as one single thing, so the page offers none.
	SuppliedParts bool          `json:"suppliedParts"`
	Records       DetailRecords `json:"records"`
}

// DetailRecords tells the item page which optional sections hold data, so an
// ordinary item only offers the ones it uses.
type DetailRecords struct {
	Equipment bool `json:"equipment"`
	Ownership bool `json:"ownership"`
	Schedules bool `json:"schedules"`
	// Warranties counts the contracts kept in addition to the item's own warranty.
	Warranties int `json:"warranties"`
}

// DetailRecords reads which optional sections of one item hold data. Cable
// ports count only for a member who may read the cable library.
func (r *GarageRepository) DetailRecords(ctx context.Context, gid, id uuid.UUID, cables bool) (DetailRecords, error) {
	var out DetailRecords
	exists := func(target *bool, queries ...func() (bool, error)) error {
		for _, query := range queries {
			found, err := query()
			if err != nil || found {
				*target = found
				return err
			}
		}
		return nil
	}
	err := exists(&out.Equipment,
		func() (bool, error) { return usageMetersForItem(r.db, gid, id).Exist(ctx) },
		func() (bool, error) {
			parts, err := countPartHistory(ctx, r.db, gid, id)
			return parts > 0, err
		},
		func() (bool, error) {
			if !cables {
				return false, nil
			}
			return r.db.CablePort.Query().Where(cableport.GroupID(gid), cableport.EntityID(id)).Exist(ctx)
		})
	if err != nil {
		return out, err
	}
	err = exists(&out.Ownership,
		func() (bool, error) { return documentsForItem(r.db, gid, id).Exist(ctx) },
		func() (bool, error) { return coverageTermsForItem(r.db, gid, id).Exist(ctx) },
		func() (bool, error) { return renewalTermsForItem(r.db, gid, id).Exist(ctx) },
		func() (bool, error) { return provenanceForItem(r.db, gid, id).Exist(ctx) },
		func() (bool, error) {
			return r.db.GaragePlatePeriod.Query().Where(garageplateperiod.EntityID(id),
				garageplateperiod.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Exist(ctx)
		})
	if err != nil {
		return out, err
	}
	out.Warranties, err = coverageTermsForItem(r.db, gid, id).Where(garagecoverageterm.KindNEQ(legacyCoverageKind)).Count(ctx)
	if err != nil {
		return out, err
	}
	schedules, err := countScheduleInventory(ctx, r.db, gid, id)
	out.Schedules = schedules != scheduleInventoryCount{}
	return out, err
}

// Resolve membership even for an unprofiled item, so the access result does
// not distinguish a hidden profile from a collection with no cable data.
func (r *EntityRepository) detailCableAccess(ctx context.Context, g Group) (string, error) {
	if !g.CablesEnabled {
		return "disabled", nil
	}
	err := cableAccess(ctx, r.db, g.ID, false)
	if errors.Is(err, ErrCableAccess) {
		return "denied", nil
	}
	if err != nil {
		return "", err
	}
	err = cableAccess(ctx, r.db, g.ID, true)
	if errors.Is(err, ErrCableAccess) {
		return CableRead, nil
	}
	return CableWrite, err
}

// ItemDetail reads the inventory projection and profile eligibility for one collection.
func (r *EntityRepository) ItemDetail(ctx context.Context, g Group, item EntityOut, vehicle VehicleDetail) (ItemDetailContext, error) {
	access, err := r.detailCableAccess(ctx, g)
	if err != nil {
		return ItemDetailContext{}, err
	}
	profile, err := r.db.CableProfile.Query().Where(cableprofile.GroupID(g.ID), cableprofile.EntityID(item.ID)).Select(cableprofile.FieldRevision, cableprofile.FieldKind).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return ItemDetailContext{}, err
	}
	physical := item.Quantity == 1 && item.EntityType != nil && !item.EntityType.IsLocation
	result := ItemDetailContext{NextWork: []DetailWork{}, Profile: "ordinary", CableAccess: access, IdentityLocked: profile != nil || vehicle.Profile != nil}
	if vehicle.Profile != nil {
		result.Profile = "vehicle"
		item.SerialNumber = ""
	} else {
		result.Item.SerialNumber = &item.SerialNumber
	}
	result.Item.EntityOut = item
	if profile != nil {
		vehicle.CanEnable = false
		if vehicle.Profile != nil {
			result.Profile = "conflict"
			vehicle = VehicleDetail{GroupID: g.ID, VehicleSummary: VehicleSummary{EntityID: item.ID}}
		} else if access == CableRead || access == CableWrite {
			result.Profile = "cable"
			result.CableRevision = profile.Revision
			result.CableKind = profile.Kind
		}
	}
	result.SuppliedParts, err = hasSupplyHistory(ctx, r.db, g.ID, item.ID)
	if err != nil {
		return ItemDetailContext{}, err
	}
	result.CanSetupCable = physical && !result.IdentityLocked && !result.SuppliedParts && access == CableWrite
	result.Garage = vehicle
	if vehicle.CanWrite && physical {
		err = checkIssueWritable(ctx, r.db, g.ID, item.ID)
		if err != nil && !errors.Is(err, ErrVehicleIneligible) && !errors.Is(err, ErrGarageIdentity) && !errors.Is(err, garage.ErrStockConflict) {
			return ItemDetailContext{}, err
		}
		result.CanCreateIssue = err == nil
	}
	return result, nil
}

// DetailWork summarizes upcoming work and whether the projection succeeded.
// A failed projection must not turn into a false "nothing due" message, or
// prevent a member from seeing independent inventory data.
type DetailWork struct {
	RuleID    uuid.UUID            `json:"ruleId"`
	Name      string               `json:"name"`
	State     garage.ScheduleState `json:"state"`
	Due       string               `json:"due"`
	Remaining string               `json:"remaining"`
	Unit      string               `json:"unit"`
	// The limits as the schedule has them, so that the page says the same about them.
	Calendar *garage.ServiceCalendarProgress `json:"calendar,omitempty" extensions:"x-nullable,x-omitempty"`
	Window   *garage.ServiceDateRange        `json:"window,omitempty"   extensions:"x-nullable,x-omitempty"`
	Usage    *garage.ServiceUsageProgress    `json:"usage,omitempty"    extensions:"x-nullable,x-omitempty"`
	Reasons  []string                        `json:"reasons,omitempty"  extensions:"x-nullable,x-omitempty"`
}

// DetailReading loads the vehicle reading for the item header.
func (r *GarageRepository) DetailReading(ctx context.Context, gid, id uuid.UUID, now time.Time) (*ReadingView, bool, error) {
	// Select directly so a primary distance meter beyond page one still wins.
	meters, err := usageMetersForItem(r.db, gid, id).Order(ent.Desc(usagemeter.FieldIsPrimary), ent.Asc(usagemeter.FieldID)).Limit(1).IDs(ctx)
	if err != nil || len(meters) == 0 {
		return nil, false, err
	}
	history, err := r.UsageHistory(ctx, gid, id, meters[0], uuid.Nil, 1, now)
	return history.Latest, history.Stale, err
}

// SetUpcoming updates the header with the next scheduled work.
func (out *ItemDetailContext) SetUpcoming(snapshot ServiceScheduleSnapshot) {
	out.WorkLimited = snapshot.ProjectionLimited
	if out.WorkLimited || len(snapshot.Upcoming) == 0 {
		return
	}
	// UpcomingService has already ranked by actionability, urgency and confirmed
	// deadline. Keep equally urgent work together, capped for Overview.
	first := snapshot.Upcoming[0]
	for _, group := range snapshot.Upcoming {
		if len(out.NextWork) == 0 {
			first = group
		}
		if group.State != first.State || group.Actionable != first.Actionable || group.EarliestDue != first.EarliestDue {
			break
		}
		for _, reason := range group.Reasons {
			if reason.Decision != nil {
				out.WorkDeferred = true
				continue
			}
			if reason.State != group.State {
				continue
			}
			if len(out.NextWork) == 3 {
				out.WorkLimited = true
				return
			}
			work := DetailWork{RuleID: reason.RuleID, Name: reason.RuleName, State: reason.State, Due: group.EarliestDue,
				Calendar: reason.Calendar, Window: reason.Window, Usage: reason.Usage, Reasons: reason.Reasons}
			if work.Name == "" {
				work.Name = reason.Target.Operation
			}
			if u := reason.Usage; u != nil && !u.LowerBound && !reason.Unresolved {
				work.Remaining, work.Unit = u.Remaining, u.Unit
			}
			out.NextWork = append(out.NextWork, work)
		}
	}
}
