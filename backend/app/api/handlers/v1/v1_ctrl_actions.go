package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

type ActionAmountResult struct {
	Completed int `json:"completed"`
}

func actionHandlerFactory(ref string, fn func(context.Context, uuid.UUID) (int, error)) errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := services.NewContext(r.Context())

		totalCompleted, err := fn(ctx, ctx.GID)
		if err != nil {
			log.Err(err).Str("action_ref", ref).Msg("failed to run action")
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}

		return server.JSON(w, http.StatusOK, ActionAmountResult{Completed: totalCompleted})
	}
}

// HandleEnsureAssetID godoc
//
//	@Summary		Ensure Asset IDs
//	@Description	Ensures all items in the database have an asset ID
//	@Tags			Actions
//	@Produce		json
//	@Success		200	{object}	ActionAmountResult
//	@Router			/v1/actions/ensure-asset-ids [Post]
//	@Security		Bearer
func (ctrl *V1Controller) HandleEnsureAssetID() errchain.HandlerFunc {
	return actionHandlerFactory("ensure asset IDs", ctrl.svc.Entities.EnsureAssetID)
}

// HandleEnsureImportRefs godoc
//
//	@Summary		Ensures Import Refs
//	@Description	Ensures all items in the database have an import ref
//	@Tags			Actions
//	@Produce		json
//	@Success		200	{object}	ActionAmountResult
//	@Router			/v1/actions/ensure-import-refs [Post]
//	@Security		Bearer
func (ctrl *V1Controller) HandleEnsureImportRefs() errchain.HandlerFunc {
	return actionHandlerFactory("ensure import refs", ctrl.svc.Entities.EnsureImportRef)
}

// HandleItemDateZeroOut godoc
//
//	@Summary		Zero Out Time Fields
//	@Description	Resets all item date fields to the beginning of the day
//	@Tags			Actions
//	@Produce		json
//	@Success		200	{object}	ActionAmountResult
//	@Router			/v1/actions/zero-item-time-fields [Post]
//	@Security		Bearer
func (ctrl *V1Controller) HandleItemDateZeroOut() errchain.HandlerFunc {
	return actionHandlerFactory("zero out date time", ctrl.repo.Entities.ZeroOutTimeFields)
}

// HandleSetPrimaryPhotos godoc
//
//	@Summary		Set Primary Photos
//	@Description	Sets the first photo of each item as the primary photo
//	@Tags			Actions
//	@Produce		json
//	@Success		200	{object}	ActionAmountResult
//	@Router			/v1/actions/set-primary-photos [Post]
//	@Security		Bearer
func (ctrl *V1Controller) HandleSetPrimaryPhotos() errchain.HandlerFunc {
	return actionHandlerFactory("set primary photos", ctrl.repo.Entities.SetPrimaryPhotos)
}

// HandleCreateMissingThumbnails godoc
//
//	@Summary		Create Missing Thumbnails
//	@Description	Creates thumbnails for items that are missing them
//	@Tags			Actions
//	@Produce		json
//	@Success		200	{object}	ActionAmountResult
//	@Router			/v1/actions/create-missing-thumbnails [Post]
//	@Security		Bearer
func (ctrl *V1Controller) HandleCreateMissingThumbnails() errchain.HandlerFunc {
	return actionHandlerFactory("create missing thumbnails", ctrl.repo.Attachments.CreateMissingThumbnails)
}

// WipeInventoryOptions represents the options for wiping inventory
type WipeInventoryOptions struct {
	WipeTags        bool `json:"wipeTags"`
	WipeLocations   bool `json:"wipeLocations"`
	WipeMaintenance bool `json:"wipeMaintenance"`
}

