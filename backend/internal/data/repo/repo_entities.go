package repo

import (
	"cmp"
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
	"github.com/samber/lo/mutable"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentuploadreceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecommandreceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecorrection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemeditreceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func entityTracer() trace.Tracer {
	return otel.Tracer("data")
}

func recordSpanError(span trace.Span, err error) {
	if err == nil {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}

type EntityRepository struct {
	db           *ent.Client
	bus          *eventbus.EventBus
	attachments  *AttachmentRepo
	search       search.Engine
	naturalIndex bool
}

type (
	FieldQuery struct {
		Name  string
		Value string
	}

	EntityQuery struct {
		AttachmentQuery        string       `json:"attachmentQuery"`
		AttachmentCategory     string       `json:"attachmentCategory"`
		AttachmentDescription  string       `json:"attachmentDescription"`
		AttachmentDateFrom     string       `json:"attachmentDateFrom"`
		AttachmentDateTo       string       `json:"attachmentDateTo"`
		AttachmentVersion      string       `json:"attachmentVersion"`
		AttachmentVendor       string       `json:"attachmentVendor"`
		AttachmentPlatform     string       `json:"attachmentPlatform"`
		AttachmentOS           string       `json:"attachmentOS"`
		AttachmentOSVersion    string       `json:"attachmentOSVersion"`
		AttachmentArchitecture string       `json:"attachmentArchitecture"`
		IsLocation             *bool        `json:"isLocation"` // nil=all, true=locations only, false=items only
		Search                 string       `json:"search"`
		ImageQuery             []byte       `json:"-"`
		Insured                *bool        `json:"insured"`    // nil=all
		NameBefore             string       `json:"nameBefore"` // only names that orderByName puts before this
		SortBy                 string       `json:"sortBy"`
		OrderBy                string       `json:"orderBy"`
		OrderDirection         string       `json:"orderDirection"`
		EntityTypeIDs          []uuid.UUID  `json:"entityTypeIds"`
		ParentIDs              []uuid.UUID  `json:"parentIds"`
		TagIDs                 []uuid.UUID  `json:"tagIds"`
		ParentItemIDs          []uuid.UUID  `json:"parentItemIds"`
		Fields                 []FieldQuery `json:"fields"`
		// ProductBarcodes matches items whose product barcode is any of these exact values.
		ProductBarcodes  []string `json:"productBarcode"`
		Page             int
		PageSize         int
		AssetID          AssetID `json:"assetId"`
		MatchAllTags     bool    `json:"matchAllTags"` // require every selected tag (AND) instead of any (OR); ignored when NegateTags is set
		NegateTags       bool    `json:"negateTags"`
		OnlyWithoutPhoto bool    `json:"onlyWithoutPhoto"`
		OnlyWithPhoto    bool    `json:"onlyWithPhoto"`
		IncludeArchived  bool    `json:"includeArchived"`
		OnlyArchived     bool    `json:"onlyArchived"`   // only archived entities; overrides IncludeArchived
		FilterChildren   bool    `json:"filterChildren"` // when true, only return root entities (no parent)
	}

	DuplicateOptions struct {
		CopyMaintenance    bool   `json:"copyMaintenance"`
		CopyAttachments    bool   `json:"copyAttachments"`
		CopyCustomFields   bool   `json:"copyCustomFields"`
		CopyPrefix         string `json:"copyPrefix"`
		DisableAutoAssetID bool   `json:"-"`
	}

	EntityFieldData struct {
		ID uuid.UUID `json:"id,omitempty"`
		// ClientRef correlates new fields with server-assigned IDs in an update response.
		ClientRef    *uuid.UUID `json:"clientRef,omitempty" extensions:"x-nullable,x-omitempty"`
		Type         string     `json:"type"                validate:"entity_field_type"`
		Name         string     `json:"name"                validate:"required,max_bytes=255"`
		TextValue    string     `json:"textValue"           validate:"max_bytes=500"`
		NumberValue  int        `json:"numberValue"`
		BooleanValue bool       `json:"booleanValue"`
		TimeValue    *FieldTime `json:"timeValue,omitempty" swaggertype:"string"`
	}

	EntityCreate struct {
		ImportRef    string    `json:"-"`
		ParentID     uuid.UUID `json:"parentId"     extensions:"x-nullable"`
		Name         string    `json:"name"         validate:"required,min=1,max=255"`
		Quantity     float64   `json:"quantity"`
		Description  string    `json:"description"  validate:"max=1000"`
		AssetID      AssetID   `json:"-"`
		EntityTypeID uuid.UUID `json:"entityTypeId" extensions:"x-nullable,x-omitempty"`
		// Only needed when ParentID is another item and this lives elsewhere (#1688).
		LocationID uuid.UUID `json:"locationId" extensions:"x-nullable,x-omitempty"`

		// Identifications — optional at create time; populated e.g. by the
		// barcode product-search import flow (#1578).
		ModelNumber  string `json:"modelNumber"  validate:"max=255" extensions:"x-nullable,x-omitempty"`
		Manufacturer string `json:"manufacturer" validate:"max=255" extensions:"x-nullable,x-omitempty"`
		// ProductBarcode is a UPC-A, EAN-13 or EAN-8 code. It is stored as its canonical digits.
		ProductBarcode string `json:"productBarcode" validate:"max=64" extensions:"x-nullable,x-omitempty"`

		// Edges
		TagIDs []uuid.UUID       `json:"tagIds"`
		Fields []EntityFieldData `json:"fields,omitempty" validate:"dive" extensions:"x-nullable,x-omitempty"`
	}

	EntityUpdate struct {
		WarrantyExpires types.Date `json:"warrantyExpires"`
		// Purchase
		PurchaseDate types.Date `json:"purchaseDate"`
		// Estimated Used-Market Value
		EstimatedMarketValueDate          types.Date `json:"estimatedMarketValueDate"`
		EstimatedMarketValueJustification string     `json:"estimatedMarketValueJustification" validate:"max=1000"`
		// Sold
		SoldDate    types.Date `json:"soldDate"`
		Name        string     `json:"name"        validate:"required,min=1,max=255"`
		Description string     `json:"description" validate:"max=1000"`
		// Identifications
		SerialNumber string `json:"serialNumber"`
		ModelNumber  string `json:"modelNumber"`
		Manufacturer string `json:"manufacturer"`
		// ProductBarcode: omitted leaves the stored code alone, "" clears it, and
		// any other value must be a valid UPC-A, EAN-13 or EAN-8 code.
		ProductBarcode  *string `json:"productBarcode,omitempty" validate:"omitempty,max=64" extensions:"x-nullable,x-omitempty"`
		WarrantyDetails string  `json:"warrantyDetails"`
		PurchaseFrom    string  `json:"purchaseFrom"             validate:"max=255"`
		SoldTo          string  `json:"soldTo"                   validate:"max=255"`
		SoldNotes       string  `json:"soldNotes"`
		// Extras
		Notes string `json:"notes"`
		// Edges
		TagIDs               []uuid.UUID       `json:"tagIds"`
		Fields               []EntityFieldData `json:"fields"               validate:"dive"`
		AssetID              AssetID           `json:"assetId"              swaggertype:"string"`
		Quantity             float64           `json:"quantity"`
		PurchasePrice        float64           `json:"purchasePrice"        extensions:"x-nullable,x-omitempty"`
		EstimatedMarketValue *float64          `json:"estimatedMarketValue" extensions:"x-nullable,x-omitempty"`
		SoldPrice            float64           `json:"soldPrice"            extensions:"x-nullable,x-omitempty"`
		ParentID             uuid.UUID         `json:"parentId"             extensions:"x-nullable,x-omitempty"`
		// Only needed when ParentID is another item and this lives elsewhere (#1688).
		// Otherwise ParentID carries the location. See resolveLocationOverride.
		LocationID               uuid.UUID              `json:"locationId"                    extensions:"x-nullable,x-omitempty"`
		ID                       uuid.UUID              `json:"id"`
		EntityTypeID             uuid.UUID              `json:"entityTypeId"                  extensions:"x-nullable,x-omitempty"`
		Insured                  bool                   `json:"insured"`
		Archived                 bool                   `json:"archived"`
		SyncChildEntityLocations bool                   `json:"syncChildEntityLocations"`
		ConfirmGarageResume      bool                   `json:"confirmGarageResume,omitempty" extensions:"x-nullable,x-omitempty"`
		GarageSaleIncludes       []RetainedInstallation `json:"garageSaleIncludes,omitempty"  extensions:"x-nullable,x-omitempty"`
		GarageSaleKeeps          []RetainedComponent    `json:"garageSaleKeeps,omitempty"     extensions:"x-nullable,x-omitempty"`
		// Warranty
		LifetimeWarranty         bool `json:"lifetimeWarranty"`
		NotifyWarrantyExpiration bool `json:"notifyWarrantyExpiration"`
		// A zero price can mean "free" or "not recorded". Set these only to say
		// which; without them a price keeps its meaning until it changes.
		SetPurchasePriceKnown *bool `json:"setPurchasePriceKnown,omitempty" extensions:"x-nullable,x-omitempty"`
		SetSoldPriceKnown     *bool `json:"setSoldPriceKnown,omitempty"     extensions:"x-nullable,x-omitempty"`
	}

	EntityPatch struct {
		ID                  uuid.UUID   `json:"id"`
		Quantity            *float64    `json:"quantity,omitempty"            extensions:"x-nullable,x-omitempty"`
		ImportRef           *string     `json:"-"                             extensions:"x-nullable,x-omitempty"`
		ParentID            uuid.UUID   `json:"parentId"                      extensions:"x-nullable,x-omitempty"`
		LocationID          uuid.UUID   `json:"locationId"                    extensions:"x-nullable,x-omitempty"`
		EntityTypeID        uuid.UUID   `json:"entityTypeId"                  extensions:"x-nullable,x-omitempty"`
		TagIDs              []uuid.UUID `json:"tagIds"                        extensions:"x-nullable,x-omitempty"`
		Archived            *bool       `json:"archived,omitempty"            extensions:"x-nullable,x-omitempty"`
		ConfirmGarageResume bool        `json:"confirmGarageResume,omitempty" extensions:"x-nullable,x-omitempty"`
		// ProductBarcode: omitted leaves the stored code alone and "" clears it.
		ProductBarcode *string `json:"productBarcode,omitempty" validate:"omitempty,max=64" extensions:"x-nullable,x-omitempty"`
	}

	EntitySummary struct {
		MatchingAttachmentIDs []uuid.UUID `json:"matchingAttachmentIds,omitempty" extensions:"x-omitempty"`
		ImportRef             string      `json:"-"`
		ID                    uuid.UUID   `json:"id"`
		AssetID               AssetID     `json:"assetId,string"`
		Name                  string      `json:"name"`
		Description           string      `json:"description"`
		Quantity              float64     `json:"quantity"`
		Insured               bool        `json:"insured"`
		Archived              bool        `json:"archived"`
		CreatedAt             time.Time   `json:"createdAt"`
		UpdatedAt             time.Time   `json:"updatedAt"`

		// Identifications, so clients can match a looked-up product against a
		// whole inventory without fetching every entity.
		Manufacturer string `json:"manufacturer"`
		ModelNumber  string `json:"modelNumber"`

		PurchasePrice float64 `json:"purchasePrice"`
		// PurchasePriceKnown marks a price of 0 as a real one. Without it 0 means
		// that no price was recorded. Any other price is known either way.
		PurchasePriceKnown   bool     `json:"purchasePriceKnown"`
		EstimatedMarketValue *float64 `json:"estimatedMarketValue" extensions:"x-nullable,x-omitempty"`

		// Edges
		Parent *EntitySummary `json:"parent,omitempty" extensions:"x-nullable,x-omitempty"`
		// Location is set only when this entity has its own location, i.e. it is
		// stored somewhere other than its parent item. Unlike EntityOut.Location
		// it is not resolved, which would cost an ancestor walk per row.
		Location   *EntitySummary     `json:"location,omitempty"   extensions:"x-nullable,x-omitempty"`
		EntityType *EntityTypeSummary `json:"entityType,omitempty" extensions:"x-nullable,x-omitempty"`
		Tags       []TagSummary       `json:"tags"`

		ImageID     *uuid.UUID `json:"imageId,omitempty"     extensions:"x-nullable,x-omitempty"`
		ThumbnailId *uuid.UUID `json:"thumbnailId,omitempty" extensions:"x-nullable,x-omitempty"`

		// Sale details
		SoldDate               types.Date `json:"soldDate"`
		DispositionRecorded    bool       `json:"dispositionRecorded,omitempty" extensions:"x-nullable,x-omitempty"`
		MergeValuesTransferred bool       `json:"-"`

		// ItemCount is the summed quantity of the unarchived items stored
		// directly in a location, populated when querying locations.
		ItemCount float64 `json:"itemCount,omitempty"`
		// ContainedItemCount is how many owned item records are in a location or
		// in any location inside it: not archived, sold or disposed of. Populated
		// when querying locations; absent when it is not available.
		ContainedItemCount *int `json:"containedItemCount,omitempty" extensions:"x-nullable,x-omitempty"`
	}

	EntityOut struct {
		// Embedded first: swag merges fields in order, so the Parent and Location
		// below must come after it to keep their own docs in the generated spec.
		EntitySummary
		Parent *EntitySummary `json:"parent,omitempty" extensions:"x-nullable,x-omitempty"`
		// Location is resolved: this entity's own location, else the nearest
		// location ancestor. Read-only — write via LocationID.
		Location *EntitySummary `json:"location,omitempty" extensions:"x-nullable,x-omitempty"`
		// LocationID is set only when this entity has its own location, nil when
		// inherited. Same name as the EntityUpdate field so a GET/PUT round trip
		// doesn't pin an inherited location or drop an explicit one.
		LocationID *uuid.UUID `json:"locationId,omitempty" extensions:"x-nullable,x-omitempty"`
		AssetID    AssetID    `json:"assetId,string"`

		SyncChildEntityLocations bool `json:"syncChildEntityLocations"`

		SerialNumber string `json:"serialNumber"`
		ModelNumber  string `json:"modelNumber"`
		Manufacturer string `json:"manufacturer"`
		// ProductBarcode holds the canonical digits of the item's product code.
		ProductBarcode string `json:"productBarcode"`
		// AIDescription is written only by enrichment. It can be cleared, not edited.
		AIDescription string `json:"aiDescription"`

		// Warranty
		LifetimeWarranty         bool       `json:"lifetimeWarranty"`
		WarrantyExpires          types.Date `json:"warrantyExpires"`
		WarrantyDetails          string     `json:"warrantyDetails"`
		NotifyWarrantyExpiration bool       `json:"notifyWarrantyExpiration"`

		// Purchase
		PurchaseDate types.Date `json:"purchaseDate"`
		PurchaseFrom string     `json:"purchaseFrom"`

		// Estimated Used-Market Value
		EstimatedMarketValueDate          types.Date `json:"estimatedMarketValueDate"`
		EstimatedMarketValueJustification string     `json:"estimatedMarketValueJustification"`

		// Sold
		SoldDate       types.Date `json:"soldDate"`
		SoldTo         string     `json:"soldTo"`
		SoldPrice      float64    `json:"soldPrice"`
		SoldNotes      string     `json:"soldNotes"`
		SoldPriceKnown bool       `json:"soldPriceKnown"`

		// Extras
		Notes string `json:"notes"`

		Attachments []ItemAttachment  `json:"attachments"`
		Fields      []EntityFieldData `json:"fields"`
		// CreatedFieldIDs is returned by PUT for new fields with a clientRef.
		CreatedFieldIDs map[string]uuid.UUID `json:"createdFieldIds,omitempty" extensions:"x-nullable,x-omitempty"`

		// Child locations (for entities whose entity_type.is_location = true).
		Children []EntitySummary `json:"children,omitempty"`
		// TotalPrice is what the owned items in this entity's subtree are worth:
		// each one's market estimate, or else its purchase price.
		TotalPrice *float64 `json:"totalPrice,omitempty" extensions:"x-nullable,x-omitempty"`
		// TotalPriceKnown reports whether any of them has a known value. When none
		// has, a TotalPrice of 0 says nothing about what they are worth.
		TotalPriceKnown *bool `json:"totalPriceKnown,omitempty" extensions:"x-nullable,x-omitempty"`
	}

	// EntityOutCount is used for container listing with child count.
	EntityOutCount struct {
		EntitySummary
		ItemCount float64 `json:"itemCount"`
	}
)

func withEntitySummaryEdges(q *ent.EntityQuery) *ent.EntityQuery {
	return q.
		WithTag().
		// The parent's type tells the UI whether to link it as an item or a
		// location; the location edge is the item's own location (#1688).
		WithParent(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
		}).
		WithLocation().
		WithEntityType().
		WithAttachments(func(aq *ent.AttachmentQuery) {
			aq.Where(
				attachment.Primary(true),
			)
			aq.WithThumbnail().WithCustomCategory()
		})
}

var mapEntitiesSummaryErr = mapTEachErrFunc(mapEntitySummary)

// primaryPhoto is the photo that stands for an entity, and the small version of
// it. Both are nil without one. The attachments have to be loaded.
func primaryPhoto(e *ent.Entity) (image, thumbnail *uuid.UUID) {
	photo, ok := lo.Find(e.Edges.Attachments, func(a *ent.Attachment) bool {
		return a.Primary && a.Type == attachment.TypePhoto
	})
	if !ok {
		return nil, nil
	}
	if photo.Edges.Thumbnail != nil && photo.Edges.Thumbnail.ID != uuid.Nil {
		thumbnail = &photo.Edges.Thumbnail.ID
	}
	return &photo.ID, thumbnail
}

func mapEntitySummary(e *ent.Entity) EntitySummary {
	var parent *EntitySummary
	if e.Edges.Parent != nil {
		p := mapEntitySummary(e.Edges.Parent)
		parent = &p
	}

	var location *EntitySummary
	if e.Edges.Location != nil {
		l := mapEntitySummary(e.Edges.Location)
		location = &l
	}

	var et *EntityTypeSummary
	if e.Edges.EntityType != nil {
		s := mapEntityTypeSummary(e.Edges.EntityType)
		et = &s
	}

	tags := lo.Ternary(e.Edges.Tag != nil, mapEach(e.Edges.Tag, mapTagSummary), []TagSummary{})

	imageID, thumbnailID := primaryPhoto(e)

	return EntitySummary{
		ID:                   e.ID,
		AssetID:              AssetID(e.AssetID),
		Name:                 e.Name,
		Description:          e.Description,
		Manufacturer:         e.Manufacturer,
		ModelNumber:          e.ModelNumber,
		ImportRef:            e.ImportRef,
		Quantity:             e.Quantity,
		CreatedAt:            e.CreatedAt,
		UpdatedAt:            e.UpdatedAt,
		Archived:             e.Archived,
		PurchasePrice:        e.PurchasePrice,
		PurchasePriceKnown:   e.GaragePurchasePriceKnown,
		EstimatedMarketValue: e.EstimatedMarketValue,

		// Edges
		Parent:     parent,
		Location:   location,
		EntityType: et,
		Tags:       tags,

		// Warranty
		Insured:     e.Insured,
		ImageID:     imageID,
		ThumbnailId: thumbnailID,

		// Sale
		SoldDate:               types.DateFromDBTime(e.SoldDate),
		DispositionRecorded:    e.GarageDispositionKind != "",
		MergeValuesTransferred: e.MergeValuesTransferred,
	}
}

var (
	mapEntityOutErr   = mapTErrFunc(mapEntityOut)
	mapEntitiesOutErr = mapTEachErrFunc(mapEntityOut)
)

// FieldTime is a JSON-friendly timestamp for EntityFieldData that accepts
// null, empty string (""), YYYY-MM-DD, RFC3339, or RFC3339Nano without failing
// legacy clients that send "" for unused timeValue fields.
type FieldTime struct {
	time.Time
}

func (ft *FieldTime) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" || s == `""` {
		ft.Time = time.Time{}
		return nil
	}
	unquoted := strings.Trim(s, `"`)
	if unquoted == "" {
		ft.Time = time.Time{}
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, unquoted); err == nil {
			ft.Time = t.UTC()
			return nil
		}
	}
	return fmt.Errorf("invalid timeValue %q", unquoted)
}

