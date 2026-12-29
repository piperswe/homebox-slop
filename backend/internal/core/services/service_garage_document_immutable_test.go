package services

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocument"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageDocumentRejectsImmutableEdgeMutation(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			group, err := f.client.Group.Create().SetName("Document guard collection").Save(ctx)
			require.NoError(t, err)
			ty, err := f.client.EntityType.Create().SetGroupID(group.ID).SetName("Document guard type").Save(ctx)
			require.NoError(t, err)
			vehicle, err := f.client.Entity.Create().SetGroupID(group.ID).SetEntityTypeID(ty.ID).SetAssetID(1).SetName("Document owner").Save(repo.FixtureCtx(ctx))
			require.NoError(t, err)
			other, err := f.client.Entity.Create().SetGroupID(group.ID).SetEntityTypeID(ty.ID).SetAssetID(2).SetName("Other document owner").Save(repo.FixtureCtx(ctx))
			require.NoError(t, err)
			original, err := f.client.Attachment.Create().SetEntityID(vehicle.ID).SetTitle("Original synthetic file").Save(repo.FixtureCtx(ctx))
			require.NoError(t, err)
			replacement, err := f.client.Attachment.Create().SetEntityID(other.ID).SetTitle("Other synthetic file").Save(repo.FixtureCtx(ctx))
			require.NoError(t, err)
			now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
			doc, err := f.client.GarageDocument.Create().SetEntityID(vehicle.ID).SetAttachmentID(original.ID).SetCategory("manual").SetTitle("Indexed file").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
			require.NoError(t, err)
			attempts := []struct {
				name  string
				apply func(*ent.GarageDocumentMutation)
			}{
				{"entity-set", func(m *ent.GarageDocumentMutation) { m.SetEntityID(other.ID) }},
				{"entity-clear", func(m *ent.GarageDocumentMutation) { m.ClearEntity() }},
				{"attachment-set", func(m *ent.GarageDocumentMutation) { m.SetAttachmentID(replacement.ID) }},
				{"attachment-clear", func(m *ent.GarageDocumentMutation) { m.ClearAttachment() }},
			}
			const ownershipError = "ownership edge cannot be updated"
			for _, attempt := range attempts {
				t.Run(attempt.name, func(t *testing.T) {
					one := f.client.GarageDocument.UpdateOneID(doc.ID)
					attempt.apply(one.Mutation())
					_, err := one.Save(ctx)
					require.ErrorContains(t, err, ownershipError)
					assert.True(t, ent.IsValidationError(err))
					mixed := f.client.GarageDocument.UpdateOneID(doc.ID).SetNotes("should not persist").AddRevision(1)
					attempt.apply(mixed.Mutation())
					_, err = mixed.Save(ctx)
					require.ErrorContains(t, err, ownershipError)
					assert.True(t, ent.IsValidationError(err))
					bulk := f.client.GarageDocument.Update().Where(garagedocument.ID(doc.ID))
					attempt.apply(bulk.Mutation())
					_, err = bulk.Save(ctx)
					require.ErrorContains(t, err, ownershipError)
					assert.True(t, ent.IsValidationError(err))
					mixedBulk := f.client.GarageDocument.Update().Where(garagedocument.ID(doc.ID)).SetTitle("should not persist").AddRevision(1)
					attempt.apply(mixedBulk.Mutation())
					_, err = mixedBulk.Save(ctx)
					require.ErrorContains(t, err, ownershipError)
					assert.True(t, ent.IsValidationError(err))
				})
			}
			unchanged, err := f.client.GarageDocument.Get(ctx, doc.ID)
			require.NoError(t, err)
			assert.Equal(t, doc.EntityID, unchanged.EntityID)
			assert.Equal(t, doc.AttachmentID, unchanged.AttachmentID)
			assert.Equal(t, doc.Title, unchanged.Title)
			assert.Equal(t, doc.Notes, unchanged.Notes)
			assert.Equal(t, doc.Revision, unchanged.Revision)
			assert.True(t, doc.UpdatedAt.Equal(unchanged.UpdatedAt))
			_, err = f.client.GarageDocument.UpdateOneID(doc.ID).SetTitle("Edited metadata").AddRevision(1).Save(ctx)
			require.NoError(t, err)
			count, err := f.client.GarageDocument.Update().Where(garagedocument.ID(doc.ID)).SetNotes("Metadata only").Save(ctx)
			require.NoError(t, err)
			assert.Equal(t, 1, count)
			updated, err := f.client.GarageDocument.Get(ctx, doc.ID)
			require.NoError(t, err)
			assert.Equal(t, "Edited metadata", updated.Title)
			assert.Equal(t, "Metadata only", updated.Notes)
			assert.Equal(t, doc.Revision+1, updated.Revision)
			assert.Equal(t, doc.EntityID, updated.EntityID)
			assert.Equal(t, doc.AttachmentID, updated.AttachmentID)
		})
	}
}
