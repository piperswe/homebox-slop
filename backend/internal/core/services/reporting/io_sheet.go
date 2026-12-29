package reporting

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

const customFieldHeaderPrefix = "HB.field."
const typedFieldHeaderPrefix = "HB.typed_field."

func customFieldHeader(f ExportItemFields) string {
	if f.Type != "" && f.Type != "text" {
		return typedFieldHeaderPrefix + f.Type + "." + f.Name
	}
	return customFieldHeaderPrefix + f.Name
}

// IOSheet is the representation of a CSV/TSV sheet that is used for importing/exporting
// items from homebox. It is used to read/write the data from/to a CSV/TSV file given
// the standard format of the file.
//
// See ExportCSVRow for the format of the data in the sheet.
type IOSheet struct {
	cells            [][]ExportItemFields
	headers          []string
	custom           []int
	index            map[string][]int
	quantityProvided []bool
	Rows             []ExportCSVRow
}

func (s *IOSheet) validateImportHeaders() error {
	if len(s.index) == 0 {
		return ErrNoHomeboxHeaders
	}
	if !s.Has("HB.name") && !s.Has("HB.import_ref") {
		return fmt.Errorf("CSV requires HB.name or HB.import_ref")
	}
	for _, col := range s.custom {
		header := s.headers[col]
		if typed, ok := strings.CutPrefix(header, typedFieldHeaderPrefix); ok {
			kind, name, found := strings.Cut(typed, ".")
			if !found || strings.TrimSpace(name) == "" || (kind != "number" && kind != "boolean" && kind != "time") {
				return fmt.Errorf("invalid typed custom field header %q", header)
			}
		} else if strings.TrimSpace(strings.TrimPrefix(header, customFieldHeaderPrefix)) == "" {
			return fmt.Errorf("invalid custom field header %q", header)
		}
	}
	return nil
}

// HasQuantity reports whether the imported row supplied a quantity, including zero.
func (s *IOSheet) HasQuantity(index int) bool {
	return index >= 0 && index < len(s.quantityProvided) && s.quantityProvided[index]
}

// RetainRows keeps parsed rows and their parallel cell metadata together.
func (s *IOSheet) RetainRows(keep func(int) bool) {
	n := 0
	for i := range s.Rows {
		if keep(i) {
			s.Rows[n], s.cells[n], s.quantityProvided[n] = s.Rows[i], s.cells[i], s.quantityProvided[i]
			n++
		}
	}
	s.Rows = s.Rows[:n]
	s.cells = s.cells[:n]
	s.quantityProvided = s.quantityProvided[:n]
}

func (s *IOSheet) indexHeaders() {
	s.index = make(map[string][]int, len(s.headers))
	s.custom = s.custom[:0]

	for i, h := range s.headers {
		if strings.HasPrefix(h, customFieldHeaderPrefix) || strings.HasPrefix(h, typedFieldHeaderPrefix) {
			s.custom = append(s.custom, i)
		}

		if strings.HasPrefix(h, "HB.") {
			s.index[h] = append(s.index[h], i)
		}
	}
}

// primaryCSVTag returns the primary header name from a csv struct tag which
// may contain alternatives separated by '|'. For example: "HB.tags|HB.labels"
// will return "HB.tags".
func primaryCSVTag(tag string) string {
	if tag == "" {
		return ""
	}
	if i := strings.Index(tag, "|"); i >= 0 {
		return strings.TrimSpace(tag[:i])
	}
	return tag
}

// csvTagAlternatives splits a tag with alternatives separated by '|'.
func csvTagAlternatives(tag string) []string {
	if tag == "" {
		return nil
	}
	parts := strings.Split(tag, "|")
	return lo.Map(parts, func(s string, _ int) string {
		return strings.TrimSpace(s)
	})
}

// findColumnForTag tries to find a column index for a csv tag. The tag may
// contain multiple alternatives separated by '|'. It will return the first
// matching column index it finds.
func (s *IOSheet) findColumnForTag(tag string) (int, bool) {
	if s.index == nil {
		s.indexHeaders()
	}

	// Try primary tag first and then alternatives.
	alts := csvTagAlternatives(tag)
	if len(alts) == 0 {
		return s.GetColumn(tag)
	}

	for _, t := range alts {
		if col, ok := s.GetColumn(t); ok {
			return col, true
		}
	}

	return 0, false
}

