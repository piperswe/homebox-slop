package v1

import (
	"bytes"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

const itemCostsPath = "/entities/{id}/ownership-costs"

// HandleCollectionOwnershipCosts godoc
//
//	@Summary	Report ownership costs across Garage vehicles
//	@Tags		Garage
//	@Param		filters	query		repo.OwnershipFilter	false	"Date, category and paging filters"
//	@Success	200		{object}	repo.OwnershipReport
//	@Router		/v1/garage/ownership-costs [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCollectionOwnershipCosts() errchain.HandlerFunc {
	return ctrl.ownershipCosts("/garage/ownership-costs")
}

// HandleItemOwnershipCosts godoc
//
//	@Summary	Report ownership costs and lifecycle totals for an item
//	@Tags		Garage
//	@Param		id		path		string					true	"Item ID"
//	@Param		filters	query		repo.OwnershipFilter	false	"Date, category and paging filters"
//	@Success	200		{object}	repo.OwnershipReport
//	@Router		/v1/entities/{id}/ownership-costs [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleItemOwnershipCosts() errchain.HandlerFunc {
	return ctrl.ownershipCosts(itemCostsPath)
}

func (ctrl *V1Controller) ownershipCosts(path string) errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.OwnershipReport, error) {
		item, filter, err := ownershipFilter(r, path == itemCostsPath)
		if err != nil {
			return repo.OwnershipReport{}, serviceError(err)
		}
		out, err := ctrl.svc.Garage.OwnershipCosts(services.NewContext(r.Context()), item, filter, time.Now())
		return out, serviceError(err)
	}, http.StatusOK))
}

// HandleCollectionOwnershipCSV godoc
//
//	@Summary	Download the collection's itemized ownership costs
//	@Tags		Garage
//	@Produce	text/csv
//	@Param		filters	query	repo.OwnershipFilter	false	"Date and category filters"
//	@Success	200		{file}	file
//	@Router		/v1/garage/ownership-costs/csv [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCollectionOwnershipCSV() errchain.HandlerFunc {
	return ctrl.ownershipCSV(false)
}

// HandleItemOwnershipCSV godoc
//
//	@Summary	Download the item's itemized ownership costs
//	@Tags		Garage
//	@Produce	text/csv
//	@Param		id		path	string					true	"Item ID"
//	@Param		filters	query	repo.OwnershipFilter	false	"Date and category filters"
//	@Success	200		{file}	file
//	@Router		/v1/entities/{id}/ownership-costs/csv [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleItemOwnershipCSV() errchain.HandlerFunc {
	return ctrl.ownershipCSV(true)
}

func (ctrl *V1Controller) ownershipCSV(scoped bool) errchain.HandlerFunc {
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		item, in, err := ownershipFilter(r, scoped)
		if err != nil {
			return serviceError(err)
		}
		var buf bytes.Buffer
		if err := ctrl.svc.Garage.OwnershipCSV(services.NewContext(r.Context()), &buf, item, in, time.Now()); err != nil {
			return serviceError(err)
		}
		return writeOwnershipDownload(w, buf.Bytes(), "ownership-costs.csv", "text/csv; charset=utf-8")
	})
}

func ownershipFilter(r *http.Request, scoped bool) (uuid.UUID, repo.OwnershipFilter, error) {
	item := uuid.Nil
	if scoped {
		var err error
		item, err = usagePathID(r, "id")
		if err != nil {
			return uuid.Nil, repo.OwnershipFilter{}, err
		}
	}
	in, err := adapters.DecodeQuery[repo.OwnershipFilter](r)
	if err != nil {
		return uuid.Nil, repo.OwnershipFilter{}, fmt.Errorf("%w: invalid ownership report filter", garage.ErrOwnershipCost)
	}
	return item, in, nil
}

func writeOwnershipDownload(w http.ResponseWriter, content []byte, name, contentType string) error {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, err := w.Write(content)
	return err
}

// HandleGarageExpense godoc
//
//	@Summary	Read one scoped non-service expense
//	@Tags		Garage
//	@Param		id			path		string	true	"Item ID"
//	@Param		recordId	path		string	true	"Expense ID"
//	@Success	200			{object}	services.GarageExpenseView
//	@Router		/v1/entities/{id}/ownership-costs/expenses/{recordId} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageExpense() errchain.HandlerFunc {
	return serviceEndpoint(itemCostsPath+"/expenses/{recordId}", false, http.StatusOK, func(ctx services.Context, item, id uuid.UUID, _ struct{}, _ time.Time) (services.GarageExpenseView, error) {
		return ctrl.svc.Garage.GarageExpense(ctx, item, id)
	})
}

