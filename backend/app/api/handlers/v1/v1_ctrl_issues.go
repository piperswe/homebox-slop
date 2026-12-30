package v1

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

func issueChildEndpoint[T any](hasRecord bool, status int, call func(services.Context, uuid.UUID, uuid.UUID, uuid.UUID, T, time.Time) (services.IssueWriteResult, error)) errchain.HandlerFunc {
	return privateGarageResponse(adapters.Action(func(r *http.Request, input T) (services.IssueWriteResult, error) {
		var empty services.IssueWriteResult
		item, err := usagePathID(r, "id")
		if err != nil {
			return empty, serviceError(err)
		}
		parent, err := usagePathID(r, "parentId")
		if err != nil {
			return empty, serviceError(err)
		}
		var id uuid.UUID
		if hasRecord {
			id, err = usagePathID(r, "recordId")
			if err != nil {
				return empty, serviceError(err)
			}
		}
		result, err := call(services.NewContext(r.Context()), item, parent, id, input, time.Now())
		return result, serviceError(err)
	}, status))
}

func issueRead[T any](call func(*http.Request, services.Context, uuid.UUID) (T, error)) errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (T, error) {
		item, err := usagePathID(r, "id")
		if err != nil {
			var zero T
			return zero, serviceError(err)
		}
		out, err := call(r, services.NewContext(r.Context()), item)
		return out, serviceError(err)
	}, http.StatusOK))
}

// HandleIssues godoc
//
//	@Summary	List item issues and open follow-ups
//	@Tags		Garage
//	@Produce	json
//	@Param		id		path		string	true	"Item ID"
//	@Param		cursor	query		string	false	"Issue cursor"
//	@Param		limit	query		integer	false	"Page size"
//	@Param		open	query		boolean	false	"Only unresolved issues"
//	@Success	200		{object}	repo.IssuePage
//	@Router		/v1/entities/{id}/issues [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleIssues() errchain.HandlerFunc {
	return issueRead(func(r *http.Request, auth services.Context, item uuid.UUID) (repo.IssuePage, error) {
		limit, err := usageLimit(r)
		if err != nil {
			return repo.IssuePage{}, err
		}
		var open bool
		if flag := r.URL.Query().Get("open"); flag != "" {
			open, err = strconv.ParseBool(flag)
			if err != nil {
				return repo.IssuePage{}, garage.ErrIssueInput
			}
		}
		return ctrl.svc.Garage.Issues(auth, item, r.URL.Query().Get("cursor"), limit, open)
	})
}

func issueTimelineParams(r *http.Request) (uuid.UUID, *repo.IssueTimelineCursor, int, error) {
	record, err := usagePathID(r, "recordId")
	if err != nil {
		return uuid.Nil, nil, 0, err
	}
	id, limit, err := usagePagination(r)
	if err != nil {
		return uuid.Nil, nil, 0, err
	}
	date := r.URL.Query().Get("beforeDate")
	if id == uuid.Nil && date == "" {
		return record, nil, limit, nil
	}
	return record, &repo.IssueTimelineCursor{Date: date, ID: id}, limit, nil
}

// HandleIssueHistory godoc
//
//	@Summary	Read private issue timeline and follow-ups
//	@Tags		Garage
//	@Produce	json
//	@Param		id				path		string	true	"Item ID"
//	@Param		recordId		path		string	true	"Issue ID"
//	@Param		cursor			query		string	false	"Timeline record cursor"
//	@Param		beforeDate		query		string	false	"Timeline date cursor"
//	@Param		followupCursor	query		string	false	"Follow-up cursor"
//	@Param		limit			query		integer	false	"Page size"
//	@Success	200				{object}	repo.IssueDetail
//	@Router		/v1/entities/{id}/issues/{recordId} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleIssueHistory() errchain.HandlerFunc {
	return issueRead(func(r *http.Request, auth services.Context, item uuid.UUID) (repo.IssueDetail, error) {
		id, before, limit, err := issueTimelineParams(r)
		if err != nil {
			return repo.IssueDetail{}, err
		}
		followup, err := optionalServiceCursor(r, "followupCursor")
		if err != nil {
			return repo.IssueDetail{}, err
		}
		return ctrl.svc.Garage.IssueHistory(auth, item, id, before, followup, limit)
	})
}