func (s *IOSheet) GetColumn(str string) (col int, ok bool) {
	if s.index == nil {
		s.indexHeaders()
	}

	columns := s.index[str]
	if len(columns) == 0 {
		return 0, false
	}
	return columns[len(columns)-1], true
}

// Read reads a CSV/TSV and populates the "Rows" field with the data from the sheet
// Custom Fields are supported via the `HB.field.*` headers. The `HB.field.*` the "Name"
// of the field is the part after the `HB.field.` prefix. Additionally, Custom Fields with
// no value are excluded from the row.Fields slice, this includes empty strings.
//
// Note That
//   - the first row is assumed to be the header
//   - at least 1 row of data is required
//   - rows and columns must be rectangular (i.e. all rows must have the same number of columns)
func (s *IOSheet) Read(data io.Reader) error {
	sheet, err := readRawCsv(data)
	if err != nil {
		return err
	}

	if len(sheet) < 2 {
		return fmt.Errorf("%w: sheet must have at least 1 row of data (header + 1)", ErrInvalidCSV)
	}

	s.headers = sheet[0]
	s.indexHeaders()
	if err := s.validateImportHeaders(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCSV, err)
	}
	s.Rows = make([]ExportCSVRow, len(sheet)-1)
	s.cells = make([][]ExportItemFields, len(s.Rows))
	s.quantityProvided = make([]bool, len(s.Rows))
	quantityColumn, quantityHeader := s.GetColumn("HB.quantity")

	for i, row := range sheet[1:] {
		if len(row) != len(s.headers) {
			return fmt.Errorf("%w: row has %d columns, expected %d", ErrInvalidCSV, len(row), len(s.headers))
		}

		rowData := ExportCSVRow{}
		s.quantityProvided[i] = quantityHeader && strings.TrimSpace(row[quantityColumn]) != ""

		st := reflect.TypeOf(ExportCSVRow{})

		for i := 0; i < st.NumField(); i++ {
			field := st.Field(i)
			tag := field.Tag.Get("csv")
			if tag == "" || tag == "-" {
				continue
			}

			col, ok := s.findColumnForTag(tag)
			if !ok {
				continue
			}

			val := row[col]
			v, err := parseCSVField(field, val)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrInvalidCSV, err)
			}
			log.Debug().
				Str("tag", tag).
				Interface("val", v).
				Str("type", fmt.Sprintf("%T", v)).
				Msg("parsed value")

			// Nil values are not allowed except for pointer fields (e.g. optional floats).
			if v == nil && field.Type.Kind() != reflect.Pointer {
				return fmt.Errorf("%w: could not convert %q to %s", ErrInvalidCSV, val, field.Type)
			}

			ptrField := reflect.ValueOf(&rowData).Elem().Field(i)
			if v == nil {
				ptrField.Set(reflect.Zero(field.Type))
			} else {
				ptrField.Set(reflect.ValueOf(v))
			}
		}

		if err := s.readPreciseNames(row, i+2, &rowData); err != nil {
			return err
		}

		// Older standard exports identify locations by the entity URL.
		if rowData.EntityKind == "" && rowData.ID != "" && strings.HasSuffix(rowData.URL, "/location/"+rowData.ID) {
			if _, err := uuid.Parse(rowData.ID); err == nil {
				rowData.EntityKind = "location"
			}
		}
		if rowData.EntityKind != "" && rowData.EntityKind != "item" && rowData.EntityKind != "location" {
			return fmt.Errorf("%w: invalid HB.entity_kind %q", ErrInvalidCSV, rowData.EntityKind)
		}
		for _, col := range s.custom {
			header := s.headers[col]
			f := ExportItemFields{Name: strings.TrimPrefix(header, customFieldHeaderPrefix), Value: restoreCSVCell(row[col])}
			if strings.HasPrefix(header, typedFieldHeaderPrefix) {
				f.Type, f.Name, _ = strings.Cut(strings.TrimPrefix(header, typedFieldHeaderPrefix), ".")
			}
			s.cells[i] = append(s.cells[i], f)
			if f.Value != "" {
				rowData.Fields = append(rowData.Fields, f)
			}
		}

		s.Rows[i] = rowData
	}

	return nil
}

