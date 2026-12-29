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

type GarageInstallation struct{ ent.Schema }

func (GarageInstallation) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageInstallation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("part_id", uuid.UUID{}).Immutable(),
		field.UUID("host_id", uuid.UUID{}).Immutable(),
	}
}

func (GarageInstallation) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("part", Entity.Type).Field("part_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("host", Entity.Type).Field("host_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("revisions", GarageInstallationRevision.Type),
	}
}

func (GarageInstallation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "part_id", "id"),
		index.Fields("group_id", "host_id", "id"),
	}
}

type GarageInstallationAction struct{ ent.Schema }

func (GarageInstallationAction) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageInstallationAction) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("undo_of_id", uuid.UUID{}).Optional().Nillable().Unique().Immutable(),
		field.String("kind").MaxLen(24).Immutable(),
		field.String("actor_label").MaxLen(255).Immutable(),
		field.String("reason").MaxLen(1000).Default("").Immutable(),
		field.Text("wheel_warnings").Optional().Nillable().Immutable(),
	}
}

func (GarageInstallationAction) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("undone_by", GarageInstallationAction.Type).Unique().
			From("undo_of").Field("undo_of_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.NoAction}),
		edge.To("revisions", GarageInstallationRevision.Type),
	}
}

func (GarageInstallationAction) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id", "id")}
}

type GarageInstallationRevision struct{ ent.Schema }

func (GarageInstallationRevision) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageInstallationRevision) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("installation_id", uuid.UUID{}).Immutable(),
		field.UUID("action_id", uuid.UUID{}).Immutable(),
		field.UUID("role_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("start_line_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("end_line_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("adapter_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("start_date").MaxLen(10).Immutable(),
		field.String("start_time").MaxLen(5).Default("").Immutable(),
		field.Int("start_order").Immutable(),
		field.String("end_date").MaxLen(10).Default("").Immutable(),
		field.String("end_time").MaxLen(5).Default("").Immutable(),
		field.Int("end_order").Default(0).Immutable(),
		field.Bool("observed").Default(false).Immutable(),
		field.Bool("voided").Default(false).Immutable(),
		field.Bool("current").Default(true),
		field.Int("revision").Positive().Immutable(),
	}
}

func (GarageInstallationRevision) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("installation", GarageInstallation.Type).Ref("revisions").Field("installation_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.From("action", GarageInstallationAction.Type).Ref("revisions").Field("action_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("role", EquipmentRole.Type).Field("role_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("start_line", ServiceLine.Type).Field("start_line_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("end_line", ServiceLine.Type).Field("end_line_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("adapter", Entity.Type).Field("adapter_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("readings", GarageInstallationReading.Type),
	}
}

func (GarageInstallationRevision) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("installation_id", "revision").Unique(),
		index.Fields("installation_id").Unique().Annotations(entsql.IndexWhere("current")),
		index.Fields("action_id", "installation_id").Unique(),
		index.Fields("role_id", "current", "end_date"),
		index.Fields("start_line_id", "current"),
		index.Fields("end_line_id", "current"),
	}
}

type GarageInstallationReading struct{ ent.Schema }

func (GarageInstallationReading) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageInstallationReading) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("revision_id", uuid.UUID{}).Immutable(),
		field.UUID("meter_id", uuid.UUID{}).Immutable(),
		field.UUID("reading_id", uuid.UUID{}).Immutable(),
		field.Enum("boundary").Values("start", "end").Immutable(),
	}
}

func (GarageInstallationReading) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("revision", GarageInstallationRevision.Type).Ref("readings").Field("revision_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("meter", UsageMeter.Type).Field("meter_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("reading", UsageReading.Type).Field("reading_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (GarageInstallationReading) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("revision_id", "boundary", "meter_id").Unique(),
		index.Fields("reading_id", "revision_id"),
	}
}