// HandleCustomerIssueHistory godoc
//
//	@Summary	Read shareable issue dates and recorded states
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string	true	"Item ID"
//	@Param		recordId	path		string	true	"Issue ID"
//	@Param		cursor		query		string	false	"Timeline record cursor"
//	@Param		beforeDate	query		string	false	"Timeline date cursor"
//	@Param		limit		query		integer	false	"Page size"
//	@Success	200			{object}	repo.CustomerIssueEvidence
//	@Router		/v1/entities/{id}/issues/{recordId}/customer-history [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCustomerIssueHistory() errchain.HandlerFunc {
	return issueRead(func(r *http.Request, auth services.Context, item uuid.UUID) (repo.CustomerIssueEvidence, error) {
		id, before, limit, err := issueTimelineParams(r)
		if err != nil {
			return repo.CustomerIssueEvidence{}, err
		}
		return ctrl.svc.Garage.CustomerIssueHistory(auth, item, id, before, limit)
	})
}

// HandleIssueInspections godoc
//
//	@Summary	List custom inspection checklists and performed inspections
//	@Tags		Garage
//	@Produce	json
//	@Param		id				path		string	true	"Item ID"
//	@Param		checklistCursor	query		string	false	"Checklist cursor"
//	@Param		cursor			query		string	false	"Inspection cursor"
//	@Param		limit			query		integer	false	"Page size"
//	@Success	200				{object}	repo.IssueInspectionsPage
//	@Router		/v1/entities/{id}/inspections [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleIssueInspections() errchain.HandlerFunc {
	return issueRead(func(r *http.Request, auth services.Context, item uuid.UUID) (repo.IssueInspectionsPage, error) {
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.IssueInspectionsPage{}, err
		}
		checklist, err := optionalServiceCursor(r, "checklistCursor")
		if err != nil {
			return repo.IssueInspectionsPage{}, err
		}
		return ctrl.svc.Garage.IssueInspections(auth, item, checklist, cursor, limit)
	})
}

// HandleRestorationProjects godoc
//
//	@Summary	List item restoration projects
//	@Tags		Garage
//	@Produce	json
//	@Param		id		path		string	true	"Item ID"
//	@Param		cursor	query		string	false	"Project cursor"
//	@Param		limit	query		integer	false	"Page size"
//	@Success	200		{object}	repo.RestorationProjectsPage
//	@Router		/v1/entities/{id}/restoration-projects [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRestorationProjects() errchain.HandlerFunc {
	return issueRead(func(r *http.Request, auth services.Context, item uuid.UUID) (repo.RestorationProjectsPage, error) {
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.RestorationProjectsPage{}, err
		}
		return ctrl.svc.Garage.RestorationProjects(auth, item, cursor, limit)
	})
}

// HandleRestorationProject godoc
//
//	@Summary	Read restoration project tasks, planned spending, and evidence
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string	true	"Item ID"
//	@Param		recordId	path		string	true	"Project ID"
//	@Success	200			{object}	repo.RestorationProjectView
//	@Router		/v1/entities/{id}/restoration-projects/{recordId} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRestorationProject() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/restoration-projects/{recordId}", false, http.StatusOK,
		func(auth services.Context, item, id uuid.UUID, _ struct{}, _ time.Time) (repo.RestorationProjectView, error) {
			return ctrl.svc.Garage.RestorationProject(auth, item, id)
		})
}

// HandleCreateIssue godoc
//
//	@Summary	Create issue
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string			true	"Item ID"
//	@Param		payload	body		repo.IssueEdit	true	"Command input"
//	@Success	201		{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/issues [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateIssue() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/issues", true, http.StatusCreated, ctrl.svc.Garage.SaveIssue)
}

// HandleUpdateIssue godoc
//
//	@Summary	Update issue
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string			true	"Item ID"
//	@Param		recordId	path		string			true	"Record ID"
//	@Param		payload		body		repo.IssueEdit	true	"Command input"
//	@Success	200			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/issues/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateIssue() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/issues/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveIssue)
}