// parseCSVField binds strict scalar validation to the declared CSV field
// type, separately from row/header and relationship handling.
func parseCSVField(field reflect.StructField, val string) (interface{}, error) {
	trimmed := strings.TrimSpace(val)

	var v interface{}
	var parseErr error

	switch field.Type {
	case reflect.TypeOf(""):
		v = restoreCSVCell(val)
	case reflect.TypeOf(int(0)):
		v = int(0)
		if trimmed != "" {
			v, parseErr = strconv.Atoi(trimmed)
		}
	case reflect.TypeOf(bool(false)):
		v = false
		if trimmed != "" {
			v, parseErr = strconv.ParseBool(trimmed)
		}
	case reflect.TypeOf(float64(0)):
		parsed := float64(0)
		if trimmed != "" {
			parsed, parseErr = strconv.ParseFloat(trimmed, 64)
		}
		if math.IsNaN(parsed) || math.IsInf(parsed, 0) || (field.Name == "Quantity" && parsed < 0) {
			parseErr = fmt.Errorf("invalid numeric value")
		}
		v = parsed
	case reflect.TypeOf((*float64)(nil)):
		if trimmed == "" {
			v = (*float64)(nil)
		} else {
			parsed, err := strconv.ParseFloat(trimmed, 64)
			if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
				return nil, fmt.Errorf("invalid number %q for %s", val, primaryCSVTag(field.Tag.Get("csv")))
			}
			v = &parsed
		}

	// Custom Types
	case reflect.TypeOf(types.Date{}):
		parsed := types.DateFromString(trimmed)
		if trimmed != "" && parsed.Time().IsZero() {
			parseErr = fmt.Errorf("invalid date")
		}
		v = parsed
	case reflect.TypeOf(repo.AssetID(0)):
		parsed := repo.AssetID(0)
		if trimmed != "" {
			var ok bool
			parsed, ok = repo.ParseAssetID(trimmed)
			if !ok {
				parseErr = fmt.Errorf("invalid asset ID")
			}
		}
		v = parsed
	case reflect.TypeOf(LocationString{}):
		v = parseLocationString(restoreCSVCell(val))
	case reflect.TypeOf(TagString{}):
		v = parseTagString(restoreCSVCell(val))
	}

	if parseErr != nil {
		return nil, fmt.Errorf("invalid value for %s: %w", primaryCSVTag(field.Tag.Get("csv")), parseErr)
	}
	return v, nil
}

// resolvePhysicalLocationID returns the entity ID whose parent chain forms the
// CSV HB.location path for item: its explicit location override when valid,
// otherwise its nearest location ancestor along the parent chain (ignoring
// intermediate items' overrides). Falls back to the first missing parent ID if
// entitiesByID is a partial slice. inheritedMemo caches nearest-location-
// ancestor results per entity ID so deep acyclic chains run in O(N) total work.
func resolvePhysicalLocationID(
	ctx context.Context,
	entitiesByID map[uuid.UUID]repo.EntityOut,
	item repo.EntityOut,
	inheritedMemo map[uuid.UUID]uuid.UUID,
) (uuid.UUID, error) {
	var overrideID uuid.UUID
	switch {
	case item.EntitySummary.Location != nil:
		overrideID = item.EntitySummary.Location.ID
	case item.LocationID != nil:
		overrideID = *item.LocationID
	}
	if overrideID != uuid.Nil {
		if loc, ok := entitiesByID[overrideID]; ok && loc.EntityType != nil && loc.EntityType.IsLocation {
			return loc.ID, nil
		}
	}

	if cached, ok := inheritedMemo[item.ID]; ok {
		return cached, nil
	}

	var path []uuid.UUID
	cachePath := func(res uuid.UUID) uuid.UUID {
		for _, id := range path {
			inheritedMemo[id] = res
		}
		return res
	}

	seen := map[uuid.UUID]bool{item.ID: true}
	path = append(path, item.ID)
	cur := item
	for cur.Parent != nil {
		if err := ctx.Err(); err != nil {
			return uuid.Nil, err
		}
		parentID := cur.Parent.ID
		if seen[parentID] {
			return cachePath(uuid.Nil), nil
		}
		parent, ok := entitiesByID[parentID]
		if !ok {
			return cachePath(parentID), nil
		}
		if parent.EntityType != nil && parent.EntityType.IsLocation {
			return cachePath(parent.ID), nil
		}
		if cached, ok := inheritedMemo[parentID]; ok {
			return cachePath(cached), nil
		}
		seen[parentID] = true
		path = append(path, parentID)
		cur = parent
	}
	return cachePath(uuid.Nil), nil
}

