package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

type GarageIssue struct{ ent.Schema }
type GarageIssueTransition struct{ ent.Schema }
type GarageObservation struct{ ent.Schema }
type GarageIssueVisit struct{ ent.Schema }
type GarageIssueFollowup struct{ ent.Schema }

func (GarageIssue) Mixin() []ent.Mixin           { return []ent.Mixin{mixins.BaseMixin{}} }
func (GarageIssueTransition) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (GarageObservation) Mixin() []ent.Mixin     { return []ent.Mixin{mixins.BaseMixin{}} }
func (GarageIssueVisit) Mixin() []ent.Mixin      { return []ent.Mixin{mixins.BaseMixin{}} }
func (GarageIssueFollowup) Mixin() []ent.Mixin   { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageIssue) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("inspection_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.Int("inspection_check").NonNegative().Optional().Nillable().Immutable(),
		field.String("title").NotEmpty().MaxLen(200),
		field.String("symptoms").MaxLen(4000).Default(""),
		field.String("severity").MaxLen(12),
		field.String("state").MaxLen(16).Default("open"),
		field.String("first_date").MaxLen(10).Default(""),
		field.Int("revision").Positive().Default(1),
		field.Int("timeline_sequence").Positive().Default(1),
	}
}
func (GarageIssue) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("inspection", GarageInspection.Type).Field("inspection_id").Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
func (GarageIssue) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "id"), index.Fields("entity_id", "state"),
		index.Fields("inspection_id", "inspection_check").Unique(),
	}
}

func (GarageIssueTransition) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("issue_id", uuid.UUID{}).Immutable(),
		field.Int("revision").Positive().Immutable(),
		field.String("state").MaxLen(16).Immutable(),
		field.String("date").MaxLen(10).Immutable(),
		field.Int("timeline_sequence").Positive().Immutable(),
		field.String("notes").MaxLen(4000).Default("").Immutable(),
	}
}
func (GarageIssueTransition) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("issue", GarageIssue.Type).Field("issue_id").Required().Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}
func (GarageIssueTransition) Indexes() []ent.Index {
	return []ent.Index{index.Fields("issue_id", "revision").Unique(), index.Fields("issue_id", "date", "timeline_sequence")}
}

func (GarageObservation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("issue_id", uuid.UUID{}).Immutable(),
		field.UUID("reading_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("date").MaxLen(10).Immutable(),
		field.Int("timeline_sequence").Positive().Immutable(),
		field.String("source").NotEmpty().MaxLen(100).Immutable(),
		field.String("symptoms").MaxLen(4000).Default("").Immutable(),
		field.String("finding").MaxLen(4000).Default("").Immutable(),
		field.String("private_notes").MaxLen(4000).Default("").Immutable(),
		field.Strings("codes").Immutable(),
	}
}
func (GarageObservation) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("issue", GarageIssue.Type).Field("issue_id").Required().Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("reading", UsageReading.Type).Field("reading_id").Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.SetNull)),
	}
}
func (GarageObservation) Indexes() []ent.Index {
	return []ent.Index{index.Fields("issue_id", "date", "timeline_sequence"), index.Fields("reading_id")}
}

func (GarageIssueVisit) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("issue_id", uuid.UUID{}).Immutable(),
		field.UUID("visit_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("date").MaxLen(10).Immutable(),
		field.Int("timeline_sequence").Positive().Immutable(),
		field.String("title").NotEmpty().MaxLen(255).Immutable(),
		field.String("notes").MaxLen(4000).Default("").Immutable(),
	}
}
func (GarageIssueVisit) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("issue", GarageIssue.Type).Field("issue_id").Required().Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("visit", ServiceVisit.Type).Field("visit_id").Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.SetNull)),
	}
}
func (GarageIssueVisit) Indexes() []ent.Index {
	return []ent.Index{index.Fields("issue_id", "visit_id").Unique(), index.Fields("visit_id"), index.Fields("issue_id", "date", "timeline_sequence")}
}

func (GarageIssueFollowup) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("issue_id", uuid.UUID{}).Immutable(),
		field.String("title").NotEmpty().MaxLen(200),
		field.String("due_date").MaxLen(10),
		field.String("closed_date").MaxLen(10).Default(""),
		field.Int("revision").Positive().Default(1),
	}
}
func (GarageIssueFollowup) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("issue", GarageIssue.Type).Field("issue_id").Required().Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}
func (GarageIssueFollowup) Indexes() []ent.Index {
	return []ent.Index{index.Fields("issue_id", "closed_date", "due_date", "id")}
}
