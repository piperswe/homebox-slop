package v1

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// HandleInstallations godoc
//
//	@Summary	Item installation history
//	@Tags		Garage
//	@Param		id		path		string	true	"Host or component item UUID"
//	@Param		cursor	query		string	false	"Next cursor"
//	@Param		limit	query		int		false	"Page size"
//	@Success	200		{object}	repo.InstallationPage
//	@Router		/v1/entities/{id}/installations [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleInstallations() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.InstallationPage, error) {
		id, err := usagePathID(r, "id")
		if err != nil {
			return repo.InstallationPage{}, serviceError(err)
		}
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.InstallationPage{}, serviceError(err)
		}
		out, err := ctrl.svc.Garage.Installations(services.NewContext(r.Context()), id, cursor, limit)
		return out, serviceError(err)
	}, http.StatusOK))
}

// HandleInstallationChange godoc
//
//	@Summary	Apply an installation change
//	@Tags		Garage
//	@Accept		json
//	@Param		command	body		repo.InstallationCommandInput	true	"Single change, batch, or undo"
//	@Success	200		{object}	repo.InstallationActionView
//	@Router		/v1/garage/installations [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleInstallationChange() errchain.HandlerFunc {
	return ctrl.installationCommand(false)
}

// HandleInstallationPreview godoc
//
//	@Summary	Preview an installation change
//	@Tags		Garage
//	@Accept		json
//	@Param		command	body		repo.InstallationCommandInput	true	"Single change, batch, or undo"
//	@Success	200		{object}	repo.InstallationActionView
//	@Router		/v1/garage/installations/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleInstallationPreview() errchain.HandlerFunc {
	return ctrl.installationCommand(true)
}

func (ctrl *V1Controller) installationCommand(preview bool) errchain.HandlerFunc {
	return serviceEndpoint("", true, http.StatusOK, func(ctx services.Context, _, _ uuid.UUID, in repo.InstallationCommandInput, now time.Time) (repo.InstallationActionView, error) {
		return ctrl.svc.Garage.ChangeInstallations(ctx, in, preview, now)
	})
}

// HandleComponents godoc
//
//	@Summary	List component provenance, spares and physical locations
//	@Tags		Garage
//	@Param		id		path		string	true	"Host or component item UUID"
//	@Param		cursor	query		string	false	"Next cursor"
//	@Param		limit	query		int		false	"Page size"
//	@Success	200		{object}	repo.ComponentPage
//	@Router		/v1/entities/{id}/components [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleComponents() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.ComponentPage, error) {
		id, err := usagePathID(r, "id")
		if err != nil {
			return repo.ComponentPage{}, serviceError(err)
		}
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.ComponentPage{}, serviceError(err)
		}
		out, err := ctrl.svc.Garage.Components(services.NewContext(r.Context()), id, cursor, limit)
		return out, serviceError(err)
	}, http.StatusOK))
}

// HandleSaveComponent godoc
//
//	@Summary	Record physical component provenance
//	@Tags		Garage
//	@Accept		json
//	@Param		id			path		string				true	"Component item UUID"
//	@Param		component	body		repo.ComponentInput	true	"Component details and prior measured usage"
//	@Success	200			{object}	repo.ComponentView
//	@Router		/v1/entities/{id}/components [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleSaveComponent() errchain.HandlerFunc {
	return serviceEndpoint("{id}", true, http.StatusOK, func(ctx services.Context, item, _ uuid.UUID, in repo.ComponentInput, now time.Time) (repo.ComponentView, error) {
		return ctrl.svc.Garage.SaveComponent(ctx, item, in, now)
	})
}

