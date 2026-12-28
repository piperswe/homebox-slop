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

type CableDefinition struct{ ent.Schema }

func (CableDefinition) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableDefinition) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.String("registry_key"),
		field.String("category"),
		field.Int64("version"),
		field.String("label"),
		field.String("value_kind"),
		field.String("unit"),
		field.String("specification"),
		field.Bool("retired"),
	}
}

type CableMatingRule struct{ ent.Schema }

func (CableMatingRule) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableMatingRule) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.String("left_key"),
		field.String("right_key"),
		field.String("requirements"),
		field.Int64("revision"),
	}
}

type CableProfile struct{ ent.Schema }

func (CableProfile) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableProfile) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.Int64("definition_version"),
		field.Int64("revision"),
		field.String("kind"),
		field.Int64("length_mm").Optional().Nillable(),
		field.String("length_evidence"),
		field.String("colors"),
		field.String("construction"),
		field.String("shielding"),
		field.String("jacket"),
		field.String("environment_rating"),
		field.Bool("reserved"),
	}
}

type CableEndpoint struct{ ent.Schema }

func (CableEndpoint) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableEndpoint) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("profile_id", uuid.UUID{}),
		field.Int64("ordinal"),
		field.String("label"),
		field.String("connector_key"),
		field.String("termination"),
		field.String("subtype"),
		field.String("role"),
		field.String("details"),
		field.UUID("host_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("photo_id", uuid.UUID{}).Optional().Nillable(),
	}
}

type CableConfiguration struct{ ent.Schema }

func (CableConfiguration) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableConfiguration) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("profile_id", uuid.UUID{}),
		field.String("label"),
		field.Int64("revision"),
	}
}

type CableTip struct{ ent.Schema }

func (CableTip) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableTip) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("configuration_id", uuid.UUID{}),
		field.UUID("interface_id", uuid.UUID{}),
		field.UUID("tip_id", uuid.UUID{}).Optional().Nillable(),
		field.String("snapshot"),
	}
}

type CablePath struct{ ent.Schema }

func (CablePath) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CablePath) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("profile_id", uuid.UUID{}),
		field.UUID("from_id", uuid.UUID{}),
		field.UUID("to_id", uuid.UUID{}),
		field.String("direction"),
		field.String("kind"),
		field.String("protocols"),
		field.String("mapping"),
		field.Int64("length_mm").Optional().Nillable(),
		field.UUID("configuration_id", uuid.UUID{}).Optional().Nillable(),
	}
}

type CableChannel struct{ ent.Schema }

func (CableChannel) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableChannel) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("path_id", uuid.UUID{}),
		field.String("signal"),
		field.String("input_role"),
		field.String("output_role"),
		field.String("mapping"),
	}
}

type CableConverter struct{ ent.Schema }

func (CableConverter) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableConverter) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("path_id", uuid.UUID{}),
		field.Int64("input_min_mv").Optional().Nillable(),
		field.Int64("input_max_mv").Optional().Nillable(),
		field.Int64("output_mv").Optional().Nillable(),
		field.Int64("cutoff_mv").Optional().Nillable(),
		field.Int64("fuse_ma").Optional().Nillable(),
		field.String("details"),
	}
}

type CableRun struct{ ent.Schema }

func (CableRun) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableRun) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("profile_id", uuid.UUID{}),
		field.Time("observed_at"),
		field.String("method"),
		field.String("operator_label"),
		field.String("conditions"),
		field.String("outcome"),
		field.String("raw_text"),
		field.UUID("tester_id", uuid.UUID{}).Optional().Nillable(),
		field.String("tester_snapshot"),
		field.UUID("corrects_id", uuid.UUID{}).Optional().Nillable(),
	}
}

type CableEvidence struct{ ent.Schema }

func (CableEvidence) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableEvidence) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("profile_id", uuid.UUID{}),
		field.UUID("run_id", uuid.UUID{}).Optional().Nillable(),
		field.String("source_class"),
		field.String("outcome").Default("not_attempted"),
		field.Time("observed_at"),
		field.String("citation"),
		field.String("notes"),
		field.UUID("attachment_id", uuid.UUID{}).Optional().Nillable(),
	}
}

