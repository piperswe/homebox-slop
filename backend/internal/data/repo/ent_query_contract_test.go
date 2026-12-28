package repo

import (
	"context"
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytemplate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/export"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/federatedcredential"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/federatedtoken"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecommandreceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/templatefield"
)

func TestEntTraversalSelectUsesDefaultUniqueness(t *testing.T) {
	ctx := t.Context()
	collection := useEmptyTestGroup(t)
	for range 2 {
		require.NoError(t, tClient.Export.Create().SetGroupID(collection.ID).SetKind(export.KindImport).SetStatus(export.StatusPending).Exec(ctx))
	}
	exportQuery := tClient.Group.Query().Where(group.ID(collection.ID)).QueryExports()
	var ids []uuid.UUID
	require.NoError(t, exportQuery.Clone().Select(export.FieldGroupID).Scan(ctx, &ids))
	require.Equal(t, []uuid.UUID{collection.ID}, ids)
	ids = nil
	require.NoError(t, exportQuery.Clone().Unique(false).Select(export.FieldGroupID).Scan(ctx, &ids))
	require.Len(t, ids, 2)

	account := useTestUser(t, userFactory())
	credential, err := tClient.FederatedCredential.Create().SetUserID(account.ID).SetName("Fixture").
		SetIssuer("https://issuer.example.invalid").SetSubject("subject").SetAudience("audience").Save(ctx)
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, tClient.FederatedToken.Create().SetCredentialID(credential.ID).
			SetToken([]byte(uuid.NewString())).SetExpiresAt(time.Now().Add(time.Hour)).Exec(ctx))
	}
	ids = nil
	require.NoError(t, tClient.FederatedToken.Query().Where(federatedtoken.HasCredentialWith(federatedcredential.ID(credential.ID))).
		QueryCredential().Select(federatedcredential.FieldID).Scan(ctx, &ids))
	require.Equal(t, []uuid.UUID{credential.ID}, ids)

	templateInput := templateFactory()
	templateInput.Fields = []TemplateField{{Name: "A", Type: "text"}, {Name: "B", Type: "text"}}
	template, err := tRepos.EntityTemplates.Create(ctx, collection.ID, templateInput)
	require.NoError(t, err)
	ids = nil
	require.NoError(t, tClient.TemplateField.Query().Where(templatefield.HasEntityTemplateWith(entitytemplate.ID(template.ID))).
		QueryEntityTemplate().Select(entitytemplate.FieldID).Scan(ctx, &ids))
	require.Equal(t, []uuid.UUID{template.ID}, ids)

	parents, err := tClient.TemplateField.Query().
		Where(templatefield.HasEntityTemplateWith(entitytemplate.ID(template.ID))).
		QueryEntityTemplate().Unique(false).WithFields().All(ctx)
	require.NoError(t, err)
	require.Len(t, parents, 2)
	for _, parent := range parents {
		require.Len(t, parent.Edges.Fields, 2)
	}

	projection := tClient.FederatedCredential.Query().Where(federatedcredential.ID(credential.ID)).Select(federatedcredential.FieldName)
	ids, err = projection.IDs(ctx)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{credential.ID}, ids)
	names, err := projection.Strings(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"Fixture"}, names)
}

func TestEntDebugDoesNotWrapTheDriverAgain(t *testing.T) {
	debug := tClient.Debug()
	require.Same(t, debug, debug.Debug())
	require.Same(t, tClient.Sql(), debug.Sql())
}

func TestEntQueryInterceptorsPreserveScanAndErrorType(t *testing.T) {
	ctx := t.Context()
	isolated := ent.NewClient(ent.Driver(sql.OpenDB(dialect.SQLite, tClient.Sql())))
	type row struct{ Name string }
	var rows []row
	sentinel := errors.New("selector failure")
	err := isolated.Group.Query().Aggregate(func(selector *sql.Selector) string {
		selector.AddError(sentinel)
		return ""
	}).Scan(ctx, &rows)
	require.ErrorContains(t, err, sentinel.Error())

	isolated.Group.Intercept(ent.InterceptFunc(func(ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(context.Context, ent.Query) (ent.Value, error) {
			return row{Name: "replacement"}, nil
		})
	}))
	var scan row
	require.NoError(t, isolated.Group.Query().Where(group.ID(tGroup.ID)).Select(group.FieldName).Scan(ctx, &scan))
	require.Equal(t, "replacement", scan.Name)
	_, err = isolated.Group.Query().All(ctx)
	require.ErrorContains(t, err, "unexpected type repo.row")
}

func TestEntCountHonorsWindowAndProjectedDistinct(t *testing.T) {
	ctx := t.Context()
	collection := useEmptyTestGroup(t)
	for range 3 {
		require.NoError(t, tClient.GarageCommandReceipt.Create().SetGroupID(collection.ID).
			SetCaller("fixture").SetCommand("test").SetRequestKey(uuid.NewString()).
			SetPayloadDigest("fixture").SetResultRef("fixture").SetExpiresAt(time.Now().Add(time.Hour)).Exec(ctx))
	}
	query := tClient.GarageCommandReceipt.Query().Where(garagecommandreceipt.GroupID(collection.ID))
	for _, test := range []struct{ offset, limit, want int }{{1, 10, 2}, {1, 0, 0}, {5, 10, 0}, {1, 1, 1}} {
		count, err := query.Clone().Offset(test.offset).Limit(test.limit).Count(ctx)
		require.NoError(t, err)
		require.Equal(t, test.want, count)
	}

	account := useTestUser(t, userFactory())
	for _, name := range []string{"One", "Two"} {
		require.NoError(t, tClient.FederatedCredential.Create().SetUserID(account.ID).SetName(name).
			SetIssuer("https://issuer.example.invalid").SetSubject("fixture").SetAudience("fixture").Exec(ctx))
	}
	projection := tClient.FederatedCredential.Query().Where(federatedcredential.UserID(account.ID)).
		Select(federatedcredential.FieldIssuer, federatedcredential.FieldAudience)
	count, err := projection.Clone().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	count, err = projection.Clone().Unique(true).Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}