// ReadItems writes the sheet to a writer.
func (s *IOSheet) ReadItems(ctx context.Context, entities []repo.EntityOut, gid uuid.UUID, repos *repo.AllRepos, hbURL string) error {
	s.Rows = make([]ExportCSVRow, len(entities))
	return s.visitItems(ctx, entities, gid, repos, hbURL, func(i int, row *ExportCSVRow) error { s.Rows[i] = *row; return nil })
}

func exportField(f repo.EntityFieldData) ExportItemFields {
	field := ExportItemFields{Name: f.Name}
	switch f.Type {
	case "number", "boolean", "time":
		field.Type = f.Type
	}
	return field
}

func (s *IOSheet) prepareHeaders(entities []repo.EntityOut) {
	maxFieldCounts := map[string]int{}
	counts := map[string]int{}
	for i := range entities {
		clear(counts)
		for _, f := range entities[i].Fields {
			name := customFieldHeader(exportField(f))
			counts[name]++
			maxFieldCounts[name] = max(maxFieldCounts[name], counts[name])
		}
	}
	// Extract and sort additional headers for deterministic output
	customHeaders := lo.Keys(maxFieldCounts)

	sort.Strings(customHeaders)

	st := reflect.TypeOf(ExportCSVRow{})

	s.headers = nil
	// Write headers (use the primary tag when alternatives are provided)
	for i := 0; i < st.NumField(); i++ {
		field := st.Field(i)
		tag := field.Tag.Get("csv")
		if tag == "" || tag == "-" {
			continue
		}

		s.headers = append(s.headers, primaryCSVTag(tag))
	}

	s.headers = append(s.headers, CSVLocationPathJSON, CSVTagsJSON)

	// Repeated columns retain the original field name. The importer already
	// reads custom fields by column position, ignoring unused cells.
	for _, name := range customHeaders {
		for range maxFieldCounts[name] {
			s.headers = append(s.headers, name)
		}
	}
	s.indexHeaders()
}

