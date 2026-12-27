package v1

import (
	"net/http"
	"time"

	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// HandleGarageConnectorDiagnosticConfirm godoc
//
//	@Summary	Confirm a stored-code draft as an observation on an existing issue
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string								true	"Vehicle item ID"
//	@Param		draftId	path		string								true	"Diagnostic draft ID"
//	@Param		body	body		repo.ConnectorDiagnosticApproval	true	"Existing issue and explicit review approval"
//	@Success	201		{object}	repo.ConnectorDiagnosticConfirmation
//	@Router		/v1/entities/{id}/connector-drafts/{draftId}/confirm [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageConnectorDiagnosticConfirm() errchain.HandlerFunc {
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		itemID, err := usagePathID(r, "id")
		if err != nil {
			return connectorError(garage.ErrConnectorInput)
		}
		draftID, err := usagePathID(r, "draftId")
		if err != nil {
			return connectorError(garage.ErrConnectorInput)
		}
		input, err := readConnectorBody[repo.ConnectorDiagnosticApproval](w, r)
		if err != nil {
			return err
		}
		out, err := ctrl.svc.Garage.ConfirmConnectorDiagnostic(services.NewContext(r.Context()), itemID, draftID, input, time.Now())
		if err != nil {
			return connectorError(err)
		}
		return server.JSON(w, http.StatusCreated, out)
	})
}
