package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

type GarageWheelItem struct{ ent.Schema }

func (GarageWheelItem) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageWheelItem) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("item_id", uuid.UUID{}).Unique().Immutable(),
		field.String("kind").MaxLen(16).Immutable(),
		field.String("layout").MaxLen(16).Default(""),
		field.String("coverage").MaxLen(80).Default(""),
		field.String("size").MaxLen(80).Default(""),
		field.String("rear_size").MaxLen(80).Default(""),
		field.String("construction").MaxLen(16).Default(""),
		field.String("load_rating").MaxLen(80).Default(""),
		field.String("speed_rating").MaxLen(80).Default(""),
		field.String("manufacture_code").MaxLen(80).Default(""),
		field.String("manufactured_on").MaxLen(10).Default(""),
		field.String("direction").MaxLen(16).Default(""),
		field.String("break_in_distance").MaxLen(20).Default(""),
		field.String("break_in_unit").MaxLen(16).Default(""),
		field.String("warranty_distance").MaxLen(20).Default(""),
		field.String("warranty_unit").MaxLen(16).Default(""),
		field.Int("warranty_months").NonNegative().Default(0),
		field.String("warranty_notes").MaxLen(1000).Default(""),
		field.Int("revision").Positive().Default(1),
	}
}

// Match the checks already present in migration 000012 on both engines.
// Field validators check Set operations, not the resulting value of atomic
// Add operations, including concurrent and multi-row updates.
func (GarageWheelItem) Annotations() []entschema.Annotation {
	return []entschema.Annotation{entsql.Annotation{Checks: map[string]string{
		"garage_wheel_items_warranty_months_check": "warranty_months BETWEEN 0 AND 1200",
		"garage_wheel_items_revision_check":        "revision > 0",
	}}}
}

func (GarageWheelItem) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("item", Entity.Type).Field("item_id").Unique().Required().Immutable().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}

type GarageWheelMeasurement struct{ ent.Schema }

func (GarageWheelMeasurement) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageWheelMeasurement) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("item_id", uuid.UUID{}).Immutable(),
		field.UUID("tire_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("role_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("line_id", uuid.UUID{}).Optional().Nillable(),
		field.String("kind").MaxLen(16).Immutable(),
		field.String("observed_date").MaxLen(10),
		field.String("observed_time").MaxLen(5).Default(""),
		field.Int("observed_order").Positive(),
		field.String("raw_value").MaxLen(20),
		field.String("raw_unit").MaxLen(16),
		field.String("basis").MaxLen(16).Default(""),
		field.String("location").MaxLen(16).Default(""),
		field.Int("revision").Positive().Default(1),
	}
}

func (GarageWheelMeasurement) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("item", Entity.Type).Field("item_id").Unique().Required().Immutable().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("tire", Entity.Type).Field("tire_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("role", EquipmentRole.Type).Field("role_id").Unique().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("line", ServiceLine.Type).Field("line_id").Unique().Annotations(entsql.OnDelete(entsql.SetNull)),
	}
}

func (GarageWheelMeasurement) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "item_id", "observed_date", "observed_order", "id"),
		index.Fields("group_id", "tire_id", "observed_date", "observed_order", "id"),
		index.Fields("line_id"),
	}
}
