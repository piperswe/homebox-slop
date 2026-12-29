package schema

import (
	"context"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/mixin"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/searchfold"
)

type searchFoldMixin struct {
	mixin.Schema
	table string
}

func (m searchFoldMixin) Fields() []ent.Field {
	sources := searchfold.Sources(m.table)
	fields := make([]ent.Field, 0, len(sources)+1)
	for _, name := range sources {
		fields = append(fields, field.Bytes(searchfold.Column(name)).Optional().StructTag(`json:"-"`))
	}
	return append(fields, field.String(searchfold.WriteMarker).Optional().StructTag(`json:"-"`))
}

func (m searchFoldMixin) Hooks() []ent.Hook {
	return []ent.Hook{func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			if mutation.Op().Is(ent.OpCreate | ent.OpUpdate | ent.OpUpdateOne) {
				if err := m.fold(mutation); err != nil {
					return nil, err
				}
			}
			return next.Mutate(ctx, mutation)
		})
	}}
}

func (m searchFoldMixin) fold(mutation ent.Mutation) error {
	touched := false
	for _, name := range searchfold.Sources(m.table) {
		field := searchfold.Column(name)
		value, supplied := mutation.Field(name)
		if supplied {
			if err := mutation.SetField(field, searchfold.FoldBytes(value.(string))); err != nil {
				return err
			}
		} else if mutation.FieldCleared(name) {
			if err := mutation.ClearField(field); err != nil {
				return err
			}
		} else {
			continue
		}
		touched = true
	}
	if touched {
		return mutation.SetField(searchfold.WriteMarker, uuid.NewString())
	}
	return nil
}