// HandleCreateGarageExpense godoc
//
//	@Summary	Record a non-service expense or credit
//	@Tags		Garage
//	@Param		id		path		string					true	"Item ID"
//	@Param		input	body		repo.GarageExpenseInput	true	"Expense or credit"
//	@Success	201		{object}	services.GarageExpenseView
//	@Router		/v1/entities/{id}/ownership-costs/expenses [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateGarageExpense() errchain.HandlerFunc {
	return serviceEndpoint(itemCostsPath+"/expenses", true, http.StatusCreated, ctrl.svc.Garage.SaveGarageExpense)
}

// HandleEditGarageExpense godoc
//
//	@Summary	Revision-check an expense correction
//	@Tags		Garage
//	@Param		id			path		string					true	"Item ID"
//	@Param		recordId	path		string					true	"Expense ID"
//	@Param		input		body		repo.GarageExpenseInput	true	"Expense revision"
//	@Success	200			{object}	services.GarageExpenseView
//	@Router		/v1/entities/{id}/ownership-costs/expenses/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEditGarageExpense() errchain.HandlerFunc {
	return serviceEndpoint(itemCostsPath+"/expenses/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveGarageExpense)
}

// HandleDeleteGarageExpense godoc
//
//	@Summary	Delete a non-service expense or credit
//	@Tags		Garage
//	@Param		id			path	string				true	"Item ID"
//	@Param		recordId	path	string				true	"Expense ID"
//	@Param		command		query	repo.ServiceCommand	true	"Revision and request key"
//	@Success	204
//	@Router		/v1/entities/{id}/ownership-costs/expenses/{recordId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDeleteGarageExpense() errchain.HandlerFunc {
	return serviceEndpoint(itemCostsPath+"/expenses/{recordId}", false, http.StatusNoContent, func(ctx services.Context, item, id uuid.UUID, in repo.ServiceCommand, now time.Time) (any, error) {
		return nil, ctrl.svc.Garage.DeleteGarageExpense(ctx, item, id, in, now)
	})
}

// HandleCreateOwnershipValuation godoc
//
//	@Summary	Record an item-level market valuation
//	@Tags		Garage
//	@Param		id		path		string							true	"Item ID"
//	@Param		input	body		repo.OwnershipValuationInput	true	"Valuation input"
//	@Success	201		{object}	repo.OwnershipValuation
//	@Router		/v1/entities/{id}/ownership-costs/valuations [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateOwnershipValuation() errchain.HandlerFunc {
	return serviceEndpoint(itemCostsPath+"/valuations", true, http.StatusCreated, ctrl.svc.Garage.OwnershipValuationSave)
}

// HandleEditOwnershipValuation godoc
//
//	@Summary	Revision-check an item-level valuation correction
//	@Tags		Garage
//	@Param		id			path		string							true	"Item ID"
//	@Param		recordId	path		string							true	"Valuation ID"
//	@Param		input		body		repo.OwnershipValuationInput	true	"Valuation input"
//	@Success	200			{object}	repo.OwnershipValuation
//	@Router		/v1/entities/{id}/ownership-costs/valuations/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEditOwnershipValuation() errchain.HandlerFunc {
	return serviceEndpoint(itemCostsPath+"/valuations/{recordId}", true, http.StatusOK, ctrl.svc.Garage.OwnershipValuationSave)
}

// HandleGarageSaleChecklist godoc
//
//	@Summary	Review outstanding work before recording a sale
//	@Tags		Garage
//	@Param		id	path		string	true	"Item ID"
//	@Success	200	{object}	repo.GarageSaleChecklist
//	@Router		/v1/entities/{id}/ownership-costs/sale-checklist [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageSaleChecklist() errchain.HandlerFunc {
	return serviceEndpoint(itemCostsPath+"/sale-checklist", false, http.StatusOK, func(ctx services.Context, item, _ uuid.UUID, _ struct{}, now time.Time) (repo.GarageSaleChecklist, error) {
		return ctrl.svc.Garage.GarageSaleChecklist(ctx, item, now)
	})
}

// HandleGaragePurchase godoc
//
//	@Summary	Record the item's purchase date and known or unknown price
//	@Tags		Garage
//	@Param		id		path		string							true	"Item ID"
//	@Param		input	body		repo.OwnershipTransactionInput	true	"Purchase input"
//	@Success	200		{object}	repo.OwnershipReport
//	@Router		/v1/entities/{id}/ownership-costs/purchase [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGaragePurchase() errchain.HandlerFunc {
	return ctrl.ownershipTransaction("purchase")
}

