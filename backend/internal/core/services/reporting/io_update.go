package reporting

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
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
		case "ID", "EntityKind", "ImportRef", "ParentImportRef", "LocationImportRef", "URL", "Location", "TagStr", "Fields", "AssetID", "ProductBarcode":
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
	// The barcode is a pointer on the update: an absent column leaves the stored
	// value alone, an empty cell clears it and anything else is validated on save.
	cells := s.cells[i]
	if s.Has(productBarcodeHeader) {
		code := strings.TrimSpace(restoreCSVCell(s.Rows[i].ProductBarcode))
		u.ProductBarcode = &code
	} else {
		u.ProductBarcode = nil
		if code, rest, ok := promoteBarcodeCell(cells); ok {
			u.ProductBarcode = &code
			cells = rest
		}
	}
	if len(s.custom) > 0 {
		u.Fields, err = mergeFields(u.Fields, cells)
	}
	return u, err
}

const productBarcodeHeader = "HB.product_barcode"

// promoteBarcodeCell reads an old sheet's "Product Barcode" custom-field column
// as the native barcode. It does so only when the row has exactly one such
// column, the column is text and its value is a valid code; otherwise every
// such column stays an ordinary custom field. The promoted cell is emptied, so
// a field of that name left on the item is removed, not duplicated.
func promoteBarcodeCell(cells []ExportItemFields) (string, []ExportItemFields, bool) {
	index := -1
	for i, cell := range cells {
		if cell.Name != repo.ProductBarcodeFieldName {
			continue
		}
		if index != -1 {
			return "", cells, false
		}
		index = i
	}
	if index == -1 || (cells[index].Type != "" && cells[index].Type != "text") {
		return "", cells, false
	}
	code, ok := gtin.Parse(cells[index].Value)
	if !ok {
		return "", cells, false
	}
	rest := slices.Clone(cells)
	rest[index].Value = ""
	return code, rest, true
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