type CableAssertion struct{ ent.Schema }

func (CableAssertion) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableAssertion) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("profile_id", uuid.UUID{}),
		field.UUID("path_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("endpoint_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("configuration_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("channel_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("evidence_id", uuid.UUID{}),
		field.String("property_key"),
		field.String("family"),
		field.Int64("version"),
		field.String("status"),
		field.String("value_kind"),
		field.String("unit"),
		field.Int64("number_value").Optional().Nillable(),
		field.Bool("bool_value").Optional().Nillable(),
		field.String("key_value").Optional().Nillable(),
		field.Time("observed_at"),
		field.UUID("supersedes_id", uuid.UUID{}).Optional().Nillable(),
		field.Bool("is_current"),
	}
}

type CableValue struct{ ent.Schema }

func (CableValue) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableValue) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("assertion_id", uuid.UUID{}).Immutable(),
		field.String("member_key").Optional().Nillable(),
		field.Int64("width_px").Optional().Nillable(),
		field.Int64("height_px").Optional().Nillable(),
		field.Int64("refresh_mhz").Optional().Nillable(),
		field.Int64("depth_bits").Optional().Nillable(),
		field.String("hdr").Optional().Nillable(),
		field.String("chroma").Optional().Nillable(),
		field.Int64("lower_bound").Optional().Nillable(),
		field.Int64("upper_bound").Optional().Nillable(),
		field.Bool("lower_inclusive").Optional().Nillable(),
		field.Bool("upper_inclusive").Optional().Nillable(),
	}
}

type CableStockMovement struct{ ent.Schema }

func (CableStockMovement) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableStockMovement) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"cable_stock_movements_sequence_no_check": "sequence_no > 0",
	})}
}

func (CableStockMovement) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.Int64("sequence_no").Positive(),
		field.UUID("spool_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("lead_id", uuid.UUID{}).Optional().Nillable(),
		field.String("snapshot"),
		field.String("operation"),
		field.Time("occurred_at"),
		field.Int64("delta_mm").Optional().Nillable(),
		field.Int64("remaining_mm").Optional().Nillable(),
		field.Int64("waste_mm"),
		field.Int64("amount_minor"),
		field.String("currency"),
		field.UUID("corrects_id", uuid.UUID{}).Optional().Nillable(),
	}
}

type CablePort struct{ ent.Schema }

func (CablePort) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CablePort) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}),
		field.String("label"),
		field.String("connector_key"),
		field.String("termination"),
		field.String("role"),
		field.String("details"),
		field.Int64("revision"),
	}
}

type CableLink struct{ ent.Schema }

func (CableLink) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableLink) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("endpoint_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("port_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("configuration_id", uuid.UUID{}).Optional().Nillable(),
		field.Time("connected_at"),
		field.Time("disconnected_at").Optional().Nillable(),
		field.String("snapshot"),
		field.Int64("revision"),
	}
}

type CableReceipt struct{ ent.Schema }

func (CableReceipt) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (CableReceipt) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.String("caller").Immutable(),
		field.String("command").Immutable(),
		field.String("request_key").Immutable(),
		field.String("digest").Immutable(),
		field.String("result_ref").Immutable(),
		field.Time("expires_at").Immutable(),
	}
}

func (CableDefinition) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CableDefinition) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("group_id", "registry_key").Unique(),
	}
}

func (CableMatingRule) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CableMatingRule) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("group_id", "left_key", "right_key").Unique(),
	}
}

func (CableProfile) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.From("entity", Entity.Type).Ref("cable_profile").Field("entity_id").Unique().Required().Immutable(),
	}
}

func (CableProfile) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("entity_id").Unique(),
		index.Fields("group_id", "kind", "length_mm"),
	}
}

func (CableEndpoint) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("profile", CableProfile.Type).Field("profile_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("host", Entity.Type).Field("host_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("photo", Attachment.Type).Field("photo_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (CableEndpoint) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("group_id", "id").Unique().StorageKey("cable_endpoints_collection_id"),
		index.Fields("profile_id", "ordinal").Unique(),
		index.Fields("profile_id", "label").Unique(),
		index.Fields("group_id", "connector_key"),
		index.Fields("host_id"),
		index.Fields("photo_id"),
	}
}

