package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

const vehicleYear = "vehicle:modelYear"
const recallsTool = "vehicle_recalls"
const vehicleTool = "vehicle_read"
const recallsSource = "nhtsa_recalls"

func vehicleText(d *repo.VehicleDescription) map[string]*string {
	return map[string]*string{"vehicle:market": &d.Market, "vehicle:generation": &d.Generation, "vehicle:trim": &d.Trim, "vehicle:powertrain": &d.Powertrain, "vehicle:drivetrain": &d.Drivetrain, "vehicle:paintCode": &d.PaintCode}
}
func garageView(p repo.VehicleProfileData) map[string]any {
	out := map[string]any{"kind": p.Kind, "capabilities": p.Capabilities, "modelYear": p.ModelYear}
	for key, v := range vehicleText(&p.VehicleDescription) {
		out[key+"Empty"] = *v == ""
	}
	return out
}
func patchVehicle(d *repo.VehicleDescription, c Change) error {
	next := *d
	if c.Field == vehicleYear {
		var year int
		if json.Unmarshal(c.Value, &year) != nil {
			return repo.ErrVehicleIneligible
		}
		next.ModelYear = &year
	} else {
		v := vehicleText(&next)[c.Field]
		if v == nil || json.Unmarshal(c.Value, v) != nil || strings.TrimSpace(*v) == "" {
			return repo.ErrVehicleIneligible
		}
	}
	if err := repo.NormalizeVehicleDescription(&next); err != nil {
		return err
	}
	*d = next
	return nil
}

func (rc *RunContext) garageTuple(p repo.VehicleProfileData) spec.VehicleTuple {
	var tuple spec.VehicleTuple
	if rc.Identity != nil {
		tuple.Make = rc.Identity.Brand
		tuple.Model = rc.Identity.Model
	}
	if p.ModelYear != nil {
		tuple.Year = *p.ModelYear
	}
	return tuple
}

// GarageInputs projects only enums, model year and presence flags after checking access.
func (rc *RunContext) GarageInputs(ctx context.Context, in Inputs) (Inputs, error) {
	block := func(reason string) (Inputs, error) {
		rc.native.blocked = &Result{State: StateNotApplicable, Reason: reason}
		return in, nil
	}
	if rc.native.stop || rc.Caller.CredentialKind == "workload" || rc.Repos == nil {
		return block("Garage access is unavailable")
	}
	g, err := rc.Repos.Groups.GroupByID(ctx, rc.GroupID)
	if err != nil {
		return in, err
	}
	if !g.Garage.Enabled {
		return block("Garage is disabled")
	}
	p := rc.native.vehicle
	if p == nil || !p.Editable {
		return block("This item has no editable vehicle profile")
	}
	rc.native.revision = int64(p.Revision)
	rc.native.tuple = rc.garageTuple(*p)
	if rc.Model != nil && rc.Model.Allows(profileGrant) {
		if rc.publicData == nil {
			rc.publicData = map[string]json.RawMessage{}
		}
		rc.publicData[profileGrant] = writerJSON(garageView(*p))
	}
	in.PrivateDigest = rc.profileDigest(StageGarage)
	return in, nil
}

func vehicleRead(_ context.Context, rc *RunContext, _ json.RawMessage) (ToolOutput, error) {
	return ToolOutput{Value: rc.publicData[profileGrant]}, nil
}

func vehicleRecalls(ctx context.Context, rc *RunContext, _ json.RawMessage) (ToolOutput, error) {
	t := rc.native.tuple
	if !researchAvailable(recallsTool, StageGarage, rc) || t.Make == "" || t.Model == "" || t.Year == 0 || guardedJSON(rc.Guard, writerJSON(t)) {
		return ToolOutput{}, errors.New("recall lookup unavailable")
	}
	if rc.native.recalls == nil {
		rows, err := sources.Recalls(ctx, rc.Research.Archive, t.Make, t.Model, t.Year)
		if err != nil {
			return ToolOutput{}, err
		}
		rc.native.recalls = &spec.RecallCheck{Vehicle: t}
		for _, row := range rows {
			if !guardedJSON(rc.Guard, writerJSON(row)) {
				rc.native.recalls.Rows = append(rc.native.recalls.Rows, row)
			}
		}
	}
	return ToolOutput{Value: rc.native.recalls.Rows}, nil
}

