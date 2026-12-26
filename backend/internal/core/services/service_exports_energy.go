package services

import (
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

const energyArchiveVersion = 15

var energyArchiveTables = []tableSpec{
	{
		name: garageenergyevent.Table, firstVersion: energyArchiveVersion, pkCol: "id",
		scope: scheduleItemScope,
		fkCols: map[string]string{
			garageenergyevent.FieldEntityID: entitiesTable, garageenergyevent.FieldExpenseID: garageexpense.Table,
			garageenergyevent.FieldReadingID: usagereading.Table,
		},
	},
}