// WriteItemsCSV emits one record at a time. The entity graph is still needed
// to resolve parent references, inherited locations and repeated field headers.
func WriteItemsCSV(ctx context.Context, dst io.Writer, entities []repo.EntityOut, gid uuid.UUID, repos *repo.AllRepos, hbURL string) error {
	var sheet IOSheet
	writer := csv.NewWriter(dst)
	var encode func(int, *ExportCSVRow) ([]string, error)
	err := sheet.visitItems(ctx, entities, gid, repos, hbURL, func(i int, row *ExportCSVRow) error {
		if i == 0 {
			if err := writer.Write(sheet.headers); err != nil {
				return err
			}
			encode = sheet.rowEncoder()
		}
		record, err := encode(i, row)
		if err != nil {
			return err
		}
		return writer.Write(record)
	})
	if err != nil {
		return err
	}
	if len(entities) == 0 {
		if err := writer.Write(sheet.headers); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func (s *IOSheet) visitItems(ctx context.Context, entities []repo.EntityOut, gid uuid.UUID, repos *repo.AllRepos, hbURL string, emit func(int, *ExportCSVRow) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.prepareHeaders(entities)
	entitiesByID := lo.SliceToMap(entities, func(item repo.EntityOut) (uuid.UUID, repo.EntityOut) {
		return item.ID, item
	})
	refs := csvExportRefs(entities)
	locationRefs := csvLocationLinkRefs(entities, refs)
	inheritedMemo := make(map[uuid.UUID]uuid.UUID, len(entities))
	pathCache := map[uuid.UUID]LocationString{}

	for i := range entities {
		if err := ctx.Err(); err != nil {
			return err
		}
		item := entities[i]

		var locString LocationString
		var parentImportRef, locationImportRef string
		if item.Parent != nil {
			if parent, ok := entitiesByID[item.Parent.ID]; ok && parent.EntityType != nil && !parent.EntityType.IsLocation {
				parentImportRef = refs[parent.ID]
			}
		}
		locationID, err := resolvePhysicalLocationID(ctx, entitiesByID, item, inheritedMemo)
		if err != nil {
			return err
		}
		if locationID != uuid.Nil {
			if location, ok := entitiesByID[locationID]; ok {
				locationImportRef = locationRefs[location.ID]
			}
			if cached, ok := pathCache[locationID]; ok {
				locString = cached
			} else {
				locPaths, err := repos.Entities.PathForEntity(ctx, gid, locationID)
				if err != nil {
					log.Error().Err(err).Msg("could not get entity path")
					return err
				}
				locString = fromPathSlice(locPaths)
				pathCache[locationID] = locString
			}
		}

		tagString := lo.Map(item.Tags, func(l repo.TagSummary, _ int) string {
			return l.Name
		})

		url := generateEntityURL(item, hbURL)

		orderFields(item.Fields)
		customFields := lo.Map(item.Fields, func(f repo.EntityFieldData, _ int) ExportItemFields {
			field := exportField(f)
			field.Value = fieldValue(f)
			return field
		})
		kind := "item"
		if item.EntityType != nil && item.EntityType.IsLocation {
			kind = "location"
		}
		row := ExportCSVRow{
			ID:         item.ID.String(),
			EntityKind: kind,
			// fill struct
			Location: locString,
			TagStr:   tagString,

			ImportRef:         refs[item.ID],
			ParentImportRef:   parentImportRef,
			LocationImportRef: locationImportRef,
			AssetID:           item.AssetID,
			Name:              item.Name,
			Quantity:          item.Quantity,
			Description:       item.Description,
			Insured:           item.Insured,
			Archived:          item.Archived,
			URL:               url,

			PurchasePrice: item.PurchasePrice,
			PurchaseFrom:  item.PurchaseFrom,
			PurchaseDate:  item.PurchaseDate,

			EstimatedMarketValue:              item.EstimatedMarketValue,
			EstimatedMarketValueDate:          item.EstimatedMarketValueDate,
			EstimatedMarketValueJustification: item.EstimatedMarketValueJustification,

			Manufacturer: item.Manufacturer,
			ModelNumber:  item.ModelNumber,
			SerialNumber: item.SerialNumber,
			// Text, so a leading zero survives the round trip.
			ProductBarcode: item.ProductBarcode,

			LifetimeWarranty: item.LifetimeWarranty,
			WarrantyExpires:  item.WarrantyExpires,
			WarrantyDetails:  item.WarrantyDetails,

			SoldTo:    item.SoldTo,
			SoldDate:  item.SoldDate,
			SoldPrice: item.SoldPrice,
			SoldNotes: item.SoldNotes,

			Notes:  item.Notes,
			Fields: customFields,
		}

		if err := emit(i, &row); err != nil {
			return err
		}
	}
	return nil
}

func generateEntityURL(entity repo.EntityOut, d string) string {
	if entity.ID == uuid.Nil {
		return ""
	}
	prefix := "item"
	if entity.EntityType != nil && entity.EntityType.IsLocation {
		prefix = "location"
	}
	return fmt.Sprintf("%s/%s/%s", d, prefix, entity.ID.String())
}

// CSV writes the current sheet to a 2d array, for compatibility with TSV/CSV files.
func (s *IOSheet) CSV() ([][]string, error) {
	memcsv := make([][]string, len(s.Rows)+1)

	memcsv[0] = s.headers
	encode := s.rowEncoder()
	for i := range s.Rows {
		record, err := encode(i, &s.Rows[i])
		if err != nil {
			return nil, err
		}
		memcsv[i+1] = record
	}
	return memcsv, nil
}

func (s *IOSheet) rowEncoder() func(int, *ExportCSVRow) ([]string, error) {
	if s.index == nil {
		s.indexHeaders()
	}
	type column struct {
		index, col int
		typ        reflect.Type
	}
	var columns []column
	st := reflect.TypeOf(ExportCSVRow{})
	for i := 0; i < st.NumField(); i++ {
		field := st.Field(i)
		tag := field.Tag.Get("csv")
		if tag == "" || tag == "-" {
			continue
		}
		if col, ok := s.findColumnForTag(tag); ok {
			columns = append(columns, column{i, col, field.Type})
		}
	}
	fieldPositions := map[string]int{}
	return func(i int, row *ExportCSVRow) ([]string, error) {
		rowIdx := i + 1
		record := make([]string, len(s.headers))
		rv := reflect.ValueOf(row).Elem()
		for _, field := range columns {
			val := rv.Field(field.index)
			var v string

			switch field.typ {
			case reflect.TypeOf(""):
				v = neutralizeCSVCell(val.String())
			case reflect.TypeOf(int(0)):
				v = strconv.Itoa(int(val.Int()))
			case reflect.TypeOf(bool(false)):
				v = strconv.FormatBool(val.Bool())
			case reflect.TypeOf(float64(0)):
				v = strconv.FormatFloat(val.Float(), 'f', -1, 64)
			case reflect.TypeOf((*float64)(nil)):
				if val.IsNil() {
					v = ""
				} else {
					v = strconv.FormatFloat(val.Elem().Float(), 'f', -1, 64)
				}

			// Custom Types
			case reflect.TypeOf(types.Date{}):
				v = val.Interface().(types.Date).String()
			case reflect.TypeOf(repo.AssetID(0)):
				v = val.Interface().(repo.AssetID).String()
			case reflect.TypeOf(LocationString{}):
				v = neutralizeCSVCell(val.Interface().(LocationString).String())
			case reflect.TypeOf(TagString{}):
				v = neutralizeCSVCell(val.Interface().(TagString).String())
			default:
				log.Debug().Str("type", field.typ.String()).Msg("unknown type")
			}

			record[field.col] = v
		}

		for _, cell := range []struct {
			header string
			names  []string
			legacy []string
		}{
			{CSVLocationPathJSON, row.Location, parseLocationString(row.Location.String())},
			{CSVTagsJSON, row.TagStr, parseTagString(row.TagStr.String())},
		} {
			if slices.Equal(cell.names, cell.legacy) {
				continue
			}
			if col, ok := s.GetColumn(cell.header); ok {
				encoded, err := writeCSVNames(cell.names)
				if err != nil {
					return nil, fmt.Errorf("%w: CSV row %d %s: %w", ErrInvalidCSV, rowIdx+1, cell.header, err)
				}
				record[col] = encoded
			}
		}

		clear(fieldPositions)
		for _, f := range row.Fields {
			header := customFieldHeader(f)
			columns := s.index[header]
			pos := fieldPositions[header]
			if pos >= len(columns) {
				continue
			}

			record[columns[pos]] = neutralizeCSVCell(f.Value)
			fieldPositions[header] = pos + 1
		}
		return record, nil
	}
}

func (s *IOSheet) readPreciseNames(raw []string, rowNumber int, row *ExportCSVRow) error {
	if col, ok := s.GetColumn(CSVLocationPathJSON); ok {
		names, err := readCSVNames(raw[col])
		if err != nil {
			return fmt.Errorf("%w: CSV row %d %s: %w", ErrInvalidCSV, rowNumber, CSVLocationPathJSON, err)
		}
		if names != nil {
			row.Location = names
		}
	}
	if col, ok := s.GetColumn(CSVTagsJSON); ok {
		names, err := readCSVNames(raw[col])
		if err != nil {
			return fmt.Errorf("%w: CSV row %d %s: %w", ErrInvalidCSV, rowNumber, CSVTagsJSON, err)
		}
		if names != nil {
			row.TagStr = lo.Uniq(names)
		}
	}
	return nil
}
