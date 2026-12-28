package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/export"
)

type updateBuilder[M any] interface {
	Mutation() M
	Exec(context.Context) error
}

func requireRejectedUpdate[M any](t *testing.T, field string, mutate func(M), builders ...updateBuilder[M]) {
	t.Helper()
	for _, builder := range builders {
		mutate(builder.Mutation())
		var validation *ent.ValidationError
		require.ErrorAs(t, builder.Exec(t.Context()), &validation)
		require.Equal(t, field, validation.Name)
	}
}

func TestEntUpdateRejectsImmutableOwnership(t *testing.T) {
	db, id := tClient, uuid.New()
	requireRejectedUpdate(t, "group", (*ent.GarageWheelMeasurementMutation).ClearGroup,
		db.GarageWheelMeasurement.Update(), db.GarageWheelMeasurement.UpdateOneID(id))
	requireRejectedUpdate(t, "item", (*ent.GarageWheelMeasurementMutation).ClearItem,
		db.GarageWheelMeasurement.Update(), db.GarageWheelMeasurement.UpdateOneID(id))
	requireRejectedUpdate(t, "item", (*ent.GarageWheelItemMutation).ClearItem,
		db.GarageWheelItem.Update(), db.GarageWheelItem.UpdateOneID(id))
	requireRejectedUpdate(t, "document", (*ent.GarageWorkDocumentMutation).ClearDocument,
		db.GarageWorkDocument.Update(), db.GarageWorkDocument.UpdateOneID(id))
	requireRejectedUpdate(t, "issue", (*ent.GarageWorkDocumentMutation).ClearIssueID,
		db.GarageWorkDocument.Update(), db.GarageWorkDocument.UpdateOneID(id))
	requireRejectedUpdate(t, "project", (*ent.GarageWorkDocumentMutation).ClearProjectID,
		db.GarageWorkDocument.Update(), db.GarageWorkDocument.UpdateOneID(id))
	requireRejectedUpdate(t, "group", (*ent.GarageValuationPointMutation).ClearGroup,
		db.GarageValuationPoint.Update(), db.GarageValuationPoint.UpdateOneID(id))
	requireRejectedUpdate(t, "entity", (*ent.GarageValuationPointMutation).ClearEntity,
		db.GarageValuationPoint.Update(), db.GarageValuationPoint.UpdateOneID(id))
	requireRejectedUpdate(t, "project", (*ent.GarageRestorationTaskMutation).ClearProject,
		db.GarageRestorationTask.Update(), db.GarageRestorationTask.UpdateOneID(id))
	requireRejectedUpdate(t, "group", (*ent.GarageReminderRunMutation).ClearGroup,
		db.GarageReminderRun.Update(), db.GarageReminderRun.UpdateOneID(id))
	requireRejectedUpdate(t, "group", (*ent.GarageProviderMutation).ClearGroup,
		db.GarageProvider.Update(), db.GarageProvider.UpdateOneID(id))
	requireRejectedUpdate(t, "issue", (*ent.GarageIssueFollowupMutation).ClearIssue,
		db.GarageIssueFollowup.Update(), db.GarageIssueFollowup.UpdateOneID(id))
	requireRejectedUpdate(t, "codes", (*ent.GarageConnectorDraftMutation).ClearCodes,
		db.GarageConnectorDraft.Update(), db.GarageConnectorDraft.UpdateOneID(id))
	requireRejectedUpdate(t, "grant", (*ent.GarageConnectorDraftMutation).ClearGrant,
		db.GarageConnectorDraft.Update(), db.GarageConnectorDraft.UpdateOneID(id))
	requireRejectedUpdate(t, "entity", (*ent.GarageDeadlineMutation).ClearEntity,
		db.GarageDeadline.Update(), db.GarageDeadline.UpdateOneID(id))
	requireRejectedUpdate(t, "slot", func(m *ent.GarageDeadlineMutation) { m.AddSlot(1) },
		db.GarageDeadline.Update(), db.GarageDeadline.UpdateOneID(id))
	requireRejectedUpdate(t, "session", func(m *ent.GarageDeadlineMutation) { m.AddSession(1) },
		db.GarageDeadline.Update(), db.GarageDeadline.UpdateOneID(id))
	requireRejectedUpdate(t, "entity", (*ent.GarageCoverageTermMutation).ClearEntity,
		db.GarageCoverageTerm.Update(), db.GarageCoverageTerm.UpdateOneID(id))
	requireRejectedUpdate(t, "group", (*ent.GarageCommandReceiptMutation).ClearGroup,
		db.GarageCommandReceipt.Update(), db.GarageCommandReceipt.UpdateOneID(id))
}

func TestEntFederatedCredentialRejectsDissociation(t *testing.T) {
	db, id := tClient, uuid.New()
	requireRejectedUpdate(t, "user", (*ent.FederatedCredentialMutation).ClearUser,
		db.FederatedCredential.Update(), db.FederatedCredential.UpdateOneID(id))
	requireRejectedUpdate(t, "tokens", (*ent.FederatedCredentialMutation).ClearTokens,
		db.FederatedCredential.Update(), db.FederatedCredential.UpdateOneID(id))
	requireRejectedUpdate(t, "tokens", func(m *ent.FederatedCredentialMutation) { m.RemoveTokenIDs(uuid.New()) },
		db.FederatedCredential.Update(), db.FederatedCredential.UpdateOneID(id))
}

func TestEntUpdateRejectsImmutableReservationBeforeWriting(t *testing.T) {
	ctx := t.Context()
	group := useEmptyTestGroup(t)
	record, err := tClient.Export.Create().SetGroupID(group.ID).SetCollectionSlot(group.ID).
		SetKind(export.KindImport).SetStatus(export.StatusPending).Save(ctx)
	require.NoError(t, err)
	bulk := tClient.Export.Update().Where(export.ID(record.ID)).SetProgress(8)
	single := tClient.Export.UpdateOneID(record.ID).SetProgress(9)
	requireRejectedUpdate(t, "collection_slot", (*ent.ExportMutation).ClearCollectionSlot, bulk, single)
	current, err := tClient.Export.Get(ctx, record.ID)
	require.NoError(t, err)
	require.Equal(t, record.CollectionSlot, current.CollectionSlot)
	require.Equal(t, record.Progress, current.Progress)
	require.True(t, record.UpdatedAt.Equal(current.UpdatedAt))
	require.NoError(t, tClient.Export.UpdateOneID(record.ID).SetProgress(10).Exec(ctx))
}
