package repo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptclaim"

	"github.com/google/uuid"
	"gocloud.dev/blob"

	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

type EntityMerge struct {
	SourceID, TargetID                                   uuid.UUID
	DryRun, CombineQuantity, CombineValues, MoveChildren bool
	AttachmentMode, FieldMode, SourceDisposition         string
	MaxAttachmentBytes                                   int64
	Currencies                                           *currencies.CurrencyRegistry
}

type EntityMergePreview struct {
	DryRun               bool                      `json:"dryRun"`
	SourceID             uuid.UUID                 `json:"sourceId"`
	TargetID             uuid.UUID                 `json:"targetId"`
	NewTargetQuantity    float64                   `json:"newTargetQuantity"`
	CombineValues        bool                      `json:"combineValues"`
	NewTargetPurchase    float64                   `json:"newTargetPurchase"`
	NewTargetMarketValue *float64                  `json:"newTargetMarketValue"`
	NewTargetSoldPrice   float64                   `json:"newTargetSoldPrice"`
	AttachmentMode       string                    `json:"attachmentMode"`
	MergeCustomFields    string                    `json:"mergeCustomFields"`
	MoveChildren         bool                      `json:"moveChildren"`
	SourceDisposition    string                    `json:"sourceDisposition"`
	SourceAttachments    int                       `json:"sourceAttachments"`
	AttachmentDecisions  []MergeAttachmentDecision `json:"attachmentDecisions,omitempty"`
	SourceFields         int                       `json:"sourceFields"`
}

type EntityMergeResult struct {
	Preview           EntityMergePreview
	Target            EntityOut
	CopiedAttachments int
	MovedChildren     int
}

// Merge holds the same transaction lock as Garage commands, attachment
// replacement and cleanup. Any failure rolls back all changes to the items.
func (r *EntityRepository) Merge(ctx context.Context, gid uuid.UUID, opts EntityMerge) (EntityMergeResult, error) {
	var result EntityMergeResult
	if opts.SourceID == opts.TargetID {
		return result, errors.New("the source and target must be different items")
	}
	scope := entity.HasGroupWith(group.ID(gid))
	var prepared map[uuid.UUID]mergeEvidence
	var err error
	if opts.AttachmentMode == "copy" || opts.AttachmentMode == "move" {
		prepared, err = r.attachments.prepareMergeAttachments(ctx, gid, opts, scope)
		if err != nil {
			return result, err
		}
	}
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback() }()
	source, err := r.getOneTx(ctx, tx, entity.ID(opts.SourceID), scope)
	if err != nil {
		return result, err
	}
	target, err := r.getOneTx(ctx, tx, entity.ID(opts.TargetID), scope)
	if err != nil {
		return result, err
	}
	// A source whose values move to the target records that as an event
	// naming the target.
	ctx = withHistoryLabel(ctx, target.Name)
	if err := validateMergePlacement(ctx, tx, gid, source.ID, target.ID, opts); err != nil {
		return result, err
	}
	decimals, err := mergeValuePrecision(ctx, tx, gid, source, target, opts)
	if err != nil {
		return result, err
	}
	result.Preview = previewEntityMerge(source, target, opts, decimals)

	documents, err := tx.Entity.Query().Where(entity.ID(source.ID), scope).
		QueryAttachments().WithThumbnail(WithThumbnailRelationships).Order(ent.Desc(attachment.FieldPrimary), ent.Asc(attachment.FieldID)).All(ctx)
	if err != nil {
		return result, err
	}
	if opts.AttachmentMode == "copy" || opts.AttachmentMode == "move" {
		result.Preview.AttachmentDecisions, err = previewAttachmentCopies(ctx, tx, target.ID, documents)
		if err != nil {
			return result, err
		}
	}
	if opts.DryRun {
		return result, previewMergeRemoval(ctx, tx, gid, opts, documents)
	}

	if opts.AttachmentMode == "copy" || opts.AttachmentMode == "move" {
		result.CopiedAttachments, err = r.attachments.copyMergeAttachments(ctx, tx, gid, target.ID, documents, prepared)
		if err != nil {
			return result, err
		}
	}
	if opts.AttachmentMode == "move" && opts.SourceDisposition != deleteMergedSource {
		if err := deleteAttachmentRows(ctx, tx, gid, documents); err != nil {
			return result, err
		}
	}

	updated, err := mergeEntityUpdate(source, target, result.Preview)
	if err != nil {
		return result, err
	}
	if err := updateEntityByGroup(ctx, tx, gid, updated, nil); err != nil {
		return result, err
	}
	if opts.MoveChildren {
		result.MovedChildren, err = moveMergedChildren(ctx, tx, gid, source.ID, target.ID)
		if err != nil {
			return result, err
		}
	}
	if err := disposeMergedSource(ctx, tx, gid, source.ID, opts, len(documents), result.MovedChildren); err != nil {
		return result, err
	}
	result.Target, err = r.getOneTx(ctx, tx, entity.ID(target.ID), scope)
	if err != nil {
		return result, err
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	r.publishMutationEvent(gid)
	return result, nil
}