func saveVehicle(tx *repo.EnrichWrite, stop bool, p repo.VehicleProfileData, changes []Change, key uuid.UUID, approved bool) (repo.VehicleProfileData, error) {
	d := p.VehicleDescription
	for _, c := range changes {
		if err := patchVehicle(&d, c); err != nil {
			return p, err
		}
	}
	basis := brandField
	if approved {
		basis = "enrich_answer"
	}
	profileHistory(tx, key.String(), basis, int64(p.Revision)+1, changes)
	saved, err := tx.PatchVehicleDescriptionTx(stop, p.Revision, d)
	if err != nil {
		return p, err
	}
	if saved.Revision != p.Revision+1 || !reflect.DeepEqual(saved.VehicleDescription, d) {
		return p, errors.New("vehicle verification failed")
	}
	return saved, nil
}

// errVehicleMoved reports that the vehicle's make, model or year changed
// while Garage researched it, so nothing found for the old vehicle is written.
var errVehicleMoved = errors.New("vehicle changed during research")

func (s *stageWrite) writeGarage(res *Result, stop bool) error {
	if res.State == StateNotApplicable || res.State == StateRetry {
		return nil
	}
	p, err := s.tx.VehicleSnapshot(stop)
	if err != nil {
		return err
	}
	if s.rc.garageTuple(p) != s.rc.native.tuple {
		return errVehicleMoved
	}
	settings, err := s.tx.Settings()
	if err != nil {
		return err
	}
	s.retired = append(s.retired, settings.RetiredFields...)
	edit := profileEdit{current: map[string]json.RawMessage{}}
	proposed := p.VehicleDescription
	for _, c := range res.Changes {
		if res.State != StateVerified || !strings.HasPrefix(c.Field, "vehicle:") || !s.profileEvidence(c) || s.seen[c.Field] || patchVehicle(&proposed, c) != nil {
			s.reject(c, "Invalid vehicle proposal or evidence")
			continue
		}
		s.seen[c.Field] = true
		current := writerJSON(p.ModelYear)
		if c.Field != vehicleYear {
			current = writerJSON(*vehicleText(&p.VehicleDescription)[c.Field])
		}
		if err := s.classifyProfile(&edit, c, current, int64(p.Revision) != s.rc.native.revision); err != nil {
			return err
		}
	}
	if len(edit.auto) > 0 {
		if !s.rc.DryRun {
			p, err = saveVehicle(s.tx, stop, p, edit.auto, s.rc.AttemptID, false)
			if err != nil {
				return err
			}
		}
		for _, c := range edit.auto {
			s.decision.Applied = append(s.decision.Applied, classified(c, ""))
		}
	}
	tuple := s.rc.garageTuple(p)
	n := &s.rc.native
	if n.recalls != nil && n.recalls.Vehicle == tuple && settings.Sources[recallsSource].Enabled {
		s.decision.Recalls = n.recalls
	} else if tuple != n.tuple && settings.Sources[recallsSource].Enabled {
		n.forget = true
		res.Reason = "Recalls were not checked for this model year"
	}
	n.revision = int64(p.Revision)
	n.tuple = tuple
	s.in.PrivateDigest = s.rc.profileDigest(StageGarage)
	return s.askProfile("vehicle:conflict", edit, n.revision)
}

type garagePermissionKey struct{}

// WithGaragePermission carries the answering or undoing caller's independent permission.
func WithGaragePermission(ctx context.Context, allowed bool) context.Context {
	return context.WithValue(ctx, garagePermissionKey{}, allowed)
}

