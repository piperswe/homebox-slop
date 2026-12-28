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

type GarageExpense struct{ ent.Schema }

func (GarageExpense) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageExpense) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("date").MaxLen(10),
		field.String("category").MaxLen(30),
		field.String("kind").MaxLen(10),
		field.String("title").MaxLen(255),
		field.String("notes").MaxLen(2500).Default(""),
		field.Int64("amount_minor").Optional().Nillable(),
		field.String("currency").MaxLen(10),
		field.Int("currency_exponent").Default(0),
		field.String("collection_currency").MaxLen(10).Optional().Nillable(),
		field.Int64("converted_minor").Optional().Nillable(),
		field.Int("converted_exponent").Default(0),
		field.String("conversion_source").MaxLen(255).Default(""),
		field.UUID("attachment_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("credit_visit_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("purchase_item_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("renewal_term_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("coverage_term_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("project_id", uuid.UUID{}).Optional().Nillable(),

		field.Int("revision").Default(1),
	}
}

func (GarageExpense) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("attachment", Attachment.Type).Field("attachment_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("credit_visit", ServiceVisit.Type).Field("credit_visit_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("purchase_item", Entity.Type).Field("purchase_item_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("renewal_term", GarageRenewalTerm.Type).Field("renewal_term_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("coverage_term", GarageCoverageTerm.Type).Field("coverage_term_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("project", GarageRestorationProject.Type).Field("project_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (GarageExpense) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "date", "id"),
		index.Fields("entity_id", "date", "id"),
		index.Fields("attachment_id"),
		index.Fields("credit_visit_id"),
		// Match the production UNIQUE constraint while allowing multiple NULLs.
		index.Fields("purchase_item_id").Unique(),
		index.Fields("renewal_term_id"),
		index.Fields("coverage_term_id"),
		index.Fields("project_id"),
	}
}