func validateMergePlacement(ctx context.Context, tx *ent.Tx, gid, sourceID, targetID uuid.UUID, opts EntityMerge) error {
	if err := checkGarageMerge(ctx, tx.Client(), gid, sourceID, targetID, opts.SourceDisposition == deleteMergedSource); err != nil {
		return err
	}
	if opts.MoveChildren || opts.SourceDisposition == deleteMergedSource {
		inside, err := isPlacedInside(ctx, tx.Entity, gid, targetID, sourceID)
		if err != nil {
			return err
		}
		if inside {
			return errors.New("cannot merge source into one of its own descendant items")
		}
	}
	return nil
}

// mergeValuePrecision validates financial provenance before merging and resolves
// the collection's currency precision for the combined values.
func mergeValuePrecision(ctx context.Context, tx *ent.Tx, gid uuid.UUID, source, target EntityOut, opts EntityMerge) (int, error) {
	if !opts.CombineValues {
		return 2, nil
	}
	if source.MergeValuesTransferred || target.MergeValuesTransferred {
		return 0, errors.New("cannot combine values already transferred by an earlier merge")
	}
	currency, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return 0, err
	}
	registry := opts.Currencies
	if registry == nil {
		defaults, err := currencies.CollectDefaults()()
		if err != nil {
			return 0, err
		}
		registry = currencies.NewCurrencyService(defaults)
	}
	decimals, ok := registry.Decimals(currency.Currency)
	if !ok {
		return 0, errors.New("collection currency precision is unavailable")
	}
	return decimals, nil
}

func previewEntityMerge(source, target EntityOut, opts EntityMerge, decimals int) EntityMergePreview {
	p := EntityMergePreview{
		DryRun: opts.DryRun, SourceID: source.ID, TargetID: target.ID,
		NewTargetQuantity: target.Quantity, CombineValues: opts.CombineValues,
		NewTargetPurchase: target.PurchasePrice, NewTargetMarketValue: target.EstimatedMarketValue,
		NewTargetSoldPrice: target.SoldPrice, AttachmentMode: opts.AttachmentMode,
		MergeCustomFields: opts.FieldMode, MoveChildren: opts.MoveChildren, SourceDisposition: opts.SourceDisposition,
		SourceAttachments: len(source.Attachments), SourceFields: len(source.Fields),
	}
	if opts.CombineQuantity {
		p.NewTargetQuantity += source.Quantity
	}
	if opts.CombineValues {
		scale := math.Pow10(decimals)
		round := func(v float64) float64 { return math.Round(v*scale) / scale }
		p.NewTargetPurchase = round(target.PurchasePrice + source.PurchasePrice)
		p.NewTargetSoldPrice = round(target.SoldPrice + source.SoldPrice)
		if target.EstimatedMarketValue != nil || source.EstimatedMarketValue != nil {
			p.NewTargetMarketValue = new(round(orDefault(target.EstimatedMarketValue, 0) + orDefault(source.EstimatedMarketValue, 0)))
		}
	}
	return p
}

