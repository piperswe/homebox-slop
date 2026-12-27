package services

import (
	"bytes"
	"encoding/csv"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const testCSVNumberFieldKind = "number"

func TestCSVPartialUpdate(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, _ := usageFixture(t, f)
			load := func(ref string) repo.EntityOut {
				t.Helper()
				item, err := f.repos.Entities.GetByRef(sc, sc.GID, ref)
				require.NoError(t, err)
				return item
			}
			apply := func(csv string) {
				t.Helper()
				_, err := f.svc.Entities.CsvImport(sc, sc.GID, strings.NewReader(csv))
				require.NoError(t, err)
			}
			apply("HB.import_ref,HB.name,HB.quantity,HB.location,HB.parent_import_ref,HB.notes,HB.tags,HB.purchase_price,HB.field.Label\np,Box,1,A,,keep,red,125,one\nc,Bag,1,B,p,,,,\n")
			box := load("p")
			u, err := box.AsUpdate()
			require.NoError(t, err)
			u.NotifyWarrantyExpiration = true
			u.SyncChildEntityLocations = true
			u.AssetID = 345
			u.Fields = append(u.Fields, repo.EntityFieldData{Name: "Label", Type: testCSVNumberFieldKind, NumberValue: 5})
			_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, u)
			require.NoError(t, err)
			apply("HB.import_ref,HB.name,HB.quantity,HB.location,HB.asset_id\np,Crate,2,A,\n")
			box = load("p")
			require.Equal(t, "Crate", box.Name)
			require.InDelta(t, 125, box.PurchasePrice, 0.001)
			require.Equal(t, "keep", box.Notes)
			require.Equal(t, repo.AssetID(345), box.AssetID)
			require.Len(t, box.Tags, 1)
			require.Len(t, box.Fields, 2)
			require.True(t, box.NotifyWarrantyExpiration)
			require.True(t, box.SyncChildEntityLocations)
			labels := "one,5"
			if (box.Fields[0].ID.String() < box.Fields[1].ID.String()) != (box.Fields[0].Type == "text") {
				labels = "5,one"
			}
			apply("HB.import_ref,HB.field.Label,HB.field.Label\np," + labels + "\n")
			require.ElementsMatch(t, box.Fields, load("p").Fields)
			_, err = f.svc.Entities.CsvImport(sc, sc.GID, strings.NewReader("HB.import_ref,HB.field.Label,HB.field.Label\np,bad,bad\n"))
			require.Error(t, err)
			apply("HB.import_ref,HB.location\nc,B\n")
			override := load("c").LocationID
			require.NotNil(t, override)
			for _, csv := range []string{
				"HB.import_ref,HB.purchase_price\np,10\nc,12",
				"HB.import_ref,HB.purchase_price\nc,10\np,12",
				"HB.import_ref,HB.parent_import_ref,HB.purchase_price\np,,10\nc,p,12",
				"HB.import_ref,HB.parent_import_ref,HB.purchase_price\nc,p,10\np,,12",
			} {
				apply(csv + "\n")
				require.Equal(t, override, load("c").LocationID)
				require.Equal(t, box.ID, load("c").Parent.ID)
			}
			for _, rows := range []string{"p,B\nc,B", "c,A\np,A"} {
				apply("HB.import_ref,HB.location\n" + rows + "\n")
				require.Nil(t, load("c").LocationID)
				require.Equal(t, box.ID, load("c").Parent.ID)
			}
			apply("HB.import_ref,HB.location\np,B\n")
			require.Equal(t, "B", load("c").Location.Name)
			apply("HB.import_ref,HB.notes,HB.labels,HB.field.Label,HB.field.Label\np,,,,\n")
			box = load("p")
			require.Empty(t, box.Notes)
			require.Empty(t, box.Tags)
			require.Empty(t, box.Fields)
			apply("HB.import_ref,HB.location,HB.parent_import_ref\nc,A,\n")
			require.Equal(t, "A", load("c").Parent.Name)
			require.NotEqual(t, uuid.Nil, box.ID)
		})
	}
}

func TestStandardCSVFullRoundTrip(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := t.Context()
			src, err := f.repos.Groups.GroupCreate(ctx, "csv-full-src", uuid.Nil)
			require.NoError(t, err)
			dst, err := f.repos.Groups.GroupCreate(ctx, "csv-full-dst", uuid.Nil)
			require.NoError(t, err)
			locationType, err := f.repos.EntityTypes.GetDefault(ctx, src.ID, true)
			require.NoError(t, err)
			root, err := f.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{
				Name: "Garage", Quantity: 1, ImportRef: "garage", EntityTypeID: locationType.ID,
			})
			require.NoError(t, err)
			shelf, err := f.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{
				Name: "Shelf", Quantity: 1, ParentID: root.ID, ImportRef: "shelf", EntityTypeID: locationType.ID,
			})
			require.NoError(t, err)
			fields := []repo.EntityFieldData{
				{Name: "Same", Type: "text", TextValue: "literal"},
				{Name: "Same", Type: testCSVNumberFieldKind, NumberValue: -12},
				{Name: "Same", Type: testCSVNumberFieldKind, NumberValue: 0},
				{Name: "Ready", Type: "boolean", BooleanValue: false},
				{Name: "Date", Type: "time", TimeValue: &repo.FieldTime{Time: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}},
			}
			_, err = f.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{
				Name: "Drill", Quantity: 1, ImportRef: "drill", ParentID: shelf.ID, Fields: fields,
			})
			require.NoError(t, err)
			_, err = f.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Loose item", Quantity: 1, ImportRef: "loose"})
			require.NoError(t, err)
			rows, err := f.svc.Entities.ExportCSV(ctx, src.ID, "https://homebox.example")
			require.NoError(t, err)
			require.Len(t, rows, 5)
			var file bytes.Buffer
			require.NoError(t, csv.NewWriter(&file).WriteAll(rows))
			for range 2 {
				n, err := f.svc.Entities.CsvImport(ctx, dst.ID, bytes.NewReader(file.Bytes()))
				require.NoError(t, err)
				require.Equal(t, 4, n)
				get := func(ref string) repo.EntityOut {
					t.Helper()
					item, err := f.repos.Entities.GetByRef(ctx, dst.ID, ref)
					require.NoError(t, err)
					return item
				}
				garage, shelf, drill, loose := get("garage"), get("shelf"), get("drill"), get("loose")
				require.True(t, garage.EntityType.IsLocation)
				require.True(t, shelf.EntityType.IsLocation)
				require.False(t, drill.EntityType.IsLocation)
				require.Nil(t, garage.Parent)
				require.NotNil(t, shelf.Parent)
				assert.Equal(t, garage.ID, shelf.Parent.ID)
				require.NotNil(t, drill.Parent)
				assert.Equal(t, shelf.ID, drill.Parent.ID)
				assert.Nil(t, loose.Parent)
				for i := range drill.Fields {
					drill.Fields[i].ID = uuid.Nil
				}
				assert.ElementsMatch(t, fields, drill.Fields)
				all, err := f.repos.Entities.GetAll(ctx, dst.ID)
				require.NoError(t, err)
				assert.Len(t, all, 4)
			}
		})
	}
}
