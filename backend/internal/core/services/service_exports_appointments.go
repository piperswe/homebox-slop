package services

import (
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
)

const appointmentArchiveVersion = 8

const serviceAppointmentTable = "service_appointments"

var appointmentArchiveTables = []tableSpec{
	{
		name: serviceAppointmentTable, firstVersion: appointmentArchiveVersion, pkCol: "id",
		scope:  scheduleItemScope,
		fkCols: map[string]string{maintenanceentry.FieldEntityID: entitiesTable, "entry_id": maintenanceArchiveTable},
	},
	{
		name: serviceappointmenttarget.Table, firstVersion: appointmentArchiveVersion, pkCol: "id",
		scope: "appointment_id IN (SELECT a.id FROM service_appointments a JOIN entities e ON e.id = a.entity_id WHERE e.group_entities = ?)",
		fkCols: map[string]string{
			"appointment_id": serviceAppointmentTable, serviceappointmenttarget.FieldScheduleRevisionID: scheduleRevisionTable,
			"baseline_line_id": serviceline.Table, "context_id": scheduleContextTable,
			"condition_report_id": scheduleReportTable, "wheel_measurement_id": wheelMeasurementTable, "performed_line_id": serviceline.Table,
		},
	},
}
