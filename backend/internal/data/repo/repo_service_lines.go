package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
)

type serviceParent struct {
	visit, history, invoice *uuid.UUID
}

func (p serviceParent) lines() predicate.ServiceLine {
	if p.visit != nil {
		return serviceline.VisitID(*p.visit)
	}
	return serviceline.HistoricalEventID(*p.history)
}

func (p serviceParent) evidence() predicate.ServiceEvidence {
	switch {
	case p.visit != nil:
		return serviceevidence.VisitID(*p.visit)
	case p.history != nil:
		return serviceevidence.HistoricalEventID(*p.history)
	default:
		return serviceevidence.InvoiceID(*p.invoice)
	}
}

func writeServiceEvidence(ctx context.Context, tx *ent.Tx, gid uuid.UUID, parent serviceParent, links []EvidenceLink) error {
	if len(links) > 25 {
		return fmt.Errorf("%w: link at most 25 evidence files", garage.ErrServiceInput)
	}
	if _, err := tx.ServiceEvidence.Delete().Where(parent.evidence()).Exec(ctx); err != nil {
		return err
	}
	seen := make(map[uuid.UUID]bool, len(links))
	for _, link := range links {
		if seen[link.AttachmentID] || (link.Kind != "receipt" && link.Kind != "service_history") {
			return fmt.Errorf("%w: invalid or duplicate evidence", garage.ErrServiceInput)
		}
		seen[link.AttachmentID] = true
		if _, err := addServiceEvidence(ctx, tx, gid, parent, link); err != nil {
			return err
		}
	}
	return nil
}

func addServiceEvidence(ctx context.Context, tx *ent.Tx, gid uuid.UUID, parent serviceParent, link EvidenceLink) (*ent.ServiceEvidence, error) {
	found, err := tx.Attachment.Query().Where(attachment.ID(link.AttachmentID),
		attachment.TypeNEQ(attachment.TypeThumbnail), attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &ent.NotFoundError{}
	}
	return tx.ServiceEvidence.Create().SetNillableVisitID(parent.visit).SetNillableHistoricalEventID(parent.history).
		SetNillableInvoiceID(parent.invoice).SetAttachmentID(link.AttachmentID).SetKind(link.Kind).Save(ctx)
}

func readServiceEvidence(ctx context.Context, db *ent.Client, p serviceParent) ([]EvidenceLink, error) {
	return mapTEachErrFunc(func(row *ent.ServiceEvidence) EvidenceLink {
		link := EvidenceLink{AttachmentID: row.AttachmentID, Kind: row.Kind}
		if a := row.Edges.Attachment; a != nil && a.Edges.Entity != nil {
			link.ItemID = &a.Edges.Entity.ID
		}
		return link
	})(db.ServiceEvidence.Query().Where(p.evidence()).WithAttachment(func(q *ent.AttachmentQuery) { q.WithEntity() }).Order(ent.Asc(serviceevidence.FieldID)).All(ctx))
}

func serviceOperationForLine(ctx context.Context, db *ent.Client, gid uuid.UUID, in ServiceLineInput, old []*ent.ServiceLine) (garage.OperationDefinition, *uuid.UUID, string, error) {
	for _, line := range old {
		if in.LineID != nil && line.ID == *in.LineID && line.OperationKey == in.OperationKey && line.OperationRevision == in.OperationRevision {
			def, err := decodeServiceDefinition(line.Definition)
			return def, line.CustomRevisionID, line.Definition, err
		}
	}
	if def, ok := garage.BuiltinOperation(in.OperationKey); ok {
		if def.Revision != in.OperationRevision {
			return garage.OperationDefinition{}, nil, "", ErrServiceRevision
		}
		return def, nil, "", nil
	}
	rev, err := latestOperation(ctx, db, gid, in.OperationKey)
	if err != nil {
		return garage.OperationDefinition{}, nil, "", err
	}
	if rev.Retired || rev.Revision != in.OperationRevision {
		return garage.OperationDefinition{}, nil, "", ErrServiceRevision
	}
	def, err := decodeServiceDefinition(rev.Definition)
	return def, &rev.ID, rev.Definition, err
}

