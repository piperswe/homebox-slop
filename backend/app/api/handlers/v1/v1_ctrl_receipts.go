package v1

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/receipts/admit"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// ReceiptUpload identifies the winning upload, including a duplicate submission.
type ReceiptUpload struct {
	ID        uuid.UUID `json:"id"`
	State     string    `json:"state"`
	Duplicate bool      `json:"duplicate"`
}

// ReceiptContains reveals only digest membership in the current collection.
type ReceiptContains struct {
	Contains bool `json:"contains"`
}

func receiptResponse(fn errchain.HandlerFunc) errchain.HandlerFunc {
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		err := fn(w, r)
		switch {
		case ent.IsNotFound(err):
			return validate.NewRequestError(errors.New("receipt not found"), http.StatusNotFound)
		case errors.Is(err, repo.ErrReceiptAttached):
			return validate.NewRequestError(enrichProblem{"receipt_attached", "Still attached to an item"}, http.StatusConflict)
		case errors.Is(err, repo.ErrReceiptUnchecked):
			return validate.NewRequestError(enrichProblem{"receipt_unchecked", "Attached files could not be checked"}, http.StatusConflict)
		case errors.Is(err, repo.ErrReceiptClaimed):
			return validate.NewRequestError(err, http.StatusConflict)
		case errors.Is(err, admit.ErrInvalid):
			return validate.NewRequestError(err, http.StatusBadRequest)
		}
		return err
	})
}

// HandleReceiptUpload godoc
//
//	@Summary	Upload a receipt original
//	@Tags		Receipts
//	@Accept		multipart/form-data
//	@Param		file	formData	file	true	"PDF, PNG, JPEG or EML up to 25 MiB"
//	@Success	200		{object}	ReceiptUpload
//	@Router		/v1/receipts [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReceiptUpload() errchain.HandlerFunc {
	return receiptResponse(adapters.Command(func(r *http.Request) (ReceiptUpload, error) {
		sc := services.NewContext(r.Context())
		f, h, err := r.FormFile("file")
		if err != nil {
			return ReceiptUpload{}, admit.ErrInvalid
		}
		defer func() { _ = f.Close() }()
		data, err := io.ReadAll(io.LimitReader(f, admit.MaxBytes+1))
		if err != nil || len(data) > admit.MaxBytes {
			return ReceiptUpload{}, validate.NewRequestError(errors.New("receipt exceeds 25 MiB"), http.StatusRequestEntityTooLarge)
		}
		out, dup, err := ctrl.repo.Receipts.Upload(sc, sc.GID, sc.UID, h.Filename, data)
		return ReceiptUpload{out.ID, out.State, dup}, err
	}, http.StatusOK))
}

// HandleReceiptList godoc
//
//	@Summary	List receipt headers
//	@Tags		Receipts
//	@Param		q			query		string	false	"Search"
//	@Param		page		query		int		false	"Page"
//	@Param		pageSize	query		int		false	"Rows per page"
//	@Success	200			{object}	repo.PaginationResult[repo.ReceiptOut]
//	@Router		/v1/receipts [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReceiptList() errchain.HandlerFunc {
	return receiptResponse(adapters.Command(func(r *http.Request) (repo.PaginationResult[repo.ReceiptOut], error) {
		sc := services.NewContext(r.Context())
		page, size, err := enrichPage(r)
		if err != nil || size > 100 {
			return repo.PaginationResult[repo.ReceiptOut]{}, validate.NewRequestError(errors.New("invalid page"), 400)
		}
		return ctrl.repo.Receipts.List(sc, sc.GID, r.URL.Query().Get("q"), page, size)
	}, http.StatusOK))
}

