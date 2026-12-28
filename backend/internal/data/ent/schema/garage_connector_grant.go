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

type GarageConnectorGrant struct{ ent.Schema }

func (GarageConnectorGrant) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageConnectorGrant) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"garage_connector_grants_rate_count_check": "rate_count BETWEEN 0 AND 12",
	})}
}

func (GarageConnectorGrant) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("meter_id", uuid.UUID{}).Optional().Nillable(),
		field.Enum("source").Values("bmw-cardata", "elm327-obd2").Immutable(),
		field.Bool("allow_readings"),
		field.Bool("allow_summary"),
		field.Bytes("secret_digest").Optional().Sensitive(),
		field.Time("expires_at"),
		field.Time("revoked_at").Optional().Nillable(),
		field.Time("last_sync_at").Optional().Nillable(),
		field.Time("source_clock").Optional().Nillable(),
		field.Time("rate_window").Optional().Nillable(),
		field.Int("rate_count").Default(0).NonNegative().Max(12),
	}
}

func (GarageConnectorGrant) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("meter", UsageMeter.Type).Field("meter_id").Unique().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.From("drafts", GarageConnectorDraft.Type).Ref("grant"),
	}
}

func (GarageConnectorGrant) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "source").Unique(),
		index.Fields("group_id"),
		index.Fields("meter_id"),
		index.Fields("secret_digest").Unique(),
	}
}