func checkServiceRole(ctx context.Context, db *ent.Client, itemID uuid.UUID, def garage.OperationDefinition, roleID, lineID *uuid.UUID, old []*ent.ServiceLine) error {
	if roleID == nil {
		return nil
	}
	role, err := serviceRoles(db, itemID).Where(equipmentrole.ID(*roleID)).Only(ctx)
	if err != nil {
		return err
	}
	wasUsed := lineID != nil && slices.ContainsFunc(old, func(v *ent.ServiceLine) bool {
		return v.ID == *lineID && v.RoleID != nil && *v.RoleID == role.ID
	})
	if role.Retired && !wasUsed {
		return fmt.Errorf("%w: select an active component role", garage.ErrServiceInput)
	}
	if role.Component != def.Component ||
		(role.Position != "" && len(def.Positions) > 0 && !slices.Contains(def.Positions, role.Position)) {
		return fmt.Errorf("%w: operation %q does not apply to this role", garage.ErrServiceInput, def.Key)
	}
	return nil
}

func writeServiceLines(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, parent serviceParent, lines []ServiceLineInput, total *int64, replaceReceipts bool) error {
	old, err := tx.ServiceLine.Query().Where(parent.lines()).Order(ent.Asc(serviceline.FieldLineOrder)).All(ctx)
	if err != nil {
		return err
	}
	submitted := len(lines)
	if !replaceReceipts {
		lines, err = retainReceiptLines(lines, old)
		if err != nil {
			return err
		}
	}
	if len(lines) > 100 {
		return fmt.Errorf("%w: add at most 100 service lines", garage.ErrServiceInput)
	}
	keep, err := validateLineEdits(old, lines)
	if err != nil {
		return err
	}
	if len(old) != len(keep) {
		if err := guardInstallationLines(ctx, tx.Client(), parent.lines(), serviceline.IDNotIn(keep...)); err != nil {
			return err
		}
	}
	if _, err := tx.ServiceLine.Delete().Where(parent.lines(), serviceline.IDNotIn(keep...)).Exec(ctx); err != nil {
		return err
	}
	// Move retained rows out of the new order's range before placing them.
	if len(keep) > 0 {
		if _, err := tx.ServiceLine.Update().Where(serviceline.IDIn(keep...)).AddLineOrder(100).Save(ctx); err != nil {
			return err
		}
	}
	w := lineWriter{ctx: ctx, tx: tx, gid: gid, itemID: itemID, parent: parent, old: old, seen: make(map[lineTarget]bool)}
	for i, line := range lines {
		if err := w.write(i, line); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
	}
	if err := w.totals.Validate(total); err != nil {
		return err
	}
	return writeReceiptRelations(ctx, tx, parent, lines, submitted)
}

func validateLineEdits(old []*ent.ServiceLine, lines []ServiceLineInput) ([]uuid.UUID, error) {
	byID := make(map[uuid.UUID]*ent.ServiceLine, len(old))
	for _, row := range old {
		byID[row.ID] = row
	}
	keep := make([]uuid.UUID, 0, len(old))
	for _, line := range lines {
		if line.LineID == nil {
			continue
		}
		saved := byID[*line.LineID]
		if saved == nil || saved.OperationKey != line.OperationKey || saved.OperationRevision != line.OperationRevision ||
			!sameRole(saved.RoleID, line.RoleID) {
			return nil, ErrServiceRevision
		}
		delete(byID, *line.LineID)
		keep = append(keep, *line.LineID)
	}
	return keep, nil
}