// HandleReceiptContains godoc
//
//	@Summary	Check whether the collection has a receipt digest
//	@Tags		Receipts
//	@Param		sha256	query		string	true	"SHA-256 hex digest"
//	@Success	200		{object}	ReceiptContains
//	@Router		/v1/receipts/contains [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReceiptContains() errchain.HandlerFunc {
	return receiptResponse(adapters.Command(func(r *http.Request) (ReceiptContains, error) {
		sc := services.NewContext(r.Context())
		d := r.URL.Query().Get("sha256")
		if b, err := hex.DecodeString(d); err != nil || len(b) != 32 {
			return ReceiptContains{}, validate.NewRequestError(errors.New("invalid digest"), 400)
		}
		found, err := ctrl.repo.Receipts.IsReceiptDigest(sc, sc.GID, strings.ToLower(d))
		return ReceiptContains{found}, err
	}, http.StatusOK))
}

// HandleReceiptGet godoc
//
//	@Summary	Read receipt details
//	@Tags		Receipts
//	@Param		id	path		string	true	"Receipt UUID"
//	@Success	200	{object}	repo.ReceiptOut
//	@Router		/v1/receipts/{id} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReceiptGet() errchain.HandlerFunc {
	return receiptResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.ReceiptOut, error) {
		sc := services.NewContext(r.Context())
		return ctrl.repo.Receipts.Get(sc, sc.GID, id)
	}, http.StatusOK))
}

// HandleReceiptOriginal godoc
//
//	@Summary	Download a receipt original
//	@Tags		Receipts
//	@Param		id	path	string	true	"Receipt UUID"
//	@Success	200	{file}	file
//	@Router		/v1/receipts/{id}/original [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReceiptOriginal() errchain.HandlerFunc {
	return receiptResponse(func(w http.ResponseWriter, r *http.Request) error {
		id, err := adapters.RouteUUID(r, "id")
		if err != nil {
			return err
		}
		sc := services.NewContext(r.Context())
		data, h, err := ctrl.repo.Receipts.Original(sc, sc.GID, id)
		if err != nil {
			return err
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": h.Filename}))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", h.MimeType)
		_, err = w.Write(data)
		return err
	})
}

func receiptAction(fn func(context.Context, uuid.UUID, uuid.UUID) error) errchain.HandlerFunc {
	return receiptResponse(func(w http.ResponseWriter, r *http.Request) error {
		id, err := adapters.RouteUUID(r, "id")
		if err != nil {
			return err
		}
		sc := services.NewContext(r.Context())
		if err = fn(sc, sc.GID, id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}

// HandleReceiptReparse godoc
//
//	@Summary	Reset a receipt for parsing
//	@Tags		Receipts
//	@Param		id	path	string	true	"Receipt UUID"
//	@Success	204
//	@Router		/v1/receipts/{id}/reparse [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReceiptReparse() errchain.HandlerFunc {
	return receiptAction(ctrl.repo.Receipts.Reparse)
}

// HandleReceiptDelete godoc
//
//	@Summary	Delete an unattached receipt
//	@Tags		Receipts
//	@Param		id	path	string	true	"Receipt UUID"
//	@Success	204
//	@Router		/v1/receipts/{id} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReceiptDelete() errchain.HandlerFunc {
	return receiptAction(ctrl.repo.Receipts.Delete)
}

// ReceiptStatus contains only the published assignment flag visible to members.
type ReceiptStatus struct {
	ParserAssigned bool `json:"parserAssigned"`
}

// HandleReceiptStatus reports parser availability without exposing the owner's settings.
//
//	@Summary	Get receipt parser availability
//	@Tags		Receipts
//	@Produce	json
//	@Success	200	{object}	ReceiptStatus
//	@Router		/v1/receipts/status [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReceiptStatus() errchain.HandlerFunc {
	return receiptResponse(adapters.Command(func(r *http.Request) (ReceiptStatus, error) {
		sc := services.NewContext(r.Context())
		snapshot, err := ctrl.svc.AI.Resolve(sc, ai.Scope{Group: sc.GID, Actor: sc.UID})
		if err != nil {
			return ReceiptStatus{}, err
		}
		assigned := snapshot.Managed && snapshot.Settings.Assignments[ai.FeatureReceipts].Mode == ai.ModeAssigned
		return ReceiptStatus{ParserAssigned: assigned}, nil
	}, http.StatusOK))
}
