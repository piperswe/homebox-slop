package repo

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

func templateFactory() EntityTemplateCreate {
	return EntityTemplateCreate{
		Name:                    fk.Str(10),
		Description:             fk.Str(100),
		Notes:                   fk.Str(50),
		DefaultQuantity:         lo.ToPtr(1.0),
		DefaultInsured:          false,
		DefaultName:             lo.ToPtr(fk.Str(20)),
		DefaultDescription:      lo.ToPtr(fk.Str(50)),
		DefaultManufacturer:     lo.ToPtr(fk.Str(15)),
		DefaultModelNumber:      lo.ToPtr(fk.Str(10)),
		DefaultLifetimeWarranty: false,
		DefaultWarrantyDetails:  lo.ToPtr(""),
		IncludeWarrantyFields:   false,
		IncludePurchaseFields:   false,
		IncludeSoldFields:       false,
		Fields:                  []TemplateField{},
	}
}

func TestEntityTemplatesRepository_Create(t *testing.T) {
	data := templateFactory()

	result, err := tRepos.EntityTemplates.Create(context.Background(), tGroup.ID, data)
	require.NoError(t, err)
	assert.NotEqual(t, uuid.Nil, result.ID)
	assert.Equal(t, data.Name, result.Name)
	assert.Equal(t, data.Description, result.Description)

	// Cleanup
	err = tRepos.EntityTemplates.Delete(context.Background(), tGroup.ID, result.ID)
	require.NoError(t, err)
}

func TestEntityTemplatesRepository_GetAll(t *testing.T) {
	data := templateFactory()

	created, err := tRepos.EntityTemplates.Create(context.Background(), tGroup.ID, data)
	require.NoError(t, err)

	results, err := tRepos.EntityTemplates.GetAll(context.Background(), tGroup.ID)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(results), 1)

	found := false
	for _, r := range results {
		if r.ID == created.ID {
			found = true
			assert.Equal(t, data.Name, r.Name)
		}
	}
	assert.True(t, found)

	// Cleanup
	err = tRepos.EntityTemplates.Delete(context.Background(), tGroup.ID, created.ID)
	require.NoError(t, err)
}

func TestEntityTemplatesRepository_GetOne(t *testing.T) {
	data := templateFactory()

	created, err := tRepos.EntityTemplates.Create(context.Background(), tGroup.ID, data)
	require.NoError(t, err)

	result, err := tRepos.EntityTemplates.GetOne(context.Background(), tGroup.ID, created.ID)
	require.NoError(t, err)
	assert.Equal(t, created.ID, result.ID)
	assert.Equal(t, data.Name, result.Name)
	assert.Equal(t, data.Description, result.Description)

	// Cleanup
	err = tRepos.EntityTemplates.Delete(context.Background(), tGroup.ID, created.ID)
	require.NoError(t, err)
}

func TestEntityTemplatesRepository_Update(t *testing.T) {
	data := templateFactory()

	created, err := tRepos.EntityTemplates.Create(context.Background(), tGroup.ID, data)
	require.NoError(t, err)

	updateData := EntityTemplateUpdate{
		ID:          created.ID,
		Name:        fk.Str(10),
		Description: fk.Str(100),
		Notes:       fk.Str(50),
	}

	result, err := tRepos.EntityTemplates.Update(context.Background(), tGroup.ID, updateData)
	require.NoError(t, err)
	assert.Equal(t, created.ID, result.ID)
	assert.Equal(t, updateData.Name, result.Name)
	assert.Equal(t, updateData.Description, result.Description)

	// Cleanup
	err = tRepos.EntityTemplates.Delete(context.Background(), tGroup.ID, created.ID)
	require.NoError(t, err)
}

func TestEntityTemplatesRepository_Delete(t *testing.T) {
	data := templateFactory()

	created, err := tRepos.EntityTemplates.Create(context.Background(), tGroup.ID, data)
	require.NoError(t, err)

	err = tRepos.EntityTemplates.Delete(context.Background(), tGroup.ID, created.ID)
	require.NoError(t, err)

	_, err = tRepos.EntityTemplates.GetOne(context.Background(), tGroup.ID, created.ID)
	require.Error(t, err)
}