func sameRole(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

type lineTarget struct {
	operation string
	role      uuid.UUID
}

type lineWriter struct {
	ctx         context.Context
	tx          *ent.Tx
	gid, itemID uuid.UUID
	parent      serviceParent
	old         []*ent.ServiceLine
	seen        map[lineTarget]bool
	totals      garage.ServiceLineTotals
}

func (w *lineWriter) write(order int, line ServiceLineInput) error {
	detail, receipt := garage.ReceiptDetailByKey(line.OperationKey)
	var def garage.OperationDefinition
	var rev *uuid.UUID
	var rawDef string
	var err error
	if receipt {
		def = detail.OperationDefinition
		if err := validateReceiptLine(detail, line); err != nil {
			return err
		}
	} else {
		def, rev, rawDef, err = serviceOperationForLine(w.ctx, w.tx.Client(), w.gid, line, w.old)
	}
	if err != nil {
		return err
	}
	if err := def.ValidateAnswers(line.Answers); err != nil {
		return err
	}
	if err := checkServiceRole(w.ctx, w.tx.Client(), w.itemID, def, line.RoleID, line.LineID, w.old); err != nil {
		return err
	}
	if !garage.ServiceText(line.Notes, 1500, false) {
		return garage.ErrServiceInput
	}
	if !receipt && def.Component != "shop_labor" && def.Component != "shop_fee" {
		key := lineTarget{operation: def.Component + "/" + def.Effect, role: uuid.Nil}
		if line.RoleID != nil {
			key.role = *line.RoleID
		}
		if w.seen[key] {
			return fmt.Errorf("%w: use distinct component roles for repeated work", garage.ErrServiceInput)
		}
		w.seen[key] = true
	}
	amount, err := line.Total()
	if err != nil {
		return err
	}
	w.totals.Add(line.OperationKey, amount)
	if line.LineID != nil {
		return w.update(order, line, amount)
	}
	if rawDef == "" {
		raw, err := json.Marshal(def)
		if err != nil {
			return err
		}
		rawDef = string(raw)
	}
	rawAnswers, err := json.Marshal(serviceAnswers(line.Answers))
	if err != nil {
		return err
	}
	return w.tx.ServiceLine.Create().SetNillableVisitID(w.parent.visit).SetNillableHistoricalEventID(w.parent.history).
		SetNillableRoleID(line.RoleID).SetNillableCustomRevisionID(rev).SetLineOrder(order).
		SetOperationKey(def.Key).SetOperationRevision(def.Revision).SetDefinition(rawDef).SetAnswers(string(rawAnswers)).
		SetAction(def.Action).SetEffect(def.Effect).SetCategory(def.Category).SetFollowUp(line.FollowUp).SetNotes(line.Notes).
		SetNillableAmountMinor(amount).SetNillablePartsMinor(line.PartsMinor).SetNillableLaborMinor(line.LaborMinor).
		SetNillableDiscountMinor(line.DiscountMinor).Exec(w.ctx)
}

func (w *lineWriter) update(order int, line ServiceLineInput, amount *int64) error {
	raw, err := json.Marshal(serviceAnswers(line.Answers))
	if err != nil {
		return err
	}
	update := w.tx.ServiceLine.UpdateOneID(*line.LineID).SetLineOrder(order).SetAnswers(string(raw)).
		SetFollowUp(line.FollowUp).SetNotes(line.Notes)
	if line.PartsMinor == nil {
		update.ClearPartsMinor()
	} else {
		update.SetPartsMinor(*line.PartsMinor)
	}
	if line.LaborMinor == nil {
		update.ClearLaborMinor()
	} else {
		update.SetLaborMinor(*line.LaborMinor)
	}
	if line.DiscountMinor == nil {
		update.ClearDiscountMinor()
	} else {
		update.SetDiscountMinor(*line.DiscountMinor)
	}
	if amount == nil {
		update.ClearAmountMinor()
	} else {
		update.SetAmountMinor(*amount)
	}
	return update.Exec(w.ctx)
}

func readServiceLines(ctx context.Context, db *ent.Client, p serviceParent) ([]ServiceLineView, error) {
	rows, err := db.ServiceLine.Query().Where(p.lines()).Order(ent.Asc(serviceline.FieldLineOrder)).All(ctx)
	if err != nil {
		return nil, err
	}
	return mapServiceLines(rows)
}

func mapServiceLines(rows []*ent.ServiceLine) ([]ServiceLineView, error) {
	out := make([]ServiceLineView, 0, len(rows))
	for _, row := range rows {
		def, err := decodeServiceDefinition(row.Definition)
		if err != nil {
			return nil, err
		}
		if def.Fields == nil {
			def.Fields = []garage.ServiceField{}
		}
		answers := make(map[string]garage.ServiceAnswer)
		if err := json.Unmarshal([]byte(row.Answers), &answers); err != nil {
			return nil, err
		}
		out = append(out, ServiceLineView{ID: row.ID, Order: row.LineOrder, Definition: def, LineKind: serviceLineKind(row.OperationKey), RelatedLineID: row.RelatedLineID, ServiceLineInput: ServiceLineInput{
			OperationKey: row.OperationKey, OperationRevision: row.OperationRevision, RoleID: row.RoleID,
			Answers: serviceAnswers(answers), FollowUp: row.FollowUp, Notes: row.Notes,
			ServiceBreakdown: garage.ServiceBreakdown{AmountMinor: row.AmountMinor, PartsMinor: row.PartsMinor,
				LaborMinor: row.LaborMinor, DiscountMinor: row.DiscountMinor},
		}})
	}
	return out, nil
}

func serviceAnswers(answers map[string]garage.ServiceAnswer) map[string]garage.ServiceAnswer {
	if answers == nil {
		return map[string]garage.ServiceAnswer{}
	}
	return answers
}
