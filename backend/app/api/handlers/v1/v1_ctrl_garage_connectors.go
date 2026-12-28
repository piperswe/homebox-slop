package v1

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

func connectorError(err error) error {
	switch {
	case err == nil, ent.IsNotFound(err):
		return err
	case errors.Is(err, repo.ErrConnectorUnauthorized):
		return validate.NewRequestError(err, http.StatusUnauthorized)
	case errors.Is(err, repo.ErrConnectorForbidden):
		return validate.NewRequestError(err, http.StatusForbidden)
	case errors.Is(err, repo.ErrConnectorLimit):
		return validate.NewRequestError(err, http.StatusTooManyRequests)
	case errors.Is(err, repo.ErrConnectorCapacity), errors.Is(err, repo.ErrConnectorConflict),
		errors.Is(err, repo.ErrGarageRequestConflict), errors.Is(err, repo.ErrGarageDisabled),
		errors.Is(err, repo.ErrGarageIdentity), errors.Is(err, repo.ErrGarageEmergencyStop), errors.Is(err, repo.ErrVehicleIneligible):
		return validate.NewRequestError(err, http.StatusConflict)
	case errors.Is(err, garage.ErrConnectorInput), errors.Is(err, garage.ErrUsageInput), errors.Is(err, garage.ErrIssueInput):
		return validate.NewRequestError(garage.ErrConnectorInput, http.StatusBadRequest)
	default:
		// Log a diagnostic class without including query, credential, or payload details.
		var postgres interface{ SQLState() string }
		if errors.As(err, &postgres) {
			return fmt.Errorf("connector request failed (SQLSTATE %s)", postgres.SQLState())
		}
		var sqlite interface{ Code() int }
		if errors.As(err, &sqlite) {
			return fmt.Errorf("connector request failed (database code %d)", sqlite.Code())
		}
		return fmt.Errorf("connector request failed (%T)", err)
	}
}

func connectorBodyError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return validate.NewRequestError(garage.ErrConnectorInput, http.StatusRequestEntityTooLarge)
	}
	return connectorError(garage.ErrConnectorInput)
}

func readConnectorBody[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var body T
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		return body, validate.NewRequestError(garage.ErrConnectorInput, http.StatusUnsupportedMediaType)
	}
	const maximumBodyBytes = 4096
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maximumBodyBytes))
	d.DisallowUnknownFields()
	if err := d.Decode(&body); err != nil {
		return body, connectorBodyError(err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return body, connectorBodyError(err)
	}
	return body, nil
}

// HandleGarageConnectors godoc
//
//	@Summary	List an item's connector grants and pending drafts
//	@Tags		Garage
//	@Produce	json
//	@Param		id	path		string	true	"Vehicle item ID"
//	@Success	200	{object}	repo.ConnectorView
//	@Router		/v1/entities/{id}/connectors [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageConnectors() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, itemID uuid.UUID) (repo.ConnectorView, error) {
		if itemID == uuid.Nil {
			return repo.ConnectorView{}, &ent.NotFoundError{}
		}
		view, err := ctrl.svc.Garage.Connectors(services.NewContext(r.Context()), itemID, time.Now())
		return view, connectorError(err)
	}, http.StatusOK))
}

// HandleGarageConnectorIssue godoc
//
//	@Summary	Consent to a scoped connector grant and reveal its secret once
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Vehicle item ID"
//	@Param		body	body		repo.ConnectorGrantInput	true	"Scopes, target, consent and expiry"
//	@Success	201		{object}	repo.ConnectorGrantIssued
//	@Router		/v1/entities/{id}/connectors [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageConnectorIssue() errchain.HandlerFunc {
	return ctrl.issueConnector(false)
}

// HandleGarageConnectorRotate godoc
//
//	@Summary	Replace a connector secret with the same scope
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Vehicle item ID"
//	@Param		connectorId	path		string						true	"Connector grant ID"
//	@Param		body		body		repo.ConnectorGrantInput	true	"Existing scopes, explicit consent and new expiry"
//	@Success	201			{object}	repo.ConnectorGrantIssued
//	@Router		/v1/entities/{id}/connectors/{connectorId}/rotate [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageConnectorRotate() errchain.HandlerFunc {
	return ctrl.issueConnector(true)
}

func (ctrl *V1Controller) issueConnector(rotate bool) errchain.HandlerFunc {
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		itemID, err := usagePathID(r, "id")
		if err != nil {
			return connectorError(garage.ErrConnectorInput)
		}
		var rotateID uuid.UUID
		if rotate {
			rotateID, err = usagePathID(r, "connectorId")
			if err != nil {
				return connectorError(garage.ErrConnectorInput)
			}
		}
		input, err := readConnectorBody[repo.ConnectorGrantInput](w, r)
		if err != nil {
			return err
		}
		grant, err := ctrl.svc.Garage.IssueConnectorGrant(services.NewContext(r.Context()), itemID, rotateID, input, time.Now())
		if err != nil {
			return connectorError(err)
		}
		return server.JSON(w, http.StatusCreated, grant)
	})
}