// HandleTransitionIssue godoc
//
//	@Summary	Transition issue
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		payload		body		repo.IssueTransitionInput	true	"Command input"
//	@Success	201			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/issues/{recordId}/transitions [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleTransitionIssue() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/issues/{recordId}/transitions", true, http.StatusCreated, ctrl.svc.Garage.TransitionIssue)
}

// HandleRecordIssueObservation godoc
//
//	@Summary	Record issue observation
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		payload		body		repo.IssueObservationInput	true	"Command input"
//	@Success	201			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/issues/{recordId}/observations [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRecordIssueObservation() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/issues/{recordId}/observations", true, http.StatusCreated, ctrl.svc.Garage.RecordIssueObservation)
}

// HandleLinkIssueVisit godoc
//
//	@Summary	Link issue visit
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string					true	"Item ID"
//	@Param		recordId	path		string					true	"Record ID"
//	@Param		payload		body		repo.IssueVisitInput	true	"Command input"
//	@Success	201			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/issues/{recordId}/visits [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleLinkIssueVisit() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/issues/{recordId}/visits", true, http.StatusCreated, ctrl.svc.Garage.LinkIssueVisit)
}

// HandleCreateIssueFollowup godoc
//
//	@Summary	Create issue followup
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string					true	"Item ID"
//	@Param		parentId	path		string					true	"Parent ID"
//	@Param		payload		body		repo.IssueFollowupInput	true	"Command input"
//	@Success	201			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/issues/{parentId}/followups [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateIssueFollowup() errchain.HandlerFunc {
	return issueChildEndpoint(false, http.StatusCreated, ctrl.svc.Garage.SaveIssueFollowup)
}

// HandleUpdateIssueFollowup godoc
//
//	@Summary	Update issue followup
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string					true	"Item ID"
//	@Param		parentId	path		string					true	"Parent ID"
//	@Param		recordId	path		string					true	"Record ID"
//	@Param		payload		body		repo.IssueFollowupInput	true	"Command input"
//	@Success	200			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/issues/{parentId}/followups/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateIssueFollowup() errchain.HandlerFunc {
	return issueChildEndpoint(true, http.StatusOK, ctrl.svc.Garage.SaveIssueFollowup)
}

// HandleCreateIssueChecklist godoc
//
//	@Summary	Create issue checklist
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		payload	body		repo.IssueChecklistInput	true	"Command input"
//	@Success	201		{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/inspection-checklists [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateIssueChecklist() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/inspection-checklists", true, http.StatusCreated, ctrl.svc.Garage.SaveIssueChecklist)
}

// HandleUpdateIssueChecklist godoc
//
//	@Summary	Update issue checklist
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		payload		body		repo.IssueChecklistInput	true	"Command input"
//	@Success	200			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/inspection-checklists/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateIssueChecklist() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/inspection-checklists/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveIssueChecklist)
}

// HandleRecordIssueInspection godoc
//
//	@Summary	Record issue inspection
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		payload	body		repo.IssueInspectionInput	true	"Command input"
//	@Success	201		{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/inspections [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRecordIssueInspection() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/inspections", true, http.StatusCreated, func(auth services.Context, itemID, _ uuid.UUID, in repo.IssueInspectionInput, now time.Time) (services.IssueWriteResult, error) {
		return ctrl.svc.Garage.RecordIssueInspection(auth, itemID, in, now)
	})
}

// HandleCreateRestorationProject godoc
//
//	@Summary	Create restoration project
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string							true	"Item ID"
//	@Param		payload	body		repo.RestorationProjectInput	true	"Command input"
//	@Success	201		{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/restoration-projects [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateRestorationProject() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/restoration-projects", true, http.StatusCreated, ctrl.svc.Garage.SaveRestorationProject)
}

// HandleUpdateRestorationProject godoc
//
//	@Summary	Update restoration project
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string							true	"Item ID"
//	@Param		recordId	path		string							true	"Record ID"
//	@Param		payload		body		repo.RestorationProjectInput	true	"Command input"
//	@Success	200			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/restoration-projects/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateRestorationProject() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/restoration-projects/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveRestorationProject)
}

