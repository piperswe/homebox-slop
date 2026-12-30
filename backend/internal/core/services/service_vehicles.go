package services

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

var (
	ErrVehicleInput       = errors.New("invalid vehicle profile")
	ErrVehicleIdentifiers = errors.New("vehicle identifiers require user-authorized access")
)

func (s *GarageService) VehicleDefinitions() garage.VehicleDefinitions {
	return garage.Definitions()
}

func (s *GarageService) Vehicles(ctx Context, q repo.VehicleQuery, candidates, suggested bool) (repo.VehiclePage, error) {
	if q.Lifecycle != "" && !q.Lifecycle.Valid() {
		return repo.VehiclePage{}, errors.Join(ErrVehicleInput, errors.New("invalid vehicle lifecycle"))
	}
	if len(q.Search) > 255 || len(q.Kind) > 64 || strings.ContainsRune(q.Search, 0) || strings.ContainsRune(q.Kind, 0) || q.Limit < 0 || q.Limit > 100 {
		return repo.VehiclePage{}, errors.Join(ErrVehicleInput, errors.New("invalid vehicle list filters"))
	}
	g, err := s.repos.Groups.GroupByID(ctx, ctx.GID)
	if err != nil {
		return repo.VehiclePage{}, err
	}
	var page repo.VehiclePage
	switch {
	case candidates && !g.Garage.Enabled:
		page.Vehicles = []repo.VehicleListEntry{}
	case candidates:
		page, err = s.repos.Garage.ListVehicleCandidates(ctx, ctx.GID, q, suggested)
	default:
		page, err = s.repos.Garage.ListVehicles(ctx, ctx.GID, q)
	}
	if err == nil && !candidates && len(page.Vehicles) > 0 {
		ids := make([]uuid.UUID, 0, len(page.Vehicles))
		for _, vehicle := range page.Vehicles {
			ids = append(ids, vehicle.EntityID)
		}
		counts, countErr := s.repos.Garage.OpenIssueCounts(ctx, ctx.GID, ids)
		for i := range page.Vehicles {
			page.Vehicles[i].OpenIssues = counts[page.Vehicles[i].EntityID]
		}
		err = countErr
	}
	page.GroupID = ctx.GID
	page.Enabled, page.CanWrite = g.Garage.Enabled, g.Garage.Enabled && !s.emergencyStop
	return page, err
}

func (s *GarageService) Vehicle(ctx Context, id uuid.UUID, identifiers, requireProfile bool) (repo.VehicleDetail, error) {
	if identifiers && IsWorkloadIdentityAuth(ctx) {
		return repo.VehicleDetail{}, ErrVehicleIdentifiers
	}
	group, err := s.repos.Groups.GroupByID(ctx, ctx.GID)
	if err != nil {
		return repo.VehicleDetail{}, err
	}
	item, err := s.repos.Entities.GetOneByGroup(ctx, ctx.GID, id)
	if err != nil {
		return repo.VehicleDetail{}, err
	}
	return s.vehicleDetail(ctx, group, item, identifiers, requireProfile)
}

// ItemDetail assembles the scoped item page and its optional Garage data.
func (s *GarageService) ItemDetail(ctx Context, id uuid.UUID) (repo.ItemDetailContext, error) {
	group, err := s.repos.Groups.GroupByID(ctx, ctx.GID)
	if err != nil {
		return repo.ItemDetailContext{}, err
	}
	item, err := s.repos.Entities.GetOneByGroup(ctx, ctx.GID, id)
	if err != nil {
		return repo.ItemDetailContext{}, err
	}
	detail, err := s.vehicleDetail(ctx, group, item, false, false)
	if err != nil {
		return repo.ItemDetailContext{}, err
	}
	out, err := s.repos.Entities.ItemDetail(ctx, group, item, detail)
	if err != nil {
		return out, err
	}
	// These reveal that private records exist, so they follow the same policy.
	if out.Profile != "conflict" && RequireGaragePrivateAccess(ctx) == nil {
		cables := out.CableAccess == repo.CableRead || out.CableAccess == repo.CableWrite
		out.Records, err = s.repos.Garage.DetailRecords(ctx, ctx.GID, id, cables)
	}
	if err != nil || out.Garage.Profile == nil {
		return out, err
	}
	now := time.Now()
	// Overview uses the same ordering and exclusions as More. Do not
	// include private activity in a workload identity response.
	out.Garage.Activity = []repo.VehicleActivity{}
	if RequireGaragePrivateAccess(ctx) == nil {
		page, activityErr := s.repos.Garage.DetailActivity(ctx, ctx.GID, id, "", 1)
		out.ActivityUnavailable = activityErr != nil
		if activityErr == nil {
			for _, event := range page.Events {
				out.Garage.Activity = append(out.Garage.Activity, repo.VehicleActivity{Kind: event.Kind, At: event.At, Name: event.Name,
					Precision: event.Precision, DateFrom: event.DateFrom, DateTo: event.DateTo})
			}
		}
	}
	out.Latest, out.ReadingStale, err = s.repos.Garage.DetailReading(ctx, ctx.GID, id, now)
	out.ReadingUnavailable = err != nil
	if detail.Enabled && detail.Lifecycle == garage.Active {
		snapshot, err := s.ServiceSchedules(ctx, id, now)
		out.WorkUnavailable = err != nil
		if err == nil {
			out.SetUpcoming(snapshot)
		}
	}
	return out, nil
}