// HandleGarageSale godoc
//
//	@Summary	Record a reviewed vehicle sale and retain the vehicle's history
//	@Tags		Garage
//	@Param		id		path		string							true	"Item ID"
//	@Param		input	body		repo.OwnershipTransactionInput	true	"Sale input"
//	@Success	200		{object}	repo.OwnershipReport
//	@Router		/v1/entities/{id}/ownership-costs/sale [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageSale() errchain.HandlerFunc {
	return ctrl.ownershipTransaction("sale")
}

func (ctrl *V1Controller) ownershipTransaction(kind string) errchain.HandlerFunc {
	return serviceEndpoint(itemCostsPath+"/"+kind, true, http.StatusOK, func(ctx services.Context, item, _ uuid.UUID, in repo.OwnershipTransactionInput, now time.Time) (repo.OwnershipReport, error) {
		return ctrl.svc.Garage.SaveOwnershipTransaction(ctx, item, in, kind == "sale", now)
	})
}

// HandleBuyerHistoryPreview godoc
//
//	@Summary	Preview the exact redacted buyer history
//	@Tags		Garage
//	@Param		id			path		string							true	"Item ID"
//	@Param		selection	body		garage.BuyerHistorySelection	true	"Fields to include"
//	@Success	200			{object}	garage.BuyerHistory
//	@Router		/v1/entities/{id}/buyer-history/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleBuyerHistoryPreview() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/buyer-history/preview", true, http.StatusOK,
		func(ctx services.Context, item, _ uuid.UUID, in garage.BuyerHistorySelection, now time.Time) (garage.BuyerHistory, error) {
			return ctrl.svc.Garage.GarageBuyerHistory(ctx, item, in, now)
		})
}

// HandleBuyerHistoryDownload godoc
//
//	@Summary	Download the previewed printable buyer history privately
//	@Tags		Garage
//	@Produce	text/html,application/zip
//	@Param		id			path	string							true	"Item ID"
//	@Param		selection	body	services.GarageBuyerDownload	true	"Preview token and selected fields"
//	@Success	200			{file}	file
//	@Router		/v1/entities/{id}/buyer-history/download [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleBuyerHistoryDownload() errchain.HandlerFunc {
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		item, err := usagePathID(r, "id")
		if err != nil {
			return serviceError(err)
		}
		in, err := adapters.DecodeBody[services.GarageBuyerDownload](r)
		if err != nil {
			return serviceError(err)
		}
		content, name, mime, err := ctrl.svc.Garage.GarageBuyerExport(services.NewContext(r.Context()), item, in, time.Now())
		if err != nil {
			return serviceError(err)
		}
		if strings.HasPrefix(mime, "text/html") {
			w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		}
		return writeOwnershipDownload(w, content, name, mime)
	})
}

// HandleGarageDisposition godoc
//
//	@Summary	Record or correct a reviewed vehicle disposition
//	@Tags		Garage
//	@Param		id		path		string					true	"Item ID"
//	@Param		input	body		repo.DispositionInput	true	"Disposition input"
//	@Success	200		{object}	repo.OwnershipReport
//	@Router		/v1/entities/{id}/ownership-costs/disposition [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageDisposition() errchain.HandlerFunc {
	return serviceEndpoint(itemCostsPath+"/disposition", true, http.StatusOK, func(ctx services.Context, item, _ uuid.UUID, in repo.DispositionInput, now time.Time) (repo.OwnershipReport, error) {
		return ctrl.svc.Garage.SaveDisposition(ctx, item, in, now)
	})
}

// HandleGarageDispositionClear godoc
//
//	@Summary	Clear a vehicle disposition after reviewing pending work
//	@Tags		Garage
//	@Param		id					path		string	true	"Item ID"
//	@Param		expectedUpdatedAt	query		string	true	"Current item revision timestamp"
//	@Param		requestKey			query		string	true	"Idempotency key"
//	@Param		confirmGarageResume	query		boolean	true	"Confirm Garage resumption review"
//	@Success	200					{object}	repo.OwnershipReport
//	@Router		/v1/entities/{id}/ownership-costs/disposition [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageDispositionClear() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.OwnershipReport, error) {
		item, err := usagePathID(r, "id")
		if err != nil {
			return repo.OwnershipReport{}, serviceError(err)
		}
		q := r.URL.Query()
		expected, err := time.Parse(time.RFC3339Nano, q.Get("expectedUpdatedAt"))
		if err != nil {
			return repo.OwnershipReport{}, serviceError(garage.ErrOwnershipCost)
		}
		in := repo.DispositionClear{ExpectedUpdatedAt: expected, RequestKey: q.Get("requestKey"),
			ConfirmGarageResume: q.Get("confirmGarageResume") == "true"}
		out, err := ctrl.svc.Garage.ClearDisposition(services.NewContext(r.Context()), item, in, time.Now())
		return out, serviceError(err)
	}, http.StatusOK))
}