func (ft FieldTime) MarshalJSON() ([]byte, error) {
	if ft.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + ft.UTC().Format(time.RFC3339Nano) + `"`), nil
}

// PrintableValue returns the stored value of the field in a stable form used by
// labels and filter suggestions; inactive storage columns are ignored.
func (f EntityFieldData) PrintableValue() string {
	switch entityfield.Type(f.Type) {
	case entityfield.TypeNumber:
		return strconv.Itoa(f.NumberValue)
	case entityfield.TypeBoolean:
		return strconv.FormatBool(f.BooleanValue)
	case entityfield.TypeTime:
		if f.TimeValue != nil && !f.TimeValue.IsZero() {
			return f.TimeValue.UTC().Format(time.RFC3339Nano)
		}
		return ""
	case entityfield.TypeText:
		return f.TextValue
	default:
		return ""
	}
}

func matchingFieldValue(f FieldQuery) predicate.EntityField {
	matches := []predicate.EntityField{
		entityfield.And(entityfield.TypeEQ(entityfield.TypeText), entityfield.TextValue(f.Value)),
	}
	if n, err := strconv.Atoi(f.Value); err == nil && strconv.Itoa(n) == f.Value {
		matches = append(matches, entityfield.And(entityfield.TypeEQ(entityfield.TypeNumber), entityfield.NumberValue(n)))
	}
	if f.Value == "true" || f.Value == "false" {
		matches = append(matches, entityfield.And(entityfield.TypeEQ(entityfield.TypeBoolean), entityfield.BooleanValue(f.Value == "true")))
	}
	if timestamp, err := time.Parse(time.RFC3339Nano, f.Value); err == nil {
		matches = append(matches, entityfield.And(entityfield.TypeEQ(entityfield.TypeTime), entityfield.TimeValue(timestamp.UTC())))
	}
	return entityfield.And(entityfield.Name(f.Name), entityfield.Or(matches...))
}

func mapEntityFields(fields []*ent.EntityField) []EntityFieldData {
	return lo.Map(fields, func(f *ent.EntityField, _ int) EntityFieldData {
		d := EntityFieldData{
			ID:           f.ID,
			Type:         f.Type.String(),
			Name:         f.Name,
			TextValue:    f.TextValue,
			NumberValue:  f.NumberValue,
			BooleanValue: f.BooleanValue,
		}
		if f.Type == entityfield.TypeTime && !f.TimeValue.IsZero() {
			t := FieldTime{Time: f.TimeValue.UTC()}
			d.TimeValue = &t
		}
		return d
	})
}

func mapEntityOut(e *ent.Entity) EntityOut {
	var attachments []ItemAttachment
	if e.Edges.Attachments != nil {
		attachments = mapEach(e.Edges.Attachments, ToItemAttachment)
	}

	var fields []EntityFieldData
	if e.Edges.Fields != nil {
		fields = mapEntityFields(e.Edges.Fields)
	}

	var parent *EntitySummary
	if e.Edges.Parent != nil {
		p := mapEntitySummary(e.Edges.Parent)
		parent = &p
	}

	var children []EntitySummary
	if e.Edges.Children != nil {
		// Only include location-type children (sub-containers), not items
		children = lo.FilterMap(e.Edges.Children, func(c *ent.Entity, _ int) (EntitySummary, bool) {
			if c.Edges.EntityType != nil && c.Edges.EntityType.IsLocation {
				return mapEntitySummary(c), true
			}
			return EntitySummary{}, false
		})
	}

	return EntityOut{
		Parent:                   parent,
		AssetID:                  AssetID(e.AssetID),
		EntitySummary:            mapEntitySummary(e),
		LifetimeWarranty:         e.LifetimeWarranty,
		WarrantyExpires:          types.DateFromDBTime(e.WarrantyExpires),
		WarrantyDetails:          e.WarrantyDetails,
		NotifyWarrantyExpiration: e.NotifyWarrantyExpiration,
		SyncChildEntityLocations: e.SyncChildEntityLocations,

		// Identification
		SerialNumber:   e.SerialNumber,
		ModelNumber:    e.ModelNumber,
		Manufacturer:   e.Manufacturer,
		ProductBarcode: e.ProductBarcode,
		AIDescription:  e.AiDescription,

		// Purchase
		PurchaseDate: types.DateFromDBTime(e.PurchaseDate),
		PurchaseFrom: e.PurchaseFrom,

		// Estimated Used-Market Value
		EstimatedMarketValueDate:          types.DateFromDBTime(e.EstimatedMarketValueDate),
		EstimatedMarketValueJustification: e.EstimatedMarketValueJustification,

		// Sold
		SoldDate:       types.DateFromDBTime(e.SoldDate),
		SoldTo:         e.SoldTo,
		SoldPrice:      e.SoldPrice,
		SoldNotes:      e.SoldNotes,
		SoldPriceKnown: e.GarageSalePriceKnown,

		// Extras
		Notes:       e.Notes,
		Attachments: attachments,
		Fields:      fields,
		Children:    children,
	}
}

// GetWarrantyExpiringOn returns the entities in a group whose warranty expires
// on the given date and that have opted in to warranty-expiration notifications.
func (r *EntityRepository) GetWarrantyExpiringOn(ctx context.Context, gid uuid.UUID, dt types.Date) ([]EntityOut, error) {
	start := dt.Time()
	end := start.AddDate(0, 0, 1)

	entities, err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.NotifyWarrantyExpiration(true),
			entity.LifetimeWarranty(false),
			entity.WarrantyExpiresGTE(start),
			entity.WarrantyExpiresLT(end),
			entity.Not(entity.HasGarageCoverageTermsWith(garagecoverageterm.LegacyLinked(true))),
			vehicleActivePredicate(),
		).
		All(ctx)
	if err != nil {
		return nil, err
	}

	return mapEach(entities, mapEntityOut), nil
}

// resolveDefaultEntityType finds or creates the default location entity type for a group.
func resolveDefaultEntityType(ctx context.Context, client *ent.EntityTypeClient, gid uuid.UUID, isLocation bool) (uuid.UUID, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.resolveDefaultEntityType",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Bool("entity_type.is_location", isLocation),
		))
	defer span.End()

	et, err := client.Query().
		Where(
			entitytype.HasGroupWith(group.ID(gid)),
			entitytype.IsLocation(isLocation),
		).
		Order(entitytype.ByCreatedAt()).
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			name := "Item"
			if isLocation {
				name = "Location"
			}
			createCtx, createSpan := entityTracer().Start(ctx, "repo.EntityRepository.resolveDefaultEntityType.create",
				trace.WithAttributes(attribute.String("entity_type.name", name)))
			created, err := client.Create().
				SetName(name).
				SetDescription("").
				SetIsLocation(isLocation).
				SetGroupID(gid).
				Save(createCtx)
			if err != nil {
				recordSpanError(createSpan, err)
				createSpan.End()
				recordSpanError(span, err)
				return uuid.Nil, err
			}
			createSpan.SetAttributes(attribute.String("entity_type.id", created.ID.String()))
			createSpan.End()
			span.SetAttributes(attribute.String("entity_type.id", created.ID.String()))
			return created.ID, nil
		}
		recordSpanError(span, err)
		return uuid.Nil, err
	}
	span.SetAttributes(attribute.String("entity_type.id", et.ID.String()))
	return et.ID, nil
}

// PublishVehicleMutation refreshes inventory views after a committed vehicle change.
func (r *EntityRepository) PublishVehicleMutation(gid uuid.UUID) {
	r.publishMutationEvent(gid)
}

func (r *EntityRepository) publishMutationEvent(gid uuid.UUID) {
	if r.bus != nil {
		r.bus.Publish(eventbus.EventEntityMutation, eventbus.GroupMutationEvent{GID: gid})
	}
}

func (r *EntityRepository) getOneTx(ctx context.Context, tx *ent.Tx, where ...predicate.Entity) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.getOneTx",
		trace.WithAttributes(
			attribute.Bool("tx", tx != nil),
			attribute.Int("predicate.count", len(where)),
		))
	defer span.End()

	var q *ent.EntityQuery
	if tx != nil {
		q = tx.Entity.Query().Where(where...)
	} else {
		q = r.db.Entity.Query().Where(where...)
	}

	e, err := q.
		WithFields().
		WithTag().
		WithParent(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
		}).
		WithLocation(func(eq *ent.EntityQuery) {
			eq.WithEntityType().WithGroup()
		}).
		WithEntityType().
		WithGroup().
		WithChildren(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
			// Match the name order of the locations tree.
			eq.Order(orderByName(false))
		}).
		WithAttachments(func(aq *ent.AttachmentQuery) {
			aq.WithThumbnail().WithCustomCategory()
		}).
		Only(ctx)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	if e.Edges.Location != nil && (e.Edges.Location.Edges.Group == nil || e.Edges.Group == nil ||
		e.Edges.Location.Edges.Group.ID != e.Edges.Group.ID || !hasResolvedLocationOverride(e)) {
		e.Edges.Location = nil
	}
	out := mapEntityOut(e)

	var client *ent.EntityClient
	if tx != nil {
		client = tx.Entity
	} else {
		client = r.db.Entity
	}
	loc, err := resolveEntityLocation(ctx, client, e)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	out.Location = loc
	if e.Edges.Location != nil {
		id := e.Edges.Location.ID
		out.LocationID = &id
	}

	span.SetAttributes(
		attribute.String("entity.id", out.ID.String()),
		attribute.Int("entity.fields.count", len(out.Fields)),
		attribute.Int("entity.tags.count", len(out.Tags)),
		attribute.Int("entity.attachments.count", len(out.Attachments)),
		attribute.Int("entity.children.count", len(out.Children)),
	)
	return out, nil
}

// maxAncestorDepth bounds the parent-chain walk in nearestLocationAncestor so
// a corrupted tree with a cycle can't spin forever.
const maxAncestorDepth = 64

// nearestLocationAncestor walks up the parent chain starting at start (an
// already-loaded direct parent, or nil) and returns the first ancestor whose
// entity type is a location. Returns nil when the chain runs out without
// hitting a location. start must have its EntityType edge loaded; ancestors
// above it are fetched one level at a time.
func nearestLocationAncestor(ctx context.Context, client *ent.EntityClient, start *ent.Entity) (*EntitySummary, error) {
	cur := start
	for depth := 0; cur != nil && depth < maxAncestorDepth; depth++ {
		if cur.Edges.EntityType != nil && cur.Edges.EntityType.IsLocation {
			s := mapEntitySummary(cur)
			return &s, nil
		}
		next, err := client.Query().
			Where(entity.ID(cur.ID)).
			QueryParent().
			WithEntityType().
			First(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return nil, nil
			}
			return nil, err
		}
		cur = next
	}
	return nil, nil
}

func (r *EntityRepository) getOne(ctx context.Context, where ...predicate.Entity) (EntityOut, error) {
	return r.getOneTx(ctx, nil, where...)
}

// GetOne returns a single entity by ID. If the entity does not exist, an error is returned.
func (r *EntityRepository) GetOne(ctx context.Context, id uuid.UUID) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetOne",
		trace.WithAttributes(attribute.String("entity.id", id.String())))
	defer span.End()

	out, err := r.getOne(ctx, entity.ID(id))
	recordSpanError(span, err)
	return out, err
}

func (r *EntityRepository) CheckRef(ctx context.Context, gid uuid.UUID, ref string) (bool, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.CheckRef",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.import_ref", ref),
		))
	defer span.End()

	q := r.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)))
	exists, err := q.Where(entity.ImportRef(ref)).Exist(ctx)
	if err != nil {
		recordSpanError(span, err)
		return exists, err
	}
	span.SetAttributes(attribute.Bool("entity.exists", exists))
	return exists, nil
}

func (r *EntityRepository) GetByRef(ctx context.Context, gid uuid.UUID, ref string) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetByRef",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.import_ref", ref),
		))
	defer span.End()

	out, err := r.getOne(ctx, entity.ImportRef(ref), entity.HasGroupWith(group.ID(gid)))
	recordSpanError(span, err)
	return out, err
}

// GetOneByGroup returns a single entity by ID, verified to belong to a specific group.
func (r *EntityRepository) GetOneByGroup(ctx context.Context, gid, id uuid.UUID) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetOneByGroup",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
		))
	defer span.End()

	out, err := r.getOne(ctx, entity.ID(id), entity.HasGroupWith(group.ID(gid)))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}

	if out.EntityType != nil {
		total, err := r.entitySubtreeValue(ctx, gid, id, out.EntityType.IsLocation)
		if err != nil {
			recordSpanError(span, err)
		} else {
			value, known := total.Float(), total.known() != nil
			out.TotalPrice, out.TotalPriceKnown = &value, &known
		}
	}

	// Child locations need the same item count the location list returns,
	// so their cards on the location page can show it.
	if len(out.Children) > 0 {
		ids := lo.Map(out.Children, func(c EntitySummary, _ int) uuid.UUID { return c.ID })
		counts, cErr := r.getChildItemCounts(ctx, gid, ids)
		if cErr != nil {
			recordSpanError(span, cErr)
		} else {
			for i := range out.Children {
				out.Children[i].ItemCount = counts[out.Children[i].ID]
			}
		}
		recordSpanError(span, r.setContainedItemCounts(ctx, gid, out.Children))
	}
	return out, nil
}

func entityQuerySpanAttrs(gid uuid.UUID, q EntityQuery) []attribute.KeyValue {
	isLocSet := q.IsLocation != nil
	isLocValue := false
	if isLocSet {
		isLocValue = *q.IsLocation
	}
	return []attribute.KeyValue{
		attribute.String("group.id", gid.String()),
		attribute.Int("query.page", q.Page),
		attribute.Int("query.page_size", q.PageSize),
		attribute.Int("query.search.length", len(q.Search)),
		attribute.Int("query.tag_ids.count", len(q.TagIDs)),
		attribute.Bool("query.negate_tags", q.NegateTags),
		attribute.Bool("query.match_all_tags", q.MatchAllTags),
		attribute.Int("query.parent_ids.count", len(q.ParentIDs)),
		attribute.Int("query.entity_type_ids.count", len(q.EntityTypeIDs)),
		attribute.Int("query.parent_item_ids.count", len(q.ParentItemIDs)),
		attribute.Int("query.fields.count", len(q.Fields)),
		attribute.Bool("query.only_with_photo", q.OnlyWithPhoto),
		attribute.Bool("query.only_without_photo", q.OnlyWithoutPhoto),
		attribute.Bool("query.include_archived", q.IncludeArchived),
		attribute.Bool("query.only_archived", q.OnlyArchived),
		attribute.Bool("query.filter_children", q.FilterChildren),
		attribute.String("query.order_by", q.OrderBy),
		attribute.String("query.order_direction", q.OrderDirection),
		attribute.Bool("query.is_location.set", isLocSet),
		attribute.Bool("query.is_location.value", isLocValue),
		attribute.Bool("query.asset_id.set", !q.AssetID.Nil()),
	}
}

// tagPredicates translates the tag filter portion of q into predicates that
// QueryByGroup ANDs with the rest of the query. Selected tags also match any
// of their descendant tags.
func (r *EntityRepository) tagPredicates(ctx context.Context, q EntityQuery) []predicate.Entity {
	tagRepo := &TagRepository{r.db, r.bus}
	ctxDescendants, descSpan := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup.tagDescendants",
		trace.WithAttributes(attribute.Int("query.tag_ids.count", len(q.TagIDs))))
	defer descSpan.End()

	// expandTags returns the given tags plus all their descendant tags,
	// falling back to just the given tags when expansion fails.
	expandTags := func(ids []uuid.UUID) []uuid.UUID {
		descendants, err := tagRepo.GetDescendantTagIDs(ctxDescendants, ids)
		if err != nil {
			recordSpanError(descSpan, err)
			log.Warn().Err(err).Msg("failed to get descendant tags, using only direct tags")
			return ids
		}
		if len(descendants) == 0 {
			return ids
		}
		return descendants
	}

	hasTag := func(l uuid.UUID, _ int) predicate.Entity {
		return entity.HasTagWith(tag.ID(l))
	}

	switch {
	case q.NegateTags:
		descendants := expandTags(q.TagIDs)
		descSpan.SetAttributes(attribute.Int("query.tag_descendants.count", len(descendants)))
		notTag := lo.Map(descendants, func(l uuid.UUID, _ int) predicate.Entity {
			return entity.Not(entity.HasTagWith(tag.ID(l)))
		})
		return []predicate.Entity{entity.And(notTag...)}
	case q.MatchAllTags:
		// Every selected tag must be present, where each tag also counts as
		// matched by any of its descendants.
		preds := make([]predicate.Entity, 0, len(q.TagIDs))
		for _, id := range q.TagIDs {
			expanded := expandTags([]uuid.UUID{id})
			preds = append(preds, entity.Or(lo.Map(expanded, hasTag)...))
		}
		return preds
	default:
		descendants := expandTags(q.TagIDs)
		descSpan.SetAttributes(attribute.Int("query.tag_descendants.count", len(descendants)))
		return []predicate.Entity{entity.Or(lo.Map(descendants, hasTag)...)}
	}
}

// orderByLocation orders the entities of a group by the name of their location,
// as effectiveLocationCTE finds it. Entities without a location sort last in
// both directions, and entities sharing a location fall back to their own name
// so pages stay stable.
func orderByLocation(gid uuid.UUID, desc bool) entity.OrderOption {
	return func(s *sql.Selector) {
		s.Prefix(sql.ExprFunc(func(b *sql.Builder) { writeEffectiveLocationCTE(b, gid) }))
		d := sql.Dialect(s.Dialect())
		placed := d.Table("effective_location")
		location := d.Table(entity.Table).As("sort_location")
		s.LeftJoin(placed).On(placed.C("item_id"), s.C(entity.FieldID))
		s.LeftJoin(location).On(location.C(entity.FieldID), placed.C("location_id"))

		// Ordering is written the same way ent writes its own order terms, see
		// (*sql.OrderFieldTerm).ToFunc.
		s.OrderExprFunc(func(b *sql.Builder) {
			writeNaturalKey(b, nameColumn(location.C(entity.FieldName)))
			if desc {
				b.WriteString(" DESC")
			}
			// SQLite and Postgres disagree on where NULLs land by default, so
			// the entities without a location are placed explicitly.
			b.WriteString(" NULLS LAST")
		})
		// "Shelf 2" and "Shelf 02" are two places, whose entities stay apart.
		s.OrderExprFunc(func(b *sql.Builder) {
			b.WriteString("LOWER(").Ident(location.C(entity.FieldName)).WriteString(")")
			if desc {
				b.WriteString(" DESC")
			}
			b.WriteString(" NULLS LAST")
		})
		// Tie-break so entities sharing a location paginate consistently.
		orderNaturally(s, false)
	}
}

