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

type Receipt struct{ ent.Schema }

func (Receipt) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (Receipt) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("uploaded_by", uuid.UUID{}).Optional().Nillable(),
		field.String("sha256").MaxLen(64),
		field.String("filename").MaxLen(255),
		field.String("mime_type").MaxLen(128),
		field.Int64("size"),
		field.String("storage_path").MaxLen(512),
		field.String("state").MaxLen(12).Default("uploaded"),
		field.String("kind").MaxLen(24).Default("unknown"),
		field.String("merchant").MaxLen(255).Default(""),
		field.String("order_number").MaxLen(128).Default(""),
		field.String("order_date").MaxLen(10).Default(""),
		field.String("currency").MaxLen(3).Default(""),
		field.Int("currency_exponent").Default(0),
		field.Int64("subtotal").Optional().Nillable(),
		field.Int64("discount").Optional().Nillable(),
		field.Int64("tax").Optional().Nillable(),
		field.Int64("shipping").Optional().Nillable(),
		field.Int64("total").Optional().Nillable(),
		field.Text("notes").Default(""),
		field.Text("parse_error").Default(""),
		field.Int("attempts").Default(0),
		field.UUID("claim_token", uuid.UUID{}).Optional().Nillable(),
		field.Time("lease_until").Optional().Nillable(),
		field.Time("parsed_at").Optional().Nillable(),
	}
}
func (Receipt) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("receipts_group"),
	}
}
func (Receipt) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "sha256").Unique(),
		index.Fields("group_id", "order_date"),
		index.Fields("state", "lease_until"),
		index.Fields("storage_path"),
	}
}

type ReceiptLine struct{ ent.Schema }

func (ReceiptLine) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (ReceiptLine) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("receipt_id", uuid.UUID{}).Immutable(),
		field.Int("position"),
		field.Text("description"),
		field.String("sku").MaxLen(128).Default(""),
		field.Float("quantity").Default(1),
		field.Int64("unit_price").Optional().Nillable(),
		field.Int64("discount").Optional().Nillable(),
		field.Int64("line_total").Optional().Nillable(),
		field.Int64("allocated_discount").Default(0),
		field.Int("page"),
		field.Bytes("vector").Optional(),
		field.String("vector_model").MaxLen(128).Default(""),
	}
}
func (ReceiptLine) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("receipt_lines_group"),
		edge.To("receipt", Receipt.Type).Field("receipt_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (ReceiptLine) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("receipt_id", "position").Unique(),
	}
}

type ReceiptClaim struct{ ent.Schema }

func (ReceiptClaim) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (ReceiptClaim) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("line_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.Float("quantity"),
		field.Int64("amount_minor"),
		field.Int64("extra"),
		field.UUID("run_id", uuid.UUID{}).Optional().Nillable(),
	}
}
func (ReceiptClaim) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("receipt_claims_group"),
		edge.To("line", ReceiptLine.Type).Field("line_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (ReceiptClaim) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id").Unique(),
		index.Fields("line_id"),
	}
}

type ReceiptAttachment struct{ ent.Schema }

func (ReceiptAttachment) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (ReceiptAttachment) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("receipt_id", uuid.UUID{}).Immutable(),
		field.UUID("attachment_id", uuid.UUID{}).Immutable(),
	}
}
func (ReceiptAttachment) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("receipt_attachments_group"),
		edge.To("receipt", Receipt.Type).Field("receipt_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("attachment", Attachment.Type).Field("attachment_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (ReceiptAttachment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("receipt_id", "attachment_id").Unique(),
		index.Fields("attachment_id"),
	}
}

type ReceiptDirectoryRevision struct{ ent.Schema }

func (ReceiptDirectoryRevision) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (ReceiptDirectoryRevision) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.Int64("revision").Default(0),
	}
}
func (ReceiptDirectoryRevision) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("receipt_directory_revisions_group"),
	}
}
func (ReceiptDirectoryRevision) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id").Unique(),
	}
}
