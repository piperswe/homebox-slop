package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceinvoicedetail"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
)

func serviceLineKind(key string) string {
	if garage.IsReceiptDetail(key) {
		return "receipt"
	}
	return "operation"
}

func validateReceiptLine(detail garage.ReceiptDetail, line ServiceLineInput) error {
	if line.OperationRevision != detail.Revision || line.RoleID != nil || line.Stock != nil ||
		len(line.PartActions) > 0 || line.PhysicalTarget != nil || line.FollowUp {
		return fmt.Errorf("%w: invalid receipt detail or service action", garage.ErrServiceInput)
	}
	return detail.ValidateReceipt(line.Answers, line.ServiceBreakdown)
}

func retainReceiptLines(lines []ServiceLineInput, old []*ent.ServiceLine) ([]ServiceLineInput, error) {
	seen := make(map[uuid.UUID]bool, len(lines))
	newReceipt := false
	for _, line := range lines {
		if line.LineID != nil {
			seen[*line.LineID] = true
		} else if garage.IsReceiptDetail(line.OperationKey) {
			newReceipt = true
		}
	}
	for _, row := range old {
		if seen[row.ID] || !garage.IsReceiptDetail(row.OperationKey) {
			continue
		}
		if newReceipt {
			return nil, fmt.Errorf("%w: send the lineId for existing receipt details or set replaceReceiptLines to replace the list", garage.ErrServiceInput)
		}
		mapped, err := mapServiceLines([]*ent.ServiceLine{row})
		if err != nil {
			return nil, err
		}
		line := mapped[0].ServiceLineInput
		line.LineID = &row.ID
		lines = append(lines, line)
	}
	return lines, nil
}

func writeReceiptRelations(ctx context.Context, tx *ent.Tx, parent serviceParent, lines []ServiceLineInput, submitted int) error {
	needsRelations := false
	for _, line := range lines {
		needsRelations = needsRelations || line.RelatedLine != nil
	}
	if !needsRelations {
		found, err := tx.ServiceLine.Query().Where(parent.lines(), serviceline.RelatedLineIDNotNil()).Exist(ctx)
		if err != nil || !found {
			return err
		}
	}
	rows, err := tx.ServiceLine.Query().Where(parent.lines()).Order(ent.Asc(serviceline.FieldLineOrder)).All(ctx)
	if err != nil {
		return err
	}
	for index, line := range lines {
		if line.RelatedLine == nil {
			continue
		}
		change := tx.ServiceLine.UpdateOneID(rows[index].ID)
		if line.RelatedLine.Index == nil {
			change.ClearRelatedLineID()
			rows[index].RelatedLineID = nil
		} else {
			target := *line.RelatedLine.Index
			if target < 0 || target >= submitted || target == index {
				return fmt.Errorf("%w: choose a different line on this record", garage.ErrServiceInput)
			}
			rows[index].RelatedLineID = &rows[target].ID
			change.SetRelatedLineID(rows[target].ID)
		}
		if err := change.Exec(ctx); err != nil {
			return err
		}
	}
	return validateReceiptRelations(rows)
}

func validateReceiptRelations(rows []*ent.ServiceLine) error {
	byID := make(map[uuid.UUID]*ent.ServiceLine, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, row := range rows {
		seen := map[uuid.UUID]bool{row.ID: true}
		child := row
		for child.RelatedLineID != nil {
			parent := byID[*child.RelatedLineID]
			if parent == nil {
				return fmt.Errorf("%w: related line for %s must belong to the same record", garage.ErrServiceInput, row.OperationKey)
			}
			if seen[parent.ID] || len(seen) > maxReceiptRelationshipDepth {
				return fmt.Errorf("%w: circular or deeply nested relationship for %s", garage.ErrServiceInput, row.OperationKey)
			}
			if child.OperationKey == "receipt.core_return" && parent.OperationKey != "receipt.core_charge" {
				return fmt.Errorf("%w: link a core return to its charge", garage.ErrServiceInput)
			}
			if isPricedServicePackage(parent.OperationKey) && (row.AmountMinor != nil && parent.AmountMinor != nil ||
				isPricedServicePackage(child.OperationKey)) {
				return fmt.Errorf("%w: itemize a package or enter one package price", garage.ErrServiceInput)
			}
			seen[parent.ID] = true
			child = parent
		}
	}
	return nil
}

const maxReceiptRelationshipDepth = 4

func isPricedServicePackage(key string) bool {
	return key == "vehicle.service" || key == "receipt.part_kit"
}

type InvoiceReceiptInput struct {
	Key     string                          `json:"key"`
	Answers map[string]garage.ServiceAnswer `json:"answers"`
	Notes   string                          `json:"notes"`
}

type InvoiceReceiptView struct {
	InvoiceReceiptInput
	Definition garage.OperationDefinition `json:"definition"`
}

func writeInvoiceDetails(ctx context.Context, tx *ent.Tx, invoice uuid.UUID, input *[]InvoiceReceiptInput) error {
	if input == nil {
		return nil
	}
	if len(*input) > 100 {
		return fmt.Errorf("%w: add at most 100 invoice details", garage.ErrServiceInput)
	}
	if _, err := tx.ServiceInvoiceDetail.Delete().Where(serviceinvoicedetail.InvoiceID(invoice)).Exec(ctx); err != nil {
		return err
	}
	for index, line := range *input {
		detail, ok := garage.ReceiptDetailByKey(line.Key)
		if !ok || !detail.InvoiceWide || !garage.ServiceText(line.Notes, 1500, false) {
			return fmt.Errorf("%w: invalid invoice detail", garage.ErrServiceInput)
		}
		if err := detail.ValidateReceipt(line.Answers, garage.ServiceBreakdown{}); err != nil {
			return err
		}
		definition, err := json.Marshal(detail.OperationDefinition)
		if err != nil {
			return err
		}
		answers, err := json.Marshal(serviceAnswers(line.Answers))
		if err != nil {
			return err
		}
		if err := tx.ServiceInvoiceDetail.Create().SetInvoiceID(invoice).SetLineOrder(index).SetDefinition(string(definition)).
			SetAnswers(string(answers)).SetNotes(line.Notes).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

func readInvoiceDetails(ctx context.Context, db *ent.Client, invoice uuid.UUID) ([]InvoiceReceiptView, error) {
	rows, err := db.ServiceInvoiceDetail.Query().Where(serviceinvoicedetail.InvoiceID(invoice)).
		Order(ent.Asc(serviceinvoicedetail.FieldLineOrder)).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) > 100 {
		return nil, garage.ErrServiceInput
	}
	out := make([]InvoiceReceiptView, 0, len(rows))
	for _, row := range rows {
		def, err := decodeServiceDefinition(row.Definition)
		if err != nil {
			return nil, err
		}
		detail, ok := garage.ReceiptDetailByKey(def.Key)
		if !ok || !detail.InvoiceWide || !reflect.DeepEqual(detail.OperationDefinition, def) ||
			!garage.ServiceText(row.Notes, 1500, false) {
			return nil, garage.ErrServiceInput
		}
		line := InvoiceReceiptInput{Key: def.Key, Notes: row.Notes}
		if err := json.Unmarshal([]byte(row.Answers), &line.Answers); err != nil {
			return nil, err
		}
		line.Answers = serviceAnswers(line.Answers)
		if err := detail.ValidateReceipt(line.Answers, garage.ServiceBreakdown{}); err != nil {
			return nil, err
		}
		out = append(out, InvoiceReceiptView{InvoiceReceiptInput: line, Definition: def})
	}
	return out, nil
}
