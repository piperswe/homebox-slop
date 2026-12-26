package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

type VehicleProfile struct{ ent.Schema }

func (VehicleProfile) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (VehicleProfile) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("kind").NotEmpty().MaxLen(64),
		field.Int("definition_version").Positive(),
		field.Int("revision").Positive(),
		field.Int("model_year").Optional().Nillable(),
		field.String("market").Default("").MaxLen(64),
		field.String("generation").Default("").MaxLen(64),
		field.String("trim").Default("").MaxLen(64),
		field.String("powertrain").Default("").MaxLen(64),
		field.String("drivetrain").Default("").MaxLen(64),
		field.String("paint_code").Default("").MaxLen(64),
		field.String("vin").Default("").MaxLen(255).StructTag(`json:"-"`),
		field.String("frame_number").Default("").MaxLen(255).StructTag(`json:"-"`),
		field.String("identifier_format").NotEmpty().MaxLen(32),
		field.String("wheel_layout").NotEmpty().MaxLen(32),
		field.String("propulsion").NotEmpty().MaxLen(32),
		field.String("final_drive").NotEmpty().MaxLen(32),
		field.String("suspension").NotEmpty().MaxLen(32),
		field.String("battery").NotEmpty().MaxLen(32),
		field.Bool("registration"),
		field.String("distance_unit").NotEmpty().MaxLen(32),
		field.Bool("riding_hours"),
	}
}

func (VehicleProfile) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("entity", Entity.Type).Ref("vehicle_profile").Field("entity_id").Unique().Required().Immutable(),
	}
}

func (VehicleProfile) Indexes() []ent.Index {
	return []ent.Index{index.Fields("vin")}
}