// orderByRankedIDs orders entities to match the rank order returned by a
// search.Ranker (highest relevance first), using sql.ExprFunc via OrderExpr
// so bound arguments are preserved across SQLite and PostgreSQL.
func orderByRankedIDs(ids []uuid.UUID) func(*sql.Selector) {
	return func(s *sql.Selector) {
		s.OrderExpr(sql.ExprFunc(func(b *sql.Builder) {
			b.WriteString("CASE ").Ident(s.C(entity.FieldID))
			for i, id := range ids {
				b.WriteString(" WHEN ").Arg(id).WriteString(" THEN ").WriteString(strconv.Itoa(i))
			}
			b.WriteString(" ELSE ").WriteString(strconv.Itoa(len(ids))).WriteString(" END ASC")
		}))
		orderNaturally(s, false)
	}
}

// resolveSearchPredicate delegates free-text matching to the configured search
// engine, requesting relevance-ranked IDs when no explicit sort field (or
// orderBy=relevance) is active and the engine implements search.Ranker.
func (r *EntityRepository) resolveSearchPredicate(ctx context.Context, gid uuid.UUID, q EntityQuery) (predicate.Entity, []uuid.UUID, error) {
	if q.Search == "" {
		return nil, nil, nil
	}
	if q.OrderBy == "" || q.OrderBy == "relevance" {
		if ranker, ok := r.search.(search.Ranker); ok {
			return ranker.Rank(ctx, gid, q.Search)
		}
	}
	pred, err := r.search.Predicate(ctx, gid, q.Search)
	return pred, nil, err
}

// writeNaturalKey writes the key that puts names in natural order, "Box 2" before
// "Box 10", ignoring case. It is textutils.NaturalKey: a function registered with
// the driver on SQLite. PostgreSQL takes the text apart into what comes before a
// number, the zeros in front of it and its other digits, and joins the parts. A
// name without a number is its own key, which spares most of that time.
func writeNaturalKey(b *sql.Builder, name func(*sql.Builder)) {
	if b.Dialect() != dialect.Postgres {
		b.WriteString("hb_natural(")
		name(b)
		b.WriteString(")")
		return
	}
	b.WriteString("CASE WHEN ")
	name(b)
	b.WriteString(" !~ '[0-9]' THEN LOWER(")
	name(b)
	b.WriteString(") ELSE (SELECT string_agg(d[1] || CASE WHEN d[2] || d[3] = '' THEN '' ELSE lpad(length(d[3])::text, 3, '0') || d[3] END, '' ORDER BY i)" +
		" FROM regexp_matches(LOWER(")
	name(b)
	b.WriteString("), '([^0-9]*)(0*)([0-9]*)', 'g') WITH ORDINALITY AS part(d, i)) END")
}

func writeIndexedNaturalKey(b *sql.Builder, s *sql.Selector) {
	if b.Dialect() == dialect.SQLite {
		b.Ident(s.C("natural_name_key"))
		return
	}
	b.WriteString("hb_natural(").Ident(s.C(entity.FieldName)).WriteString(")")
}

// nameColumn writes a column for writeNaturalKey.
func nameColumn(column string) func(*sql.Builder) {
	return func(b *sql.Builder) { b.Ident(column) }
}

// orderNaturally orders by name in natural order. Names with the same key, such
// as "Box 2" and "Box 02", go by their text and then by ID, so pages are stable.
func orderNaturally(s *sql.Selector, desc bool) {
	orderEntityName(s, desc, false)
}

func orderEntityName(s *sql.Selector, desc, indexed bool) {
	direction := func(b *sql.Builder) {
		if desc {
			b.WriteString(" DESC")
		}
	}
	s.OrderExprFunc(func(b *sql.Builder) {
		if indexed {
			writeIndexedNaturalKey(b, s)
		} else {
			writeNaturalKey(b, nameColumn(s.C(entity.FieldName)))
		}
		direction(b)
	})
	s.OrderExprFunc(func(b *sql.Builder) {
		b.WriteString("LOWER(").Ident(s.C(entity.FieldName)).WriteString(")")
		direction(b)
	})
	s.OrderBy(sql.Asc(s.C(entity.FieldID)))
}

// orderByName orders by name, see orderNaturally.
func orderByName(desc bool) entity.OrderOption {
	return func(s *sql.Selector) { orderNaturally(s, desc) }
}

// nameBefore matches names that orderByName puts ahead of value, whatever their
// ID. The value goes through the same expressions as the names, so the number of
// matches is the position of the first name at or after value.
func nameBefore(value string, indexed bool) predicate.Entity {
	return func(s *sql.Selector) {
		s.Where(sql.P(func(b *sql.Builder) {
			writeNameBefore(b, s, value, indexed)
		}))
	}
}

func writeNameBefore(b *sql.Builder, s *sql.Selector, value string, indexed bool) {
	argument := func(b *sql.Builder) { b.WriteString("CAST(").Arg(value).WriteString(" AS text)") }
	b.WriteString("(")
	if indexed {
		writeIndexedNaturalKey(b, s)
	} else {
		writeNaturalKey(b, nameColumn(s.C(entity.FieldName)))
	}
	b.WriteString(", LOWER(").Ident(s.C(entity.FieldName)).WriteString(")) < (")
	writeNaturalKey(b, argument)
	b.WriteString(", LOWER(")
	argument(b)
	b.WriteString("))")
}

// entityInGroup compares the foreign key directly so the database can use an
// index ordered by group and name.
func entityInGroup(gid uuid.UUID) predicate.Entity {
	return func(s *sql.Selector) {
		s.Where(sql.EQ(s.C(entity.GroupColumn), gid))
	}
}

// applyEntityOrder applies the ORDER BY for q.OrderBy / q.OrderDirection and
// returns the resolved order field name for logging. When no direction is
// given, timestamps sort newest first and every other field ascending.
func applyEntityOrder(qb *ent.EntityQuery, gid uuid.UUID, q EntityQuery, indexed bool) (*ent.EntityQuery, string) {
	var orderBy string
	defaultDesc := false

	switch q.OrderBy {
	case "createdAt":
		orderBy = entity.FieldCreatedAt
		defaultDesc = true
	case "updatedAt":
		orderBy = entity.FieldUpdatedAt
		defaultDesc = true
	case "assetId":
		orderBy = entity.FieldAssetID
	case "quantity":
		orderBy = entity.FieldQuantity
	case "insured":
		orderBy = entity.FieldInsured
	case "archived":
		orderBy = entity.FieldArchived
	case "knownPurchasePrice":
		// Detail tables keep unknown prices after known zeroes in either direction.
		qb = qb.Order(func(s *sql.Selector) {
			s.OrderExprFunc(func(b *sql.Builder) {
				b.WriteString("CASE WHEN ").Ident(s.C(entity.FieldPurchasePrice)).
					WriteString(" = 0 AND NOT ").Ident(s.C(entity.FieldGaragePurchasePriceKnown)).
					WriteString(" THEN 1 ELSE 0 END")
			})
		})
		orderBy = entity.FieldPurchasePrice
	case "purchasePrice":
		orderBy = entity.FieldPurchasePrice
	case "estimatedMarketValue":
		opts := []sql.OrderTermOption{sql.OrderNullsLast()}
		if q.OrderDirection == "desc" {
			opts = append(opts, sql.OrderDesc())
		}
		return qb.Order(entity.ByEstimatedMarketValue(opts...), ent.Asc(entity.FieldID)), entity.FieldEstimatedMarketValue
	case "location":
		// Sort by the name of the nearest location ancestor.
		return qb.Order(orderByLocation(gid, q.OrderDirection == "desc")), "location"
	default: // "name"
		// Ignore case, so names group by letter; SQLite would otherwise put
		// every capital before every lower-case letter.
		desc := q.OrderDirection == "desc"
		return qb.Order(func(s *sql.Selector) { orderEntityName(s, desc, indexed) }), entity.FieldName
	}

	desc := q.OrderDirection == "desc" || (q.OrderDirection == "" && defaultDesc)
	if desc {
		return qb.Order(ent.Desc(orderBy), ent.Asc(entity.FieldID)), orderBy
	}
	return qb.Order(ent.Asc(orderBy), ent.Asc(entity.FieldID)), orderBy
}

// matchingEntities shares the exact filters and ordering across all projections.
//
//nolint:gocyclo // Existing filtering and validation branches remain explicit.
func (r *EntityRepository) matchingEntities(ctx context.Context, gid uuid.UUID, q EntityQuery) (*entityMatches, error) {
	if q.Search != "" || len(q.ImageQuery) > 0 {
		r = r.scopedSearch(ctx, gid)
	}
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup",
		trace.WithAttributes(entityQuerySpanAttrs(gid, q)...))
	defer span.End()

	qb := r.db.Entity.Query().Where(entityInGroup(gid))

	attachmentFilter := AttachmentSearch{
		Query: q.AttachmentQuery, Category: q.AttachmentCategory, Description: q.AttachmentDescription, DateFrom: q.AttachmentDateFrom,
		DateTo: q.AttachmentDateTo, Version: q.AttachmentVersion, Vendor: q.AttachmentVendor,
		Platform: q.AttachmentPlatform, OS: q.AttachmentOS, OSVersion: q.AttachmentOSVersion,
		Architecture: q.AttachmentArchitecture,
	}
	var matchingAttachmentPredicates []predicate.Attachment
	if attachmentFilter != (AttachmentSearch{}) {
		metadata, err := attachmentSearchPredicates(attachmentFilter)
		if err != nil {
			return nil, err
		}
		category, err := attachmentCategoryPredicates(attachmentFilter)
		if err != nil {
			return nil, err
		}
		matchingAttachmentPredicates = append([]predicate.Attachment{attachment.TypeNEQ(attachment.TypeThumbnail)}, metadata...)
		matchingAttachmentPredicates = append(matchingAttachmentPredicates, category...)
		qb.Where(entity.HasAttachmentsWith(matchingAttachmentPredicates...))
	}

	// Filter by exact entity types when provided; otherwise use legacy
	// location-vs-item behavior for backward compatibility.
	if len(q.EntityTypeIDs) > 0 {
		qb = qb.Where(entity.HasEntityTypeWith(entitytype.IDIn(q.EntityTypeIDs...)))
	} else {
		switch {
		case q.IsLocation != nil && *q.IsLocation:
			qb = qb.Where(entity.HasEntityTypeWith(entitytype.IsLocation(true)))
		default:
			// nil or false: exclude locations
			qb = qb.Where(
				entity.Or(
					entity.Not(entity.HasEntityType()),
					entity.HasEntityTypeWith(entitytype.IsLocation(false)),
				),
			)
		}
	}

	if q.FilterChildren {
		qb = qb.Where(entity.Not(entity.HasParent()))
	}

	if q.Insured != nil {
		qb = qb.Where(entity.Insured(*q.Insured))
	}

	switch {
	case q.OnlyArchived:
		qb = qb.Where(entity.Archived(true))
	case q.IncludeArchived:
		qb = qb.Where(
			entity.Or(
				entity.Archived(true),
				entity.Archived(false),
			),
		)
	default:
		qb = qb.Where(entity.Archived(false))
	}

	if !q.AssetID.Nil() {
		qb = qb.Where(entity.AssetID(int64(q.AssetID)))
	}

	var andPredicates []predicate.Entity
	{
		if len(q.TagIDs) > 0 {
			andPredicates = append(andPredicates, r.tagPredicates(ctx, q)...)
		}

		if q.OnlyWithoutPhoto {
			andPredicates = append(andPredicates, entity.Not(
				entity.HasAttachmentsWith(
					attachment.And(
						attachment.Primary(true),
						attachment.TypeEQ(attachment.TypePhoto),
					),
				)),
			)
		}

		if q.OnlyWithPhoto {
			andPredicates = append(andPredicates, entity.HasAttachmentsWith(
				attachment.And(
					attachment.Primary(true),
					attachment.TypeEQ(attachment.TypePhoto),
				),
			),
			)
		}

		if len(q.ParentIDs) > 0 {
			// The UI's location filter. Matches the effective location so an
			// item nested under another item but stored elsewhere lands in the
			// right list (#1688).
			if r.RobustSearchEnabled() && (q.Search != "" || !q.AssetID.Nil()) {
				descendants, err := r.robustPhysicalDescendants(ctx, gid, q.ParentIDs)
				if err != nil {
					return nil, err
				}
				andPredicates = append(andPredicates, entity.IDIn(descendants...))
			} else {
				andPredicates = append(andPredicates, effectiveLocationIn(gid, q.ParentIDs))
			}
		}

		if len(q.Fields) > 0 {
			fieldPredicates := lo.Map(q.Fields, func(f FieldQuery, _ int) predicate.Entity {
				return entity.HasFieldsWith(matchingFieldValue(f))
			})
			andPredicates = append(andPredicates, entity.Or(fieldPredicates...))
		}

		if len(q.ParentItemIDs) > 0 {
			andPredicates = append(andPredicates, entity.HasParentWith(entity.IDIn(q.ParentItemIDs...)))
		}
	}

	if codes := lo.Filter(q.ProductBarcodes, func(code string, _ int) bool { return code != "" }); len(codes) > 0 {
		andPredicates = append(andPredicates, entity.ProductBarcodeIn(codes...))
	}

	if len(andPredicates) > 0 {
		qb = qb.Where(entity.And(andPredicates...))
	}

	var searchPred predicate.Entity
	var rankedIDs []uuid.UUID
	var err error
	if len(q.ImageQuery) > 0 {
		rankedIDs, err = r.rankImages(ctx, gid, qb, q.ImageQuery)
		searchPred = entity.IDIn(rankedIDs...)
		q.OrderBy = "relevance"
	} else if ranker, ok := r.search.(*search.EmbeddingEngine); ok && ranker.Experimental() && q.Search != "" {
		eligible, eligibleErr := qb.Clone().IDs(ctx)
		if eligibleErr != nil {
			return nil, eligibleErr
		}
		if eligible == nil {
			eligible = []uuid.UUID{}
		}
		searchPred, rankedIDs, err = ranker.RankEligibleWithImages(ctx, gid, q.Search, eligible, func(photoCtx context.Context, text string, identities map[uuid.UUID]string) (search.PhotoRankings, error) {
			return r.rankTextPhotos(photoCtx, gid, qb.Clone(), text, identities)
		})
	} else {
		searchPred, rankedIDs, err = r.resolveSearchPredicate(ctx, gid, q)
	}
	if err != nil {
		return nil, err
	}
	if searchPred != nil {
		qb = qb.Where(searchPred)
	}

	span.SetAttributes(attribute.Int("query.predicates.and.count", len(andPredicates)))

	// Applied after search matching, not with the filters above: the ranking
	// engines decide what matches from the rows they are given, and this must
	// only count part of that result.
	if q.NameBefore != "" {
		qb = qb.Where(nameBefore(q.NameBefore, r.naturalIndex))
	}

	return &entityMatches{qb, matchingAttachmentPredicates, rankedIDs, gid, q, r.naturalIndex}, nil
}

type entityMatches struct {
	query        *ent.EntityQuery
	attachments  []predicate.Attachment
	rankedIDs    []uuid.UUID
	gid          uuid.UUID
	filters      EntityQuery
	naturalIndex bool
}

// Apply ordering after counting: location ordering installs a recursive join.
func (m *entityMatches) ordered() *ent.EntityQuery {
	qb, rankedIDs, gid, q := m.query, m.rankedIDs, m.gid, m.filters
	var orderBy string
	if len(rankedIDs) > 0 && (q.OrderBy == "" || q.OrderBy == "relevance") {
		qb = qb.Order(orderByRankedIDs(rankedIDs))
		orderBy = "relevance"
	} else {
		qb, orderBy = applyEntityOrder(qb, gid, q, m.naturalIndex)
	}

	// log order direction
	log.Debug().
		Str("orderBy", orderBy).
		Str("orderDirection", q.OrderDirection).
		Msg("QueryByGroup order")

	return qb
}

// QueryByGroup loads summary edges only for the requested page.
func (r *EntityRepository) QueryByGroup(ctx context.Context, gid uuid.UUID, q EntityQuery) (PaginationResult[EntitySummary], error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup.fetchPage")
	defer span.End()
	matches, err := r.matchingEntities(ctx, gid, q)
	if err != nil {
		return PaginationResult[EntitySummary]{}, err
	}
	return r.fetchEntityPage(ctx, matches, -1)
}

func (r *EntityRepository) fetchEntityPage(ctx context.Context, matches *entityMatches, count int) (PaginationResult[EntitySummary], error) {
	q, gid := matches.filters, matches.gid
	span := trace.SpanFromContext(ctx)
	if count < 0 {
		countCtx, countSpan := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup.count")
		var err error
		count, err = matches.query.Count(countCtx)
		if err != nil {
			recordSpanError(countSpan, err)
			countSpan.End()
			recordSpanError(span, err)
			return PaginationResult[EntitySummary]{}, err
		}
		countSpan.SetAttributes(attribute.Int("query.total.count", count))
		countSpan.End()
	}
	if count == 0 {
		return PaginationResult[EntitySummary]{Page: q.Page, PageSize: q.PageSize, Items: []EntitySummary{}}, nil
	}

	matchingAttachmentPredicates := matches.attachments
	ordered := *matches
	ordered.query = matches.query.Clone()
	qb := withEntitySummaryEdges(ordered.ordered())

	if q.PageSize >= 0 {
		qb = qb.
			Offset(calculateOffset(q.Page, q.PageSize)).
			Limit(q.PageSize)
	}

	fetchCtx, fetchSpan := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup.fetch")
	entities, err := mapEntitiesSummaryErr(qb.All(fetchCtx))
	if err != nil {
		recordSpanError(fetchSpan, err)
		fetchSpan.End()
		recordSpanError(span, err)
		return PaginationResult[EntitySummary]{}, err
	}
	fetchSpan.SetAttributes(attribute.Int("query.results.count", len(entities)))
	fetchSpan.End()

	if len(matchingAttachmentPredicates) != 0 && len(entities) != 0 {
		ids := lo.Map(entities, func(e EntitySummary, _ int) uuid.UUID { return e.ID })
		files, err := r.db.Attachment.Query().Where(matchingAttachmentPredicates...).
			Where(attachment.HasEntityWith(entity.IDIn(ids...), entity.HasGroupWith(group.ID(gid)))).
			Select(attachment.FieldID).WithEntity(func(q *ent.EntityQuery) { q.Select(entity.FieldID) }).
			Order(ent.Asc(attachment.FieldID)).All(ctx)
		if err != nil {
			return PaginationResult[EntitySummary]{}, err
		}
		byEntity := make(map[uuid.UUID][]uuid.UUID)
		for _, file := range files {
			if owner := file.Edges.Entity; owner != nil {
				byEntity[owner.ID] = append(byEntity[owner.ID], file.ID)
			}
		}
		for i := range entities {
			entities[i].MatchingAttachmentIDs = byEntity[entities[i].ID]
		}
	}

	// Populate ItemCount for location-type entities
	if q.IsLocation != nil && *q.IsLocation && len(entities) > 0 {
		childCtx, childSpan := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup.childItemCounts",
			trace.WithAttributes(attribute.Int("locations.count", len(entities))))
		recordSpanError(childSpan, r.setLocationCounts(childCtx, gid, entities))
		childSpan.End()
	}

	span.SetAttributes(
		attribute.Int("query.results.count", len(entities)),
		attribute.Int("query.total.count", count),
	)

	return PaginationResult[EntitySummary]{
		Page:     q.Page,
		PageSize: q.PageSize,
		Total:    count,
		Items:    entities,
	}, nil
}

