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

type GarageDocument struct{ ent.Schema }

func (GarageDocument) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageDocument) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"garage_documents_revision_check": "revision > 0",
	})}
}

func (GarageDocument) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("attachment_id", uuid.UUID{}).Immutable(),
		field.String("category").MaxLen(32),
		field.String("title").MaxLen(255).NotEmpty(),
		field.String("document_on").MaxLen(10).Default(""),
		field.Text("notes").MaxLen(2500).Default(""),
		field.Int("revision").Positive().Default(1),
	}
}

func (GarageDocument) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("attachment", Attachment.Type).Field("attachment_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.From("evidence", GarageDocumentEvidence.Type).Ref("document"),
	}
}

func (GarageDocument) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "attachment_id").Unique(),
		index.Fields("entity_id", "category", "id"),
		index.Fields("attachment_id"),
	}
}

type GarageProvenance struct{ ent.Schema }

func (GarageProvenance) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageProvenance) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("part_id", uuid.UUID{}).Optional().Nillable(),
		field.String("part_name").MaxLen(255).Default(""),
		field.String("kind").MaxLen(32),
		field.String("originality").MaxLen(20),
		field.String("confidence").MaxLen(20),
		field.String("source").MaxLen(500).NotEmpty(),
		field.String("precision").MaxLen(10),
		field.String("date_from").MaxLen(10).Default(""),
		field.String("date_to").MaxLen(10).Default(""),
		field.String("subject").MaxLen(255).NotEmpty(),
		field.Text("description").MaxLen(2500).Default(""),
		field.Int("revision").Positive().Default(1),
	}
}

func (GarageProvenance) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("part", Entity.Type).Field("part_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (GarageProvenance) Indexes() []ent.Index {
	return []ent.Index{index.Fields("entity_id", "id"), index.Fields("part_id")}
}

type GarageRenewalTerm struct{ ent.Schema }

func (GarageRenewalTerm) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageRenewalTerm) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("previous_id", uuid.UUID{}).Optional().Nillable().Unique().Immutable(),
		field.String("kind").MaxLen(20).Immutable(),
		field.String("jurisdiction").MaxLen(160).NotEmpty(),
		field.String("reference").MaxLen(160).Default(""),
		field.String("effective_on").MaxLen(10),
		field.String("expires_on").MaxLen(10).Default(""),
		field.Bool("remind").Default(false),
		field.Text("notes").MaxLen(2500).Default(""),
		field.Int("revision").Positive().Default(1),
	}
}

func (GarageRenewalTerm) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("next", GarageRenewalTerm.Type).Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.NoAction}).
			From("previous").Field("previous_id").Unique().Immutable(),
	}
}

func (GarageRenewalTerm) Indexes() []ent.Index {
	return []ent.Index{index.Fields("entity_id", "kind", "effective_on").Unique()}
}

type GaragePlatePeriod struct{ ent.Schema }

func (GaragePlatePeriod) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GaragePlatePeriod) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("jurisdiction").MaxLen(160).NotEmpty(),
		field.String("plate").MaxLen(80).Default(""),
		field.String("effective_on").MaxLen(10),
		field.Int("revision").Positive().Default(1),
	}
}

func (GaragePlatePeriod) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (GaragePlatePeriod) Indexes() []ent.Index {
	return []ent.Index{index.Fields("entity_id", "effective_on").Unique()}
}

type GarageCoverageTerm struct{ ent.Schema }

func (GarageCoverageTerm) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageCoverageTerm) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("previous_id", uuid.UUID{}).Optional().Nillable().Unique().Immutable(),
		field.UUID("meter_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("baseline_reading_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("wheel_source_id", uuid.UUID{}).Optional().Nillable().Unique().Immutable(),
		field.Bool("legacy_linked").Default(false),
		field.String("kind").MaxLen(20),
		field.String("name").MaxLen(255).NotEmpty(),
		field.String("starts_on").MaxLen(10).Default(""),
		field.String("expires_on").MaxLen(10).Default(""),
		field.Int("duration_months").NonNegative().Default(0),
		field.Int("duration_days").NonNegative().Default(0),
		field.Bool("lifetime").Default(false),
		field.String("usage_limit").MaxLen(20).Default(""),
		field.String("usage_unit").MaxLen(16).Default(""),
		field.String("usage_mode").MaxLen(16).Default(""),
		field.String("usage_source").MaxLen(16).Default(""),
		field.Bool("usage_inclusive").Default(false),
		field.String("provider").MaxLen(255).Default(""),
		field.String("reference").MaxLen(160).Default(""),
		field.String("claim_contact").MaxLen(500).Default(""),
		field.Text("exclusions").MaxLen(2500).Default(""),
		field.Text("notes").MaxLen(2500).Default(""),
		field.Bool("remind").Default(false),
		field.Int("revision").Positive().Default(1),
	}
}

func (GarageCoverageTerm) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("next", GarageCoverageTerm.Type).Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.NoAction}).
			From("previous").Field("previous_id").Unique().Immutable(),
		edge.To("meter", UsageMeter.Type).Field("meter_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("baseline_reading", UsageReading.Type).Field("baseline_reading_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("wheel_source", GarageWheelItem.Type).Field("wheel_source_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (GarageCoverageTerm) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "id"),
		index.Fields("entity_id").Unique().Annotations(entsql.IndexWhere("legacy_linked")),
		index.Fields("meter_id"), index.Fields("baseline_reading_id"),
	}
}

type GarageDocumentEvidence struct{ ent.Schema }

func (GarageDocumentEvidence) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"garage_document_evidence_source": "(CASE WHEN provenance_id IS NULL THEN 0 ELSE 1 END) + " +
			"(CASE WHEN renewal_id IS NULL THEN 0 ELSE 1 END) + " +
			"(CASE WHEN coverage_id IS NULL THEN 0 ELSE 1 END) + " +
			"(CASE WHEN observation_id IS NULL THEN 0 ELSE 1 END) = 1",
	})}
}

func (GarageDocumentEvidence) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageDocumentEvidence) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("document_id", uuid.UUID{}).Immutable(),
		field.UUID("provenance_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("renewal_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("coverage_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("observation_id", uuid.UUID{}).Optional().Nillable().Immutable(),
	}
}

func (GarageDocumentEvidence) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("document", GarageDocument.Type).Field("document_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("provenance", GarageProvenance.Type).Field("provenance_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("renewal", GarageRenewalTerm.Type).Field("renewal_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("coverage", GarageCoverageTerm.Type).Field("coverage_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("observation", CatalogComponentObservation.Type).Field("observation_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (GarageDocumentEvidence) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("provenance_id", "document_id").Unique(),
		index.Fields("renewal_id", "document_id").Unique(),
		index.Fields("coverage_id", "document_id").Unique(),
		index.Fields("observation_id", "document_id").Unique(),
		index.Fields("document_id"),
	}
}
