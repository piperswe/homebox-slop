package services

import (
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagevaluationpoint"
)

const ownershipArchiveVersion = 14

var ownershipArchiveTables = []tableSpec{
	{
		name: garageexpense.Table, firstVersion: ownershipArchiveVersion, scope: "group_id = ?", pkCol: "id",
		groupCols: []string{garageexpense.FieldGroupID}, currencyFK: garageexpense.FieldCollectionCurrency, fkCols: map[string]string{
			garageexpense.FieldEntityID: entitiesTable, garageexpense.FieldAttachmentID: attachmentsTable, garageexpense.FieldCreditVisitID: serviceVisitTable, garageexpense.FieldPurchaseItemID: entitiesTable,
		},
	},
	{
		name: garagevaluationpoint.Table, firstVersion: ownershipArchiveVersion, scope: "group_id = ?", pkCol: "id",
		groupCols: []string{garagevaluationpoint.FieldGroupID}, currencyFK: garagevaluationpoint.FieldCurrency, fkCols: map[string]string{garagevaluationpoint.FieldEntityID: entitiesTable},
	},
}
