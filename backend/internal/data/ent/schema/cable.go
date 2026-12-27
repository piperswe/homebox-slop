package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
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

func (CableProfile) Edges() []ent.Edge {
	return []ent.Edge{edge.From("entity", Entity.Type).Ref("cable_profile").Field("entity_id").Unique().Required().Immutable()}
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
		field.UUID("assertion_id", uuid.UUID{}),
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
func (CableStockMovement) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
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
		field.String("caller"),
		field.String("command"),
		field.String("request_key"),
		field.String("digest"),
		field.String("result_ref"),
		field.Time("expires_at"),
	}
}