func mergeEntityUpdate(source, target EntityOut, preview EntityMergePreview) (EntityUpdate, error) {
	update, err := target.AsUpdate()
	if err != nil {
		return update, err
	}
	update.Quantity = preview.NewTargetQuantity
	update.PurchasePrice = preview.NewTargetPurchase
	update.EstimatedMarketValue = preview.NewTargetMarketValue
	update.SoldPrice = preview.NewTargetSoldPrice
	tags := make(map[uuid.UUID]bool, len(target.Tags))
	for _, tag := range target.Tags {
		tags[tag.ID] = true
	}
	for _, tag := range source.Tags {
		if !tags[tag.ID] {
			update.TagIDs = append(update.TagIDs, tag.ID)
		}
	}
	if preview.MergeCustomFields == "skip" {
		return update, nil
	}
	update.Fields = mergeRepeatedFields(update.Fields, source.Fields, preview.MergeCustomFields == "prefer_source")
	mergeProductBarcode(&update, source.ProductBarcode, target.ProductBarcode)
	return update, nil
}

// mergeProductBarcode keeps the target's barcode. An empty target takes the
// source's. When both are set and differ, the source's survives as a custom
// field, so a merge never drops a code.
func mergeProductBarcode(update *EntityUpdate, source, target string) {
	switch {
	case source == "" || source == target:
	case target == "":
		update.ProductBarcode = &source
	default:
		for _, f := range update.Fields {
			if f.Name == MergedProductBarcodeFieldName && f.Type == "text" && f.TextValue == source {
				return
			}
		}
		update.Fields = append(update.Fields, EntityFieldData{Type: "text", Name: MergedProductBarcodeFieldName, TextValue: source})
	}
}

// mergeRepeatedFields treats the name and type as the conflict key, preserving
// all repeated values in the chosen group. Source field IDs never cross items.
func mergeRepeatedFields(target, source []EntityFieldData, preferSource bool) []EntityFieldData {
	key := func(f EntityFieldData) string { return strings.ToLower(f.Name) + "\x00" + f.Type }
	targetGroups := map[string][]EntityFieldData{}
	sourceGroups := map[string][]EntityFieldData{}
	for _, f := range target {
		targetGroups[key(f)] = append(targetGroups[key(f)], f)
	}
	for _, f := range source {
		sourceGroups[key(f)] = append(sourceGroups[key(f)], f)
	}
	out := make([]EntityFieldData, 0, len(target)+len(source))
	written := map[string]bool{}
	for _, f := range target {
		k := key(f)
		if !preferSource || len(sourceGroups[k]) == 0 {
			out = append(out, f)
			continue
		}
		if written[k] {
			continue
		}
		written[k] = true
		for i, replacement := range sourceGroups[k] {
			replacement.ID = uuid.Nil
			if i < len(targetGroups[k]) {
				replacement.ID = targetGroups[k][i].ID
			}
			out = append(out, replacement)
		}
	}
	for _, f := range source {
		if len(targetGroups[key(f)]) > 0 {
			continue
		}
		f.ID = uuid.Nil
		out = append(out, f)
	}
	return out
}

func moveMergedChildren(ctx context.Context, tx *ent.Tx, gid, sourceID, targetID uuid.UUID) (int, error) {
	children, err := tx.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.HasParentWith(entity.ID(sourceID))).
		WithLocation().All(ctx)
	if err != nil {
		return 0, err
	}
	for _, child := range children {
		var locationID uuid.UUID
		if child.Edges.Location != nil {
			locationID = child.Edges.Location.ID
		}
		parent, override, err := resolveMove(ctx, tx.Entity, gid, child.ID, targetID, locationID)
		if err != nil {
			return 0, err
		}
		edit := tx.Entity.UpdateOneID(child.ID).SetParentID(parent)
		if override == uuid.Nil {
			edit.ClearLocation()
		} else {
			edit.SetLocationID(override)
		}
		if err := edit.Exec(ctx); err != nil {
			return 0, err
		}
	}
	return len(children), nil
}

