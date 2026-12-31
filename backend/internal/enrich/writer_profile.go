package enrich

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

type profileProposal struct {
	Revision int64    `json:"revision"`
	Changes  []Change `json:"changes"`
}

type profileEdit struct {
	current       map[string]json.RawMessage
	pending, auto []Change
}

// profileText gives a value the form history keeps it in: history stores a
// number as text, so 1000 and "1000" are the same value.
func profileText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	return string(bytes.TrimSpace(raw))
}

func (s *stageWrite) ownsProfileValue(field string, current json.RawMessage) (bool, error) {
	h, found, err := s.tx.NewestChange(field, uuid.Nil)
	if err != nil || !found || h.Imported || h.Actor.Kind != repo.ActorEnrichment || profileText(h.New) != profileText(current) {
		return false, err
	}
	return s.tx.HasRun(h.Actor.RunID)
}

func (s *stageWrite) classifyProfile(edit *profileEdit, c Change, current json.RawMessage, force bool) error {
	if bytes.Equal(current, c.Value) {
		s.decision.Agreed = append(s.decision.Agreed, classified(c, ""))
		return nil
	}
	if !force && len(current) > 0 && string(current) != "null" && string(current) != `""` {
		owned, err := s.ownsProfileValue(c.Field, current)
		if err != nil {
			return err
		}
		if owned && c.Field == cableLength {
			owned, err = s.ownsProfileValue("cable:lengthEvidence", writerJSON(brandField))
			if err != nil {
				return err
			}
		}
		force = !owned
	}
	if force {
		edit.current[c.Field] = current
		edit.pending = append(edit.pending, c)
	} else {
		edit.auto = append(edit.auto, c)
	}
	return nil
}

func (s *stageWrite) profileEvidence(c Change) bool {
	if c.Ref != uuid.Nil || !slices.Contains(s.def.Owns, c.Field) || slices.ContainsFunc(s.retired, func(f string) bool { return strings.EqualFold(f, c.Field) }) || c.Basis != brandField || c.Source.Kind != listingEvidence || guardedJSON(s.rc.Guard, writerJSON(c)) {
		return false
	}
	_, ok := s.evidence(c, c.Source)
	return ok
}

func (s *stageWrite) askProfile(key string, edit profileEdit, revision int64) error {
	if len(edit.pending) == 0 {
		return nil
	}
	var ev []Evidence
	values := map[string]json.RawMessage{}
	for _, c := range edit.pending {
		ev = append(ev, c.Source)
		values[c.Field] = c.Value
	}
	p := proposal{Change: Change{Field: key, Value: writerJSON(values)}, Profile: &profileProposal{revision, edit.pending}}
	return s.ask(spec.QuestionProfile, key, writerJSON(edit.current), p, ev)
}

func cableCurrent(p cables.Profile, key string) json.RawMessage {
	if key == cableLength {
		return writerJSON(p.LengthMM)
	}
	if v := cableText(&p)[key]; v != nil {
		return writerJSON(*v)
	}
	return writerJSON(nil)
}

func (s *stageWrite) writeCable(res *Result) error {
	if res.State != StateVerified || len(res.Changes) == 0 {
		return nil
	}
	d, err := s.tx.CableSnapshot()
	if err != nil {
		return err
	}
	create := d.Revision == 0
	if s.item.Quantity != 1 || (create && (s.rc.Identity == nil || !strings.EqualFold(strings.TrimSpace(s.rc.Identity.Category), "cable"))) {
		res.State, res.Reason = StateUnresolved, "This item cannot hold the proposed cable profile"
		return nil
	}
	proposed := d.Profile
	if create {
		proposed.LengthEvidence = cables.Unknown
	}
	edit := profileEdit{current: map[string]json.RawMessage{}}
	for _, c := range res.Changes {
		if !s.profileEvidence(c) || s.seen[c.Field] || patchCable(&proposed, c, create) != nil {
			s.reject(c, "Invalid cable proposal or evidence")
			continue
		}
		s.seen[c.Field] = true
		if err := s.classifyProfile(&edit, c, cableCurrent(d.Profile, c.Field), create || d.Revision != s.rc.native.revision); err != nil {
			return err
		}
	}
	if create && proposed.Validate(cables.Registry()) != nil {
		res.State, res.Reason = StateUnresolved, "A complete cable profile needs a valid kind and connectors"
		return nil
	}
	if len(edit.auto) > 0 {
		if !s.rc.DryRun {
			d, err = saveCableChanges(s.tx, d, edit.auto, s.rc.AttemptID.String(), false)
			if err != nil {
				return err
			}
			s.rc.native.revision = d.Revision
			s.in.PrivateDigest = s.rc.profileDigest(StageCable)
		}
		for _, c := range edit.auto {
			s.decision.Applied = append(s.decision.Applied, classified(c, ""))
		}
	}
	key := "cable:conflict"
	if create {
		key = "cable:create"
	}
	return s.askProfile(key, edit, d.Revision)
}

