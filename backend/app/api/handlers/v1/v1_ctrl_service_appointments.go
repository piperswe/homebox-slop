package v1

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

const (
	appointmentsPath = "/entities/{id}/appointments"
	appointmentPath  = appointmentsPath + "/{recordId}"
)

// HandleGarageReminderStatus godoc
//
//	@Summary	Garage reminder health and restore review status
//	@Tags		Garage
//	@Success	200	{object}	repo.GarageReminderStatus
//	@Router		/v1/garage/reminders [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageReminderStatus() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.GarageReminderStatus, error) {
		status, err := ctrl.svc.Garage.ReminderStatus(services.NewContext(r.Context()))
		return status, serviceError(err)
	}, http.StatusOK))
}

// HandleServiceAppointments godoc
//
//	@Summary	List service appointments
//	@Tags		Garage
//	@Param		id		path		string	true	"Item ID"
//	@Param		cursor	query		string	false	"Appointment cursor"
//	@Param		limit	query		int		false	"Page size"
//	@Success	200		{object}	repo.ServiceAppointmentPage
//	@Router		/v1/entities/{id}/appointments [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleServiceAppointments() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.ServiceAppointmentPage, error) {
		itemID, err := usagePathID(r, "id")
		if err != nil {
			return repo.ServiceAppointmentPage{}, serviceError(err)
		}
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.ServiceAppointmentPage{}, serviceError(err)
		}
		page, err := ctrl.svc.Garage.ServiceAppointments(services.NewContext(r.Context()), itemID, cursor, limit, time.Now())
		return page, serviceError(err)
	}, http.StatusOK))
}

// HandleServiceAppointment godoc
//
//	@Summary	Get a service appointment
//	@Tags		Garage
//	@Param		id			path		string	true	"Item ID"
//	@Param		recordId	path		string	true	"Appointment ID"
//	@Success	200			{object}	repo.ServiceAppointmentView
//	@Router		/v1/entities/{id}/appointments/{recordId} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleServiceAppointment() errchain.HandlerFunc {
	return serviceEndpoint(appointmentPath, false, http.StatusOK,
		func(auth services.Context, item, id uuid.UUID, _ struct{}, now time.Time) (repo.ServiceAppointmentView, error) {
			return ctrl.svc.Garage.ServiceAppointment(auth, item, id, now)
		})
}

// HandleCreateServiceAppointment godoc
//
//	@Summary	Book service against current occurrences
//	@Tags		Garage
//	@Param		id		path		string							true	"Item ID"
//	@Param		payload	body		repo.ServiceAppointmentUpdate	true	"Appointment details and targets"
//	@Success	201		{object}	repo.ServiceAppointmentView
//	@Router		/v1/entities/{id}/appointments [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateServiceAppointment() errchain.HandlerFunc {
	return serviceEndpoint(appointmentsPath, true, http.StatusCreated, ctrl.svc.Garage.SaveServiceAppointment)
}

// HandleUpdateServiceAppointment godoc
//
//	@Summary	Reschedule or change a service appointment
//	@Tags		Garage
//	@Param		id			path		string							true	"Item ID"
//	@Param		recordId	path		string							true	"Appointment ID"
//	@Param		payload		body		repo.ServiceAppointmentUpdate	true	"Appointment details and targets"
//	@Success	200			{object}	repo.ServiceAppointmentView
//	@Router		/v1/entities/{id}/appointments/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateServiceAppointment() errchain.HandlerFunc {
	return serviceEndpoint(appointmentPath, true, http.StatusOK, ctrl.svc.Garage.SaveServiceAppointment)
}

// HandleCancelServiceAppointment godoc
//
//	@Summary	Cancel a service appointment
//	@Tags		Garage
//	@Param		id			path		string				true	"Item ID"
//	@Param		recordId	path		string				true	"Appointment ID"
//	@Param		payload		body		repo.ServiceCommand	true	"Revision and request key"
//	@Success	200			{object}	repo.ServiceAppointmentView
//	@Router		/v1/entities/{id}/appointments/{recordId}/cancel [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCancelServiceAppointment() errchain.HandlerFunc {
	return serviceEndpoint(appointmentPath, true, http.StatusOK, ctrl.svc.Garage.CancelServiceAppointment)
}

// HandleCompleteServiceAppointment godoc
//
//	@Summary	Complete a booked appointment with the actual visit and performed targets
//	@Tags		Garage
//	@Param		id			path		string								true	"Item ID"
//	@Param		recordId	path		string								true	"Appointment ID"
//	@Param		payload		body		repo.ServiceAppointmentCompletion	true	"Actual service and performed targets"
//	@Success	200			{object}	repo.ServiceVisit
//	@Router		/v1/entities/{id}/appointments/{recordId}/complete [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCompleteServiceAppointment() errchain.HandlerFunc {
	return ctrl.completeServiceAppointment(false)
}

// HandlePreviewServiceAppointmentCompletion godoc
//
//	@Summary	Preview completing a booked appointment
//	@Tags		Garage
//	@Param		id			path		string								true	"Item ID"
//	@Param		recordId	path		string								true	"Appointment ID"
//	@Param		payload		body		repo.ServiceAppointmentCompletion	true	"Actual service and performed targets"
//	@Success	200			{object}	repo.ServiceVisit
//	@Router		/v1/entities/{id}/appointments/{recordId}/complete/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePreviewServiceAppointmentCompletion() errchain.HandlerFunc {
	return ctrl.completeServiceAppointment(true)
}

func (ctrl *V1Controller) completeServiceAppointment(preview bool) errchain.HandlerFunc {
	return serviceEndpoint(appointmentPath, true, http.StatusOK,
		func(auth services.Context, item, id uuid.UUID, input repo.ServiceAppointmentCompletion, now time.Time) (repo.ServiceVisit, error) {
			return ctrl.svc.Garage.CompleteServiceAppointment(auth, item, id, input, preview, now)
		})
}
