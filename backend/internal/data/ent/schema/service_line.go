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

type ServiceLine struct{ ent.Schema }

func (ServiceLine) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ServiceLine) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("visit_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("historical_event_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("role_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("custom_revision_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("related_line_id", uuid.UUID{}).Optional().Nillable(),
		field.Int("line_order"),
		field.String("operation_key").MaxLen(100),
		field.Int("operation_revision"),
		field.String("definition"),
		field.String("answers"),
		field.String("action").MaxLen(40),
		field.String("effect").MaxLen(60),
		field.String("category").MaxLen(50),
		field.Bool("follow_up").Default(false),
		field.String("notes").MaxLen(1500).Default(""),
		field.Int64("parts_minor").Optional().Nillable(),
		field.Int64("labor_minor").Optional().Nillable(),
		field.Int64("discount_minor").Optional().Nillable(),
		field.Int64("amount_minor").Optional().Nillable(),
	}
}

func (ServiceLine) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("visit", ServiceVisit.Type).Field("visit_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("historical_event", HistoricalEvent.Type).Field("historical_event_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("role", EquipmentRole.Type).Field("role_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("custom_revision", ServiceOperationRevision.Type).Field("custom_revision_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("related_line", ServiceLine.Type).Field("related_line_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.From("referring_lines", ServiceLine.Type).Ref("related_line"),
	}
}

func (ServiceLine) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("visit_id", "line_order").Unique(),
		index.Fields("historical_event_id", "line_order").Unique(),
		index.Fields("operation_key", "visit_id"),
		index.Fields("role_id"),
	}
}