// HandleComponentUsage godoc
//
//	@Summary	Calculate confirmed usage while a component was mounted
//	@Tags		Garage
//	@Param		id			path		string	true	"Component item UUID"
//	@Param		dimension	query		string	true	"Usage dimension"
//	@Param		unit		query		string	true	"Display unit"
//	@Param		measure		query		string	false	"Exact meter name when several meters share a dimension"
//	@Success	200			{object}	repo.MountedUsageView
//	@Router		/v1/entities/{id}/installations/usage [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleComponentUsage() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.MountedUsageView, error) {
		id, err := usagePathID(r, "id")
		if err != nil {
			return repo.MountedUsageView{}, serviceError(err)
		}
		q := r.URL.Query()
		out, err := ctrl.svc.Garage.ComponentUsage(services.NewContext(r.Context()), id,
			garage.Dimension(q.Get("dimension")), q.Get("measure"), q.Get("unit"), time.Now())
		return out, serviceError(err)
	}, http.StatusOK))
}

// HandleComponentCompatibility godoc
//
//	@Summary	List directional compatibility evidence for a component
//	@Tags		Garage
//	@Param		id		path		string	true	"Component item UUID"
//	@Param		cursor	query		string	false	"Next cursor"
//	@Param		limit	query		int		false	"Page size"
//	@Success	200		{object}	repo.CompatibilityPage
//	@Router		/v1/entities/{id}/components/compatibility [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleComponentCompatibility() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.CompatibilityPage, error) {
		id, err := usagePathID(r, "id")
		if err != nil {
			return repo.CompatibilityPage{}, serviceError(err)
		}
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.CompatibilityPage{}, serviceError(err)
		}
		out, err := ctrl.svc.Garage.ComponentCompatibility(services.NewContext(r.Context()), id, cursor, limit)
		return out, serviceError(err)
	}, http.StatusOK))
}

// HandleCreateCompatibility godoc
//
//	@Summary	Record directional compatibility evidence
//	@Tags		Garage
//	@Accept		json
//	@Param		id			path		string					true	"Component item UUID"
//	@Param		evidence	body		repo.CompatibilityInput	true	"Destination and evidence"
//	@Success	200			{object}	repo.CompatibilityView
//	@Router		/v1/entities/{id}/components/compatibility [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateCompatibility() errchain.HandlerFunc {
	return ctrl.compatibilityCommand("{id}")
}

// HandleEditCompatibility godoc
//
//	@Summary	Correct directional compatibility evidence
//	@Tags		Garage
//	@Accept		json
//	@Param		id			path		string					true	"Component item UUID"
//	@Param		recordId	path		string					true	"Evidence UUID"
//	@Param		evidence	body		repo.CompatibilityInput	true	"Corrected evidence"
//	@Success	200			{object}	repo.CompatibilityView
//	@Router		/v1/entities/{id}/components/compatibility/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEditCompatibility() errchain.HandlerFunc {
	return ctrl.compatibilityCommand("{id}/{recordId}")
}

func (ctrl *V1Controller) compatibilityCommand(path string) errchain.HandlerFunc {
	return serviceEndpoint(path, true, http.StatusOK, func(ctx services.Context, item, id uuid.UUID, in repo.CompatibilityInput, now time.Time) (repo.CompatibilityView, error) {
		return ctrl.svc.Garage.SaveCompatibility(ctx, item, id, in, now)
	})
}

// HandleComponentWork godoc
//
//	@Summary	Read a physical component's service operations across hosts
//	@Tags		Garage
//	@Param		id		path		string	true	"Component item UUID"
//	@Param		cursor	query		string	false	"Next cursor"
//	@Param		limit	query		int		false	"Page size"
//	@Success	200		{object}	repo.ComponentWorkPage
//	@Router		/v1/entities/{id}/components/work [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleComponentWork() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.ComponentWorkPage, error) {
		id, err := usagePathID(r, "id")
		if err != nil {
			return repo.ComponentWorkPage{}, serviceError(err)
		}
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.ComponentWorkPage{}, serviceError(err)
		}
		out, err := ctrl.svc.Garage.ComponentWork(services.NewContext(r.Context()), id, cursor, limit)
		return out, serviceError(err)
	}, http.StatusOK))
}