// QueryByGroupWithValue shares one location match set with the page and value
// queries when it is small enough to pass to SQL as a bounded list of IDs.
func (r *EntityRepository) QueryByGroupWithValue(ctx context.Context, gid uuid.UUID, q EntityQuery) (EntityListResult, error) {
	if len(q.ParentIDs) != 0 && (q.IsLocation == nil || !*q.IsLocation) && q.Search == "" && len(q.ImageQuery) == 0 {
		result, used, err := r.locationPageWithValue(ctx, gid, q)
		if used || err != nil {
			return result, err
		}
	}
	page, err := r.QueryByGroup(ctx, gid, q)
	if err != nil {
		return EntityListResult{}, err
	}
	value, known := OwnedValue(page.Items)
	if page.Total > len(page.Items) {
		value, known, err = r.MatchingValue(ctx, gid, q)
	}
	return EntityListResult{PaginationResult: page, TotalPrice: value, TotalPriceKnown: known}, err
}

func (r *EntityRepository) locationPageWithValue(ctx context.Context, gid uuid.UUID, q EntityQuery) (EntityListResult, bool, error) {
	options := &stdsql.TxOptions{ReadOnly: true}
	if r.db.Dialect() == dialect.Postgres {
		options.Isolation = stdsql.LevelRepeatableRead
	}
	tx, err := r.db.BeginTx(ctx, options)
	if err != nil {
		return EntityListResult{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	scoped := *r
	scoped.db = tx.Client()
	matches, err := scoped.matchingEntities(ctx, gid, q)
	if err != nil {
		return EntityListResult{}, false, err
	}
	const maxLocationMatches = 500
	ids, err := matches.query.Clone().Limit(maxLocationMatches + 1).IDs(ctx)
	if err != nil || len(ids) > maxLocationMatches {
		return EntityListResult{}, false, err
	}
	matches.query = scoped.db.Entity.Query().Where(entityInGroup(gid), entity.IDIn(ids...))
	page, err := scoped.fetchEntityPage(ctx, matches, len(ids))
	if err != nil {
		return EntityListResult{}, false, err
	}
	value, known := OwnedValue(page.Items)
	if page.Total > len(page.Items) {
		value, known, err = matchingValue(ctx, matches.query)
		if err != nil {
			return EntityListResult{}, false, err
		}
	}
	return EntityListResult{PaginationResult: page, TotalPrice: value, TotalPriceKnown: known}, true, tx.Commit()
}

// getChildItemCounts returns a map of entity ID → sum of child item quantities for the given location IDs.
func (r *EntityRepository) getChildItemCounts(ctx context.Context, gid uuid.UUID, locationIDs []uuid.UUID) (map[uuid.UUID]float64, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.getChildItemCounts",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Int("locations.count", len(locationIDs)),
		))
	defer span.End()

	if len(locationIDs) == 0 {
		return nil, nil
	}

	// Build placeholders for the IN clause
	placeholders := make([]string, len(locationIDs))
	args := make([]any, 0, len(locationIDs)+1)
	args = append(args, gid)
	for i, id := range locationIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, id)
	}

	query := fmt.Sprintf(effectiveLocationCTE+`
		SELECT p.location_id, COALESCE(SUM(e.quantity), 0)
		FROM effective_location p
		JOIN entities e ON e.id = p.item_id
		JOIN entity_types et ON et.id = e.entity_type_entities
		WHERE e.group_entities = $1
			AND et.is_location = false
			AND e.archived = false
			AND p.location_id IN (%s)
		GROUP BY p.location_id
	`, strings.Join(placeholders, ","))

	rows, err := r.db.Sql().QueryContext(ctx, query, args...)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	result := make(map[uuid.UUID]float64)
	for rows.Next() {
		var parentID uuid.UUID
		var count float64
		if err := rows.Scan(&parentID, &count); err != nil {
			recordSpanError(span, err)
			return nil, err
		}
		result[parentID] = count
	}
	if err := rows.Err(); err != nil {
		recordSpanError(span, err)
		return result, err
	}
	span.SetAttributes(attribute.Int("results.count", len(result)))
	return result, nil
}

// QueryByAssetID returns entities by asset ID.
func (r *EntityRepository) QueryByAssetID(ctx context.Context, gid uuid.UUID, assetID AssetID, page int, pageSize int) (PaginationResult[EntitySummary], error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.QueryByAssetID",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Int64("entity.asset_id", int64(assetID)),
			attribute.Int("query.page", page),
			attribute.Int("query.page_size", pageSize),
		))
	defer span.End()

	if assetID.Nil() {
		return PaginationResult[EntitySummary]{Page: page, PageSize: pageSize, Items: []EntitySummary{}}, nil
	}
	qb := r.db.Entity.Query().Where(
		entity.HasGroupWith(group.ID(gid)),
		entity.AssetID(int64(assetID)),
	)
	total, err := qb.Clone().Count(ctx)
	if err != nil {
		recordSpanError(span, err)
		return PaginationResult[EntitySummary]{}, err
	}
	if pageSize >= 0 {
		qb.Offset(calculateOffset(page, pageSize)).Limit(pageSize)
	}

	entities, err := mapEntitiesSummaryErr(
		qb.Order(ent.Asc(entity.FieldName), ent.Asc(entity.FieldID)).
			WithTag().
			// Same edges as QueryByGroup, so cards on the asset page show the
			// own-location badge and link item parents correctly.
			WithParent(func(eq *ent.EntityQuery) {
				eq.WithEntityType()
			}).
			WithLocation().
			WithEntityType().
			WithAttachments(func(aq *ent.AttachmentQuery) {
				aq.WithThumbnail().WithCustomCategory()
			}).
			All(ctx),
	)
	if err != nil {
		recordSpanError(span, err)
		return PaginationResult[EntitySummary]{}, err
	}

	span.SetAttributes(attribute.Int("query.results.count", len(entities)))
	return PaginationResult[EntitySummary]{
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		Items:    entities,
	}, nil
}

// GetIDsByAssetIDRange returns the IDs of entities in the group whose asset ID
// falls within [start, end], keyed by asset ID. Asset IDs without an entity are
// absent from the map.
func (r *EntityRepository) GetIDsByAssetIDRange(ctx context.Context, gid uuid.UUID, start, end AssetID) (map[AssetID]uuid.UUID, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetIDsByAssetIDRange",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Int64("asset_id.start", int64(start)),
			attribute.Int64("asset_id.end", int64(end)),
		))
	defer span.End()

	entities, err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.AssetIDGTE(int64(start)),
			entity.AssetIDLTE(int64(end)),
		).
		// Same ordering as QueryByAssetID, so duplicates resolve the same way
		Order(ent.Asc(entity.FieldName)).
		Select(entity.FieldID, entity.FieldAssetID).
		All(ctx)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}

	ids := make(map[AssetID]uuid.UUID, len(entities))
	for _, e := range entities {
		// Asset IDs aren't enforced unique; keep the first by name
		if _, ok := ids[AssetID(e.AssetID)]; !ok {
			ids[AssetID(e.AssetID)] = e.ID
		}
	}

	span.SetAttributes(attribute.Int("results.count", len(ids)))
	return ids, nil
}

// GetAll returns all the entities in the database with the Tags, Parent, and EntityType eager loaded.
func (r *EntityRepository) GetAll(ctx context.Context, gid uuid.UUID) ([]EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAll",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	out, err := mapEntitiesOutErr(r.db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid))).
		WithTag().
		WithParent(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
		}).
		WithLocation(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
		}).
		WithEntityType().
		WithFields().
		WithAttachments(func(aq *ent.AttachmentQuery) {
			aq.WithThumbnail().WithCustomCategory()
		}).
		All(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.Int("entities.count", len(out)))
	return out, nil
}

// EnsureAssetIDs allocates IDs for zero-valued items in creation order.
func (r *EntityRepository) EnsureAssetIDs(ctx context.Context, gid uuid.UUID) (int, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	ids, err := tx.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.AssetID(0)).
		Order(ent.Asc(entity.FieldCreatedAt)).IDs(ctx)
	if err != nil {
		return 0, err
	}
	highest, err := r.GetHighestAssetIDTx(ctx, tx, gid)
	if err != nil {
		return 0, err
	}
	if int64(len(ids)) > math.MaxInt64-int64(highest) {
		return 0, errors.New("no asset IDs remain")
	}
	for _, id := range ids {
		highest++
		if err := tx.Entity.UpdateOneID(id).SetAssetID(int64(highest)).Exec(ctx); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if len(ids) > 0 {
		r.publishMutationEvent(gid)
	}
	return len(ids), nil
}

func (r *EntityRepository) GetHighestAssetIDTx(ctx context.Context, tx *ent.Tx, gid uuid.UUID) (AssetID, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetHighestAssetIDTx",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Bool("tx", tx != nil),
		))
	defer span.End()

	var q *ent.EntityQuery
	if tx != nil {
		q = tx.Entity.Query().Where(
			entity.HasGroupWith(group.ID(gid)),
		).Order(
			ent.Desc(entity.FieldAssetID),
		).Limit(1)
	} else {
		q = r.db.Entity.Query().Where(
			entity.HasGroupWith(group.ID(gid)),
		).Order(
			ent.Desc(entity.FieldAssetID),
		).Limit(1)
	}

	result, err := q.First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return 0, nil
		}
		recordSpanError(span, err)
		return 0, err
	}

	span.SetAttributes(attribute.Int64("entity.asset_id.highest", result.AssetID))
	return AssetID(result.AssetID), nil
}

func (r *EntityRepository) GetHighestAssetID(ctx context.Context, gid uuid.UUID) (AssetID, error) {
	return r.GetHighestAssetIDTx(ctx, nil, gid)
}

func validateQuantity(op string, quantity float64) error {
	if math.IsNaN(quantity) || math.IsInf(quantity, 0) {
		return fmt.Errorf("%s: invalid quantity: must be a finite number", op)
	}
	if quantity < 0 {
		return fmt.Errorf("%s: invalid quantity: must not be negative", op)
	}

	return nil
}

type EntityCreateOptions struct {
	AutoAssetID     bool
	ReplayImportRef bool
	// Extend overlays metadata on the newly inserted row. It runs inside the
	// transaction and must not perform database or external work.
	Extend func(EntityOut, *EntityUpdate) error
}

var ErrAmbiguousImportRef = errors.New("multiple items have this import reference")

func (r *EntityRepository) Create(ctx context.Context, gid uuid.UUID, data EntityCreate) (EntityOut, error) {
	out, _, err := r.CreateWithOptions(ctx, gid, data, EntityCreateOptions{})
	return out, err
}

func (r *EntityRepository) CreateWithOptions(ctx context.Context, gid uuid.UUID, data EntityCreate, options EntityCreateOptions) (EntityOut, bool, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Create",
		trace.WithAttributes(attribute.String("group.id", gid.String()), attribute.String("entity.name", data.Name)))
	defer span.End()

	if err := validateQuantity("create entity", data.Quantity); err != nil {
		return EntityOut{}, false, err
	}
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return EntityOut{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	if options.ReplayImportRef && data.ImportRef != "" {
		out, err := r.getOneTx(ctx, tx, entity.HasGroupWith(group.ID(gid)), entity.ImportRef(data.ImportRef))
		if !ent.IsNotFound(err) {
			if ent.IsNotSingular(err) {
				err = ErrAmbiguousImportRef
			}
			return out, err == nil, err
		}
	}
	if options.AutoAssetID {
		highest, err := r.GetHighestAssetIDTx(ctx, tx, gid)
		if err != nil {
			return EntityOut{}, false, err
		}
		data.AssetID = highest + 1
	}

	id, err := insertEntity(ctx, tx, gid, data)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, false, err
	}
	where := []predicate.Entity{entity.ID(id), entity.HasGroupWith(group.ID(gid))}
	out, err := r.getOneTx(ctx, tx, where...)
	if err != nil {
		return EntityOut{}, false, err
	}
	if options.Extend != nil {
		update, err := out.AsUpdate()
		if err != nil {
			return EntityOut{}, false, err
		}
		if err := options.Extend(out, &update); err != nil {
			return EntityOut{}, false, err
		}
		if err := updateEntityByGroup(ctx, tx, gid, update, nil); err != nil {
			return EntityOut{}, false, err
		}
		out, err = r.getOneTx(ctx, tx, where...)
		if err != nil {
			return EntityOut{}, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return EntityOut{}, false, err
	}
	r.publishMutationEvent(gid)
	return out, false, nil
}

func insertEntity(ctx context.Context, tx *ent.Tx, gid uuid.UUID, data EntityCreate) (uuid.UUID, error) {
	if err := checkCableAsset(ctx, tx.Client(), gid, uuid.Nil, int64(data.AssetID), false); err != nil {
		return uuid.Nil, err
	}
	// Reject cross-group UUIDs in the request body before any write hits the DB.
	// Without these checks, an authenticated caller in group A could reparent
	// onto group B's location, attach group B's tags, or set a group B
	// entity type — corrupting tenant trees and confirming cross-group UUIDs.
	if err := assertEntityInGroup(ctx, tx.Entity, gid, data.ParentID); err != nil {
		return uuid.Nil, err
	}
	if err := assertEntityTypeInGroup(ctx, tx.EntityType, gid, data.EntityTypeID); err != nil {
		return uuid.Nil, err
	}
	if err := assertTagsInGroup(ctx, tx.Tag, gid, data.TagIDs); err != nil {
		return uuid.Nil, err
	}

	barcode, err := NormalizeProductBarcode(data.ProductBarcode)
	if err != nil {
		return uuid.Nil, err
	}

	parentID, locationOverride, err := resolveLocationOverride(ctx, tx.Entity, gid, uuid.Nil, data.ParentID, data.LocationID)
	if err != nil {
		return uuid.Nil, err
	}

	entityTypeID := data.EntityTypeID
	if entityTypeID == uuid.Nil {
		entityTypeID, err = resolveDefaultEntityType(ctx, tx.EntityType, gid, false)
		if err != nil {
			return uuid.Nil, err
		}
	}

	if err := validateLocationPlacement(ctx, tx.Client(), gid, uuid.Nil, entityTypeID, parentID, locationOverride); err != nil {
		return uuid.Nil, err
	}

	q := tx.Entity.Create().
		SetImportRef(data.ImportRef).
		SetName(data.Name).
		SetQuantity(data.Quantity).
		SetDescription(data.Description).
		SetModelNumber(data.ModelNumber).
		SetManufacturer(data.Manufacturer).
		SetProductBarcode(barcode).
		SetGroupID(gid).
		SetAssetID(int64(data.AssetID))

	if parentID != uuid.Nil {
		q.SetParentID(parentID)
	}

	if locationOverride != uuid.Nil {
		q.SetLocationID(locationOverride)
	}

	q.SetEntityTypeID(entityTypeID)

	if len(data.TagIDs) > 0 {
		q.AddTagIDs(data.TagIDs...)
	}

	result, err := q.Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}

	for _, field := range data.Fields {
		builder := tx.EntityField.Create().
			SetEntityID(result.ID).
			SetType(entityfield.Type(field.Type)).
			SetName(field.Name)
		switch field.Type {
		case "number":
			builder.SetNumberValue(field.NumberValue)
		case "boolean":
			builder.SetBooleanValue(field.BooleanValue)
		case "time":
			if field.TimeValue != nil {
				builder.SetTimeValue(field.TimeValue.Time)
			} else {
				builder.SetTimeValue(time.Time{})
			}
		default:
			builder.SetTextValue(field.TextValue)
		}
		if _, err = builder.Save(ctx); err != nil {
			wrapped := fmt.Errorf("failed to create field %s: %w", field.Name, err)
			return uuid.Nil, wrapped
		}
	}

	return result.ID, nil
}

// EntityCreateFromTemplate contains all data needed to create an entity from a template.
type EntityCreateFromTemplate struct {
	Name               string
	Description        string
	Manufacturer       string
	ModelNumber        string
	WarrantyDetails    string
	ProductBarcode     string
	TagIDs             []uuid.UUID
	Fields             []EntityFieldData
	Quantity           float64
	ParentID           uuid.UUID
	LocationID         uuid.UUID
	EntityTypeID       uuid.UUID
	Insured            bool
	LifetimeWarranty   bool
	DisableAutoAssetID bool
}