// decodeWipeInventoryOptions accepts a missing body for compatibility, or one
// complete JSON object of boolean options. In a destructive action, ambiguous
// or malformed input must never be treated as an instruction to wipe defaults.
func decodeWipeInventoryOptions(w http.ResponseWriter, r *http.Request) (WipeInventoryOptions, error) {
	var options WipeInventoryOptions
	if r.Body == nil {
		return options, nil
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64*1024))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return options, validate.NewRequestError(errors.New("wipe options body is too large"), http.StatusRequestEntityTooLarge)
		}
		return options, validate.NewRequestError(errors.New("failed to read wipe options"), http.StatusBadRequest)
	}
	if len(data) == 0 {
		return options, nil
	}

	invalid := func() (WipeInventoryOptions, error) {
		return WipeInventoryOptions{}, validate.NewRequestError(errors.New("wipe options must be one JSON object containing only unique boolean options"), http.StatusBadRequest)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return invalid()
	}
	seen := make(map[string]bool, 3)
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return invalid()
		}
		// Retain the standard JSON decoder's case-insensitive field matching,
		// while rejecting duplicate options even if the spelling differs.
		name = strings.ToLower(name)
		if seen[name] {
			return invalid()
		}
		seen[name] = true
		token, err := decoder.Token()
		value, ok := token.(bool)
		if err != nil || !ok {
			return invalid()
		}
		switch name {
		case "wipetags":
			options.WipeTags = value
		case "wipelocations":
			options.WipeLocations = value
		case "wipemaintenance":
			options.WipeMaintenance = value
		default:
			return invalid()
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return invalid()
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return invalid()
	}
	return options, nil
}

// HandleWipeInventory godoc
//
//	@Summary		Wipe Inventory
//	@Description	Deletes all items in the inventory
//	@Tags			Actions
//	@Produce		json
//	@Param			options	body		WipeInventoryOptions	false	"Wipe options"
//	@Success		200		{object}	ActionAmountResult
//	@Failure		409		{object}	validate.ErrorResponse
//	@Router			/v1/actions/wipe-inventory [Post]
//	@Security		Bearer
func (ctrl *V1Controller) HandleWipeInventory() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if ctrl.isDemo {
			return validate.NewRequestError(errors.New("wipe inventory is not allowed in demo mode"), http.StatusForbidden)
		}

		ctx := services.NewContext(r.Context())

		isOwner, err := ctrl.repo.Groups.IsOwnerOf(ctx, ctx.UID, ctx.GID)
		if err != nil {
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}
		if !isOwner {
			return validate.NewRequestError(errors.New("only an owner of the collection can wipe the inventory"), http.StatusForbidden)
		}

		options, err := decodeWipeInventoryOptions(w, r)
		if err != nil {
			return err
		}

		totalCompleted, err := ctrl.repo.Entities.WipeInventory(ctx, ctx.GID, options.WipeTags, options.WipeLocations, options.WipeMaintenance)
		if err != nil {
			log.Err(err).Str("action_ref", "wipe inventory").Msg("failed to run action")
			if conflict := inventoryConflict(err); conflict != nil {
				return conflict
			}
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}

		// Publish mutation events for wiped resources
		if ctrl.bus != nil {
			if options.WipeTags {
				ctrl.bus.Publish(eventbus.EventTagMutation, eventbus.GroupMutationEvent{GID: ctx.GID})
			}
			if options.WipeLocations {
				ctrl.bus.Publish(eventbus.EventEntityMutation, eventbus.GroupMutationEvent{GID: ctx.GID})
			}
		}

		return server.JSON(w, http.StatusOK, ActionAmountResult{Completed: totalCompleted})
	}
}

// CopyBarcodesOptions names the custom field whose values become product
// barcodes.
type CopyBarcodesOptions struct {
	Field string `json:"field" validate:"required,max=255"`
}

// HandleCopyBarcodes godoc
//
//	@Summary		Copy product barcodes from a custom field
//	@Description	Copies the value of the named custom field into the product barcode of each item that has none. Values that are not valid product barcodes, and items whose fields of that name disagree, are skipped. The custom field is left in place.
//	@Tags			Actions
//	@Accept			json
//	@Produce		json
//	@Param			options	body		CopyBarcodesOptions	true	"Custom field to copy from"
//	@Success		200		{object}	ActionAmountResult
//	@Router			/v1/actions/copy-barcodes [Post]
//	@Security		Bearer
func (ctrl *V1Controller) HandleCopyBarcodes() errchain.HandlerFunc {
	return adapters.Action(func(r *http.Request, options CopyBarcodesOptions) (ActionAmountResult, error) {
		ctx := services.NewContext(r.Context())
		n, err := ctrl.repo.Entities.CopyBarcodesFromField(ctx, ctx.GID, options.Field)
		return ActionAmountResult{Completed: n}, err
	}, http.StatusOK)
}
