package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// APIKey holds the schema definition for static, user-issued API keys that
// authenticate as the owning user.
type APIKey struct {
	ent.Schema
}

func (APIKey) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
		UserMixin{
			ref:   "api_keys",
			field: "user_id",
		},
	}
}

func (APIKey) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"api_keys_cable_scope_check": "cable_scope IN ('none','read','write')",
	})}
}

func (APIKey) Fields() []ent.Field {
	return []ent.Field{
		field.String("cable_scope").MaxLen(8).Default("none").StructTag(`json:"-" swaggerignore:"true"`),
		field.String("name").
			MaxLen(255).
			NotEmpty(),
		field.Bytes("token").
			Unique().
			Sensitive(),
		field.Time("expires_at").
			Optional().
			Nillable(),
		field.Time("last_used_at").
			Optional().
			Nillable(),
	}
}

func (APIKey) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id"),
	}
}
