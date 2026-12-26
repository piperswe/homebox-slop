package repo

import (
	"context"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissue"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuefollowup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

func hasOpenIssueFollowup(sel *entsql.Selector) {
	issues := entsql.Table(garageissue.Table)
	followups := entsql.Table(garageissuefollowup.Table)
	sel.Where(entsql.Exists(entsql.Select(followups.C(garageissuefollowup.FieldID)).
		From(followups).Join(issues).
		On(followups.C(garageissuefollowup.FieldIssueID), issues.C(garageissue.FieldID)).
		Where(entsql.And(
			entsql.ColumnsEQ(issues.C(garageissue.FieldEntityID), sel.C(entity.FieldID)),
			entsql.NEQ(issues.C(garageissue.FieldState), string(garage.IssueResolved)),
			entsql.EQ(followups.C(garageissuefollowup.FieldClosedDate), ""),
		))))
}

func refreshResumedIssueFollowups(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, archived *bool, soldDate *time.Time, confirmed bool) error {
	retired := retiredVehicleForResume(archived, soldDate)
	if retired == nil || confirmed {
		return nil
	}
	hasFollowups, err := tx.Entity.Query().Where(entity.ID(itemID), entity.HasGroupWith(group.ID(gid)), retired, hasOpenIssueFollowup).Exist(ctx)
	if err != nil || !hasFollowups {
		return err
	}
	return markActiveGarageRemindersDirty(ctx, tx, gid)
}

func issueFollowupNotices(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID, today string) (map[uuid.UUID][]reminders.Notice, error) {
	out := make(map[uuid.UUID][]reminders.Notice)
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.GarageIssueFollowup.Query().Where(garageissuefollowup.ClosedDate(""), garageissuefollowup.DueDateLTE(today),
		garageissuefollowup.HasIssueWith(garageissue.EntityIDIn(ids...), garageissue.StateNEQ(string(garage.IssueResolved)),
			garageissue.HasEntityWith(entity.HasGroupWith(group.ID(gid))))).
		WithIssue(func(q *ent.GarageIssueQuery) { q.Select(garageissue.FieldEntityID) }).
		Order(ent.Asc(garageissuefollowup.FieldDueDate, garageissuefollowup.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		itemID := row.Edges.Issue.EntityID
		out[itemID] = append(out[itemID], reminders.Notice{
			Selector: reminders.Selector{IssueFollowupID: row.ID},
			Sources: []reminders.Source{{
				Key:  reminders.Key{IssueFollowupID: row.ID, Stage: reminders.Due},
				Name: row.Title, Day: row.DueDate,
			}},
		})
	}
	return out, nil
}