func disposeMergedSource(ctx context.Context, tx *ent.Tx, gid, sourceID uuid.UUID, opts EntityMerge, attachments, movedChildren int) error {
	switch opts.SourceDisposition {
	case "archive":
		update := tx.Entity.UpdateOneID(sourceID).SetArchived(true)
		if opts.CombineValues {
			update.SetMergeValuesTransferred(true)
		}
		return update.Exec(ctx)
	case deleteMergedSource:
		_, err := deleteEntities(ctx, tx, gid, false, entity.ID(sourceID))
		return err
	}
	// An explicitly kept source can also transfer its monetary values.
	// Preserve its record, but mark the contribution so spend is not doubled.
	if opts.CombineValues || movedChildren > 0 || (opts.AttachmentMode == "move" && attachments > 0) {
		update := tx.Entity.UpdateOneID(sourceID).SetUpdatedAt(time.Now())
		if opts.CombineValues {
			update.SetMergeValuesTransferred(true)
		}
		return update.Exec(ctx)
	}
	return nil
}

// Copies share immutable storage keys within a collection. Database rows keep
// their own identity and thumbnail edge. No object write needs to be undone if
// a later inventory update or a restrictive document link rejects the merge.
type mergeEvidence struct {
	original, thumbnail, identity string
}

// Check storage outside the writer. The final transaction rechecks the
// evidence against the current rows before publishing another reference.
func (r *AttachmentRepo) prepareMergeAttachments(ctx context.Context, gid uuid.UUID, opts EntityMerge, scope predicate.Entity) (map[uuid.UUID]mergeEvidence, error) {
	files, err := r.db.Entity.Query().Where(entity.ID(opts.SourceID), scope).QueryAttachments().
		WithThumbnail(WithThumbnailRelationships).Order(ent.Desc(attachment.FieldPrimary), ent.Asc(attachment.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	targetFiles, err := r.db.Entity.Query().Where(entity.ID(opts.TargetID), scope).QueryAttachments().All(ctx)
	if err != nil {
		return nil, err
	}

	keys, err := attachmentTargetKeys(ctx, r.db.AttachmentTarget, files, targetFiles)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]bool, len(targetFiles))
	for _, file := range targetFiles {
		existing[attachmentCopyIdentity(file, keys[file.ID])] = true
	}
	prepared := make(map[uuid.UUID]mergeEvidence)
	var bucket *blob.Bucket
	defer func() {
		if bucket != nil {
			_ = bucket.Close()
		}
	}()
	for _, file := range files {
		if file.Type == attachment.TypeThumbnail || existing[attachmentCopyIdentity(file, keys[file.ID])] {
			continue
		}
		evidence, err := r.mergeEvidence(gid, file)
		evidence.identity = attachmentCopyIdentity(file, keys[file.ID])
		if err != nil {
			return nil, err
		}
		if evidence.original != "" {
			if bucket == nil {
				bucket, err = blob.OpenBucket(ctx, r.GetConnString())
				if err != nil {
					return nil, err
				}
			}
			if err := checkMergeEvidenceSize(ctx, bucket, file.ID, evidence, opts.MaxAttachmentBytes); err != nil {
				return nil, err
			}
		}
		prepared[file.ID] = evidence
		existing[attachmentCopyIdentity(file, keys[file.ID])] = true
	}
	return prepared, nil
}

