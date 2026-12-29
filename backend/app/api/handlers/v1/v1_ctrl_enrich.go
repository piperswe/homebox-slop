package v1

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// enrichSources is the research source catalog the settings are validated
// against: each name maps to whether the source needs a key. It is empty
// until the sources themselves exist, so no source can be configured yet.
func enrichSources() map[string]bool {
	return map[string]bool{}
}

// enrichOperatorSecrets names the sources the operator's configuration
// already holds a token for. Only the names leave this function.
func (ctrl *V1Controller) enrichOperatorSecrets() []string {
	names := []string{}
	if ctrl.config == nil {
		return names
	}
	if ctrl.config.Barcode.TokenDiscogs != "" {
		names = append(names, "discogs")
	}
	if ctrl.config.Barcode.TokenBarcodespider != "" {
		names = append(names, "barcodespider")
	}
	return names
}

func enrichError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repo.ErrEnrichVersion):
		return validate.NewRequestError(err, http.StatusConflict)
	case errors.Is(err, repo.ErrEnrichInvalid):
		return validate.NewRequestError(err, http.StatusUnprocessableEntity)
	default:
		return err
	}
}

// HandleEnrichSettingsGet godoc
//
//	@Summary		Get the collection's enrichment settings
//	@Description	Owners only. Returns the defaults with version 0 until settings are saved. Source keys are never returned, only their names.
//	@Tags			Enrichment
//	@Produce		json
//	@Success		200	{object}	repo.EnrichSettings
//	@Failure		403	{object}	validate.ErrorResponse
//	@Router			/v1/enrichment/settings [get]
//	@Security		Bearer
func (ctrl *V1Controller) HandleEnrichSettingsGet() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.EnrichSettings, error) {
		auth := services.NewContext(r.Context())
		return ctrl.repo.Enrich.Settings(auth, auth.GID)
	}, http.StatusOK))
}

// HandleEnrichSettingsPut godoc
//
//	@Summary		Save the collection's enrichment settings
//	@Description	Owners only. Send back the version that was read; a save over a newer version is refused with 409. Ceilings are in micro-USD and 0 means no ceiling.
//	@Tags			Enrichment
//	@Accept			json
//	@Produce		json
//	@Param			payload	body		repo.EnrichSettings	true	"Settings, with the version that was read"
//	@Success		200		{object}	repo.EnrichSettings
//	@Failure		400		{object}	validate.ErrorResponse
//	@Failure		403		{object}	validate.ErrorResponse
//	@Failure		409		{object}	validate.ErrorResponse
//	@Failure		422		{object}	validate.ErrorResponse
//	@Router			/v1/enrichment/settings [put]
//	@Security		Bearer
func (ctrl *V1Controller) HandleEnrichSettingsPut() errchain.HandlerFunc {
	h := adapters.Command(func(r *http.Request) (repo.EnrichSettings, error) {
		var in repo.EnrichSettings
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			return repo.EnrichSettings{}, validate.NewRequestError(errors.New("malformed enrichment settings"), http.StatusBadRequest)
		}
		auth := services.NewContext(r.Context())
		current, err := ctrl.repo.Enrich.Settings(auth, auth.GID)
		if err != nil {
			return repo.EnrichSettings{}, err
		}
		// Which keys exist is the server's knowledge, never the client's claim.
		in.SecretsSet = current.SecretsSet
		in.OperatorSecrets = ctrl.enrichOperatorSecrets()
		if err := in.Validate(enrichSources()); err != nil {
			return repo.EnrichSettings{}, enrichError(err)
		}
		if _, err := ctrl.repo.Enrich.SaveSettings(auth, auth.GID, in.Version, in); err != nil {
			return repo.EnrichSettings{}, enrichError(err)
		}
		return ctrl.repo.Enrich.Settings(auth, auth.GID)
	}, http.StatusOK)
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		return h(w, r)
	})
}
