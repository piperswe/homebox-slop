package services

import (
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type IssueWriteResult struct {
	ID uuid.UUID `json:"id"`
}

type issueResourceWrite[T any] struct {
	ItemID   uuid.UUID
	RecordID uuid.UUID
	ParentID uuid.UUID
	Input    T
}

// Issues lists a page of an item's issues, the most severe first. The cursor is the
// NextCursor of the page before, or empty.
func (s *GarageService) Issues(ctx Context, itemID uuid.UUID, cursor string, limit int, open bool) (repo.IssuePage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.IssuePage{}, err
	}
	return s.repos.Garage.Issues(ctx, ctx.GID, itemID, cursor, size, open)
}

func (s *GarageService) IssueHistory(ctx Context, itemID, issueID uuid.UUID, before *repo.IssueTimelineCursor, followupCursor uuid.UUID, limit int) (repo.IssueDetail, error) {
	size, err := issueTimelineSize(before, limit)
	if err != nil {
		return repo.IssueDetail{}, err
	}
	return s.repos.Garage.IssueHistory(ctx, ctx.GID, itemID, issueID, before, followupCursor, size)
}

func (s *GarageService) CustomerIssueHistory(ctx Context, itemID, issueID uuid.UUID, before *repo.IssueTimelineCursor, limit int) (repo.CustomerIssueEvidence, error) {
	size, err := issueTimelineSize(before, limit)
	if err != nil {
		return repo.CustomerIssueEvidence{}, err
	}
	return s.repos.Garage.CustomerIssueHistory(ctx, ctx.GID, itemID, issueID, before, size)
}

func issueTimelineSize(before *repo.IssueTimelineCursor, limit int) (int, error) {
	if before != nil {
		if before.ID == uuid.Nil {
			return 0, garage.ErrIssueInput
		}
		if err := garage.IssueDate(before.Date, ""); err != nil {
			return 0, err
		}
	}
	return usagePageSize(limit)
}

func (s *GarageService) IssueInspections(ctx Context, itemID, checklistCursor, reportCursor uuid.UUID, limit int) (repo.IssueInspectionsPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.IssueInspectionsPage{}, err
	}
	return s.repos.Garage.IssueInspections(ctx, ctx.GID, itemID, checklistCursor, reportCursor, size)
}

func (s *GarageService) RestorationProjects(ctx Context, itemID, cursor uuid.UUID, limit int) (repo.RestorationProjectsPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.RestorationProjectsPage{}, err
	}
	return s.repos.Garage.RestorationProjects(ctx, ctx.GID, itemID, cursor, size)
}

func (s *GarageService) RestorationProject(ctx Context, itemID, id uuid.UUID) (repo.RestorationProjectView, error) {
	return s.repos.Garage.RestorationProject(ctx, ctx.GID, itemID, id)
}