// HandleCreateRestorationTask godoc
//
//	@Summary	Create restoration task
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Item ID"
//	@Param		parentId	path		string						true	"Parent ID"
//	@Param		payload		body		repo.RestorationTaskInput	true	"Command input"
//	@Success	201			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/restoration-projects/{parentId}/tasks [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateRestorationTask() errchain.HandlerFunc {
	return issueChildEndpoint(false, http.StatusCreated, ctrl.svc.Garage.SaveRestorationTask)
}

// HandleUpdateRestorationTask godoc
//
//	@Summary	Update restoration task
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Item ID"
//	@Param		parentId	path		string						true	"Parent ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		payload		body		repo.RestorationTaskInput	true	"Command input"
//	@Success	200			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/restoration-projects/{parentId}/tasks/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateRestorationTask() errchain.HandlerFunc {
	return issueChildEndpoint(true, http.StatusOK, ctrl.svc.Garage.SaveRestorationTask)
}

// HandleLinkIssueDocument godoc
//
//	@Summary	Link an indexed document and issue record
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string					true	"Item ID"
//	@Param		parentId	path		string					true	"Parent record ID"
//	@Param		payload		body		repo.WorkDocumentInput	true	"Command input"
//	@Success	201			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/issues/{parentId}/documents [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleLinkIssueDocument() errchain.HandlerFunc {
	return issueChildEndpoint(false, http.StatusCreated,
		func(auth services.Context, itemID, parentID, _ uuid.UUID, input repo.WorkDocumentInput, now time.Time) (services.IssueWriteResult, error) {
			return ctrl.svc.Garage.LinkWorkDocument(auth, itemID, parentID, repo.WorkDocumentIssue, input, now)
		})
}

// HandleUnlinkIssueDocument godoc
//
//	@Summary	Unlink an indexed document and issue record
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string				true	"Item ID"
//	@Param		parentId	path		string				true	"Parent record ID"
//	@Param		recordId	path		string				true	"Document link ID"
//	@Param		payload		body		repo.IssueRequest	true	"Command input"
//	@Success	200			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/issues/{parentId}/documents/{recordId}/unlink [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUnlinkIssueDocument() errchain.HandlerFunc {
	return issueChildEndpoint(true, http.StatusOK,
		func(auth services.Context, itemID, parentID, linkID uuid.UUID, input repo.IssueRequest, now time.Time) (services.IssueWriteResult, error) {
			return ctrl.svc.Garage.UnlinkWorkDocument(auth, itemID, parentID, linkID, repo.WorkDocumentIssue, input, now)
		})
}

// HandleLinkRestorationDocument godoc
//
//	@Summary	Link an indexed document and restoration record
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string					true	"Item ID"
//	@Param		parentId	path		string					true	"Parent record ID"
//	@Param		payload		body		repo.WorkDocumentInput	true	"Command input"
//	@Success	201			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/restoration-projects/{parentId}/documents [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleLinkRestorationDocument() errchain.HandlerFunc {
	return issueChildEndpoint(false, http.StatusCreated,
		func(auth services.Context, itemID, parentID, _ uuid.UUID, input repo.WorkDocumentInput, now time.Time) (services.IssueWriteResult, error) {
			return ctrl.svc.Garage.LinkWorkDocument(auth, itemID, parentID, repo.WorkDocumentProject, input, now)
		})
}

// HandleUnlinkRestorationDocument godoc
//
//	@Summary	Unlink an indexed document and restoration record
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string				true	"Item ID"
//	@Param		parentId	path		string				true	"Parent record ID"
//	@Param		recordId	path		string				true	"Document link ID"
//	@Param		payload		body		repo.IssueRequest	true	"Command input"
//	@Success	200			{object}	services.IssueWriteResult
//	@Router		/v1/entities/{id}/restoration-projects/{parentId}/documents/{recordId}/unlink [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUnlinkRestorationDocument() errchain.HandlerFunc {
	return issueChildEndpoint(true, http.StatusOK,
		func(auth services.Context, itemID, parentID, linkID uuid.UUID, input repo.IssueRequest, now time.Time) (services.IssueWriteResult, error) {
			return ctrl.svc.Garage.UnlinkWorkDocument(auth, itemID, parentID, linkID, repo.WorkDocumentProject, input, now)
		})
}