// CreateFromTemplate creates an entity with all template data in a single transaction.
func (r *EntityRepository) CreateFromTemplate(ctx context.Context, gid uuid.UUID, data EntityCreateFromTemplate) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.CreateFromTemplate",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.name", data.Name),
			attribute.Float64("entity.quantity", data.Quantity),
			attribute.Bool("entity.parent_id.set", data.ParentID != uuid.Nil),
			attribute.Bool("entity.entity_type_id.set", data.EntityTypeID != uuid.Nil),
			attribute.Int("entity.tags.count", len(data.TagIDs)),
			attribute.Int("entity.fields.count", len(data.Fields)),
		))
	defer span.End()

	if err := validateQuantity("create entity from template", data.Quantity); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	// Same group-ownership checks as Create. Done before opening the tx so a
	// rejected request doesn't leave a dangling transaction.
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, data.ParentID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	if err := assertEntityTypeInGroup(ctx, r.db.EntityType, gid, data.EntityTypeID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	if err := assertTagsInGroup(ctx, r.db.Tag, gid, data.TagIDs); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	// entity_type is a required edge. The user-selected type takes precedence;
	// fall back to the group's default item type when none was provided so
	// creation from a template doesn't fail the required-edge validation.
	if data.EntityTypeID == uuid.Nil {
		etID, err := resolveDefaultEntityType(ctx, r.db.EntityType, gid, false)
		if err != nil {
			recordSpanError(span, err)
			return EntityOut{}, err
		}
		data.EntityTypeID = etID
	}

	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	committed := false
	defer func() {
		if !committed {
			if err := tx.Rollback(); err != nil {
				log.Warn().Err(err).Msg("failed to rollback transaction during template entity creation")
			}
		}
	}()

	templateParentID, templateLocationOverride, err := resolveLocationOverride(ctx, tx.Entity, gid, uuid.Nil, data.ParentID, data.LocationID)
	if err != nil {
		return EntityOut{}, err
	}
	if err := validateLocationPlacement(ctx, tx.Client(), gid, uuid.Nil, data.EntityTypeID, templateParentID, templateLocationOverride); err != nil {
		return EntityOut{}, err
	}

	// Get next asset ID within transaction
	var nextAssetID AssetID
	if !data.DisableAutoAssetID {
		highest, err := r.GetHighestAssetIDTx(ctx, tx, gid)
		if err != nil {
			recordSpanError(span, err)
			return EntityOut{}, err
		}
		nextAssetID = highest + 1
	}
	span.SetAttributes(attribute.Int64("entity.asset_id", int64(nextAssetID)))

	barcode, err := NormalizeProductBarcode(data.ProductBarcode)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	// Create entity with all template data
	newEntityID := uuid.New()
	span.SetAttributes(attribute.String("entity.id", newEntityID.String()))

	entityCtx, entitySpan := entityTracer().Start(ctx, "repo.EntityRepository.CreateFromTemplate.entity")
	entityBuilder := tx.Entity.Create().
		SetID(newEntityID).
		SetName(data.Name).
		SetDescription(data.Description).
		SetQuantity(data.Quantity).
		SetGroupID(gid).
		SetAssetID(int64(nextAssetID)).
		SetInsured(data.Insured).
		SetManufacturer(data.Manufacturer).
		SetModelNumber(data.ModelNumber).
		SetLifetimeWarranty(data.LifetimeWarranty).
		SetWarrantyDetails(data.WarrantyDetails).
		SetProductBarcode(barcode)

	if templateParentID != uuid.Nil {
		entityBuilder.SetParentID(templateParentID)
	}

	if templateLocationOverride != uuid.Nil {
		entityBuilder.SetLocationID(templateLocationOverride)
	}

	entityBuilder.SetEntityTypeID(data.EntityTypeID)

	if len(data.TagIDs) > 0 {
		entityBuilder.AddTagIDs(data.TagIDs...)
	}

	_, err = entityBuilder.Save(entityCtx)
	if err != nil {
		recordSpanError(entitySpan, err)
		entitySpan.End()
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	entitySpan.End()

	if len(data.Fields) > 0 {
		fieldsCtx, fieldsSpan := entityTracer().Start(ctx, "repo.EntityRepository.CreateFromTemplate.fields",
			trace.WithAttributes(attribute.Int("fields.count", len(data.Fields))))
		for _, field := range data.Fields {
			fieldBuilder := tx.EntityField.Create().
				SetEntityID(newEntityID).
				SetType(entityfield.Type(field.Type)).
				SetName(field.Name)
			switch field.Type {
			case "number":
				fieldBuilder.SetNumberValue(field.NumberValue)
			case "boolean":
				fieldBuilder.SetBooleanValue(field.BooleanValue)
			case "time":
				if field.TimeValue != nil {
					fieldBuilder.SetTimeValue(field.TimeValue.Time)
				} else {
					fieldBuilder.SetTimeValue(time.Time{})
				}
			default:
				fieldBuilder.SetTextValue(field.TextValue)
			}
			_, err = fieldBuilder.Save(fieldsCtx)
			if err != nil {
				wrapped := fmt.Errorf("failed to create field %s: %w", field.Name, err)
				recordSpanError(fieldsSpan, wrapped)
				fieldsSpan.End()
				recordSpanError(span, wrapped)
				return EntityOut{}, wrapped
			}
		}
		fieldsSpan.End()
	}

	_, commitSpan := entityTracer().Start(ctx, "repo.EntityRepository.CreateFromTemplate.commit")
	if err = tx.Commit(); err != nil {
		recordSpanError(commitSpan, err)
		commitSpan.End()
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	commitSpan.End()
	committed = true

	r.publishMutationEvent(gid)
	out, err := r.GetOne(ctx, newEntityID)
	recordSpanError(span, err)
	return out, err
}

func (r *EntityRepository) Delete(ctx context.Context, id uuid.UUID) error {
	g, err := r.db.Entity.Query().Where(entity.ID(id)).QueryGroup().OnlyID(ctx)
	if err != nil {
		return err
	}
	return r.DeleteByGroup(ctx, g, id)
}

func (r *EntityRepository) DeleteByGroup(ctx context.Context, gid, id uuid.UUID) error {
	return r.DeleteWithGarageConfirmation(ctx, gid, id, false)
}

type EntityDeletionPreview struct {
	CableEvidenceInUse bool           `json:"cableEvidenceInUse,omitempty"`
	Cables             *CableDeletion `json:"cables,omitempty"`
	OwnershipRecords   int            `json:"ownershipRecords"`
	serviceInventoryCount
	scheduleInventoryCount
	issueInventoryCount
	garageOwnershipInventoryCount
	GarageDocumentOwners []GarageDocumentOwner `json:"garageDocumentOwners"`
	GarageCorrections    int                   `json:"garageCorrections"`
	VehicleProfiles      int                   `json:"vehicleProfiles"`
	UsageMeters          int                   `json:"usageMeters"`
	EnergyEvents         int                   `json:"energyEvents"`
	UsageReadings        int                   `json:"usageReadings"`
	MaintenanceEntries   int                   `json:"maintenanceEntries"`
	Attachments          int                   `json:"attachments"`
}

func (r *EntityRepository) DeletionPreview(ctx context.Context, gid, id uuid.UUID) (EntityDeletionPreview, error) {
	var result EntityDeletionPreview
	q := r.db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)))
	if _, err := q.Clone().OnlyID(ctx); err != nil {
		return result, err
	}
	var err error
	links, err := activeCableLinks(ctx, r.db, gid, id)
	if err != nil {
		return result, err
	}
	if len(links) > 0 {
		if err := cableAccess(ctx, r.db, gid, false); err != nil {
			return result, err
		}
	}
	result.Cables, err = cableDeletion(ctx, r.db, gid, id, links)
	if err != nil {
		return result, err
	}
	result.CableEvidenceInUse, err = externalCableEvidence(ctx, r.db, gid, id)
	if err != nil {
		return result, err
	}
	result.VehicleProfiles, err = q.Clone().QueryVehicleProfile().Count(ctx)
	if err != nil {
		return result, err
	}
	result.GarageCorrections, err = r.db.GarageCorrection.Query().Where(garagecorrection.EntityID(id),
		garagecorrection.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Count(ctx)
	if err != nil {
		return result, err
	}
	result.UsageMeters, err = usageMetersForItem(r.db, gid, id).Count(ctx)
	if err != nil {
		return result, err
	}
	result.UsageReadings, err = meterReadingCount(ctx, r.db, id)
	if err != nil {
		return result, err
	}
	result.EnergyEvents, err = energyForItem(r.db, gid, id).Where(garageenergyevent.Removed(false)).Count(ctx)
	if err != nil {
		return result, err
	}
	result.MaintenanceEntries, err = r.db.MaintenanceEntry.Query().Where(maintenanceentry.HasEntityWith(entity.ID(id))).Count(ctx)
	if err != nil {
		return result, err
	}
	result.Attachments, err = q.QueryAttachments().Count(ctx)
	if err != nil {
		return result, err
	}
	result.serviceInventoryCount, err = countServiceInventory(ctx, r.db, gid, id)
	if err != nil {
		return result, err
	}
	result.scheduleInventoryCount, err = countScheduleInventory(ctx, r.db, gid, id)
	if err != nil {
		return result, err
	}
	result.OwnershipRecords, err = countOwnershipHistory(ctx, r.db, gid, []uuid.UUID{id})
	if err != nil {
		return result, err
	}
	result.issueInventoryCount, err = countIssueInventory(ctx, r.db, gid, id)
	if err != nil {
		return result, err
	}
	result.garageOwnershipInventoryCount, err = countOwnershipInventory(ctx, r.db, gid, id)
	if err != nil {
		return result, err
	}
	result.GarageDocumentOwners, err = garageDocumentOwners(ctx, r.db, gid, id)
	return result, err
}

func (r *EntityRepository) DeleteWithGarageConfirmation(ctx context.Context, gid, id uuid.UUID, confirmed bool) error {
	return r.DeleteWithConfirmation(ctx, gid, id, confirmed, "")
}
func (r *EntityRepository) DeleteWithConfirmation(ctx context.Context, gid, id uuid.UUID, confirmed bool, cableConfirmation string) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := assertEntityInGroup(ctx, tx.Entity, gid, id); err != nil {
		return err
	}
	if err := guardCableRemoval(ctx, tx.Client(), gid, id); err != nil {
		return err
	}
	if err := guardPartsItemDeletion(ctx, tx, gid, []predicate.Entity{entity.ID(id), entity.HasGroupWith(group.ID(gid))}); err != nil {
		return err
	}
	if !confirmed {
		count, err := garageHistoryCount(ctx, tx.Client(), gid, id)
		if err != nil {
			return err
		}
		if count > 0 {
			return ErrGarageDelete
		}
	}

	if err := disconnectCables(ctx, tx.Client(), gid, id, &cableConfirmation); err != nil {
		return err
	}
	if err := removeOwnCableProfile(ctx, tx, gid, id); err != nil {
		return err
	}
	if _, err := deleteEntities(ctx, tx, gid, false, entity.ID(id)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.publishMutationEvent(gid)
	return nil
}

func deleteEntities(ctx context.Context, tx *ent.Tx, gid uuid.UUID, cleanCollectionParts bool, filters ...predicate.Entity) (int, error) {
	filters = append(filters, entity.HasGroupWith(group.ID(gid)))
	ids, err := tx.Entity.Query().Where(filters...).IDs(ctx)
	if err != nil {
		return 0, err
	}
	if err := releaseItemReceiptClaims(ctx, tx, gid, ids); err != nil {
		return 0, err
	}
	if err := (&EnrichRepository{db: tx.Client()}).scrubDeletedTx(ctx, tx, gid, ids); err != nil {
		return 0, err
	}

	if _, err := tx.GarageEnergyEvent.Delete().Where(garageenergyevent.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return 0, err
	}
	if err := removeItemIssues(ctx, tx, filters); err != nil {
		return 0, err
	}
	if err := removeGarageOwnership(ctx, tx, filters); err != nil {
		return 0, err
	}
	if cleanCollectionParts {
		if err := wipeCables(ctx, tx, gid); err != nil {
			return 0, err
		}
		// Adopted warranty terms restrict deletion of their source wheel.
		if err := removeCollectionParts(ctx, tx, gid); err != nil {
			return 0, err
		}
	}
	if err := removeItemSchedules(ctx, tx, filters); err != nil {
		return 0, err
	}
	if err := removeItemServiceHistory(ctx, tx, gid, filters); err != nil {
		return 0, err
	}
	files, err := tx.Entity.Query().Where(filters...).QueryAttachments().WithThumbnail().All(ctx)
	if err != nil {
		return 0, err
	}
	// The items go next, and their history with them, so their attachments
	// are not recorded as removed first.
	if err := deleteAttachmentRows(withItemsBeingDeleted(ctx), tx, gid, files); err != nil {
		return 0, err
	}
	return tx.Entity.Delete().Where(filters...).Exec(ctx)
}