func TestTemplateFieldDefaultsRoundTrip(t *testing.T) {
	ctx := context.Background()
	date := time.Date(2026, 7, 8, 9, 10, 11, 0, time.UTC)
	data := templateFactory()
	data.Fields = []TemplateField{
		{Type: "number", Name: "Count", NumberValue: 17},
		{Type: "boolean", Name: "Enabled", BooleanValue: true},
		{Type: "time", Name: "Date", TimeValue: date},
		{Type: "text", Name: "Label", TextValue: "Example"},
	}
	created, err := tRepos.EntityTemplates.Create(ctx, tGroup.ID, data)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tRepos.EntityTemplates.Delete(ctx, tGroup.ID, created.ID)) })
	checkValues := func(fields []TemplateField, count int, enabled bool, date time.Time) {
		t.Helper()
		byName := make(map[string]TemplateField)
		for _, field := range fields {
			byName[field.Name] = field
		}
		require.Len(t, byName, 4)
		assert.Equal(t, count, byName["Count"].NumberValue)
		assert.Equal(t, enabled, byName["Enabled"].BooleanValue)
		assert.True(t, date.Equal(byName["Date"].TimeValue))
		assert.Equal(t, "Example", byName["Label"].TextValue)
	}
	checkValues(created.Fields, 17, true, date)
	nextDate := date.AddDate(0, 0, 1)
	for i := range created.Fields {
		switch created.Fields[i].Type {
		case "number":
			created.Fields[i].NumberValue = -4
		case "boolean":
			created.Fields[i].BooleanValue = false
		case "time":
			created.Fields[i].TimeValue = nextDate
		}
	}
	updated, err := tRepos.EntityTemplates.Update(ctx, tGroup.ID, EntityTemplateUpdate{ID: created.ID, Name: data.Name, Fields: created.Fields})
	require.NoError(t, err)
	checkValues(updated.Fields, -4, false, nextDate)

	fields := make([]EntityFieldData, 0, len(updated.Fields))
	for _, field := range updated.Fields {
		fields = append(fields, field.EntityFieldData())
	}
	item, err := tRepos.Entities.CreateFromTemplate(ctx, tGroup.ID, EntityCreateFromTemplate{Name: "Typed item", Quantity: 1, Fields: fields})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tRepos.Entities.Delete(ctx, item.ID)) })
	byName := make(map[string]EntityFieldData)
	for _, field := range item.Fields {
		byName[field.Name] = field
	}
	assert.Equal(t, -4, byName["Count"].NumberValue)
	assert.False(t, byName["Enabled"].BooleanValue)
	require.NotNil(t, byName["Date"].TimeValue)
	assert.True(t, nextDate.Equal(byName["Date"].TimeValue.Time))
	assert.Equal(t, "Example", byName["Label"].TextValue)
}

func TestTemplateMutationsRollbackOnLateFailure(t *testing.T) {
	ctx := context.Background()
	before, err := tRepos.EntityTemplates.GetAll(ctx, tGroup.ID)
	require.NoError(t, err)
	data := templateFactory()
	data.Fields = []TemplateField{
		{Type: "text", Name: "First", TextValue: "valid"},
		{Type: "text", Name: "Second", TextValue: strings.Repeat("x", 501)},
	}
	_, err = tRepos.EntityTemplates.Create(ctx, tGroup.ID, data)
	require.Error(t, err)
	after, err := tRepos.EntityTemplates.GetAll(ctx, tGroup.ID)
	require.NoError(t, err)
	assert.Len(t, after, len(before))

	data.Fields = data.Fields[:1]
	created, err := tRepos.EntityTemplates.Create(ctx, tGroup.ID, data)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tRepos.EntityTemplates.Delete(ctx, tGroup.ID, created.ID)) })

	edited := created.Fields[0]
	edited.TextValue = "changed"
	// A missing field ID fails in storage after the header and first field
	// updates have run, checking transaction rollback rather than validation.
	_, err = tRepos.EntityTemplates.Update(ctx, tGroup.ID, EntityTemplateUpdate{
		ID: created.ID, Name: "Modified",
		Fields: []TemplateField{edited, {ID: lo.ToPtr(uuid.New()), Type: "text", Name: "Unknown"}},
	})
	require.Error(t, err)
	unchanged, err := tRepos.EntityTemplates.GetOne(ctx, tGroup.ID, created.ID)
	require.NoError(t, err)
	assert.Equal(t, created.Name, unchanged.Name)
	assert.Equal(t, created.Fields, unchanged.Fields)
}

func TestTemplateDefaultTagsStayWithinCollection(t *testing.T) {
	ctx := context.Background()
	other, err := tRepos.Groups.GroupCreate(ctx, "other-template-group", uuid.Nil)
	require.NoError(t, err)
	foreignTag, err := tRepos.Tags.Create(ctx, other.ID, TagCreate{Name: "private tag"})
	require.NoError(t, err)
	localTag := useTags(t, 1)[0]
	data := templateFactory()
	data.DefaultTagIDs = lo.ToPtr([]uuid.UUID{foreignTag.ID})
	_, err = tRepos.EntityTemplates.Create(ctx, tGroup.ID, data)
	require.True(t, ent.IsNotFound(err))

	data.DefaultTagIDs = lo.ToPtr([]uuid.UUID{localTag.ID})
	created, err := tRepos.EntityTemplates.Create(ctx, tGroup.ID, data)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tRepos.EntityTemplates.Delete(ctx, tGroup.ID, created.ID)) })
	_, err = tRepos.EntityTemplates.Update(ctx, tGroup.ID, EntityTemplateUpdate{
		ID: created.ID, Name: "Edited", DefaultTagIDs: lo.ToPtr([]uuid.UUID{foreignTag.ID}),
	})
	require.True(t, ent.IsNotFound(err))
	unchanged, err := tRepos.EntityTemplates.GetOne(ctx, tGroup.ID, created.ID)
	require.NoError(t, err)
	require.Len(t, unchanged.DefaultTags, 1)
	assert.Equal(t, localTag.ID, unchanged.DefaultTags[0].ID)

	// A legacy template can contain a cross-collection tag in its JSON.
	// Reading it must not disclose that tag's name or ID.
	require.NoError(t, tClient.EntityTemplate.UpdateOneID(created.ID).SetDefaultTagIds([]uuid.UUID{localTag.ID, foreignTag.ID}).Exec(ctx))
	read, err := tRepos.EntityTemplates.GetOne(ctx, tGroup.ID, created.ID)
	require.NoError(t, err)
	require.Len(t, read.DefaultTags, 1)
	assert.Equal(t, localTag.ID, read.DefaultTags[0].ID)
}
