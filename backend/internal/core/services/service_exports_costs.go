package services

import (
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagevaluationpoint"
)

const costArchiveVersion = 14

var costArchiveTables = []tableSpec{
	{
		name: garageexpense.Table, firstVersion: costArchiveVersion, scope: garageExportGroupScope, pkCol: "id",
		groupCols: []string{garageexpense.FieldGroupID}, currencyFK: garageexpense.FieldCollectionCurrency, fkCols: map[string]string{
			garageexpense.FieldEntityID: entitiesTable, garageexpense.FieldAttachmentID: attachmentsTable, garageexpense.FieldCreditVisitID: serviceVisitTable, garageexpense.FieldPurchaseItemID: entitiesTable,
			garageexpense.FieldProjectID:      projectArchiveTable,
			garageexpense.FieldCoverageTermID: coverageTermTable,
			garageexpense.FieldRenewalTermID:  renewalTermTable,
		},
	},
	{
		name: garagevaluationpoint.Table, firstVersion: costArchiveVersion, scope: garageExportGroupScope, pkCol: "id",
		groupCols: []string{garagevaluationpoint.FieldGroupID}, currencyFK: garagevaluationpoint.FieldCurrency, fkCols: map[string]string{garagevaluationpoint.FieldEntityID: entitiesTable},
	},
}