func (w *Writer) undoGarage(ctx context.Context, tx *repo.EnrichWrite, rows []repo.ItemChange, report *UndoReport) error {
	var edits []repo.ItemChange
	schedule := false
	for _, h := range rows {
		if h.Kind == repo.HistoryVehicleProfile {
			edits = append(edits, h)
		}
		if h.Kind == repo.HistoryAttachmentAdded && attachmentStage(h) == StageGarage {
			schedule = true
		}
	}
	if len(edits) == 0 && !schedule {
		return nil
	}
	if ctx.Value(garagePermissionKey{}) == false {
		return repo.ErrVehicleIneligible
	}
	p, err := tx.VehicleSnapshot(w.stop)
	if err != nil {
		return err
	}
	if len(edits) == 0 || edits[len(edits)-1].Actor.Kind != repo.ActorEnrichment {
		return nil
	}
	d := p.VehicleDescription
	revision := p.Revision
	var set uuid.UUID
	var fields []string
	for i := len(edits) - 1; i >= 0; i-- {
		h := edits[i]
		if h.Actor.Kind != repo.ActorEnrichment {
			break
		}
		if h.ChangeSet != set {
			if set != uuid.Nil {
				revision--
			}
			set = h.ChangeSet
		}
		var meta struct {
			Revision int `json:"profileRevision"`
		}
		if json.Unmarshal(h.Source, &meta) != nil || meta.Revision != revision {
			report.Skipped = append(report.Skipped, UndoSkip{"vehicle", "Vehicle changed since the run"})
			return nil
		}
		key := "vehicle:" + h.Field
		old := asText(h.Old)
		if key == vehicleYear {
			d.ModelYear = nil
			if old != "" {
				var year int
				if err := json.Unmarshal([]byte(old), &year); err != nil {
					return err
				}
				d.ModelYear = &year
			}
		} else if v := vehicleText(&d)[key]; v != nil {
			*v = old
		} else {
			return ErrProposalChanged
		}
		fields = append(fields, key)
	}
	tx.HistoryBasis("enrich_undo", nil)
	if _, err := tx.PatchVehicleDescriptionTx(w.stop, p.Revision, d); err != nil {
		return err
	}
	report.Restored = append(report.Restored, fields...)
	return tx.Forget(string(StageGarage))
}

func (w *Writer) answerNative(ctx context.Context, tx *repo.EnrichWrite, item repo.EntityOut, q repo.EnrichQuestion, choice string) error {
	if q.Stage == string(StageGarage) {
		if ctx.Value(garagePermissionKey{}) == false {
			return repo.ErrVehicleIneligible
		}
		if _, err := tx.VehicleSnapshot(w.stop); err != nil {
			return err
		}
	} else if _, err := tx.CableSnapshot(); err != nil {
		return err
	}
	if choice == applyChoice {
		return approveProfile(tx, item, q, w.stop)
	}
	return tx.Forget(q.Stage)
}

func refreshRecalls(tx *repo.EnrichWrite, row repo.EnrichStageRow, u *repo.EnrichStageUpdate) error {
	var decision Decision
	var result Result
	if len(row.Decision) == 0 || len(row.Result) == 0 {
		return nil
	}
	if err := json.Unmarshal(row.Decision, &decision); err != nil {
		return err
	}
	if err := json.Unmarshal(row.Result, &result); err != nil {
		return err
	}
	if decision.Recalls == nil {
		return nil
	}
	vehicle, err := tx.VehicleSnapshot(false)
	if err != nil {
		return err
	}
	if vehicle.ModelYear == nil || decision.Recalls.Vehicle.Year != *vehicle.ModelYear {
		decision.Recalls = nil
		result.Recalls = nil
		result.Reason = "Recalls were not checked for this model year"
		u.Reason = result.Reason
		u.Decision = writerJSON(decision)
		u.Result = writerJSON(result)
	}
	return nil
}
