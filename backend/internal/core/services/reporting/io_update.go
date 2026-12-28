package reporting

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func (s *IOSheet) Has(tag string) bool {
	_, ok := s.findColumnForTag(tag)
	return ok
}

// Overlay only scalar columns present in the file. References and placement
// require group lookups and are handled by the importer.
func (s *IOSheet) Overlay(i int, item repo.EntityOut) (repo.EntityUpdate, error) {
	u, err := item.AsUpdate()
	if err != nil {
		return u, err
	}
	row := reflect.ValueOf(s.Rows[i])
	dst := reflect.ValueOf(&u).Elem()
	for j := 0; j < row.NumField(); j++ {
		f := row.Type().Field(j)
		switch f.Name {
		case "ID", "EntityKind", "ImportRef", "ParentImportRef", "LocationImportRef", "URL", "Location", "TagStr", "Fields", "AssetID":
			continue
		}
		if f.Name == "Quantity" && !s.HasQuantity(i) {
			continue
		}
		if s.Has(f.Tag.Get("csv")) {
			dst.FieldByName(f.Name).Set(row.Field(j))
		}
	}
	if !s.Rows[i].AssetID.Nil() {
		u.AssetID = s.Rows[i].AssetID
	}
	if len(s.custom) > 0 {
		u.Fields, err = mergeFields(u.Fields, s.cells[i])
	}
	return u, err
}

func orderFields(fields []repo.EntityFieldData) {
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].ID.String() < fields[j].ID.String() })
}

func mergeFields(existing []repo.EntityFieldData, cells []ExportItemFields) ([]repo.EntityFieldData, error) {
	orderFields(existing)
	// Typed columns identify a field by name and type. If a sheet contains
	// any typed column for a name, its legacy text columns refer to text
	// siblings only; old sheets with no type annotations retain the legacy
	// matching behavior (by name and position).
	typedNames := map[string]bool{}
	for _, cell := range cells {
		if cell.Type != "" {
			typedNames[cell.Name] = true
		}
	}
	type fieldKey struct{ name, kind string }
	indices := map[fieldKey][]int{}
	for i, f := range existing {
		key := fieldKey{name: f.Name}
		if typedNames[f.Name] {
			key.kind = f.Type
			if key.kind == "" {
				key.kind = "text"
			}
		}
		indices[key] = append(indices[key], i)
	}
	removed := map[int]bool{}
	for _, cell := range cells {
		key := fieldKey{name: cell.Name}
		if typedNames[cell.Name] {
			key.kind = cell.Type
			if key.kind == "" {
				key.kind = "text"
			}
		}
		ids := indices[key]
		if len(ids) == 0 {
			if cell.Value != "" {
				kind := cell.Type
				if kind == "" {
					kind = "text"
				}
				f := repo.EntityFieldData{Name: cell.Name, Type: kind}
				if err := setFieldValue(&f, cell.Value); err != nil {
					return nil, fmt.Errorf("field %q: %w", cell.Name, err)
				}
				existing = append(existing, f)
			}
			continue
		}
		idx := ids[0]
		indices[key] = ids[1:]
		f := &existing[idx]
		if cell.Value == "" {
			removed[idx] = true
			continue
		}
		if fieldValue(*f) == cell.Value {
			continue
		}
		if err := setFieldValue(f, cell.Value); err != nil {
			return nil, fmt.Errorf("field %q: %w", cell.Name, err)
		}
	}
	out := existing[:0]
	for i, f := range existing {
		if !removed[i] {
			out = append(out, f)
		}
	}
	return out, nil
}

func setFieldValue(f *repo.EntityFieldData, v string) error {
	f.TextValue = ""
	var err error
	switch f.Type {
	case "number":
		f.NumberValue, err = strconv.Atoi(v)
	case "boolean":
		f.BooleanValue, err = strconv.ParseBool(v)
	case "time":
		var parsed time.Time
		parsed, err = time.Parse(time.RFC3339, v)
		f.TimeValue = &repo.FieldTime{Time: parsed}
	default:
		f.TextValue = v
	}
	return err
}

func fieldValue(f repo.EntityFieldData) string {
	val := f.TextValue
	switch f.Type {
	case "number":
		if val == "" {
			val = strconv.Itoa(f.NumberValue)
		}
	case "boolean":
		if val == "" {
			val = strconv.FormatBool(f.BooleanValue)
		}
	case "time":
		if val == "" && f.TimeValue != nil {
			val = f.TimeValue.UTC().Format(time.RFC3339Nano)
		}
	}
	return val
}