func (r *AttachmentRepo) copyMergeAttachments(ctx context.Context, tx *ent.Tx, gid, targetID uuid.UUID, originals []*ent.Attachment, prepared map[uuid.UUID]mergeEvidence) (int, error) {
	targetFiles, err := tx.Entity.Query().Where(entity.ID(targetID)).QueryAttachments().All(ctx)
	if err != nil {
		return 0, err
	}
	keys, err := attachmentTargetKeys(ctx, tx.AttachmentTarget, originals, targetFiles)
	if err != nil {
		return 0, err
	}
	existing := make(map[string]bool, len(targetFiles))
	hasPhoto := false
	for _, file := range targetFiles {
		existing[attachmentCopyIdentity(file, keys[file.ID])] = true
		hasPhoto = hasPhoto || file.Type == attachment.TypePhoto
	}
	count := 0
	for _, file := range originals {
		if file.Type == attachment.TypeThumbnail || existing[attachmentCopyIdentity(file, keys[file.ID])] {
			continue
		}
		evidence, err := r.mergeEvidence(gid, file)
		evidence.identity = attachmentCopyIdentity(file, keys[file.ID])
		if err != nil {
			return 0, err
		}
		if checked, ok := prepared[file.ID]; !ok || checked != evidence {
			return 0, errors.New("attachment evidence changed during the merge; retry the operation")
		}
		b := attachmentCopyBuilder(tx, targetID, file)
		if file.Type == attachment.TypePhoto {
			b.SetPrimary(!hasPhoto)
			hasPhoto = true
		}
		if thumb := file.Edges.Thumbnail; thumb != nil {
			cloned, err := tx.Attachment.Create().SetType(thumb.Type).SetPath(thumb.Path).
				SetMimeType(thumb.MimeType).SetTitle(thumb.Title).Save(ctx)
			if err != nil {
				return 0, err
			}
			b.SetThumbnailID(cloned.ID)
		}
		saved, err := b.Save(ctx)
		if err != nil {
			return 0, err
		}
		if err := cloneAttachmentTargets(ctx, tx, file.ID, saved.ID); err != nil {
			return 0, err
		}
		existing[attachmentCopyIdentity(file, keys[file.ID])] = true
		count++
	}
	return count, nil
}

func (r *AttachmentRepo) mergeEvidence(gid uuid.UUID, file *ent.Attachment) (mergeEvidence, error) {
	if isExternalLink(file.MimeType) {
		if _, ok := ParseExternalAttachmentURL(file.Path); !ok || file.Edges.Thumbnail != nil {
			return mergeEvidence{}, ErrInvalidAttachmentReference
		}
		return mergeEvidence{}, nil
	}
	key, err := r.AttachmentBlobKey(gid, file.Path, file.MimeType)
	if err != nil {
		return mergeEvidence{}, fmt.Errorf("read attachment %s for merge: %w", file.ID, err)
	}
	evidence := mergeEvidence{original: key}
	if file.Edges.Thumbnail != nil {
		thumb, err := AttachmentThumbnail(gid, file)
		if err != nil {
			return mergeEvidence{}, err
		}
		evidence.thumbnail, err = r.AttachmentBlobKey(gid, thumb.Path, thumb.MimeType)
		if err != nil {
			return mergeEvidence{}, fmt.Errorf("read attachment %s for merge: %w", thumb.ID, err)
		}
	}
	return evidence, nil
}

func checkMergeEvidenceSize(ctx context.Context, bucket *blob.Bucket, id uuid.UUID, evidence mergeEvidence, maxBytes int64) error {
	for _, key := range []string{evidence.original, evidence.thumbnail} {
		if key == "" {
			continue
		}
		a, err := bucket.Attributes(ctx, key)
		if err != nil {
			return fmt.Errorf("read attachment %s for merge: %w", id, err)
		}
		if maxBytes > 0 && a.Size > maxBytes {
			return fmt.Errorf("attachment %s exceeds the merge upload limit", id)
		}
	}
	return nil
}

func previewMergeRemoval(ctx context.Context, tx *ent.Tx, gid uuid.UUID, opts EntityMerge, documents []*ent.Attachment) error {
	if opts.SourceDisposition == deleteMergedSource {
		if _, err := tx.ReceiptClaim.Delete().Where(receiptclaim.GroupID(gid), receiptclaim.EntityID(opts.SourceID)).Exec(ctx); err != nil {
			return err
		}
	} else if opts.AttachmentMode != "move" {
		return nil
	}
	return deleteAttachmentRows(ctx, tx, gid, documents)
}

const deleteMergedSource = "delete"