func (CableConfiguration) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("profile", CableProfile.Type).Field("profile_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CableConfiguration) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("group_id", "id").Unique().StorageKey("cable_configurations_collection_id"),
		index.Fields("profile_id"),
	}
}

func (CableTip) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("configuration", CableConfiguration.Type).Field("configuration_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("interface", CableEndpoint.Type).Field("interface_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("tip", Entity.Type).Field("tip_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (CableTip) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("configuration_id", "interface_id").Unique(),
		index.Fields("tip_id"),
		index.Fields("interface_id"),
	}
}

func (CablePath) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("profile", CableProfile.Type).Field("profile_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("fromEndpoint", CableEndpoint.Type).Field("from_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("toEndpoint", CableEndpoint.Type).Field("to_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("configuration", CableConfiguration.Type).Field("configuration_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (CablePath) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("profile_id"),
		index.Fields("from_id", "to_id"),
		index.Fields("configuration_id"),
		index.Fields("to_id"),
	}
}

func (CableChannel) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("path", CablePath.Type).Field("path_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CableChannel) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("path_id", "signal"),
	}
}

func (CableConverter) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("path", CablePath.Type).Field("path_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CableConverter) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("path_id"),
	}
}

func (CableRun) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("profile", CableProfile.Type).Field("profile_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("tester", Entity.Type).Field("tester_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("corrections", CableRun.Type).Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.From("corrects", CableRun.Type).Ref("corrections").Field("corrects_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (CableRun) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("profile_id", "observed_at"),
		index.Fields("tester_id"),
		index.Fields("corrects_id"),
	}
}

func (CableEvidence) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("profile", CableProfile.Type).Field("profile_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("run", CableRun.Type).Field("run_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("attachment", Attachment.Type).Field("attachment_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (CableEvidence) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("profile_id", "source_class"),
		index.Fields("attachment_id"),
		index.Fields("run_id"),
	}
}

func (CableAssertion) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("profile", CableProfile.Type).Field("profile_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("path", CablePath.Type).Field("path_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("endpoint", CableEndpoint.Type).Field("endpoint_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("configuration", CableConfiguration.Type).Field("configuration_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("channel", CableChannel.Type).Field("channel_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("evidence", CableEvidence.Type).Field("evidence_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("corrections", CableAssertion.Type).Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.From("supersedes", CableAssertion.Type).Ref("corrections").Field("supersedes_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (CableAssertion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("group_id", "id").Unique().StorageKey("cable_assertions_collection_id"),
		index.Fields("profile_id", "observed_at"),
		index.Fields("group_id", "property_key", "is_current", "number_value"),
		index.Fields("path_id"),
		index.Fields("configuration_id"),
		index.Fields("evidence_id"),
		index.Fields("endpoint_id"),
		index.Fields("channel_id"),
		index.Fields("supersedes_id"),
	}
}

func (CableValue) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("assertion", CableAssertion.Type).Field("assertion_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CableValue) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("assertion_id"),
		index.Fields("width_px", "height_px", "refresh_mhz"),
	}
}

func (CableStockMovement) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("spool", Entity.Type).Field("spool_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("lead", Entity.Type).Field("lead_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("corrections", CableStockMovement.Type).Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.From("corrects", CableStockMovement.Type).Ref("corrections").Field("corrects_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (CableStockMovement) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("spool_id", "sequence_no").Unique(),
		index.Fields("lead_id"),
		index.Fields("corrects_id"),
	}
}

func (CablePort) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CablePort) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("group_id", "id").Unique().StorageKey("cable_ports_collection_id"),
		index.Fields("entity_id"),
	}
}

func (CableLink) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("endpoint", CableEndpoint.Type).Field("endpoint_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("port", CablePort.Type).Field("port_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("configuration", CableConfiguration.Type).Field("configuration_id").Unique().Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (CableLink) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("group_id", "connected_at"),
		index.Fields("endpoint_id"),
		index.Fields("port_id"),
		index.Fields("configuration_id"),
	}
}

func (CableReceipt) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CableReceipt) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id"),
		index.Fields("group_id", "caller", "command", "request_key").Unique(),
		index.Fields("expires_at"),
	}
}
