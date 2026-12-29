package repo

import (
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// This file owns the names and value encodings of item history, in both
// directions: from an entity column to the name a history row stores, and
// between a history row and the field key an enrichment change uses.
//
// History rows store the API field name (modelNumber, productBarcode,
// aiDescription), never the column name.

// History kinds.
const (
	HistoryCreated           = "created"
	HistoryFieldKind         = "field"
	HistoryCustomField       = "custom_field"
	HistoryTagAdded          = "tag_added"
	HistoryTagRemoved        = "tag_removed"
	HistoryAttachmentAdded   = "attachment_added"
	HistoryAttachmentRemoved = "attachment_removed"
	HistoryMoved             = "moved"
	HistoryMerged            = "merged"
	HistoryVehicleProfile    = "vehicle_profile"
	HistoryCableProfile      = "cable_profile"
)

// Names of history fields that are not a single entity column.
const (
	HistoryFieldParent            = "parent"
	HistoryFieldLocation          = "location"
	HistoryFieldEntityType        = "entityType"
	HistoryFieldMarketValue       = "marketValue"
	HistoryFieldPurchasePrice     = "purchasePrice"
	HistoryFieldSoldPrice         = "soldPrice"
	HistoryFieldDisposition       = "disposition"
	HistoryFieldValuesTransferred = "valuesTransferred"
	HistoryFieldSerialNumber      = "serialNumber"
)

const historyNull = "null"

// historyColumns maps every entity column a history row can come from to the
// name of the history field it belongs to. Several columns share a field when
// the field is one value compared as a unit. A column missing from this map
// and from historyUntracked fails TestHistoryFields_EveryColumnIsClassified.
var historyColumns = map[string]string{
	entity.FieldName:                     "name",
	entity.FieldDescription:              "description",
	entity.FieldAiDescription:            "aiDescription",
	entity.FieldProductBarcode:           "productBarcode",
	entity.FieldNotes:                    "notes",
	entity.FieldQuantity:                 "quantity",
	entity.FieldInsured:                  "insured",
	entity.FieldArchived:                 "archived",
	entity.FieldAssetID:                  "assetId",
	entity.FieldSerialNumber:             HistoryFieldSerialNumber,
	entity.FieldModelNumber:              "modelNumber",
	entity.FieldManufacturer:             "manufacturer",
	entity.FieldLifetimeWarranty:         "lifetimeWarranty",
	entity.FieldWarrantyExpires:          "warrantyExpires",
	entity.FieldWarrantyDetails:          "warrantyDetails",
	entity.FieldNotifyWarrantyExpiration: "notifyWarrantyExpiration",
	entity.FieldPurchaseDate:             "purchaseDate",
	entity.FieldPurchaseFrom:             "purchaseFrom",
	entity.FieldSoldDate:                 "soldDate",
	entity.FieldSoldTo:                   "soldTo",
	entity.FieldSoldNotes:                "soldNotes",
	entity.FieldSyncChildEntityLocations: "syncChildEntityLocations",
	entity.FieldImportRef:                "importRef",

	entity.FieldEstimatedMarketValue:              HistoryFieldMarketValue,
	entity.FieldEstimatedMarketValueDate:          HistoryFieldMarketValue,
	entity.FieldEstimatedMarketValueJustification: HistoryFieldMarketValue,

	// A price is {"amount","known"}: a confirmed zero differs from no price.
	entity.FieldPurchasePrice:            HistoryFieldPurchasePrice,
	entity.FieldGaragePurchasePriceKnown: HistoryFieldPurchasePrice,
	entity.FieldGarageSalePriceKnown:     HistoryFieldSoldPrice,

	entity.FieldGarageDispositionKind:      HistoryFieldDisposition,
	entity.FieldGarageDispositionPrecision: HistoryFieldDisposition,
	entity.FieldGarageDispositionDate:      HistoryFieldDisposition,
	entity.FieldGarageDispositionNotes:     HistoryFieldDisposition,

	entity.FieldMergeValuesTransferred: HistoryFieldValuesTransferred,
}

// sold_price belongs to two history fields: its own price, and the price of a
// disposition.
var historySoldPriceFields = []string{HistoryFieldSoldPrice, HistoryFieldDisposition}

// historyUntracked lists the entity columns that never produce history:
// bookkeeping, and values derived from tracked ones.
var historyUntracked = map[string]bool{
	entity.FieldID:        true,
	entity.FieldCreatedAt: true,
	entity.FieldUpdatedAt: true,
}

// historyEdges are the entity edges whose changes are recorded.
var historyEdges = map[string]bool{
	entity.EdgeParent:     true,
	entity.EdgeLocation:   true,
	entity.EdgeTag:        true,
	entity.EdgeEntityType: true,
}

func historyColumnTracked(column string) bool {
	if column == entity.FieldSoldPrice {
		return true
	}
	_, ok := historyColumns[column]
	return ok
}

// HistoryValue is the text form of one scalar in history: dates as
// YYYY-MM-DD, nothing as "", numbers as plain decimals, booleans as true or
// false. Two values are equal when their text is equal.
func HistoryValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case *string:
		if x == nil {
			return ""
		}
		return *x
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case *float64:
		if x == nil {
			return ""
		}
		return strconv.FormatFloat(*x, 'f', -1, 64)
	case time.Time:
		if x.IsZero() {
			return ""
		}
		return types.DateFromDBTime(x).String()
	case *time.Time:
		if x == nil {
			return ""
		}
		return HistoryValue(*x)
	case types.Date:
		if x.Time().IsZero() {
			return ""
		}
		return x.String()
	case sql.NullString:
		return x.String
	case sql.NullBool:
		return strconv.FormatBool(x.Valid && x.Bool)
	case sql.NullInt64:
		if !x.Valid {
			return "0"
		}
		return strconv.FormatInt(x.Int64, 10)
	case sql.NullFloat64:
		if !x.Valid {
			return ""
		}
		return strconv.FormatFloat(x.Float64, 'f', -1, 64)
	case sql.NullTime:
		if !x.Valid {
			return ""
		}
		return HistoryValue(x.Time)
	case uuid.UUID:
		if x == uuid.Nil {
			return ""
		}
		return x.String()
	default:
		raw, err := json.Marshal(x)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

// historyJSON encodes one scalar as the JSON string a history row stores.
func historyJSON(v any) string {
	raw, err := json.Marshal(HistoryValue(v))
	if err != nil {
		return historyNull
	}
	return string(raw)
}

// historyObject encodes a value made of several parts. Keys are sorted by
// encoding/json, so equal values have equal text.
func historyObject(parts map[string]any) string {
	raw, err := json.Marshal(parts)
	if err != nil {
		return historyNull
	}
	return string(raw)
}

// historyPrice is the {"amount","known"} value of a price. known follows the
// rule in repo_owned_items.go: a non-zero price is known, and zero is known
// only when it was confirmed.
func historyPrice(amount float64, knownFlag bool) string {
	return historyObject(map[string]any{"amount": HistoryValue(amount), "known": amount != 0 || knownFlag})
}

// Change field keys that have no single history field.
const (
	changeTags        = "tags"
	changeCustom      = "custom:"
	changeAttachment  = "attachment:"
	changeLink        = "link:"
	changeManifest    = "manifest:"
	changeCable       = "cable:"
	changeVehicle     = "vehicle:"
	historyLinkPrefix = "link/"
	historyManifest   = "manifest/"
)

// HistoryField returns the history kind and field for an enrichment change
// field key (name, custom:<name>, tags, attachment:<category>, cable:<field>
// and the rest of the plan's change keys).
func HistoryField(changeField string) (kind, field string) {
	switch {
	case changeField == changeTags:
		return HistoryTagAdded, ""
	case strings.HasPrefix(changeField, changeCustom):
		return HistoryCustomField, strings.TrimPrefix(changeField, changeCustom)
	case strings.HasPrefix(changeField, changeAttachment):
		return HistoryAttachmentAdded, strings.TrimPrefix(changeField, changeAttachment)
	case strings.HasPrefix(changeField, changeLink):
		return HistoryAttachmentAdded, historyLinkPrefix + strings.TrimPrefix(changeField, changeLink)
	case strings.HasPrefix(changeField, changeManifest):
		return HistoryAttachmentAdded, historyManifest + strings.TrimPrefix(changeField, changeManifest)
	case strings.HasPrefix(changeField, changeCable):
		return HistoryCableProfile, strings.TrimPrefix(changeField, changeCable)
	case strings.HasPrefix(changeField, changeVehicle):
		return HistoryVehicleProfile, strings.TrimPrefix(changeField, changeVehicle)
	default:
		return HistoryFieldKind, changeField
	}
}

// ChangeField is the inverse of HistoryField. A kind that no change key
// produces (created, moved, merged) returns "".
func ChangeField(kind, field string) string {
	switch kind {
	case HistoryFieldKind:
		return field
	case HistoryCustomField:
		return changeCustom + field
	case HistoryTagAdded, HistoryTagRemoved:
		return changeTags
	case HistoryAttachmentAdded, HistoryAttachmentRemoved:
		switch {
		case strings.HasPrefix(field, historyLinkPrefix):
			return changeLink + strings.TrimPrefix(field, historyLinkPrefix)
		case strings.HasPrefix(field, historyManifest):
			return changeManifest + strings.TrimPrefix(field, historyManifest)
		default:
			return changeAttachment + field
		}
	case HistoryCableProfile:
		return changeCable + field
	case HistoryVehicleProfile:
		return changeVehicle + field
	default:
		return ""
	}
}
