package repo

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

// MaxAIDescriptionRunes bounds the text enrichment may store on an item.
const MaxAIDescriptionRunes = 20000

// ProductBarcodeFieldName is the custom field that held an item's product
// barcode before entities.product_barcode existed.
const (
	ProductBarcodeFieldName       = "Product Barcode"
	ProductBarcodeRawFieldName    = "Product Barcode Raw Value"
	LegacyProductBarcodeFieldName = "Legacy product barcode"
	MergedProductBarcodeFieldName = "Merged product barcode"
)

// NormalizeProductBarcode returns the canonical digits every write to
// entities.product_barcode stores. An empty value clears the barcode; anything
// else must be a UPC-A, EAN-13 or EAN-8 code with a valid check digit.
func NormalizeProductBarcode(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	code, ok := gtin.Parse(value)
	if !ok {
		return "", validate.NewFieldErrors(validate.NewFieldError("productBarcode",
			"product barcode must be a UPC-A, EAN-13 or EAN-8 code with a valid check digit"))
	}
	return code, nil
}

// SetAIDescription stores enrichment's description of an item. It is the only
// write path for the column besides ClearAIDescription.
func (r *EntityRepository) SetAIDescription(ctx context.Context, gid, id uuid.UUID, text string) error {
	if utf8.RuneCountInString(text) > MaxAIDescriptionRunes {
		return validate.NewFieldErrors(validate.NewFieldError("aiDescription", "AI description is longer than 20000 characters"))
	}
	return r.writeAIDescription(ctx, gid, id, text)
}

// ClearAIDescription removes enrichment's description of an item.
func (r *EntityRepository) ClearAIDescription(ctx context.Context, gid, id uuid.UUID) error {
	return r.writeAIDescription(ctx, gid, id, "")
}

func (r *EntityRepository) writeAIDescription(ctx context.Context, gid, id uuid.UUID, text string) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := SetAIDescriptionTx(ctx, tx, gid, id, text); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.publishMutationEvent(gid)
	return nil
}

// SetAIDescriptionTx writes the column inside the caller's transaction. An
// empty text clears it.
func SetAIDescriptionTx(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, text string) error {
	n, err := tx.Entity.Update().
		Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
		SetAiDescription(text).
		Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return &ent.NotFoundError{}
	}
	return nil
}

// PromoteBarcodeField decides the native barcode of an item built from a
// template or a CSV row, where a field named ProductBarcodeFieldName used to
// carry it. That field is the barcode only when exactly one field has the
// name, it is a text field and its value parses. It is then removed from the
// fields, and its code is the item's barcode unless explicit names another:
// an explicit value, even an empty one, wins. In every other case the fields
// stay ordinary custom fields.
func PromoteBarcodeField(fields []EntityFieldData, explicit *string) (string, []EntityFieldData, error) {
	promoted, rest := promotableBarcodeField(fields)
	if explicit != nil {
		// The field held the barcode this request replaces, so it does not
		// stay behind as a custom field with the old code in it.
		code, err := NormalizeProductBarcode(*explicit)
		if err != nil {
			return "", fields, err
		}
		return code, rest, nil
	}
	return promoted, rest, nil
}

// promotableBarcodeField returns the code of the one field that carries a
// barcode and the fields without it, or "" and the fields unchanged.
func promotableBarcodeField(fields []EntityFieldData) (string, []EntityFieldData) {
	index := -1
	for i, f := range fields {
		if f.Name != ProductBarcodeFieldName {
			continue
		}
		if index != -1 {
			return "", fields
		}
		index = i
	}
	if index == -1 || fields[index].Type != "text" {
		return "", fields
	}
	code, ok := gtin.Parse(fields[index].TextValue)
	if !ok {
		return "", fields
	}
	rest := make([]EntityFieldData, 0, len(fields)-1)
	rest = append(rest, fields[:index]...)
	rest = append(rest, fields[index+1:]...)
	return code, rest
}