func (s *GarageService) SaveIssue(ctx Context, itemID, id uuid.UUID, in repo.IssueEdit, now time.Time) (IssueWriteResult, error) {
	payload := issueResourceWrite[repo.IssueEdit]{ItemID: itemID, RecordID: id, Input: in}
	result, err := s.usageCommand(ctx, now, "m9_SaveIssue", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveIssue(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return IssueWriteResult{ID: result}, err
}

func (s *GarageService) TransitionIssue(ctx Context, itemID, id uuid.UUID, in repo.IssueTransitionInput, now time.Time) (IssueWriteResult, error) {
	payload := issueResourceWrite[repo.IssueTransitionInput]{ItemID: itemID, RecordID: id, Input: in}
	result, err := s.usageCommand(ctx, now, "m9_TransitionIssue", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.TransitionIssue(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return IssueWriteResult{ID: result}, err
}

func (s *GarageService) RecordIssueObservation(ctx Context, itemID, id uuid.UUID, in repo.IssueObservationInput, now time.Time) (IssueWriteResult, error) {
	payload := issueResourceWrite[repo.IssueObservationInput]{ItemID: itemID, RecordID: id, Input: in}
	result, err := s.usageCommand(ctx, now, "m9_RecordIssueObservation", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.RecordIssueObservation(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return IssueWriteResult{ID: result}, err
}

func (s *GarageService) LinkIssueVisit(ctx Context, itemID, id uuid.UUID, in repo.IssueVisitInput, now time.Time) (IssueWriteResult, error) {
	payload := issueResourceWrite[repo.IssueVisitInput]{ItemID: itemID, RecordID: id, Input: in}
	result, err := s.usageCommand(ctx, now, "m9_LinkIssueVisit", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.LinkIssueVisit(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return IssueWriteResult{ID: result}, err
}

func (s *GarageService) SaveIssueFollowup(ctx Context, itemID, parentID, id uuid.UUID, in repo.IssueFollowupInput, now time.Time) (IssueWriteResult, error) {
	payload := issueResourceWrite[repo.IssueFollowupInput]{ItemID: itemID, ParentID: parentID, RecordID: id, Input: in}
	result, err := s.usageCommand(ctx, now, "m9_SaveIssueFollowup", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveIssueFollowup(ctx, tx, ctx.GID, itemID, parentID, id, in, now)
	})
	return IssueWriteResult{ID: result}, err
}

func (s *GarageService) SaveIssueChecklist(ctx Context, itemID, id uuid.UUID, in repo.IssueChecklistInput, now time.Time) (IssueWriteResult, error) {
	in = in.Normalized()
	payload := issueResourceWrite[repo.IssueChecklistInput]{ItemID: itemID, RecordID: id, Input: in}
	result, err := s.usageCommand(ctx, now, "m9_SaveIssueChecklist", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveIssueChecklist(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return IssueWriteResult{ID: result}, err
}

func (s *GarageService) RecordIssueInspection(ctx Context, itemID uuid.UUID, in repo.IssueInspectionInput, now time.Time) (IssueWriteResult, error) {
	payload := issueResourceWrite[repo.IssueInspectionInput]{ItemID: itemID, Input: in}
	result, err := s.usageCommand(ctx, now, "m9_RecordIssueInspection", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.RecordIssueInspection(ctx, tx, ctx.GID, itemID, in, now)
	})
	return IssueWriteResult{ID: result}, err
}

func (s *GarageService) SaveRestorationProject(ctx Context, itemID, id uuid.UUID, in repo.RestorationProjectInput, now time.Time) (IssueWriteResult, error) {
	payload := issueResourceWrite[repo.RestorationProjectInput]{ItemID: itemID, RecordID: id, Input: in}
	result, err := s.usageCommand(ctx, now, "m9_SaveRestorationProject", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveRestorationProject(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return IssueWriteResult{ID: result}, err
}

func (s *GarageService) SaveRestorationTask(ctx Context, itemID, parentID, id uuid.UUID, in repo.RestorationTaskInput, now time.Time) (IssueWriteResult, error) {
	payload := issueResourceWrite[repo.RestorationTaskInput]{ItemID: itemID, ParentID: parentID, RecordID: id, Input: in}
	result, err := s.usageCommand(ctx, now, "m9_SaveRestorationTask", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveRestorationTask(ctx, tx, ctx.GID, itemID, parentID, id, in, now)
	})
	return IssueWriteResult{ID: result}, err
}

func (s *GarageService) LinkWorkDocument(ctx Context, itemID, ownerID uuid.UUID, owner repo.WorkDocumentOwner, in repo.WorkDocumentInput, now time.Time) (IssueWriteResult, error) {
	payload := issueResourceWrite[repo.WorkDocumentInput]{ItemID: itemID, ParentID: ownerID, Input: in}
	id, err := s.usageCommand(ctx, now, "m9_document_link_"+string(owner), in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.LinkWorkDocument(ctx, tx, ctx.GID, itemID, ownerID, in.DocumentID, owner, now)
	})
	return IssueWriteResult{ID: id}, err
}

func (s *GarageService) UnlinkWorkDocument(ctx Context, itemID, ownerID, linkID uuid.UUID, owner repo.WorkDocumentOwner, in repo.IssueRequest, now time.Time) (IssueWriteResult, error) {
	payload := issueResourceWrite[repo.IssueRequest]{ItemID: itemID, ParentID: ownerID, RecordID: linkID, Input: in}
	id, err := s.usageCommand(ctx, now, "m9_document_unlink_"+string(owner), in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.UnlinkWorkDocument(ctx, tx, ctx.GID, itemID, ownerID, linkID, owner)
	})
	return IssueWriteResult{ID: id}, err
}
