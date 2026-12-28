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

type GarageConnectorDraft struct{ ent.Schema }

func (GarageConnectorDraft) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageConnectorDraft) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"garage_connector_drafts_fingerprint_check": "length(fingerprint) = 64",
		"garage_connector_drafts_payload_check":     "((reason = 'diagnostics' AND codes IS NOT NULL AND value = '' AND unit = '') OR (reason <> 'diagnostics' AND codes IS NULL AND length(value) > 0 AND unit IN ('km', 'mi')))",
	})}
}

func (GarageConnectorDraft) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("grant_id", uuid.UUID{}).Immutable(),
		field.String("fingerprint").MinLen(64).MaxLen(64).NotEmpty().Immutable(),
		field.Time("observed_at").Immutable(),
		field.Time("expires_at").Immutable(),
		field.String("value").MaxLen(20).Default("").Immutable(),
		field.String("unit").MaxLen(2).Default("").Immutable(),
		field.JSON("codes", []string{}).Optional().Immutable(),
		field.Enum("reason").Values("diagnostics", "stale", "reset", "jump").Immutable(),
		field.Enum("state").Values("pending", "dismissed", "confirmed").Default("pending"),
	}
}

func (GarageConnectorDraft) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("grant", GarageConnectorGrant.Type).Field("grant_id").Unique().Required().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (GarageConnectorDraft) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("grant_id", "fingerprint").Unique(),
		index.Fields("expires_at"),
	}
}
