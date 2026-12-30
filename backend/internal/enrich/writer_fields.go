package enrich

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

const (
	descriptionField = "description"
	heldItem         = "held_item"
	aiText           = "aiDescription"
	barcode          = "productBarcode"
	serial           = "serialNumber"
	customPrefix     = "custom:"
	tagField         = "tags"
	brandField       = "manufacturer"
	modelField       = "modelNumber"
)

func writerJSON(v any) json.RawMessage {
	// Only server-built strings, validated raw values, and typed records.
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func asText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

func fieldKey(c Change) string {
	if strings.HasPrefix(c.Field, customPrefix) {
		return customPrefix + c.Ref.String()
	}
	return c.Field
}

func customRow(item repo.EntityOut, c Change) (repo.EntityFieldData, bool) {
	for _, f := range item.Fields {
		if f.ID == c.Ref && c.Field == customPrefix+f.Name {
			return f, true
		}
	}
	return repo.EntityFieldData{}, false
}

func customValue(f repo.EntityFieldData, v string) (repo.EntityFieldData, error) {
	var err error
	switch f.Type {
	case "text":
		if len(v) > 500 {
			return f, errors.New("custom field too long")
		}
		f.TextValue = v
	case "number":
		f.NumberValue, err = strconv.Atoi(v)
	case "boolean":
		f.BooleanValue, err = strconv.ParseBool(v)
	case "time":
		f.TimeValue = nil
		if v != "" {
			f.TimeValue = &repo.FieldTime{}
			err = json.Unmarshal(writerJSON(v), f.TimeValue)
		}
	default:
		err = errors.New("unknown field type")
	}
	return f, err
}

func currentText(item repo.EntityOut, c Change) string {
	switch c.Field {
	case warrantyExpires:
		return item.WarrantyExpires.String()
	case warrantyDetails:
		return item.WarrantyDetails
	case lifetimeWarranty:
		return strconv.FormatBool(item.LifetimeWarranty)
	case purchaseFrom:
		return item.PurchaseFrom
	case purchaseDate:
		return item.PurchaseDate.String()
	case repo.HistoryFieldPurchasePrice:
		if item.PurchasePrice != 0 || item.PurchasePriceKnown {
			return repo.HistoryValue(item.PurchasePrice)
		}
	case repo.HistoryFieldMarketValue:
		if item.EstimatedMarketValue != nil || !item.EstimatedMarketValueDate.Time().IsZero() || item.EstimatedMarketValueJustification != "" {
			return string(writerJSON(map[string]string{"value": repo.HistoryValue(item.EstimatedMarketValue), "date": repo.HistoryValue(item.EstimatedMarketValueDate), "justification": item.EstimatedMarketValueJustification}))
		}
	case "name":
		return item.Name
	case descriptionField:
		return item.Description
	case aiText:
		return item.AIDescription
	case serial:
		return item.SerialNumber
	case barcode:
		return item.ProductBarcode
	case brandField:
		return item.Manufacturer
	case modelField:
		return item.ModelNumber
	case tagField:
		for _, v := range item.Tags {
			if v.ID == c.Ref {
				return v.Name
			}
		}
	default:
		if f, ok := customRow(item, c); ok {
			return f.PrintableValue()
		}
	}
	return ""
}

// snapshotValue mirrors Project's representation, including row IDs for
// same-named custom fields. Only projected keys are ever consulted.
func snapshotValue(item repo.EntityOut, key string) json.RawMessage {
	switch key {
	case purchaseDate:
		return writerJSON(item.PurchaseDate)
	case purchaseFrom:
		return writerJSON(item.PurchaseFrom)
	case repo.HistoryFieldPurchasePrice:
		return writerJSON(map[string]any{"amount": item.PurchasePrice, "known": item.PurchasePrice != 0 || item.PurchasePriceKnown})
	case "notes":
		return writerJSON(item.Notes)
	case "entityType":
		if item.EntityType != nil {
			return writerJSON(item.EntityType.Name)
		}
	case tagField:
		tags := map[uuid.UUID]string{}
		for _, t := range item.Tags {
			tags[t.ID] = t.Name
		}
		return writerJSON(tags)
	case "name", descriptionField, aiText, serial, barcode, brandField, modelField:
		return writerJSON(currentText(item, Change{Field: key}))
	default:
		for _, v := range item.Fields {
			if key == customPrefix+v.ID.String() {
				return writerJSON(projectedField{v.ID, v.Name, v.Type, v.PrintableValue()})
			}
		}
	}
	return nil
}

func fieldAllowed(def Definition, retired []string, c Change) string {
	custom := strings.HasPrefix(c.Field, customPrefix)
	owned := slices.Contains(def.Owns, c.Field) || custom && slices.Contains(def.Owns, "custom:*")
	if !owned {
		return "not owned by this stage"
	}
	if slices.ContainsFunc(retired, func(s string) bool {
		return strings.EqualFold(s, c.Field) || custom && strings.EqualFold(s, strings.TrimPrefix(c.Field, customPrefix))
	}) {
		return "retired field"
	}
	switch c.Field {
	case marketKey:
		if def.Stage == StageValue && c.Ref == uuid.Nil {
			return ""
		}
	case repo.HistoryFieldPurchasePrice:
		if def.Stage == StagePurchase && c.Ref == uuid.Nil {
			return ""
		}
	case brandField, modelField, barcode, serial:
		if def.Stage == StageIdentify && c.Ref == uuid.Nil {
			return ""
		}
	case "name", aiText:
		if def.Stage == StageRecord && c.Ref == uuid.Nil {
			return ""
		}
	case tagField:
		if def.Stage == StageRecord {
			return ""
		}
	default:
		if custom && def.Stage == StageRecord && c.Ref != uuid.Nil {
			return ""
		}
	}
	return "unsupported field"
}

func normalizeChange(tx *repo.EnrichWrite, item repo.EntityOut, c *Change, composing bool) (string, error) {
	v := asText(c.Value)
	if c.Field == repo.HistoryFieldPurchasePrice {
		var price *float64
		if c.Source.ReceiptID == nil || c.Basis != "receipt" || json.Unmarshal(c.Value, &price) != nil || price == nil || *price < 0 {
			return "invalid purchase price", nil
		}
		c.Value = writerJSON(*price)
		return "", nil
	}
	if c.Field == tagField {
		if v != "" {
			id, err := uuid.Parse(v)
			if err != nil || c.Ref != uuid.Nil && c.Ref != id {
				return "invalid tag", nil
			}
			c.Ref = id
		}
		ok, err := tx.HasTag(c.Ref)
		if err != nil || !ok {
			return "unknown tag", err
		}
		c.Value = writerJSON(c.Ref)
		return "", nil
	}
	if strings.TrimSpace(v) == "" {
		return "empty or invalid value", nil
	}
	switch {
	case c.Field == barcode:
		digits, ok := gtin.Parse(v)
		if !ok {
			return "invalid barcode", nil
		}
		v = digits
	case strings.HasPrefix(c.Field, customPrefix):
		f, ok := customRow(item, *c)
		if !ok || privateField.MatchString(f.Name) || vehicleField.MatchString(f.Name) {
			return "unknown or private custom field", nil
		}
		f, err := customValue(f, v)
		if err != nil {
			return "invalid custom value", nil
		}
		v = f.PrintableValue()
	case c.Field == aiText:
		if !composing && utf8.RuneCountInString(v) > repo.MaxAIDescriptionRunes {
			return "AI description too long", nil
		}
	// The columns' limits count bytes, so a value of 255 characters can
	// still be refused by storage and take the whole stage with it.
	case len(v) > 255:
		return "value too long", nil
	}
	c.Value = writerJSON(v)
	return "", nil
}

func setValue(tx *repo.EnrichWrite, item repo.EntityOut, c Change, undo bool) error {
	v := asText(c.Value)
	switch c.Field {
	case repo.HistoryFieldMarketValue:
		return tx.RestoreMarketValue(json.RawMessage(v))
	case lifetimeWarranty:
		b, err := strconv.ParseBool(changeText(c))
		if err != nil {
			return err
		}
		return tx.SetColumn(c.Field, b)
	case warrantyDetails, purchaseFrom:
		return tx.SetColumn(c.Field, v)
	case warrantyExpires, purchaseDate:
		if v == "" {
			return tx.SetColumn(c.Field, nil)
		}
		d, err := time.Parse(time.DateOnly, v)
		if err != nil {
			return err
		}
		return tx.SetColumn(c.Field, d)
	case repo.HistoryFieldPurchasePrice:
		if undo && v == "" {
			return tx.SetColumn(c.Field, nil)
		}
		amount, err := strconv.ParseFloat(changeText(c), 64)
		if err != nil {
			return err
		}
		return tx.SetColumn(c.Field, amount)
	case tagField:
		return tx.SetTag(c.Ref, !undo)
	case aiText:
		return tx.SetAIDescription(v)
	case "name", descriptionField, brandField, modelField, barcode, serial:
		return tx.SetColumn(c.Field, v)
	default:
		f, ok := customRow(item, c)
		if !ok {
			return errors.New("custom field not found")
		}
		f, err := customValue(f, v)
		if err != nil {
			return err
		}
		return tx.SetField(f)
	}
}

func changeText(c Change) string {
	if (c.Field == lifetimeWarranty || c.Field == repo.HistoryFieldPurchasePrice) && len(c.Value) > 0 && c.Value[0] != '"' {
		return string(c.Value)
	}
	return asText(c.Value)
}

func historyText(row repo.ItemChange, raw json.RawMessage) string {
	switch row.Field {
	case lifetimeWarranty:
		return changeText(Change{Field: lifetimeWarranty, Value: raw})
	case repo.HistoryFieldMarketValue:
		if row.Kind == repo.HistoryFieldKind {
			return string(raw)
		}
	case repo.HistoryFieldPurchasePrice:
		if row.Kind == repo.HistoryFieldKind {
			var price struct {
				Amount string
				Known  bool
			}
			if json.Unmarshal(raw, &price) == nil && price.Known {
				return price.Amount
			}
			return ""
		}
	}
	if row.Kind == repo.HistoryCustomField {
		var f projectedField
		if json.Unmarshal(raw, &f) == nil {
			return f.Value
		}
	}
	return asText(raw)
}

func ownsCurrent(tx *repo.EnrichWrite, c Change, current string) (bool, error) {
	h, found, err := tx.NewestChange(c.Field, c.Ref)
	if err != nil || !found || h.Imported || h.Actor.Kind != repo.ActorEnrichment || historyText(h, h.New) != current {
		return false, err
	}
	return tx.HasRun(h.Actor.RunID)
}
