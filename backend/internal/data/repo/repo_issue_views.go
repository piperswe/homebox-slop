package repo

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissue"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissueevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuefollowup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuetransition"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageobservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageworkdocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type IssueSummary struct {
	ID           uuid.UUID         `json:"id"`
	Title        string            `json:"title"`
	State        garage.IssueState `json:"state"`
	Severity     string            `json:"severity"`
	FirstDate    string            `json:"firstDate"`
	Revision     int               `json:"revision"`
	NextFollowup string            `json:"nextFollowup,omitempty" extensions:"x-nullable,x-omitempty"`
}

type IssuePage struct {
	GroupID   uuid.UUID `json:"groupId"`
	OpenCount int       `json:"openCount"`
	// Version is another number after any issue of the item is added or changed. Issues
	// can move to another page then, so pages of two versions do not make one list.
	Version    int            `json:"version"`
	Issues     []IssueSummary `json:"issues"`
	NextCursor string         `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

type IssueTimelineCursor struct {
	Date string    `json:"date"`
	ID   uuid.UUID `json:"id"`
}

type IssueTimelineEvent struct {
	IssueTimelineCursor
	sequence     int
	Kind         string            `json:"kind"`
	State        garage.IssueState `json:"state,omitempty"        extensions:"x-nullable,x-omitempty"`
	Title        string            `json:"title,omitempty"        extensions:"x-nullable,x-omitempty"`
	Source       string            `json:"source,omitempty"       extensions:"x-nullable,x-omitempty"`
	Symptoms     string            `json:"symptoms,omitempty"     extensions:"x-nullable,x-omitempty"`
	Finding      string            `json:"finding,omitempty"      extensions:"x-nullable,x-omitempty"`
	PrivateNotes string            `json:"privateNotes,omitempty" extensions:"x-nullable,x-omitempty"`
	Codes        []string          `json:"codes,omitempty"        extensions:"x-nullable,x-omitempty"`
	ReadingID    *uuid.UUID        `json:"readingId,omitempty"    extensions:"x-nullable,x-omitempty"`
	ReadingValue string            `json:"readingValue,omitempty" extensions:"x-nullable,x-omitempty"`
	ReadingUnit  string            `json:"readingUnit,omitempty"  extensions:"x-nullable,x-omitempty"`
	VisitID      *uuid.UUID        `json:"visitId,omitempty"      extensions:"x-nullable,x-omitempty"`
	Evidence     []EvidenceLink    `json:"evidence,omitempty"     extensions:"x-nullable,x-omitempty"`
}

type IssueFollowupView struct {
	ID         uuid.UUID `json:"id"`
	Title      string    `json:"title"`
	DueDate    string    `json:"dueDate"`
	ClosedDate string    `json:"closedDate,omitempty" extensions:"x-nullable,x-omitempty"`
	Revision   int       `json:"revision"`
}

type IssueDetail struct {
	IssueSummary
	GroupID         uuid.UUID            `json:"groupId"`
	Symptoms        string               `json:"symptoms"`
	InspectionID    *uuid.UUID           `json:"inspectionId,omitempty"    extensions:"x-nullable,x-omitempty"`
	InspectionCheck *int                 `json:"inspectionCheck,omitempty" extensions:"x-nullable,x-omitempty"`
	Timeline        []IssueTimelineEvent `json:"timeline"`
	NextTimeline    *IssueTimelineCursor `json:"nextTimeline,omitempty"    extensions:"x-nullable,x-omitempty"`
	Followups       []IssueFollowupView  `json:"followups"`
	NextFollowupID  *uuid.UUID           `json:"nextFollowupId,omitempty"  extensions:"x-nullable,x-omitempty"`
	Documents       []WorkDocumentView   `json:"documents"`
}

// CustomerIssueEvidence is an allowlist of facts for a shareable timeline.
// All editable prose, document references, and private notes stay in IssueDetail.
type CustomerIssueEvidence struct {
	State     garage.IssueState    `json:"state"`
	FirstDate string               `json:"firstDate"`
	Events    []CustomerIssueEvent `json:"events"`
	Next      *IssueTimelineCursor `json:"next,omitempty" extensions:"x-nullable,x-omitempty"`
}

type CustomerIssueEvent struct {
	Date  string            `json:"date"`
	Kind  string            `json:"kind"`
	State garage.IssueState `json:"state,omitempty" extensions:"x-nullable,x-omitempty"`
}

func summarizeIssue(row *ent.GarageIssue) IssueSummary {
	return IssueSummary{ID: row.ID, Title: row.Title, State: garage.IssueState(row.State),
		Severity: row.Severity, FirstDate: row.FirstDate, Revision: row.Revision}
}

// issueRank sorts issues by what needs attention first. An issue that is resolved
// comes after all others, however severe it was.
func issueRank(state garage.IssueState, severity string) int {
	rank := 3
	switch severity {
	case "critical":
		rank = 0
	case "high":
		rank = 1
	case "moderate":
		rank = 2
	}
	if state == garage.IssueResolved {
		rank += 4
	}
	return rank
}

// An issue cursor holds the rank that the last issue of the page had, because the
// issue can be resolved or get another severity before the next page is read.
func issueCursor(rank int, id uuid.UUID) string {
	return fmt.Sprintf("%d-%s", rank, id)
}

func parseIssueCursor(cursor string) (int, uuid.UUID, error) {
	head, tail, _ := strings.Cut(cursor, "-")
	rank, err := strconv.Atoi(head)
	if err != nil || rank < 0 || rank > 7 {
		return 0, uuid.Nil, fmt.Errorf("%w: invalid cursor", garage.ErrIssueInput)
	}
	id, err := uuid.Parse(tail)
	if err != nil {
		return 0, uuid.Nil, fmt.Errorf("%w: invalid cursor", garage.ErrIssueInput)
	}
	return rank, id, nil
}

func issueRankColumn(s *entsql.Selector) string {
	return fmt.Sprintf(`(CASE %s WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'moderate' THEN 2 ELSE 3 END + CASE %s WHEN '%s' THEN 4 ELSE 0 END)`,
		s.C(garageissue.FieldSeverity), s.C(garageissue.FieldState), garage.IssueResolved)
}

// Issues lists a page of an item's issues, the most severe first and what is resolved
// last. The cursor is the NextCursor of the page before, or empty.
func (r *GarageRepository) Issues(ctx context.Context, gid, itemID uuid.UUID, cursor string, limit int, open bool) (IssuePage, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return IssuePage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := serviceItem(ctx, tx.Client(), gid, itemID); err != nil {
		return IssuePage{}, err
	}
	query := issuesForItem(tx.Client(), gid, itemID)
	version, err := query.Clone().Aggregate(func(s *entsql.Selector) string {
		return "COALESCE(SUM(" + s.C(garageissue.FieldRevision) + "), 0)"
	}).Int(ctx)
	if err != nil {
		return IssuePage{}, err
	}
	count, err := query.Clone().Where(garageissue.StateNEQ(string(garage.IssueResolved))).Count(ctx)
	if err != nil {
		return IssuePage{}, err
	}
	if open {
		query.Where(garageissue.StateNEQ(string(garage.IssueResolved)))
	}
	if cursor != "" {
		rank, last, err := parseIssueCursor(cursor)
		if err != nil {
			return IssuePage{}, err
		}
		query.Where(func(s *entsql.Selector) {
			s.Where(entsql.P(func(b *entsql.Builder) {
				column := issueRankColumn(s)
				b.WriteString("(" + column + " > ").Arg(rank)
				b.WriteString(" OR (" + column + " = ").Arg(rank)
				b.WriteString(" AND " + s.C(garageissue.FieldID) + " > ").Arg(last)
				b.WriteString("))")
			}))
		})
	}
	rows, err := query.Order(func(s *entsql.Selector) {
		s.OrderExpr(entsql.Expr(issueRankColumn(s) + ", " + s.C(garageissue.FieldID)))
	}).Limit(limit + 1).All(ctx)
	if err != nil {
		return IssuePage{}, err
	}
	page := IssuePage{GroupID: gid, OpenCount: count, Version: version, Issues: []IssueSummary{}}
	if len(rows) > limit {
		last := rows[limit-1]
		page.NextCursor = issueCursor(issueRank(garage.IssueState(last.State), last.Severity), last.ID)
		rows = rows[:limit]
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	var next []struct {
		IssueID uuid.UUID `json:"issue_id"`
		Date    string    `json:"date"`
	}
	if len(ids) != 0 {
		err = tx.GarageIssueFollowup.Query().Where(garageissuefollowup.IssueIDIn(ids...), garageissuefollowup.ClosedDate("")).
			GroupBy(garageissuefollowup.FieldIssueID).Aggregate(ent.As(ent.Min(garageissuefollowup.FieldDueDate), "date")).Scan(ctx, &next)
		if err != nil {
			return IssuePage{}, err
		}
	}
	dates := make(map[uuid.UUID]string, len(next))
	for _, followup := range next {
		dates[followup.IssueID] = followup.Date
	}
	for _, row := range rows {
		summary := summarizeIssue(row)
		summary.NextFollowup = dates[row.ID]
		page.Issues = append(page.Issues, summary)
	}
	return page, nil
}

func (r *GarageRepository) OpenIssueCounts(ctx context.Context, gid uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	counts := make(map[uuid.UUID]int, len(ids))
	if len(ids) == 0 {
		return counts, nil
	}
	var rows []struct {
		EntityID uuid.UUID `json:"entity_id"`
		Count    int       `json:"count"`
	}
	err := r.db.GarageIssue.Query().Where(garageissue.EntityIDIn(ids...), garageissue.StateNEQ(string(garage.IssueResolved)),
		garageissue.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).
		GroupBy(garageissue.FieldEntityID).Aggregate(ent.Count()).Scan(ctx, &rows)
	for _, row := range rows {
		counts[row.EntityID] = row.Count
	}
	return counts, err
}

func (r *GarageRepository) IssueHistory(ctx context.Context, gid, itemID, issueID uuid.UUID, before *IssueTimelineCursor, followupCursor uuid.UUID, limit int) (IssueDetail, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return IssueDetail{}, err
	}
	defer func() { _ = tx.Rollback() }()
	row, err := checkedIssue(ctx, tx.Client(), gid, itemID, issueID)
	if err != nil {
		return IssueDetail{}, err
	}
	events, err := issueTimeline(ctx, tx.Client(), row.ID, before, limit+1)
	if err != nil {
		return IssueDetail{}, err
	}
	out := IssueDetail{IssueSummary: summarizeIssue(row), GroupID: gid, Symptoms: row.Symptoms,
		InspectionID: row.InspectionID, InspectionCheck: row.InspectionCheck, Timeline: events, Followups: []IssueFollowupView{}}
	if len(events) > limit {
		out.NextTimeline = &events[limit-1].IssueTimelineCursor
		out.Timeline = events[:limit]
	}
	query := tx.GarageIssueFollowup.Query().Where(garageissuefollowup.IssueID(issueID))
	next, err := query.Clone().Where(garageissuefollowup.ClosedDate("")).Order(ent.Asc(garageissuefollowup.FieldDueDate)).First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return IssueDetail{}, err
	}
	if next != nil {
		out.NextFollowup = next.DueDate
	}
	if followupCursor != uuid.Nil {
		query.Where(garageissuefollowup.IDGT(followupCursor))
	}
	followups, err := query.Order(ent.Asc(garageissuefollowup.FieldID)).Limit(limit + 1).All(ctx)
	if err != nil {
		return IssueDetail{}, err
	}
	if len(followups) > limit {
		out.NextFollowupID = &followups[limit-1].ID
		followups = followups[:limit]
	}
	for _, followup := range followups {
		out.Followups = append(out.Followups, IssueFollowupView{ID: followup.ID, Title: followup.Title,
			DueDate: followup.DueDate, ClosedDate: followup.ClosedDate, Revision: followup.Revision})
	}
	out.Documents, err = workDocuments(ctx, tx.Client(), gid, itemID, garageworkdocument.IssueID(issueID))
	return out, err
}

func (r *GarageRepository) CustomerIssueHistory(ctx context.Context, gid, itemID, issueID uuid.UUID, before *IssueTimelineCursor, limit int) (CustomerIssueEvidence, error) {
	detail, err := r.IssueHistory(ctx, gid, itemID, issueID, before, uuid.Nil, limit)
	if err != nil {
		return CustomerIssueEvidence{}, err
	}
	out := CustomerIssueEvidence{State: detail.State, FirstDate: detail.FirstDate,
		Events: make([]CustomerIssueEvent, 0, len(detail.Timeline)), Next: detail.NextTimeline}
	for _, event := range detail.Timeline {
		out.Events = append(out.Events, CustomerIssueEvent{Date: event.Date, Kind: event.Kind, State: event.State})
	}
	return out, nil
}

func issueTimeline(ctx context.Context, db *ent.Client, issueID uuid.UUID, before *IssueTimelineCursor, limit int) ([]IssueTimelineEvent, error) {
	transitions := db.GarageIssueTransition.Query().Where(garageissuetransition.IssueID(issueID))
	observations := db.GarageObservation.Query().Where(garageobservation.IssueID(issueID)).WithReading()
	visits := db.GarageIssueVisit.Query().Where(garageissuevisit.IssueID(issueID))
	if before != nil {
		sequence, err := issueTimelineSequence(ctx, db, issueID, *before)
		if err != nil {
			return nil, err
		}
		filter := func(s *entsql.Selector) {
			date, order := s.C("date"), s.C("timeline_sequence")
			s.Where(entsql.Or(entsql.LT(date, before.Date), entsql.And(entsql.EQ(date, before.Date), entsql.LT(order, sequence))))
		}
		transitions.Where(filter)
		observations.Where(filter)
		visits.Where(filter)
	}
	t, err := transitions.Order(ent.Desc(garageissuetransition.FieldDate, garageissuetransition.FieldTimelineSequence)).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	o, err := observations.Order(ent.Desc(garageobservation.FieldDate, garageobservation.FieldTimelineSequence)).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	v, err := visits.Order(ent.Desc(garageissuevisit.FieldDate, garageissuevisit.FieldTimelineSequence)).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]IssueTimelineEvent, 0, len(t)+len(o)+len(v))
	for _, row := range t {
		items = append(items, IssueTimelineEvent{IssueTimelineCursor: IssueTimelineCursor{Date: row.Date, ID: row.ID}, sequence: row.TimelineSequence,
			Kind: "state", State: garage.IssueState(row.State), PrivateNotes: row.Notes})
	}
	oIDs := make([]uuid.UUID, 0, len(o))
	for _, row := range o {
		oIDs = append(oIDs, row.ID)
	}
	evidence := make(map[uuid.UUID][]EvidenceLink, len(oIDs))
	if len(oIDs) > 0 {
		rows, err := queryIssueEvidence(db).Where(garageissueevidence.ObservationIDIn(oIDs...)).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			evidence[*row.ObservationID] = append(evidence[*row.ObservationID], issueEvidenceLink(row))
		}
	}
	for _, row := range o {
		event := IssueTimelineEvent{IssueTimelineCursor: IssueTimelineCursor{Date: row.Date, ID: row.ID}, sequence: row.TimelineSequence, Kind: "observation",
			Source: row.Source, Symptoms: row.Symptoms, Finding: row.Finding, PrivateNotes: row.PrivateNotes,
			Codes: row.Codes, ReadingID: row.ReadingID, Evidence: evidence[row.ID]}
		if reading := row.Edges.Reading; reading != nil {
			event.ReadingValue, event.ReadingUnit = reading.RawValue, reading.RawUnit
		}
		items = append(items, event)
	}
	for _, row := range v {
		items = append(items, IssueTimelineEvent{IssueTimelineCursor: IssueTimelineCursor{Date: row.Date, ID: row.ID}, sequence: row.TimelineSequence,
			Kind: "visit", Title: row.Title, PrivateNotes: row.Notes, VisitID: row.VisitID})
	}
	slices.SortFunc(items, func(a, b IssueTimelineEvent) int {
		if byDate := cmp.Compare(b.Date, a.Date); byDate != 0 {
			return byDate
		}
		return cmp.Compare(b.sequence, a.sequence)
	})
	return items[:min(limit, len(items))], nil
}

// Resolve the cursor in the current issue so the public token stays date + ID.
func issueTimelineSequence(ctx context.Context, db *ent.Client, issueID uuid.UUID, before IssueTimelineCursor) (int, error) {
	filter := func(s *entsql.Selector) {
		s.Where(entsql.And(entsql.EQ(s.C("issue_id"), issueID), entsql.EQ(s.C("date"), before.Date), entsql.EQ(s.C("id"), before.ID)))
	}
	t, err := db.GarageIssueTransition.Query().Where(filter).Select(garageissuetransition.FieldTimelineSequence).Only(ctx)
	if !ent.IsNotFound(err) {
		if err != nil {
			return 0, err
		}
		return t.TimelineSequence, nil
	}
	o, err := db.GarageObservation.Query().Where(filter).Select(garageobservation.FieldTimelineSequence).Only(ctx)
	if !ent.IsNotFound(err) {
		if err != nil {
			return 0, err
		}
		return o.TimelineSequence, nil
	}
	v, err := db.GarageIssueVisit.Query().Where(garageissuevisit.IssueID(issueID), garageissuevisit.ID(before.ID)).
		Select(garageissuevisit.FieldDate, garageissuevisit.FieldTimelineSequence).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return 0, garage.ErrIssueInput
		}
		return 0, err
	}
	if v.Date != before.Date {
		return 0, fmt.Errorf("%w: the repair attempt date changed. Refresh the issue timeline", ErrServiceRevision)
	}
	return v.TimelineSequence, nil
}