func profileHistory(tx *repo.EnrichWrite, key, basis string, revision int64, changes []Change) {
	entries := map[string]string{}
	for _, c := range changes {
		_, name, _ := strings.Cut(c.Field, ":")
		entries[name] = string(writerJSON(struct {
			Evidence
			Revision int64 `json:"profileRevision"`
		}{c.Source, revision}))
		if name == "lengthMm" {
			entries["lengthEvidence"] = entries[name]
		}
		entries["created"] = entries[name]
	}
	tx.HistoryBasis(basis, writerJSON(changes[0].Source))
	tx.ProfileHistory(uuid.MustParse(key), entries)
}

func saveCableChanges(tx *repo.EnrichWrite, d repo.CableDetail, changes []Change, key string, approved bool) (repo.CableDetail, error) {
	p := d.Profile
	if d.Revision == 0 {
		p.LengthEvidence = cables.Unknown
	}
	for _, c := range changes {
		if err := patchCable(&p, c, d.Revision == 0); err != nil {
			return d, err
		}
	}
	basis := brandField
	if approved {
		basis = "enrich_answer"
	}
	profileHistory(tx, key, basis, d.Revision+1, changes)
	saved, err := tx.SaveCable(repo.CableSave{RequestKey: key, ExpectedRevision: d.Revision, Profile: p})
	if err != nil {
		return d, err
	}
	if saved.Revision != d.Revision+1 || !sameCableEdit(p, saved.Profile, changes) {
		return d, errors.New("cable verification failed")
	}
	return saved, nil
}

func sameCableEdit(expected, actual cables.Profile, changes []Change) bool {
	for _, c := range changes {
		if c.Field == cableEnds {
			if !slices.EqualFunc(expected.Endpoints, actual.Endpoints, func(a, b cables.Endpoint) bool { return a.ID == b.ID && a.Connector == b.Connector }) {
				return false
			}
		} else if !bytes.Equal(cableCurrent(expected, c.Field), cableCurrent(actual, c.Field)) {
			return false
		}
	}
	return expected.LengthEvidence == actual.LengthEvidence
}

func reviewedProfile(q repo.EnrichQuestion, changes []Change) bool {
	var proof []Evidence
	if json.Unmarshal(q.Evidence, &proof) != nil || len(proof) != len(changes) {
		return false
	}
	values := make(map[string]json.RawMessage, len(changes))
	for i, c := range changes {
		if c.Ref != uuid.Nil || c.Basis != brandField || !bytes.Equal(writerJSON(c.Source), writerJSON(proof[i])) {
			return false
		}
		values[c.Field] = c.Value
	}
	return len(values) == len(changes) && bytes.Equal(q.Proposed, writerJSON(values))
}