// HandleGarageConnectorRevoke godoc
//
//	@Summary	Disconnect a connector and revoke its active secret
//	@Tags		Garage
//	@Param		id			path	string	true	"Vehicle item ID"
//	@Param		connectorId	path	string	true	"Connector grant ID"
//	@Success	204
//	@Router		/v1/entities/{id}/connectors/{connectorId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageConnectorRevoke() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, itemID uuid.UUID) (any, error) {
		id, err := usagePathID(r, "connectorId")
		if err != nil {
			return nil, connectorError(garage.ErrConnectorInput)
		}
		return nil, connectorError(ctrl.svc.Garage.RevokeConnectorGrant(services.NewContext(r.Context()), itemID, id, time.Now()))
	}, http.StatusNoContent))
}

// HandleGarageConnectorDraftDismiss godoc
//
//	@Summary	Dismiss a connector draft
//	@Tags		Garage
//	@Param		id		path	string	true	"Vehicle item ID"
//	@Param		draftId	path	string	true	"Draft ID"
//	@Success	204
//	@Router		/v1/entities/{id}/connector-drafts/{draftId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageConnectorDraftDismiss() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, itemID uuid.UUID) (any, error) {
		id, err := usagePathID(r, "draftId")
		if err != nil {
			return nil, connectorError(garage.ErrConnectorInput)
		}
		return nil, connectorError(ctrl.svc.Garage.DismissConnectorDraft(services.NewContext(r.Context()), itemID, id, time.Now()))
	}, http.StatusNoContent))
}

func (ctrl *V1Controller) connectorEndpoint(handler func(http.ResponseWriter, *http.Request, services.Context, []byte, time.Time) error) errchain.HandlerFunc {
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		auth := r.Header.Values("Authorization")
		if len(auth) != 1 {
			return connectorError(repo.ErrConnectorUnauthorized)
		}
		scheme, token, ok := strings.Cut(auth[0], " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" {
			return connectorError(repo.ErrConnectorUnauthorized)
		}
		ctx := services.NewContext(r.Context())
		now := time.Now()
		digest, err := ctrl.svc.Garage.AuthorizeConnectorRequest(ctx, token, now)
		if err != nil {
			if errors.Is(err, repo.ErrConnectorLimit) {
				w.Header().Set("Retry-After", "60")
			}
			return connectorError(err)
		}
		if r.URL.RawQuery != "" || len(r.Header.Values("X-Tenant")) != 0 {
			return connectorError(garage.ErrConnectorInput)
		}
		return handler(w, r, ctx, digest, now)
	})
}

// HandleGarageConnectorReadingIngest godoc
//
//	@Summary	Submit one odometer sample using a reading grant
//	@Tags		Garage Connectors
//	@Accept		json
//	@Produce	json
//	@Param		body	body		garage.ConnectorReading	true	"Observed counter sample"
//	@Success	200		{object}	repo.ConnectorResult
//	@Router		/v1/garage/integration/readings [post]
//	@Security	GarageConnector
func (ctrl *V1Controller) HandleGarageConnectorReadingIngest() errchain.HandlerFunc {
	return ctrl.connectorEndpoint(func(w http.ResponseWriter, r *http.Request, ctx services.Context, digest []byte, now time.Time) error {
		reading, err := readConnectorBody[garage.ConnectorReading](w, r)
		if err != nil {
			return err
		}
		out, err := ctrl.svc.Garage.IngestConnectorReading(ctx, digest, reading, now)
		if err != nil {
			return connectorError(err)
		}
		return server.JSON(w, http.StatusOK, out)
	})
}

// HandleGarageConnectorDiagnosticIngest godoc
//
//	@Summary	Submit stored codes for human review using a diagnostic draft grant
//	@Tags		Garage Connectors
//	@Accept		json
//	@Produce	json
//	@Param		body	body		garage.ConnectorDiagnostics	true	"Stored codes from one scan"
//	@Success	200		{object}	repo.ConnectorResult
//	@Router		/v1/garage/integration/diagnostic-drafts [post]
//	@Security	GarageConnector
func (ctrl *V1Controller) HandleGarageConnectorDiagnosticIngest() errchain.HandlerFunc {
	return ctrl.connectorEndpoint(func(w http.ResponseWriter, r *http.Request, ctx services.Context, digest []byte, now time.Time) error {
		sample, err := readConnectorBody[garage.ConnectorDiagnostics](w, r)
		if err != nil {
			return err
		}
		out, err := ctrl.svc.Garage.IngestConnectorDiagnostics(ctx, digest, sample, now)
		if err != nil {
			return connectorError(err)
		}
		return server.JSON(w, http.StatusOK, out)
	})
}

// HandleGarageConnectorSummary godoc
//
//	@Summary	Read the bound meter's latest value and freshness using a summary grant
//	@Tags		Garage Connectors
//	@Produce	json
//	@Success	200	{object}	repo.ConnectorSummary
//	@Router		/v1/garage/integration/summary [get]
//	@Security	GarageConnector
func (ctrl *V1Controller) HandleGarageConnectorSummary() errchain.HandlerFunc {
	return ctrl.connectorEndpoint(func(w http.ResponseWriter, r *http.Request, ctx services.Context, digest []byte, now time.Time) error {
		if r.Body != http.NoBody && r.ContentLength != 0 {
			return connectorError(garage.ErrConnectorInput)
		}
		out, err := ctrl.svc.Garage.ConnectorSummary(ctx, digest, now)
		if err != nil {
			return connectorError(err)
		}
		return server.JSON(w, http.StatusOK, out)
	})
}