func (r *EntityRepository) WipeInventory(ctx context.Context, gid uuid.UUID, wipeTags bool, wipeContainers bool, wipeMaintenance bool) (int, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ItemEditReceipt.Delete().Where(itemeditreceipt.GroupID(gid)).Exec(ctx); err != nil {
		return 0, err
	}
	if _, err := tx.GarageCommandReceipt.Delete().Where(garagecommandreceipt.GroupID(gid)).Exec(ctx); err != nil {
		return 0, err
	}

	if _, err := tx.AttachmentUploadReceipt.Delete().Where(attachmentuploadreceipt.GroupID(gid)).Exec(ctx); err != nil {
		return 0, err
	}

	deleted := 0
	if wipeMaintenance {
		deleted, err = tx.MaintenanceEntry.Query().Where(maintenanceentry.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Count(ctx)
		if err != nil {
			return 0, err
		}
	}

	// Garage relationships owned by the selected items must be removed
	// before deleting evidence and inventory here.
	var filters []predicate.Entity
	if !wipeContainers {
		filters = append(filters, entity.HasEntityTypeWith(entitytype.IsLocation(false)))
	}
	n, err := deleteEntities(ctx, tx, gid, true, filters...)
	if err != nil {
		return 0, err
	}
	deleted += n
	if wipeMaintenance {
		if _, err := tx.MaintenanceEntry.Delete().Where(maintenanceentry.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Exec(ctx); err != nil {
			return 0, err
		}
	}

	if wipeTags {
		n, err := tx.Tag.Delete().Where(tag.HasGroupWith(group.ID(gid))).Exec(ctx)
		if err != nil {
			return 0, err
		}
		deleted += n
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	r.publishMutationEvent(gid)
	return deleted, nil
}

// AsUpdate preserves current field values when constructing a partial change.
func (existing EntityOut) AsUpdate() (EntityUpdate, error) {
	var upd EntityUpdate
	raw, err := json.Marshal(existing)
	if err != nil {
		return upd, fmt.Errorf("encode current entity: %w", err)
	}
	// LocationID round-trips here as the explicit override only. The resolved
	// Location must not be copied in: that would pin an inherited location.
	if err := json.Unmarshal(raw, &upd); err != nil {
		return upd, fmt.Errorf("decode current entity: %w", err)
	}
	if existing.Parent != nil {
		upd.ParentID = existing.Parent.ID
	}
	if existing.EntityType != nil {
		upd.EntityTypeID = existing.EntityType.ID
	}
	upd.TagIDs = make([]uuid.UUID, 0, len(existing.Tags))
	for _, t := range existing.Tags {
		upd.TagIDs = append(upd.TagIDs, t.ID)
	}
	return upd, nil
}

func (r *EntityRepository) UpdateByGroup(ctx context.Context, gid uuid.UUID, data EntityUpdate) (EntityOut, error) {
	return r.updateByGroup(ctx, gid, data, nil, false)
}

// UpdateByGroupVersioned commits a read-modify-write only if the exact version
// read by the caller is still current. The precondition and mutation share a
// transaction, so validation failures never consume the version.
func (r *EntityRepository) UpdateByGroupVersioned(ctx context.Context, gid uuid.UUID, data EntityUpdate, expected time.Time) (EntityOut, error) {
	return r.updateByGroup(ctx, gid, data, &expected, false)
}

// PreviewUpdateByGroupVersioned validates the same transaction as a committed
// update, rolling back all changes and publishing no mutation event.
func (r *EntityRepository) PreviewUpdateByGroupVersioned(ctx context.Context, gid uuid.UUID, data EntityUpdate, expected time.Time) error {
	_, err := r.updateByGroup(ctx, gid, data, &expected, true)
	return err
}

func (r *EntityRepository) updateByGroup(ctx context.Context, gid uuid.UUID, data EntityUpdate, expected *time.Time, preview bool) (EntityOut, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return EntityOut{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if expected != nil {
		if err := r.lockEntityVersion(ctx, tx, gid, data.ID, *expected); err != nil {
			return EntityOut{}, err
		}
	}
	createdFieldIDs := make(map[string]uuid.UUID)
	if err := updateEntityByGroup(ctx, tx, gid, data, createdFieldIDs); err != nil {
		return EntityOut{}, err
	}
	if expected != nil {
		if err := advanceEntityVersion(ctx, tx, gid, data.ID, *expected); err != nil {
			return EntityOut{}, err
		}
	}
	if preview {
		return EntityOut{}, tx.Rollback()
	}
	if err := tx.Commit(); err != nil {
		return EntityOut{}, err
	}
	r.publishMutationEvent(gid)
	out, err := r.GetOneByGroup(ctx, gid, data.ID)
	if err == nil {
		out.CreatedFieldIDs = createdFieldIDs
	}
	return out, err
}

// ErrInvalidEntityUpdateReference identifies a missing or out-of-group field
// reference during an update. It is paired with the underlying not-found error.
var ErrInvalidEntityUpdateReference = errors.New("item update contains an invalid collection reference")

func entityUpdateReferenceError(err error) error {
	if ent.IsNotFound(err) {
		return errors.Join(ErrInvalidEntityUpdateReference, err)
	}
	return err
}

func updateEntityByGroup(ctx context.Context, tx *ent.Tx, gid uuid.UUID, data EntityUpdate, createdFieldIDs map[string]uuid.UUID) error { //nolint:gocyclo // updates all entity fields, edges, and custom fields
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.UpdateByGroup",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", data.ID.String()),
			attribute.String("entity.name", data.Name),
			attribute.Float64("entity.quantity", data.Quantity),
			attribute.Bool("entity.archived", data.Archived),
			attribute.Bool("entity.parent_id.set", data.ParentID != uuid.Nil),
			attribute.Bool("entity.entity_type_id.set", data.EntityTypeID != uuid.Nil),
			attribute.Bool("entity.sync_child_locations", data.SyncChildEntityLocations),
			attribute.Int("entity.tags.count", len(data.TagIDs)),
			attribute.Int("entity.fields.count", len(data.Fields)),
		))
	defer span.End()

	if err := validateQuantity("update entity", data.Quantity); err != nil {
		recordSpanError(span, err)
		return err
	}
	db := tx.Client()

	// The entity being updated must itself live in the caller's group. The
	// group predicate on the update below makes a cross-tenant ID a silent
	// no-op rather than an error, so without this guard execution falls
	// through to the field sync — which can only scope by entity ID — and
	// mutates a foreign group's fields before the scoped read at the end
	// turns the request into a 404. Fail closed up front instead, so any
	// edge added to this function later inherits the check.
	if data.ID == uuid.Nil {
		err := &ent.NotFoundError{}
		recordSpanError(span, err)
		return err
	}
	priorPrices, err := db.Entity.Query().Where(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid))).
		Select(entity.FieldAssetID, entity.FieldPurchasePrice, entity.FieldSoldPrice, entity.FieldSoldDate, entity.FieldGarageDispositionKind,
			entity.FieldGarageDispositionPrecision, entity.FieldGarageDispositionDate).Only(ctx)
	if err != nil {
		recordSpanError(span, err)
		return err
	}

	// See EntityRepository.Create for the rationale on these cross-group
	// reference checks. Applied before the update so a rejected request never
	// mutates the row.
	if err := assertEntityInGroup(ctx, db.Entity, gid, data.ParentID); err != nil {
		recordSpanError(span, err)
		return entityUpdateReferenceError(err)
	}
	if err := assertEntityTypeInGroup(ctx, db.EntityType, gid, data.EntityTypeID); err != nil {
		recordSpanError(span, err)
		return entityUpdateReferenceError(err)
	}
	if err := assertTagsInGroup(ctx, db.Tag, gid, data.TagIDs); err != nil {
		recordSpanError(span, err)
		return entityUpdateReferenceError(err)
	}

	if err := validateGarageShape(ctx, db, gid, data.ID, &data.Quantity, data.EntityTypeID); err != nil {
		return err
	}
	if data.AssetID.Nil() {
		data.AssetID = 0
	}
	var barcode *string
	if data.ProductBarcode != nil {
		code, err := NormalizeProductBarcode(*data.ProductBarcode)
		if err != nil {
			recordSpanError(span, err)
			return err
		}
		barcode = &code
	}
	if priorPrices.AssetID != int64(data.AssetID) {
		if err := checkCableAsset(ctx, db, gid, data.ID, int64(data.AssetID), false); err != nil {
			return err
		}
	}
	soldDate := data.SoldDate.Time()
	if data.Archived || !soldDate.IsZero() {
		if err := disconnectCables(ctx, db, gid, data.ID, nil); err != nil {
			return err
		}
	}
	explicitDisposition := priorPrices.GarageDispositionKind != ""
	resumeSaleDate := &soldDate
	if explicitDisposition {
		if data.SoldDate.String() != types.DateFromDBTime(priorPrices.SoldDate).String() || data.SoldPrice != priorPrices.SoldPrice {
			return ErrDispositionConflict
		}
		if lastDay := dispositionLastDay(priorPrices); lastDay != "" && data.PurchaseDate.String() > lastDay {
			return ErrDispositionConflict
		}
		resumeSaleDate = nil
	}
	if err := checkPartsSale(ctx, db, gid, data.ID, soldDate, data.GarageSaleIncludes, data.GarageSaleKeeps); err != nil {
		return err
	}
	if err := prepareGarageResume(ctx, tx, gid, data.ID, &data.Archived, resumeSaleDate, data.ConfirmGarageResume); err != nil {
		recordSpanError(span, err)
		return err
	}

	// parentID may come back rewritten; see repo_entity_location.go.
	parentID, locationOverride, err := resolveMove(ctx, db.Entity, gid, data.ID, data.ParentID, data.LocationID)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	if err := validateLocationPlacement(ctx, db, gid, data.ID, data.EntityTypeID, parentID, locationOverride); err != nil {
		return err
	}
	span.SetAttributes(attribute.Bool("entity.location_override.set", locationOverride != uuid.Nil))

	q := db.Entity.Update().Where(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid))).
		SetName(data.Name).
		SetDescription(data.Description).
		SetSerialNumber(data.SerialNumber).
		SetModelNumber(data.ModelNumber).
		SetManufacturer(data.Manufacturer).
		SetArchived(data.Archived).
		SetPurchaseFrom(data.PurchaseFrom).
		SetPurchasePrice(data.PurchasePrice).
		SetEstimatedMarketValueJustification(data.EstimatedMarketValueJustification).
		SetSoldTo(data.SoldTo).
		SetSoldPrice(data.SoldPrice).
		SetSoldNotes(data.SoldNotes).
		SetNotes(data.Notes).
		SetLifetimeWarranty(data.LifetimeWarranty).
		SetNotifyWarrantyExpiration(data.NotifyWarrantyExpiration).
		SetInsured(data.Insured).
		SetWarrantyDetails(data.WarrantyDetails).
		SetQuantity(data.Quantity).
		SetAssetID(int64(data.AssetID)).
		SetSyncChildEntityLocations(data.SyncChildEntityLocations)
	if barcode != nil {
		q.SetProductBarcode(*barcode)
	}

	// Most inventory inputs cannot distinguish an empty price from zero. Unless
	// the caller says which, keep a confirmation while its price is unchanged.
	if data.SetPurchasePriceKnown != nil {
		q.SetGaragePurchasePriceKnown(*data.SetPurchasePriceKnown)
	} else if data.PurchasePrice != priorPrices.PurchasePrice {
		q.SetGaragePurchasePriceKnown(false)
	}
	if !explicitDisposition {
		if data.SetSoldPriceKnown != nil {
			q.SetGarageSalePriceKnown(*data.SetSoldPriceKnown)
		} else if data.SoldPrice != priorPrices.SoldPrice {
			q.SetGarageSalePriceKnown(false)
		}
	}

	// Date fields are nullable. Writing types.Date{}.Time() would persist
	// the 0001-01-01 sentinel that ZeroOutTimeFields then has to chase —
	// clear the column instead so absent dates round-trip as NULL/"".
	if t := data.PurchaseDate.Time(); t.IsZero() {
		q.ClearPurchaseDate()
	} else {
		q.SetPurchaseDate(t)
	}
	if data.EstimatedMarketValue == nil {
		q.ClearEstimatedMarketValue()
	} else {
		q.SetEstimatedMarketValue(*data.EstimatedMarketValue)
	}
	if t := data.EstimatedMarketValueDate.Time(); t.IsZero() {
		q.ClearEstimatedMarketValueDate()
	} else {
		q.SetEstimatedMarketValueDate(t)
	}
	if t := data.SoldDate.Time(); t.IsZero() {
		q.ClearSoldDate()
	} else {
		q.SetSoldDate(t)
	}
	if t := data.WarrantyExpires.Time(); t.IsZero() {
		q.ClearWarrantyExpires()
	} else {
		q.SetWarrantyExpires(t)
	}

	if data.EntityTypeID != uuid.Nil {
		q.SetEntityTypeID(data.EntityTypeID)
	}

	tagsCtx, tagsSpan := entityTracer().Start(ctx, "repo.EntityRepository.UpdateByGroup.tags")
	currentTags, err := db.Entity.Query().
		Where(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid))).
		QueryTag().All(tagsCtx)
	if err != nil {
		recordSpanError(tagsSpan, err)
		tagsSpan.End()
		recordSpanError(span, err)
		return err
	}

	set := newIDSet(currentTags)

	added := 0
	for _, l := range data.TagIDs {
		if set.Contains(l) {
			set.Remove(l)
			continue
		}
		q.AddTagIDs(l)
		added++
	}

	removed := set.Len()
	if removed > 0 {
		q.RemoveTagIDs(set.Slice()...)
	}
	tagsSpan.SetAttributes(
		attribute.Int("tags.added.count", added),
		attribute.Int("tags.removed.count", removed),
	)
	tagsSpan.End()

	if parentID != uuid.Nil {
		q.SetParentID(parentID)
	} else {
		q.ClearParent()
	}

	if locationOverride != uuid.Nil {
		q.SetLocationID(locationOverride)
	} else {
		q.ClearLocation()
	}

	_, execSpan := entityTracer().Start(ctx, "repo.EntityRepository.UpdateByGroup.exec")
	err = q.Exec(ctx)
	if err != nil {
		recordSpanError(execSpan, err)
		execSpan.End()
		recordSpanError(span, err)
		return err
	}
	execSpan.End()

	// Sync means "children have no location of their own", so drop theirs.
	// Only the location column: touching parent here is what flattened the
	// hierarchy on every save before #1591.
	if data.SyncChildEntityLocations {
		syncCtx, syncSpan := entityTracer().Start(ctx, "repo.EntityRepository.UpdateByGroup.syncChildLocations")
		cleared, err := clearChildLocationOverrides(syncCtx, db.Entity, gid, data.ID)
		if err != nil {
			recordSpanError(syncSpan, err)
			syncSpan.End()
			recordSpanError(span, err)
			return err
		}
		syncSpan.SetAttributes(attribute.Int("children.location_overrides.cleared", cleared))
		syncSpan.End()
	} else if _, err := reconcileChildLocationOverrides(ctx, db.Entity, db.EntityType, gid, data.ID, data.EntityTypeID); err != nil {
		recordSpanError(span, err)
		return err
	}

	fieldsCtx, fieldsSpan := entityTracer().Start(ctx, "repo.EntityRepository.UpdateByGroup.fields",
		trace.WithAttributes(attribute.Int("fields.input.count", len(data.Fields))))
	fields, err := db.EntityField.Query().
		Where(entityfield.HasEntityWith(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid)))).
		All(fieldsCtx)
	if err != nil {
		recordSpanError(fieldsSpan, err)
		fieldsSpan.End()
		recordSpanError(span, err)
		return err
	}

	fieldIds := newIDSet(fields)
	fieldsSpan.SetAttributes(attribute.Int("fields.existing.count", len(fields)))

	createdFields := 0
	updatedFields := 0
	matched := matchFieldsByName(fields, data.Fields)
	existing := make(map[uuid.UUID]*ent.EntityField, len(fields))
	for _, row := range fields {
		existing[row.ID] = row
	}
	// Update Existing Fields
	for i, f := range data.Fields {
		if id, ok := matched[i]; ok {
			// The caller sent no ID, but this is the row it means. Its
			// client reference resolves to that row.
			f.ID = id
			if createdFieldIDs != nil && f.ClientRef != nil {
				createdFieldIDs[f.ClientRef.String()] = id
			}
		}
		if f.ID == uuid.Nil {
			create := db.EntityField.Create().
				SetEntityID(data.ID).
				SetType(entityfield.Type(f.Type)).
				SetName(f.Name).
				SetTextValue(f.TextValue).
				SetNumberValue(f.NumberValue).
				SetBooleanValue(f.BooleanValue)
			if f.TimeValue != nil {
				create.SetTimeValue(f.TimeValue.Time)
			} else if entityfield.Type(f.Type) == entityfield.TypeTime {
				create.SetTimeValue(time.Time{})
			}
			saved, err := create.Save(fieldsCtx)
			if err != nil {
				recordSpanError(fieldsSpan, err)
				fieldsSpan.End()
				recordSpanError(span, err)
				return err
			}
			if createdFieldIDs != nil && f.ClientRef != nil {
				createdFieldIDs[f.ClientRef.String()] = saved.ID
			}
			createdFields++
			continue
		}

		if row := existing[f.ID]; row != nil && fieldUnchanged(row, f) {
			fieldIds.Remove(f.ID)
			continue
		}

		opt := db.EntityField.Update().
			Where(
				entityfield.ID(f.ID),
				entityfield.HasEntityWith(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid))),
			).
			SetType(entityfield.Type(f.Type)).
			SetName(f.Name).
			SetTextValue(f.TextValue).
			SetNumberValue(f.NumberValue).
			SetBooleanValue(f.BooleanValue)
		if f.TimeValue != nil {
			opt.SetTimeValue(f.TimeValue.Time)
		} else if entityfield.Type(f.Type) == entityfield.TypeTime {
			opt.SetTimeValue(time.Time{})
		}

		_, err = opt.Save(fieldsCtx)
		if err != nil {
			recordSpanError(fieldsSpan, err)
			fieldsSpan.End()
			recordSpanError(span, err)
			return err
		}
		updatedFields++

		fieldIds.Remove(f.ID)
	}

	deletedFields := 0
	if fieldIds.Len() > 0 {
		deletedFields, err = db.EntityField.Delete().
			Where(
				entityfield.IDIn(fieldIds.Slice()...),
				entityfield.HasEntityWith(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid))),
			).Exec(fieldsCtx)
		if err != nil {
			recordSpanError(fieldsSpan, err)
			fieldsSpan.End()
			recordSpanError(span, err)
			return err
		}
	}
	fieldsSpan.SetAttributes(
		attribute.Int("fields.created.count", createdFields),
		attribute.Int("fields.updated.count", updatedFields),
		attribute.Int("fields.deleted.count", deletedFields),
	)
	fieldsSpan.End()
	return nil
}

// matchFieldsByName pairs incoming custom fields that carry no ID with the
// rows they mean, by index into incoming. Fields sent with an ID claim their
// rows first, and a field with a client reference is always new. Of the rest, a field is paired only when it is the one incoming
// field, and the row the one unclaimed row, with that name and type: several
// fields may share a name, and guessing between them would move a value to
// the wrong one.
func matchFieldsByName(existing []*ent.EntityField, incoming []EntityFieldData) map[int]uuid.UUID {
	type key struct{ name, kind string }
	claimed := make(map[uuid.UUID]bool, len(incoming))
	for _, f := range incoming {
		if f.ID != uuid.Nil {
			claimed[f.ID] = true
		}
	}
	rows := map[key][]uuid.UUID{}
	for _, row := range existing {
		if !claimed[row.ID] {
			k := key{row.Name, string(row.Type)}
			rows[k] = append(rows[k], row.ID)
		}
	}
	wanted := map[key][]int{}
	for i, f := range incoming {
		// A client reference marks a field the editor just added. It is a
		// new field even when one with its name was removed in the same save.
		if f.ID == uuid.Nil && f.ClientRef == nil {
			k := key{f.Name, f.Type}
			wanted[k] = append(wanted[k], i)
		}
	}
	out := map[int]uuid.UUID{}
	for k, indexes := range wanted {
		if len(indexes) == 1 && len(rows[k]) == 1 {
			out[indexes[0]] = rows[k][0]
		}
	}
	return out
}

// fieldUnchanged reports whether saving f over row would change nothing.
func fieldUnchanged(row *ent.EntityField, f EntityFieldData) bool {
	if string(row.Type) != f.Type || row.Name != f.Name || row.TextValue != f.TextValue ||
		row.NumberValue != f.NumberValue || row.BooleanValue != f.BooleanValue {
		return false
	}
	switch {
	case f.TimeValue != nil:
		return row.TimeValue.Equal(f.TimeValue.Time)
	case entityfield.Type(f.Type) == entityfield.TypeTime:
		return row.TimeValue.IsZero()
	default:
		return true
	}
}

// ErrOptimisticConflict is returned when an atomic updated_at precondition fails.
var ErrOptimisticConflict = errors.New("the item changed after it was loaded; reload it before saving")

// lockEntityVersion checks the exact database version within a write transaction.
// SQLite's storage lock already reserves the writer, so comparing decoded
// instants avoids false conflicts caused by legacy timezone offsets in SQL text.
// PostgreSQL additionally acquires a row lock with an exact timestamp predicate.
func (r *EntityRepository) lockEntityVersion(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, expected time.Time) error {
	current, err := tx.Entity.Query().
		Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
		Select(entity.FieldUpdatedAt).Only(ctx)
	if err != nil {
		return err
	}
	if !current.UpdatedAt.Equal(expected) {
		return ErrOptimisticConflict
	}
	if r.db.Dialect() == "postgres" {
		affected, err := tx.Entity.Update().
			Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)), entity.UpdatedAtEQ(current.UpdatedAt)).
			SetUpdatedAt(current.UpdatedAt).Save(ctx)
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrOptimisticConflict
		}
	}
	return nil
}

// Versions are exposed to some MCP clients at millisecond precision. Make
// successful guarded writes distinguishable even when the clock has not ticked.
func advanceEntityVersion(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, expected time.Time) error {
	now := time.Now().UTC()
	next := expected.UTC().Truncate(time.Millisecond).Add(time.Millisecond)
	if now.Before(next) {
		now = next
	}
	return tx.Entity.Update().
		Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
		SetUpdatedAt(now).Exec(ctx)
}

// TouchUpdatedAt bumps an entity's updated_at timestamp within the given group
// so incremental sync consumers observe field and attachment mutations.
func (r *EntityRepository) TouchUpdatedAt(ctx context.Context, gid, id uuid.UUID) error {
	_, err := r.db.Entity.Update().
		Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	return err
}

func (r *EntityRepository) GetAllZeroImportRef(ctx context.Context, gid uuid.UUID) ([]uuid.UUID, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAllZeroImportRef",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	var ids []uuid.UUID

	err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.Or(
				entity.ImportRefEQ(""),
				entity.ImportRefIsNil(),
			),
		).
		Select(entity.FieldID).
		Scan(ctx, &ids)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}

	span.SetAttributes(attribute.Int("entities.count", len(ids)))
	return ids, nil
}

// patchSyncTags reconciles an entity's tag set against want: tags in want
// but not currently attached are added; currently attached tags absent from
// want are removed. want must be non-nil — callers omit the call entirely
// when the patch doesn't touch tags.
func patchSyncTags(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, want []uuid.UUID) error {
	tagsCtx, tagsSpan := entityTracer().Start(ctx, "repo.EntityRepository.Patch.tags",
		trace.WithAttributes(attribute.Int("tags.input.count", len(want))))
	defer tagsSpan.End()

	currentTags, err := tx.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).QueryTag().All(tagsCtx)
	if err != nil {
		recordSpanError(tagsSpan, err)
		return err
	}
	set := newIDSet(currentTags)

	addTags := []uuid.UUID{}
	for _, l := range want {
		if set.Contains(l) {
			set.Remove(l)
		} else {
			addTags = append(addTags, l)
		}
	}

	if len(addTags) > 0 {
		if err := tx.Entity.Update().
			Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
			AddTagIDs(addTags...).
			Exec(tagsCtx); err != nil {
			recordSpanError(tagsSpan, err)
			return err
		}
	}
	if set.Len() > 0 {
		if err := tx.Entity.Update().
			Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
			RemoveTagIDs(set.Slice()...).
			Exec(tagsCtx); err != nil {
			recordSpanError(tagsSpan, err)
			return err
		}
	}
	tagsSpan.SetAttributes(
		attribute.Int("tags.added.count", len(addTags)),
		attribute.Int("tags.removed.count", set.Len()),
	)
	return nil
}

func validateEntityPatch(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, data EntityPatch) error {
	db := tx.Client()
	if id == uuid.Nil {
		return &ent.NotFoundError{}
	}
	if err := assertEntityInGroup(ctx, db.Entity, gid, id); err != nil {
		return err
	}
	if err := assertEntityInGroup(ctx, db.Entity, gid, data.ParentID); err != nil {
		return err
	}
	if err := assertEntityTypeInGroup(ctx, db.EntityType, gid, data.EntityTypeID); err != nil {
		return err
	}
	// Nil leaves tags alone, while an empty slice explicitly clears them.
	if data.TagIDs != nil {
		if err := assertTagsInGroup(ctx, db.Tag, gid, data.TagIDs); err != nil {
			return err
		}
	}
	if err := validateGarageShape(ctx, db, gid, id, data.Quantity, data.EntityTypeID); err != nil {
		return err
	}
	return nil
}

func (r *EntityRepository) Patch(ctx context.Context, gid, id uuid.UUID, data EntityPatch) error {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Patch",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
			attribute.Bool("patch.import_ref.set", data.ImportRef != nil),
			attribute.Bool("patch.quantity.set", data.Quantity != nil),
			attribute.Bool("patch.parent_id.set", data.ParentID != uuid.Nil),
			attribute.Bool("patch.entity_type_id.set", data.EntityTypeID != uuid.Nil),
			attribute.Bool("patch.tag_ids.set", data.TagIDs != nil),
			attribute.Bool("patch.archived.set", data.Archived != nil),
		))
	defer span.End()

	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	committed := false
	defer func() {
		if !committed {
			if err := tx.Rollback(); err != nil {
				log.Warn().Err(err).Msg("failed to rollback transaction during entity patch")
			}
		}
	}()

	if err := patchEntityInTx(ctx, tx, gid, id, data); err != nil {
		return err
	}

	_, commitSpan := entityTracer().Start(ctx, "repo.EntityRepository.Patch.commit")
	if err := tx.Commit(); err != nil {
		recordSpanError(commitSpan, err)
		commitSpan.End()
		recordSpanError(span, err)
		return err
	}
	commitSpan.End()
	committed = true

	r.publishMutationEvent(gid)
	return nil
}