func (s *GarageService) vehicleDetail(ctx Context, group repo.Group, item repo.EntityOut, identifiers, requireProfile bool) (repo.VehicleDetail, error) {
	id := item.ID
	detail, err := s.repos.Garage.GetVehicle(ctx, ctx.GID, id, item, s.VehicleDefinitions(), identifiers)
	if err == nil && requireProfile && detail.Profile == nil {
		err = &ent.NotFoundError{}
	}
	detail.Enabled, detail.CanWrite = group.Garage.Enabled, group.Garage.Enabled && !s.emergencyStop
	detail.Currency, detail.TimeZone = group.Currency, group.Garage.TimeZone
	if err == nil && detail.Profile != nil && detail.Lifecycle != garage.Active && group.Garage.Enabled && !s.emergencyStop {
		detail.PendingSchedules, err = s.repos.Garage.ServiceSchedulesOnResume(ctx, ctx.GID, id, time.Now())
		if errors.Is(err, repo.ErrScheduleProjectionLimit) {
			detail.ScheduleProjectionLimited, err = true, nil
		}
	}
	if err == nil {
		counts, countErr := s.repos.Garage.OpenIssueCounts(ctx, ctx.GID, []uuid.UUID{id})
		detail.OpenIssues = counts[id]
		err = countErr
	}
	return detail, err
}

func normalizeVehicle(update *repo.VehicleUpdate, definitions garage.VehicleDefinitions) error {
	if len(update.RequestKey) > 255 {
		return errors.Join(ErrVehicleInput, errors.New("requestKey must be at most 255 bytes"))
	}
	if err := repo.NormalizeVehicleDescription(&update.VehicleDescription); err != nil {
		return errors.Join(ErrVehicleInput, err)
	}
	fields := []*string{&update.Kind, &update.RequestKey, &update.VIN, &update.FrameNumber}
	for _, field := range fields {
		*field = strings.TrimSpace(*field)
		if strings.ContainsRune(*field, 0) {
			return errors.Join(ErrVehicleInput, errors.New("vehicle fields cannot contain NUL"))
		}
	}
	if err := validate.Check(update); err != nil {
		return errors.Join(ErrVehicleInput, err)
	}
	kind, ok := definitions.Kind(update.Kind)
	if !ok {
		return errors.Join(ErrVehicleInput, errors.New("unknown vehicle kind"))
	}
	if update.Capabilities == nil {
		if update.ExpectedRevision > 0 {
			return errors.Join(ErrVehicleInput, errors.New("vehicle edits require capabilities"))
		}
		update.Capabilities = &kind.Defaults
	}
	if err := definitions.Options.Validate(*update.Capabilities); err != nil {
		return errors.Join(ErrVehicleInput, err)
	}
	return nil
}

func (s *GarageService) PreviewVehicle(ctx Context, id uuid.UUID, update repo.VehicleUpdate) (repo.VehicleReview, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.VehicleReview{}, err
	}
	if s.emergencyStop {
		return repo.VehicleReview{}, repo.ErrGarageEmergencyStop
	}
	g, err := s.repos.Groups.GroupByID(ctx, ctx.GID)
	if err != nil {
		return repo.VehicleReview{}, err
	}
	if !g.Garage.Enabled {
		return repo.VehicleReview{}, repo.ErrGarageDisabled
	}
	definitions := s.VehicleDefinitions()
	if err := normalizeVehicle(&update, definitions); err != nil {
		return repo.VehicleReview{}, err
	}
	return s.repos.Garage.PreviewVehicle(ctx, ctx.GID, id, update, definitions)
}

func (s *GarageService) SaveVehicle(ctx Context, id uuid.UUID, update repo.VehicleUpdate, now time.Time) (repo.VehicleDetail, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.VehicleDetail{}, err
	}
	definitions := s.VehicleDefinitions()
	if err := normalizeVehicle(&update, definitions); err != nil {
		return repo.VehicleDetail{}, err
	}
	payload, err := json.Marshal(struct {
		ID     uuid.UUID
		Update repo.VehicleUpdate
	}{id, update})
	if err != nil {
		return repo.VehicleDetail{}, err
	}
	digest := sha256.Sum256(payload)
	caller := "user:" + ctx.UID.String()
	if credential, ok := ctx.Value(ContextWorkloadIdentity).(uuid.UUID); ok {
		caller = "workload:" + credential.String()
	}
	_, replayed, err := s.Command(ctx, ctx.GID, now, repo.GarageCommand{
		Caller: caller, Name: "vehicle_put", Key: update.RequestKey, Digest: hex.EncodeToString(digest[:]),
	}, func(tx *ent.Tx) (string, error) {
		return s.repos.Garage.SaveVehicle(ctx, tx, ctx.GID, id, update, definitions, now)
	})
	if err != nil {
		return repo.VehicleDetail{}, err
	}
	if !replayed {
		s.repos.Entities.PublishVehicleMutation(ctx.GID)
	}
	return s.Vehicle(ctx, id, false, true)
}