func approveProfile(tx *repo.EnrichWrite, item repo.EntityOut, q repo.EnrichQuestion, stop bool) error {
	var p proposal
	if json.Unmarshal(q.Change, &p) != nil || p.Profile == nil || len(p.Profile.Changes) == 0 || !reviewedProfile(q, p.Profile.Changes) || !item.UpdatedAt.Equal(p.Revision) {
		return ErrProposalChanged
	}
	settings, err := tx.Settings()
	if err != nil {
		return err
	}
	def := answerDefinition(Stage(q.Stage))
	for _, c := range p.Profile.Changes {
		if !slices.Contains(def.Owns, c.Field) || slices.ContainsFunc(settings.RetiredFields, func(f string) bool { return strings.EqualFold(f, c.Field) }) || c.Source.Kind != listingEvidence || c.Source.URL == "" {
			return ErrProposalChanged
		}
	}
	if def.Stage == StageGarage {
		d, err := tx.VehicleSnapshot(stop)
		if err != nil {
			return err
		}
		if int64(d.Revision) != p.Profile.Revision {
			return ErrProposalChanged
		}
		if _, err := saveVehicle(tx, stop, d, p.Profile.Changes, q.ID, true); err != nil {
			return err
		}
		return tx.Forget(q.Stage)
	}
	if def.Stage != StageCable {
		return ErrProposalChanged
	}
	d, err := tx.CableSnapshot()
	if err != nil {
		return err
	}
	if d.Revision != p.Profile.Revision || item.Quantity != 1 {
		return ErrProposalChanged
	}
	_, err = saveCableChanges(tx, d, p.Profile.Changes, q.ID.String(), true)
	if err != nil {
		return err
	}
	return tx.Forget(q.Stage)
}

func undoCable(tx *repo.EnrichWrite, rows []repo.ItemChange, report *UndoReport) error {
	var edits []repo.ItemChange
	for _, h := range rows {
		if h.Kind == repo.HistoryCableProfile {
			edits = append(edits, h)
		}
	}
	if len(edits) == 0 {
		return nil
	}
	d, err := tx.CableSnapshot()
	if err != nil {
		return err
	}
	if edits[len(edits)-1].Actor.Kind != repo.ActorEnrichment {
		return nil
	}
	changed, err := tx.CableChangedSince(d.ID, edits[0].At)
	if err != nil {
		return err
	}
	revision := d.Revision
	var set uuid.UUID
	var fields []string
	for i := len(edits) - 1; i >= 0; i-- {
		h := edits[i]
		if h.Actor.Kind != repo.ActorEnrichment {
			break
		}
		if set != h.ChangeSet {
			if set != uuid.Nil {
				revision--
			}
			set = h.ChangeSet
		}
		var meta struct {
			Revision int64 `json:"profileRevision"`
		}
		if changed || json.Unmarshal(h.Source, &meta) != nil || meta.Revision != revision {
			report.Skipped = append(report.Skipped, UndoSkip{"cable", "Cable or test results changed since the run"})
			return nil
		}
		key := "cable:" + h.Field
		old := asText(h.Old)
		switch key {
		case cableLength:
			d.Profile.LengthMM = nil
			if old != "" {
				mm, err := strconv.ParseInt(old, 10, 64)
				if err != nil {
					return err
				}
				d.Profile.LengthMM = &mm
			}
		case "cable:lengthEvidence":
			d.Profile.LengthEvidence = old
		default:
			v := cableText(&d.Profile)[key]
			if v == nil {
				return ErrProposalChanged
			}
			*v = old
		}
		fields = append(fields, key)
	}
	tx.HistoryBasis("enrich_undo", nil)
	if _, err = tx.SaveCable(repo.CableSave{RequestKey: uuid.NewString(), ExpectedRevision: d.Revision, Profile: d.Profile}); err != nil {
		return err
	}
	report.Restored = append(report.Restored, fields...)
	return tx.Forget(string(StageCable))
}

// VerifyProfile checks the revision read back at save time. Later member
// revisions are authoritative, as for ordinary item fields.
func (rc *RunContext) VerifyProfile(tx *repo.EnrichWrite, h repo.ItemChange) error {
	if h.Actor.Kind != repo.ActorEnrichment || h.Imported {
		return nil
	}
	var meta struct {
		Revision int64 `json:"profileRevision"`
	}
	if json.Unmarshal(h.Source, &meta) != nil || meta.Revision < 1 {
		return ErrProposalChanged
	}
	if h.Kind == repo.HistoryCableProfile {
		p, err := tx.CableSnapshot()
		if err != nil {
			return err
		}
		if p.Revision < meta.Revision {
			return ErrProposalChanged
		}
	} else {
		p, err := tx.VehicleSnapshot(rc.native.stop)
		if err != nil {
			return err
		}
		if int64(p.Revision) < meta.Revision {
			return ErrProposalChanged
		}
	}
	return nil
}