// patchEntityInTx applies the same validated patch for ordinary writes and
// atomic inventory CSV imports. Its caller owns commit and mutation events.
func patchEntityInTx(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, data EntityPatch) error {
	span := trace.SpanFromContext(ctx)
	if err := validateEntityPatch(ctx, tx, gid, id, data); err != nil {
		recordSpanError(span, err)
		return err
	}
	placement, err := resolvePatchPlacement(ctx, tx.Client(), gid, id, data)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	if err := prepareGarageResume(ctx, tx, gid, id, data.Archived, nil, data.ConfirmGarageResume); err != nil {
		recordSpanError(span, err)
		return err
	}

	q := tx.Entity.Update().
		Where(
			entity.ID(id),
			entity.HasGroupWith(group.ID(gid)),
		)

	if data.ImportRef != nil {
		q.SetImportRef(*data.ImportRef)
	}

	if data.ProductBarcode != nil {
		code, err := NormalizeProductBarcode(*data.ProductBarcode)
		if err != nil {
			recordSpanError(span, err)
			return err
		}
		q.SetProductBarcode(code)
	}

	if data.Quantity != nil {
		if err := validateQuantity("patch entity", *data.Quantity); err != nil {
			recordSpanError(span, err)
			return err
		}

		q.SetQuantity(*data.Quantity)
	}

	if data.LocationID != uuid.Nil || data.ParentID != uuid.Nil {
		if placement.parent != uuid.Nil {
			q.SetParentID(placement.parent)
		}
		if placement.override != uuid.Nil {
			q.SetLocationID(placement.override)
		} else {
			q.ClearLocation()
		}
	}

	if data.EntityTypeID != uuid.Nil {
		q.SetEntityTypeID(data.EntityTypeID)
	}

	if data.Archived != nil {
		if *data.Archived {
			if err := disconnectCables(ctx, tx.Client(), gid, id, nil); err != nil {
				return err
			}
		}
		q.SetArchived(*data.Archived)
	}

	_, execSpan := entityTracer().Start(ctx, "repo.EntityRepository.Patch.exec")
	err = q.Exec(ctx)
	if err != nil {
		recordSpanError(execSpan, err)
		execSpan.End()
		recordSpanError(span, err)
		return err
	}
	execSpan.End()

	if data.TagIDs != nil {
		if err := patchSyncTags(ctx, tx, gid, id, data.TagIDs); err != nil {
			recordSpanError(span, err)
			return err
		}
	}

	if _, err := reconcileChildLocationOverrides(ctx, tx.Entity, tx.EntityType, gid, id, data.EntityTypeID); err != nil {
		recordSpanError(span, err)
		return err
	}

	// A parent change deliberately leaves children alone: they stay attached
	// to this entity and follow it through the ancestor chain (#1591).

	return nil
}

func (r *EntityRepository) GetAllCustomFieldValues(ctx context.Context, gid uuid.UUID, name string) ([]string, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAllCustomFieldValues",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("field.name", name),
		))
	defer span.End()

	fields, err := r.db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid))).
		QueryFields().
		Where(entityfield.Name(name)).
		Select(entityfield.FieldType, entityfield.FieldTextValue, entityfield.FieldNumberValue, entityfield.FieldBooleanValue, entityfield.FieldTimeValue).
		All(ctx)
	if err != nil {
		wrapped := fmt.Errorf("failed to get field values: %w", err)
		recordSpanError(span, wrapped)
		return nil, wrapped
	}
	valueStrings := lo.Uniq(lo.Map(mapEntityFields(fields), func(f EntityFieldData, _ int) string {
		return f.PrintableValue()
	}))
	sort.Strings(valueStrings)

	span.SetAttributes(attribute.Int("values.count", len(valueStrings)))
	return valueStrings, nil
}

func (r *EntityRepository) GetAllCustomFieldNames(ctx context.Context, gid uuid.UUID) ([]string, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAllCustomFieldNames",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	type st struct {
		Name string `json:"name"`
	}

	var fields []st

	err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
		).
		QueryFields().
		Unique(true).
		Order(ent.Asc(entityfield.FieldName)).
		Select(entityfield.FieldName).
		Scan(ctx, &fields)
	if err != nil {
		wrapped := fmt.Errorf("failed to get custom fields: %w", err)
		recordSpanError(span, wrapped)
		return nil, wrapped
	}

	fieldNames := lo.Map(fields, func(f st, _ int) string {
		return f.Name
	})

	span.SetAttributes(attribute.Int("names.count", len(fieldNames)))
	return fieldNames, nil
}

// ZeroOutTimeFields sets all date fields to the beginning of the day.
func (r *EntityRepository) ZeroOutTimeFields(ctx context.Context, gid uuid.UUID) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.ZeroOutTimeFields",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := tx.Entity.Query().Where(
		entity.HasGroupWith(group.ID(gid)),
		entity.Or(
			entity.PurchaseDateNotNil(),
			entity.SoldDateNotNil(),
			entity.WarrantyExpiresNotNil(),
		),
	)

	loadCtx, loadSpan := entityTracer().Start(ctx, "repo.EntityRepository.ZeroOutTimeFields.load")
	var entities []struct {
		ID              uuid.UUID  `json:"id"`
		PurchaseDate    *time.Time `json:"purchase_date"`
		SoldDate        *time.Time `json:"sold_date"`
		WarrantyExpires *time.Time `json:"warranty_expires"`
	}
	err = q.Select(entity.FieldID, entity.FieldPurchaseDate, entity.FieldSoldDate, entity.FieldWarrantyExpires).Scan(loadCtx, &entities)
	if err != nil {
		wrapped := fmt.Errorf("ZeroOutTimeFields() -> failed to get entities: %w", err)
		recordSpanError(loadSpan, wrapped)
		loadSpan.End()
		recordSpanError(span, wrapped)
		return -1, wrapped
	}
	loadSpan.SetAttributes(attribute.Int("entities.count", len(entities)))
	loadSpan.End()

	// Only update real date columns that contain a noncanonical value.
	// A nullable scan distinguishes the zero-year sentinel from SQL NULL.
	normalize := func(stored *time.Time, clear func(), set func(time.Time)) bool {
		if stored == nil {
			return false
		}
		if stored.UTC().Year() < 100 {
			clear()
			return true
		}
		normalized := types.DateFromDBTime(*stored).Time()
		if stored.Equal(normalized) {
			return false
		}
		set(normalized)
		return true
	}

	_, updateSpan := entityTracer().Start(ctx, "repo.EntityRepository.ZeroOutTimeFields.update",
		trace.WithAttributes(attribute.Int("entities.count", len(entities))))
	defer func() {
		updateSpan.End()
	}()

	updated := 0

	for _, e := range entities {
		updateQ := tx.Entity.Update().Where(entity.ID(e.ID))

		purchaseChanged := normalize(e.PurchaseDate, func() { updateQ.ClearPurchaseDate() }, func(t time.Time) { updateQ.SetPurchaseDate(t) })
		soldChanged := normalize(e.SoldDate, func() { updateQ.ClearSoldDate() }, func(t time.Time) { updateQ.SetSoldDate(t) })
		warrantyChanged := normalize(e.WarrantyExpires, func() { updateQ.ClearWarrantyExpires() }, func(t time.Time) { updateQ.SetWarrantyExpires(t) })
		if !purchaseChanged && !soldChanged && !warrantyChanged {
			continue
		}

		_, err = updateQ.Save(ctx)
		if err != nil {
			wrapped := fmt.Errorf("ZeroOutTimeFields() -> failed to update entity: %w", err)
			recordSpanError(updateSpan, wrapped)
			recordSpanError(span, wrapped)
			return 0, wrapped
		}

		updated++
	}
	if updated > 0 {
		if err := markLinkedWarrantyRemindersDirty(ctx, tx, gid, uuid.Nil); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}

	updateSpan.SetAttributes(attribute.Int("entities.updated.count", updated))
	span.SetAttributes(attribute.Int("entities.updated.count", updated))
	if updated > 0 {
		r.publishMutationEvent(gid)
	}
	return updated, nil
}

func (r *EntityRepository) SetPrimaryPhotos(ctx context.Context, gid uuid.UUID) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.SetPrimaryPhotos",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	entityIDs, err := tx.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.HasAttachmentsWith(attachment.TypeEQ(attachment.TypePhoto)),
		).IDs(ctx)
	if err != nil {
		return 0, err
	}
	updated := 0
	for _, id := range entityIDs {
		changed, err := ensurePrimaryPhoto(ctx, tx, id, uuid.Nil, uuid.Nil, uuid.Nil)
		if err != nil {
			return 0, err
		}
		if changed {
			updated++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	span.SetAttributes(attribute.Int("entities.updated.count", updated))
	if updated > 0 {
		r.publishMutationEvent(gid)
	}
	return updated, nil
}

// Duplicate creates a copy of an entity with configurable options for what data to copy.
func (r *EntityRepository) Duplicate(ctx context.Context, gid, id uuid.UUID, options DuplicateOptions) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.source_id", id.String()),
			attribute.Bool("options.copy_maintenance", options.CopyMaintenance),
			attribute.Bool("options.copy_attachments", options.CopyAttachments),
			attribute.Bool("options.copy_custom_fields", options.CopyCustomFields),
			attribute.String("options.copy_prefix", options.CopyPrefix),
		))
	defer span.End()

	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	committed := false
	defer func() {
		if !committed {
			if err := tx.Rollback(); err != nil {
				log.Warn().Err(err).Msg("failed to rollback transaction during entity duplication")
			}
		}
	}()

	out, err := r.duplicateInTx(ctx, tx, gid, id, options, false)
	if err != nil {
		return EntityOut{}, err
	}
	if err := tx.Commit(); err != nil {
		return EntityOut{}, err
	}
	committed = true
	r.publishMutationEvent(gid)
	return r.GetOneByGroup(ctx, gid, out.ID)
}

// SplitByGroup makes the duplicate, its allocation, and the source update
// visible atomically. The caller provides the source snapshot version and a
// configure callback to apply the split allocation to the duplicate.
func (r *EntityRepository) SplitByGroup(ctx context.Context, gid uuid.UUID, source EntityUpdate, expected time.Time, options DuplicateOptions, configure func(EntityOut, *EntityUpdate) error) (EntityOut, EntityOut, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.lockEntityVersion(ctx, tx, gid, source.ID, expected); err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	if err := rejectCableProfiles(ctx, tx.Client(), gid, entity.ID(source.ID)); err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	history, err := garageHistoryCount(ctx, tx.Client(), gid, source.ID)
	if err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	if history > 0 {
		return EntityOut{}, EntityOut{}, ErrGarageIdentity
	}
	// A split allocates values from the same historical purchase, so
	// both halves must retain any already-transferred financial provenance.
	created, err := r.duplicateInTx(ctx, tx, gid, source.ID, options, true)
	if err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	newUpdate, err := created.AsUpdate()
	if err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	if err := configure(created, &newUpdate); err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	if err := updateEntityByGroup(ctx, tx, gid, newUpdate, nil); err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	if err := updateEntityByGroup(ctx, tx, gid, source, nil); err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	if err := advanceEntityVersion(ctx, tx, gid, source.ID, expected); err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	updatedSource, err := r.getOneTx(ctx, tx, entity.ID(source.ID), entity.HasGroupWith(group.ID(gid)))
	if err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	updatedSplit, err := r.getOneTx(ctx, tx, entity.ID(created.ID), entity.HasGroupWith(group.ID(gid)))
	if err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	if err := tx.Commit(); err != nil {
		return EntityOut{}, EntityOut{}, err
	}
	r.publishMutationEvent(gid)
	return updatedSource, updatedSplit, nil
}

func (r *EntityRepository) duplicateInTx(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, options DuplicateOptions, preserveValueProvenance bool) (EntityOut, error) { //nolint:gocyclo // copies entity, fields, attachments, and maintenance
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.duplicateInTx")
	defer span.End()

	// Get the original entity with all its data
	originalEntity, err := r.getOneTx(ctx, tx, entity.ID(id), entity.HasGroupWith(group.ID(gid)))
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	history, err := garageHistoryCount(ctx, tx.Client(), gid, id)
	if err != nil {
		return EntityOut{}, err
	}
	if history > 0 {
		originalEntity.SerialNumber = ""
		originalEntity.Archived = false
		originalEntity.SoldTo = ""
		originalEntity.SoldPrice = 0
		originalEntity.SoldNotes = ""
		originalEntity.SoldDate = types.Date{}
		options.CopyMaintenance = false
		options.CopyAttachments = false
		options.CopyCustomFields = false
	}

	var nextAssetID AssetID
	if !options.DisableAutoAssetID {
		highest, err := r.GetHighestAssetIDTx(ctx, tx, gid)
		if err != nil {
			recordSpanError(span, err)
			return EntityOut{}, err
		}
		nextAssetID = highest + 1
	}

	if options.CopyPrefix == "" {
		options.CopyPrefix = "Copy of "
	}

	newEntityID := uuid.New()
	span.SetAttributes(
		attribute.String("entity.new_id", newEntityID.String()),
		attribute.Int64("entity.new_asset_id", int64(nextAssetID)),
	)

	entityCtx, entitySpan := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate.entity")
	entityBuilder := tx.Entity.Create().
		SetID(newEntityID).
		SetName(options.CopyPrefix + originalEntity.Name).
		SetDescription(originalEntity.Description).
		SetQuantity(originalEntity.Quantity).
		SetGroupID(gid).
		SetAssetID(int64(nextAssetID)).
		SetSerialNumber(originalEntity.SerialNumber).
		SetModelNumber(originalEntity.ModelNumber).
		SetManufacturer(originalEntity.Manufacturer).
		SetLifetimeWarranty(originalEntity.LifetimeWarranty).
		SetWarrantyDetails(originalEntity.WarrantyDetails).
		SetNotifyWarrantyExpiration(originalEntity.NotifyWarrantyExpiration).
		SetPurchaseFrom(originalEntity.PurchaseFrom).
		SetPurchasePrice(originalEntity.PurchasePrice).
		SetMergeValuesTransferred(preserveValueProvenance && originalEntity.MergeValuesTransferred).
		SetEstimatedMarketValueJustification(originalEntity.EstimatedMarketValueJustification).
		SetSoldTo(originalEntity.SoldTo).
		SetSoldPrice(originalEntity.SoldPrice).
		SetSoldNotes(originalEntity.SoldNotes).
		SetNotes(originalEntity.Notes).
		SetInsured(originalEntity.Insured).
		SetArchived(originalEntity.Archived).
		SetAiDescription(originalEntity.AIDescription).
		SetSyncChildEntityLocations(originalEntity.SyncChildEntityLocations)
	// The barcode used to be a custom field, so it follows the same option.
	if options.CopyCustomFields {
		entityBuilder.SetProductBarcode(originalEntity.ProductBarcode)
	}

	// Skip Set on zero dates so the duplicate's nullable date columns end up
	// NULL rather than the 0001-01-01 sentinel.
	if t := originalEntity.PurchaseDate.Time(); !t.IsZero() {
		entityBuilder.SetPurchaseDate(t)
	}
	if originalEntity.EstimatedMarketValue != nil {
		entityBuilder.SetEstimatedMarketValue(*originalEntity.EstimatedMarketValue)
	}
	if t := originalEntity.EstimatedMarketValueDate.Time(); !t.IsZero() {
		entityBuilder.SetEstimatedMarketValueDate(t)
	}
	if t := originalEntity.SoldDate.Time(); !t.IsZero() {
		entityBuilder.SetSoldDate(t)
	}
	if t := originalEntity.WarrantyExpires.Time(); !t.IsZero() {
		entityBuilder.SetWarrantyExpires(t)
	}

	if originalEntity.Parent != nil {
		entityBuilder.SetParentID(originalEntity.Parent.ID)
	}

	// Read the raw edge, not originalEntity.Location — that one is resolved, so
	// copying it would pin a duplicate that should have kept inheriting.
	srcLocationID, err := tx.Entity.Query().Where(entity.ID(id)).QueryLocation().OnlyID(ctx)
	switch {
	case err == nil:
		entityBuilder.SetLocationID(srcLocationID)
	case !ent.IsNotFound(err):
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	if originalEntity.EntityType != nil {
		entityBuilder.SetEntityTypeID(originalEntity.EntityType.ID)
	}

	// Add tags
	if len(originalEntity.Tags) > 0 {
		tagIDs := lo.Map(originalEntity.Tags, func(tag TagSummary, _ int) uuid.UUID {
			return tag.ID
		})
		entityBuilder.AddTagIDs(tagIDs...)
	}

	_, err = entityBuilder.Save(entityCtx)
	if err != nil {
		recordSpanError(entitySpan, err)
		entitySpan.End()
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	entitySpan.End()

	// Copy custom fields if requested
	if options.CopyCustomFields {
		fieldsCtx, fieldsSpan := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate.fields",
			trace.WithAttributes(attribute.Int("fields.count", len(originalEntity.Fields))))
		copied := 0
		for _, field := range originalEntity.Fields {
			fb := tx.EntityField.Create().
				SetEntityID(newEntityID).
				SetType(entityfield.Type(field.Type)).
				SetName(field.Name).
				SetTextValue(field.TextValue).
				SetNumberValue(field.NumberValue).
				SetBooleanValue(field.BooleanValue)
			if field.TimeValue != nil {
				fb.SetTimeValue(field.TimeValue.Time)
			} else if entityfield.Type(field.Type) == entityfield.TypeTime {
				fb.SetTimeValue(time.Time{})
			}
			_, err = fb.Save(fieldsCtx)
			if err != nil {
				recordSpanError(fieldsSpan, err)
				log.Warn().Err(err).Str("field_name", field.Name).Msg("failed to copy custom field during duplication")
				continue
			}
			copied++
		}
		fieldsSpan.SetAttributes(attribute.Int("fields.copied.count", copied))
		fieldsSpan.End()
	}

	// Copy attachments if requested
	if options.CopyAttachments {
		attCtx, attSpan := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate.attachments",
			trace.WithAttributes(attribute.Int("attachments.count", len(originalEntity.Attachments))))
		copied := 0
		for _, att := range originalEntity.Attachments {
			originalAttachment, err := tx.Attachment.Query().
				Where(attachment.ID(att.ID), attachment.HasEntityWith(entity.ID(id), entity.HasGroupWith(group.ID(gid)))).
				WithThumbnail(WithThumbnailRelationships).Only(attCtx)
			if err != nil {
				recordSpanError(attSpan, err)
				attSpan.End()
				return EntityOut{}, err
			}

			if originalAttachment.Type == attachment.TypeThumbnail {
				continue
			}
			builder := attachmentCopyBuilder(tx, newEntityID, originalAttachment).SetPrimary(originalAttachment.Primary)
			if originalAttachment.Edges.Thumbnail != nil {
				thumb, err := AttachmentThumbnail(gid, originalAttachment)
				if err != nil {
					attSpan.End()
					return EntityOut{}, err
				}
				cloned, err := tx.Attachment.Create().SetType(thumb.Type).SetPath(thumb.Path).
					SetTitle(thumb.Title).SetMimeType(thumb.MimeType).Save(attCtx)
				if err != nil {
					attSpan.End()
					return EntityOut{}, err
				}
				builder.SetThumbnailID(cloned.ID)
			}
			saved, err := builder.Save(attCtx)
			if err == nil {
				err = cloneAttachmentTargets(attCtx, tx, originalAttachment.ID, saved.ID)
			}
			if err != nil {
				recordSpanError(attSpan, err)
				attSpan.End()
				return EntityOut{}, err
			}
			copied++
		}
		attSpan.SetAttributes(attribute.Int("attachments.copied.count", copied))
		attSpan.End()
	}

	// Copy maintenance entries if requested
	if options.CopyMaintenance {
		maintCtx, maintSpan := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate.maintenance")
		maintenanceEntries, err := tx.MaintenanceEntry.Query().
			Where(maintenanceentry.HasEntityWith(entity.ID(id))).
			All(maintCtx)
		if err != nil {
			recordSpanError(maintSpan, err)
		} else {
			maintSpan.SetAttributes(attribute.Int("maintenance.count", len(maintenanceEntries)))
			copied := 0
			for _, entry := range maintenanceEntries {
				_, err = tx.MaintenanceEntry.Create().
					SetEntityID(newEntityID).
					SetDate(entry.Date).
					SetScheduledDate(entry.ScheduledDate).
					SetName(entry.Name).
					SetDescription(entry.Description).
					SetCost(entry.Cost).
					SetNillableEstimatedCost(entry.EstimatedCost).
					SetNillableActualCost(entry.ActualCost).
					SetLegacyCostStatus(entry.LegacyCostStatus).
					Save(maintCtx)
				if err != nil {
					recordSpanError(maintSpan, err)
					log.Warn().Err(err).Str("maintenance_entry_id", entry.ID.String()).Msg("failed to copy maintenance entry during duplication")
					continue
				}
				copied++
			}
			maintSpan.SetAttributes(attribute.Int("maintenance.copied.count", copied))
		}
		maintSpan.End()
	}

	return r.getOneTx(ctx, tx, entity.ID(newEntityID), entity.HasGroupWith(group.ID(gid)))
}

