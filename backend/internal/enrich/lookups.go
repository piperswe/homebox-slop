package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

type lookupFact struct {
	Source string `json:"source"`
	Field  string `json:"field"`
	Value  string `json:"value"`
}

func (rc *RunContext) researchDigest(stage Stage, vin string) string {
	var grants, names []string
	if rc.Model != nil {
		for _, key := range stageRequirement(stage).Data {
			if rc.Model.Allows(key) {
				grants = append(grants, key)
			}
		}
	}
	for _, s := range sources.Catalog() {
		if enabled(rc, stage, s.Name) {
			names = append(names, s.Name)
		}
	}
	if stage == StageIdentify && rc.Research.decodeVIN != nil {
		rc.vinKey = inputDigest(writerJSON([]any{vin, grants}))
		if b, ok := rc.Model.(bindingInfo); ok {
			rc.vinKey = inputDigest(writerJSON([]any{rc.vinKey, b.Profile(), b.Recipient()}))
		}
	}
	return inputDigest(writerJSON([]any{grants, names, rc.Settings.SearchBackend, rc.vinKey}))
}

func (rc *RunContext) lookup(source, field, value string) {
	if value == "" || rc.Guard.Check(value) != nil {
		return
	}
	rc.lookups = append(rc.lookups, lookupFact{source, field, value})
	if field == brandField || field == modelField || field == barcode {
		rc.Retrieved.AddLookup(source, field)
	}
}

// AddProductRows converts product lookup results into field-scoped evidence.
func (rc *RunContext) AddProductRows(v any) {
	rows, _ := v.([]map[string]string)
	for _, row := range rows {
		for _, k := range []string{"name", brandField, modelField, barcode} {
			rc.lookup(row["source"], k, row[k])
		}
	}
}

// KeyedResearch keeps vehicle identifiers outside tool arguments and prompts.
func (rc *RunContext) KeyedResearch(ctx context.Context, code string) error {
	if rc.Retrieved == nil {
		rc.Retrieved = &Retrieved{}
	}
	if researchAvailable(vinTool, StageIdentify, rc) {
		if rc.decodedVIN == nil {
			v, err := rc.Research.decodeVIN(ctx, vinAccess(rc))
			if fatalLookup(ctx, err) {
				return err
			}
			rc.decodedVIN = &v
		}
		v := rc.decodedVIN
		rc.lookup("nhtsa", brandField, v.Make)
		rc.lookup("nhtsa", modelField, v.Model)
		rc.lookup("nhtsa", "year", v.ModelYear)
	}
	if !gtin.ValidLabel(code) {
		code = rc.photoCode
	}
	isbn := len(code) == 13 && (strings.HasPrefix(code, "978") || strings.HasPrefix(code, "979"))
	if !isbn && gtin.ValidLabel(code) && rc.Model.Allows("customFields") && rc.Guard.Check(code) == nil && enabled(rc, StageIdentify, "musicbrainz") && rc.Research.Archive != nil {
		rec, ok, err := sources.LookupMusicBrainz(ctx, rc.Research.Archive, code)
		if fatalLookup(ctx, err) {
			return err
		}
		if ok {
			rc.lookup(rec.Source, "title", rec.Title)
			maker := rec.Publisher
			if maker == "" {
				maker = rec.Creator
			}
			rc.lookup(rec.Source, brandField, maker)
			rc.lookup(rec.Source, modelField, rec.CatalogNumber)
			rc.lookup(rec.Source, barcode, code)
		}
	}
	return nil
}

func fatalLookup(ctx context.Context, err error) bool {
	return err != nil && (ctx.Err() != nil || errors.Is(err, sources.ErrReservation) || PauseReason(err) != "")
}

func (rc *RunContext) publicExtras(fields map[string]json.RawMessage) {
	for k, v := range rc.publicData {
		fields[k] = v
	}
	if len(rc.lookups) > 0 {
		fields["lookups"] = writerJSON(rc.lookups)
	}
}

func (rc *RunContext) carryVIN(prev *RunContext) {
	if prev != nil && rc != nil && prev.vinKey != "" && prev.vinKey == rc.vinKey {
		rc.decodedVIN = prev.decodedVIN
	}
}
