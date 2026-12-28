package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

type GarageComponent struct{ ent.Schema }

func (GarageComponent) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageComponent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"garage_components_revision_check":        "revision > 0",
		"garage_components_original_host_check":   "original_host_id IS NULL OR (original_host_id <> part_id AND origin = 'factory')",
		"garage_components_designated_host_check": "designated_host_id IS NULL OR designated_host_id <> part_id",
	})}
}

func (GarageComponent) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("part_id", uuid.UUID{}).Immutable(),
		field.UUID("original_host_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("designated_host_id", uuid.UUID{}).Optional().Nillable(),
		field.Enum("kind").Values("part", "accessory", "key").Default("part"),
		field.Enum("origin").Values("unknown", "factory", "replacement").Default("unknown"),
		field.Enum("confidence").Values("unknown", "reported", "confirmed").Default("unknown"),
		field.String("source").MaxLen(1000).Default(""),
		field.Int("revision").Default(1).Positive(),
	}
}

func (GarageComponent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("part", Entity.Type).Field("part_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("original_host", Entity.Type).Field("original_host_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("designated_host", Entity.Type).Field("designated_host_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("prior_usage", GarageComponentPriorUsage.Type).
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (GarageComponent) Indexes() []ent.Index {
	// Edge-bound fields do not generate a unique column from field.Unique.
	return []ent.Index{index.Fields("part_id").Unique(), index.Fields("original_host_id", "part_id"), index.Fields("designated_host_id", "part_id")}
}

type GarageComponentPriorUsage struct{ ent.Schema }

func (GarageComponentPriorUsage) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageComponentPriorUsage) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("component_id", uuid.UUID{}).Immutable(),
		field.String("measure").MaxLen(80),
		field.Enum("dimension").Values("distance", "duration", "cycles", "volume"),
		field.String("raw_value").MaxLen(20),
		field.String("raw_unit").MaxLen(16),
		field.Bool("complete").Default(false),
	}
}

func (GarageComponentPriorUsage) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("component", GarageComponent.Type).Ref("prior_usage").Field("component_id").Unique().Required().Immutable(),
	}
}

func (GarageComponentPriorUsage) Indexes() []ent.Index {
	return []ent.Index{index.Fields("component_id", "measure").Unique()}
}

type GarageCompatibilityEvidence struct{ ent.Schema }

func (GarageCompatibilityEvidence) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageCompatibilityEvidence) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("part_id", uuid.UUID{}).Immutable(),
		field.UUID("role_id", uuid.UUID{}).Immutable(),
		field.UUID("adapter_id", uuid.UUID{}).Optional().Nillable(),
		field.Enum("state").Values("unknown", "compatible", "incompatible", "conditional"),
		field.Enum("source").Values("owner", "published"),
		field.String("reference").MaxLen(1000).Default(""),
		field.String("constraints").MaxLen(1000).Default(""),
		field.Int("revision").Default(1).Positive(),
	}
}

func (GarageCompatibilityEvidence) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("part", Entity.Type).Field("part_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("role", EquipmentRole.Type).Field("role_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("adapter", Entity.Type).Field("adapter_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (GarageCompatibilityEvidence) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id", "part_id", "role_id", "id")}
}