// ============================================================================
// Container / Location methods (absorbed from LocationRepository)
// ============================================================================

type ContainerQuery struct {
	FilterChildren bool `json:"filterChildren" schema:"filterChildren"`
}

// GetAllContainers returns all container entities (entity_type.is_location = true) with child entity counts.
func (r *EntityRepository) GetAllContainers(ctx context.Context, gid uuid.UUID, filter ContainerQuery) ([]EntityOutCount, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAllContainers",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Bool("filter.children", filter.FilterChildren),
		))
	defer span.End()

	query := effectiveLocationCTE + `--sql
		SELECT
			e.id,
			e.name,
			e.description,
			e.created_at,
			e.updated_at,
			(
				SELECT
					SUM(child.quantity)
				FROM
					effective_location p JOIN entities child ON child.id = p.item_id
				JOIN
					entity_types ct ON ct.id = child.entity_type_entities
				WHERE
					p.location_id = e.id
					AND child.archived = false
					AND ct.is_location = false
			) as item_count,
			et.id,
			et.name,
			et.is_location,
			et.color,
			et.icon
		FROM
			entities e
		JOIN
			entity_types et ON et.id = e.entity_type_entities
		WHERE
			e.group_entities = $1
			AND et.is_location = true
			{{ FILTER_CHILDREN }}
`

	if filter.FilterChildren {
		query = strings.Replace(query, "{{ FILTER_CHILDREN }}", "AND e.entity_children IS NULL", 1)
	} else {
		query = strings.Replace(query, "{{ FILTER_CHILDREN }}", "", 1)
	}

	rows, err := r.db.Sql().QueryContext(ctx, query, gid)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	list := []EntityOutCount{}
	for rows.Next() {
		var ct EntityOutCount

		var maybeCount *float64
		var et EntityTypeSummary

		err := rows.Scan(
			&ct.ID, &ct.Name, &ct.Description, &ct.CreatedAt, &ct.UpdatedAt, &maybeCount,
			&et.ID, &et.Name, &et.IsLocation, &et.Color, &et.Icon,
		)
		if err != nil {
			recordSpanError(span, err)
			return nil, err
		}

		if maybeCount != nil {
			ct.ItemCount = *maybeCount
		}
		ct.EntityType = &et

		list = append(list, ct)
	}

	if err := rows.Err(); err != nil {
		recordSpanError(span, err)
		return list, err
	}
	counts, err := r.ownedItemCounts(ctx, gid)
	if err != nil {
		recordSpanError(span, err)
		return list, err
	}
	for i := range list {
		n := counts[list[i].ID]
		list[i].ContainedItemCount = &n
	}
	sortByName(list, func(c EntityOutCount) (string, uuid.UUID) { return c.Name, c.ID })
	span.SetAttributes(attribute.Int("containers.count", len(list)))
	return list, nil
}

// GetItemCountByGroup returns the summed quantity of non-archived items whose
// effective location is the given entity.
func (r *EntityRepository) GetItemCountByGroup(ctx context.Context, gid, id uuid.UUID) (float64, error) {
	counts, err := r.getChildItemCounts(ctx, gid, []uuid.UUID{id})
	if err != nil {
		return 0, err
	}
	return counts[id], nil
}

// GetContainerByGroup returns a single container entity by ID, verified to belong to a specific group.
func (r *EntityRepository) GetContainerByGroup(ctx context.Context, gid, id uuid.UUID) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetContainerByGroup",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
		))
	defer span.End()

	out, err := mapEntityOutErr(r.db.Entity.Query().
		Where(
			entity.ID(id),
			entity.HasGroupWith(group.ID(gid)),
		).
		WithGroup().
		WithParent().
		WithChildren(func(eq *ent.EntityQuery) {
			eq.Order(orderByName(false))
		}).
		WithEntityType().
		Only(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.Int("entity.children.count", len(out.Children)))
	return out, nil
}

// CreateContainer creates a container entity (with a location-type entity_type).
func (r *EntityRepository) CreateContainer(ctx context.Context, gid uuid.UUID, data EntityCreate) (EntityOut, error) {
	return r.CreateContainerWithAssetID(ctx, gid, data, false)
}

func (r *EntityRepository) CreateContainerWithAssetID(ctx context.Context, gid uuid.UUID, data EntityCreate, autoAssetID bool) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.CreateContainer",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.name", data.Name),
			attribute.Bool("entity.parent_id.set", data.ParentID != uuid.Nil),
			attribute.Bool("entity.entity_type_id.set", data.EntityTypeID != uuid.Nil),
		))
	defer span.End()

	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return EntityOut{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if !autoAssetID {
		if err := checkCableAsset(ctx, tx.Client(), gid, uuid.Nil, int64(data.AssetID), false); err != nil {
			return EntityOut{}, err
		}
	}
	if autoAssetID {
		highest, err := r.GetHighestAssetIDTx(ctx, tx, gid)
		if err != nil {
			return EntityOut{}, err
		}
		data.AssetID = highest + 1
	}

	if data.ParentID != uuid.Nil {
		validateCtx, validateSpan := entityTracer().Start(ctx, "repo.EntityRepository.CreateContainer.validateParent")
		// HasGroupWith filter scopes the parent lookup to this tenant — without
		// it a caller could reparent under another group's location and surface
		// it back via the "parent not found" branch as an existence oracle.
		parentEntity, err := tx.Entity.Query().
			Where(entity.ID(data.ParentID), entity.HasGroupWith(group.ID(gid))).
			WithEntityType().
			Only(validateCtx)
		if err != nil {
			wrapped := fmt.Errorf("parent entity not found: %w", err)
			recordSpanError(validateSpan, wrapped)
			validateSpan.End()
			recordSpanError(span, wrapped)
			return EntityOut{}, wrapped
		}
		if parentEntity.Edges.EntityType == nil || !parentEntity.Edges.EntityType.IsLocation {
			wrapped := fmt.Errorf("locations can only have other locations as parents, not items")
			recordSpanError(validateSpan, wrapped)
			validateSpan.End()
			recordSpanError(span, wrapped)
			return EntityOut{}, wrapped
		}
		validateSpan.End()
	}

	if err := assertEntityTypeInGroup(ctx, tx.EntityType, gid, data.EntityTypeID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	q := tx.Entity.Create().
		SetName(data.Name).
		SetDescription(data.Description).
		SetAssetID(int64(data.AssetID)).
		SetGroupID(gid)

	if data.ParentID != uuid.Nil {
		q.SetParentID(data.ParentID)
	}

	if data.EntityTypeID != uuid.Nil {
		isLocation, err := tx.EntityType.Query().Where(entitytype.ID(data.EntityTypeID),
			entitytype.HasGroupWith(group.ID(gid)), entitytype.IsLocation(true)).Exist(ctx)
		if err != nil {
			return EntityOut{}, err
		}
		if !isLocation {
			return EntityOut{}, validate.NewFieldErrors(validate.NewFieldError(entityTypeField, "a location requires a location entity type"))
		}
		q.SetEntityTypeID(data.EntityTypeID)
	} else {
		// Auto-resolve default "Location" entity type for the group
		etID, err := resolveDefaultEntityType(ctx, tx.EntityType, gid, true)
		if err != nil {
			recordSpanError(span, err)
			return EntityOut{}, err
		}
		q.SetEntityTypeID(etID)
	}

	result, err := q.Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	if err := tx.Commit(); err != nil {
		return EntityOut{}, err
	}
	span.SetAttributes(attribute.String("entity.id", result.ID.String()))
	result.Edges.Group = &ent.Group{ID: gid}
	r.publishMutationEvent(gid)
	return mapEntityOut(result), nil
}

// UpdateContainer updates a container entity.
func (r *EntityRepository) UpdateContainer(ctx context.Context, gid, id uuid.UUID, data EntityUpdate) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.UpdateContainer",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
			attribute.String("entity.name", data.Name),
			attribute.Bool("entity.parent_id.set", data.ParentID != uuid.Nil),
		))
	defer span.End()

	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return EntityOut{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)),
		entity.HasEntityTypeWith(entitytype.IsLocation(true))).OnlyID(ctx); err != nil {
		return EntityOut{}, err
	}

	if data.ParentID != uuid.Nil {
		validateCtx, validateSpan := entityTracer().Start(ctx, "repo.EntityRepository.UpdateContainer.validateParent")
		// Same tenant-scope reasoning as CreateContainer above.
		parentEntity, err := tx.Entity.Query().
			Where(entity.ID(data.ParentID), entity.HasGroupWith(group.ID(gid))).
			WithEntityType().
			Only(validateCtx)
		if err != nil {
			wrapped := fmt.Errorf("parent entity not found: %w", err)
			recordSpanError(validateSpan, wrapped)
			validateSpan.End()
			recordSpanError(span, wrapped)
			return EntityOut{}, wrapped
		}
		if parentEntity.Edges.EntityType == nil || !parentEntity.Edges.EntityType.IsLocation {
			wrapped := fmt.Errorf("locations can only have other locations as parents, not items")
			recordSpanError(validateSpan, wrapped)
			validateSpan.End()
			recordSpanError(span, wrapped)
			return EntityOut{}, wrapped
		}
		validateSpan.End()

		if err := assertNoPlacementLoop(ctx, tx.Entity, gid, id, data.ParentID, uuid.Nil); err != nil {
			recordSpanError(span, err)
			return EntityOut{}, err
		}
	}

	q := tx.Entity.Update().
		Where(
			entity.ID(id),
			entity.HasGroupWith(group.ID(gid)),
		).
		SetName(data.Name).
		SetDescription(data.Description)

	if data.ParentID != uuid.Nil {
		q.SetParentID(data.ParentID)
	} else {
		q.ClearParent()
	}

	_, err = q.Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	if err := tx.Commit(); err != nil {
		return EntityOut{}, err
	}
	r.publishMutationEvent(gid)
	// Scope the returned record to the caller's group (see UpdateByGroup). The update
	// is group-scoped, so an unscoped GetOne would return a foreign group's entity
	// when id belongs to another tenant.
	out, err := r.GetOneByGroup(ctx, gid, id)
	recordSpanError(span, err)
	return out, err
}

// DeleteContainerByGroup deletes a container entity by group.
func (r *EntityRepository) DeleteContainerByGroup(ctx context.Context, gid, id uuid.UUID) error {
	return r.DeleteByGroup(ctx, gid, id)
}

// ============================================================================
// Tree and Path methods (absorbed from LocationRepository)
// ============================================================================

type TreeItem struct {
	ID       uuid.UUID   `json:"id"`
	Name     string      `json:"name"`
	Type     string      `json:"type"`
	Color    *string     `json:"color,omitempty" extensions:"x-nullable,x-omitempty"`
	Icon     *string     `json:"icon,omitempty"  extensions:"x-nullable,x-omitempty"`
	Children []*TreeItem `json:"children"`
	// ContainedItemCount is how many owned item records are in a location or in
	// any location inside it. Archived, sold and disposed items are listed in
	// the tree but not counted. Locations only.
	ContainedItemCount *int `json:"containedItemCount,omitempty" extensions:"x-nullable,x-omitempty"`
	// HasListedItems includes archived, sold and disposed items at any depth,
	// even when item nodes are omitted. Locations only.
	HasListedItems *bool `json:"hasListedItems,omitempty" extensions:"x-nullable,x-omitempty"`
}

type TreeQuery struct {
	WithItems bool `json:"withItems" schema:"withItems"`
}

type EntityPathType string

const (
	EntityPathTypeLocation EntityPathType = "location"
	EntityPathTypeItem     EntityPathType = "item"
)

type EntityPath struct {
	Type EntityPathType `json:"type"`
	ID   uuid.UUID      `json:"id"`
	Name string         `json:"name"`
}

func (r *EntityRepository) PathForEntity(ctx context.Context, gid, entityID uuid.UUID) ([]EntityPath, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.PathForEntity",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", entityID.String()),
		))
	defer span.End()

	query := `WITH RECURSIVE entity_path AS (
		SELECT e.id, e.name, e.entity_children, et.is_location
		FROM entities e
		LEFT JOIN entity_types et ON et.id = e.entity_type_entities AND et.group_entity_types = $2
		WHERE e.id = $1 AND e.group_entities = $2

		UNION ALL

		SELECT e.id, e.name, e.entity_children, et.is_location
		FROM entities e
		JOIN entity_path ep ON e.id = ep.entity_children
		LEFT JOIN entity_types et ON et.id = e.entity_type_entities AND et.group_entity_types = $2
		WHERE e.group_entities = $2
	  )

	  SELECT id, name, COALESCE(is_location, FALSE)
	  FROM entity_path`

	queryCtx, querySpan := entityTracer().Start(ctx, "repo.EntityRepository.PathForEntity.query")
	rows, err := r.db.Sql().QueryContext(queryCtx, query, entityID, gid)
	if err != nil {
		recordSpanError(querySpan, err)
		querySpan.End()
		recordSpanError(span, err)
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var path []EntityPath

	for rows.Next() {
		var entry EntityPath
		var isLocation bool
		if err := rows.Scan(&entry.ID, &entry.Name, &isLocation); err != nil {
			recordSpanError(querySpan, err)
			querySpan.End()
			recordSpanError(span, err)
			return nil, err
		}
		entry.Type = EntityPathTypeItem
		if isLocation {
			entry.Type = EntityPathTypeLocation
		}
		path = append(path, entry)
	}

	if err := rows.Err(); err != nil {
		recordSpanError(querySpan, err)
		querySpan.End()
		recordSpanError(span, err)
		return nil, err
	}
	querySpan.SetAttributes(attribute.Int("path.depth", len(path)))
	querySpan.End()

	// Reverse the order so that the root is first
	mutable.Reverse(path)

	span.SetAttributes(attribute.Int("path.depth", len(path)))
	return path, nil
}

// Tree returns the location hierarchy, optionally with the items in it. Every
// entity sits where effectiveLocationCTE places it, so the items shown under a
// location are the ones its counts and values are about.
func (r *EntityRepository) Tree(ctx context.Context, gid uuid.UUID, tq TreeQuery) ([]TreeItem, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Tree",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Bool("query.with_items", tq.WithItems),
		))
	defer span.End()

	places, err := loadPlacement(ctx, r.db, gid)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	counts, err := places.ownedCounts(ctx, r.db, gid)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}

	where := []predicate.Entity{entity.HasGroupWith(group.ID(gid))}
	if !tq.WithItems {
		where = append(where, entity.HasEntityTypeWith(entitytype.IsLocation(true)))
	}
	rows, err := r.db.Entity.Query().
		Where(where...).
		WithEntityType().
		WithParent(func(q *ent.EntityQuery) { q.Select(entity.FieldID) }).
		Select(entity.FieldName).
		All(ctx)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}

	tree := buildTree(rows, places, counts)
	span.SetAttributes(
		attribute.Int("entities.count", len(rows)),
		attribute.Int("tree.roots.count", len(tree)),
	)
	return tree, nil
}

// buildTree leaves out items without a location, and locations that are part of
// a loop, which old data may contain: neither can be reached from a root.
func buildTree(rows []*ent.Entity, places placement, counts map[uuid.UUID]int) []TreeItem {
	nodes := make(map[uuid.UUID]*TreeItem, len(rows))
	keys := make(map[uuid.UUID]nameKey, len(rows))
	for _, e := range rows {
		keys[e.ID] = newNameKey(e.Name, e.ID)
		node := &TreeItem{ID: e.ID, Name: e.Name, Type: string(EntityPathTypeItem), Children: []*TreeItem{}}
		if et := e.Edges.EntityType; et != nil {
			node.Color, node.Icon = lo.EmptyableToPtr(et.Color), lo.EmptyableToPtr(et.Icon)
			if et.IsLocation {
				n := counts[e.ID]
				node.HasListedItems = new(bool)
				node.Type, node.ContainedItemCount = string(EntityPathTypeLocation), &n
			}
		}
		nodes[e.ID] = node
	}

	// Placement includes all items even in a locations-only response. Stop at
	// the first marked ancestor: its entire path is already marked, and this
	// also bounds the walk for cycles in legacy data.
	for id, location := range places.location {
		if node := nodes[id]; node != nil && node.HasListedItems != nil {
			continue
		}
		for parent := nodes[location]; parent != nil && parent.HasListedItems != nil && !*parent.HasListedItems; parent = nodes[location] {
			*parent.HasListedItems = true
			location = places.location[location]
		}
	}

	itemParent := make(map[uuid.UUID]uuid.UUID, len(rows))
	for _, e := range rows {
		if parent := e.Edges.Parent; parent != nil && nodes[e.ID].Type == string(EntityPathTypeItem) {
			itemParent[e.ID] = parent.ID
		}
	}
	// Items that contain each other, in old data, would hide each other.
	looped := func(id uuid.UUID) bool {
		seen := map[uuid.UUID]bool{}
		for cur, ok := itemParent[id]; ok && !seen[cur]; cur, ok = itemParent[cur] {
			if cur == id {
				return true
			}
			seen[cur] = true
		}
		return false
	}

	var roots []*TreeItem
	for _, e := range rows {
		node := nodes[e.ID]
		isLocation := node.Type == string(EntityPathTypeLocation)
		location, placed := places.location[e.ID]
		if !placed {
			if isLocation {
				roots = append(roots, node)
			}
			continue
		}
		// An item stays with the item it belongs to while both are in the same
		// place, however that came about. Otherwise it is shown directly in its
		// location.
		under := location
		if parent := e.Edges.Parent; parent != nil && !isLocation && !looped(e.ID) {
			if at, ok := places.location[parent.ID]; ok && at == location && nodes[parent.ID] != nil &&
				nodes[parent.ID].Type == string(EntityPathTypeItem) {
				under = parent.ID
			}
		}
		if parent := nodes[under]; parent != nil {
			parent.Children = append(parent.Children, node)
		}
	}

	byPlace := func(a, b *TreeItem) int {
		return cmp.Or(
			cmp.Compare(b.Type, a.Type), // locations before items
			keys[a.ID].compare(keys[b.ID]),
		)
	}
	for _, node := range nodes {
		slices.SortFunc(node.Children, byPlace)
	}
	slices.SortFunc(roots, byPlace)
	return lo.Map(roots, func(node *TreeItem, _ int) TreeItem { return *node })
}
