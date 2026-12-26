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

// GarageEnergyEvent stores both fuel stops and charge sessions so the unique
// expense edge applies across the two independent measurement streams.
type GarageEnergyEvent struct{ ent.Schema }

func (GarageEnergyEvent) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageEnergyEvent) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("expense_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("reading_id", uuid.UUID{}).Optional().Nillable(),
		field.Enum("stream").Values("fuel", "charging").Immutable(),
		field.Time("occurred_at"),
		field.String("local_date").NotEmpty().MaxLen(10),
		field.String("local_time").NotEmpty().MaxLen(5),
		field.String("energy_type").MaxLen(32),
		field.String("quantity").MaxLen(20),
		field.String("unit").MaxLen(16),
		field.String("basis").MaxLen(16),
		field.Bool("full").StorageKey("is_full").Default(false),
		field.Int("end_charge").Optional().Nillable().Min(1).Max(100),
		field.Bool("gap_before").Default(false),
		field.Bool("removed").Default(false),
		field.String("station").MaxLen(160).Default("").Sensitive(),
		field.Int("revision").Positive().Default(1),
	}
}

func (GarageEnergyEvent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("expense", GarageExpense.Type).Field("expense_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("reading", UsageReading.Type).Field("reading_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (GarageEnergyEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("expense_id").Unique(),
		index.Fields("reading_id"),
		index.Fields("entity_id", "stream", "occurred_at").Unique().
			Annotations(entsql.IndexWhere("NOT removed")),
		index.Fields("entity_id", "occurred_at", "id").StorageKey("garageenergyevent_active_timeline").
			Annotations(entsql.IndexWhere("NOT removed")),
		index.Fields("entity_id", "stream", "occurred_at").StorageKey("garageenergyevent_stream_timeline"),
		index.Fields("entity_id", "stream", "occurred_at").StorageKey("garageenergyevent_stream_resets").
			Annotations(entsql.IndexWhere("removed OR gap_before OR is_full")),
		index.Fields("entity_id", "local_date"),
	}
}

func (GarageEnergyEvent) Annotations() []entschema.Annotation {
	return []entschema.Annotation{entsql.Annotation{Checks: map[string]string{
		"energy_event_expense": `((removed AND expense_id IS NULL AND reading_id IS NULL AND
			station = '' AND energy_type = '' AND quantity = '' AND unit = '' AND basis = '' AND
			NOT is_full AND end_charge IS NULL AND NOT gap_before) OR
			(NOT removed AND expense_id IS NOT NULL AND energy_type <> '' AND quantity <> '' AND unit <> '' AND basis <> ''))`,
	}}}
}
