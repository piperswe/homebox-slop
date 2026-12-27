package services

import (
	"bytes"
	"encoding/csv"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestStandardCSVDistinctLocationReferences(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := t.Context()
			src, err := f.repos.Groups.GroupCreate(ctx, "CSV sibling source", uuid.Nil)
			require.NoError(t, err)
			dst, err := f.repos.Groups.GroupCreate(ctx, "CSV sibling destination", uuid.Nil)
			require.NoError(t, err)
			makeLocation := func(gid, parent uuid.UUID, name, ref string) repo.EntityOut {
				t.Helper()
				typ, err := f.repos.EntityTypes.GetDefault(ctx, gid, true)
				require.NoError(t, err)
				got, err := f.repos.Entities.Create(ctx, gid, repo.EntityCreate{Name: name, ImportRef: ref, ParentID: parent, EntityTypeID: typ.ID, Quantity: 1})
				require.NoError(t, err)
				return got
			}
			root := makeLocation(src.ID, uuid.Nil, "Room", "room")
			first := makeLocation(src.ID, root.ID, "Shelf", "shelf-a")
			second := makeLocation(src.ID, root.ID, "Shelf", "shelf-b")
			firstChild := makeLocation(src.ID, first.ID, "Drawer", "drawer-a")
			secondChild := makeLocation(src.ID, second.ID, "Drawer", "drawer-b")
			makeItem := func(ref string, parent, override uuid.UUID) repo.EntityOut {
				t.Helper()
				got, err := f.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: ref, ImportRef: ref, Quantity: 1, ParentID: parent, LocationID: override})
				require.NoError(t, err)
				return got
			}
			a := makeItem("item-a", firstChild.ID, uuid.Nil)
			_ = makeItem("item-b", secondChild.ID, uuid.Nil)
			_ = makeItem("nested-part", a.ID, secondChild.ID)
			seededRoot := makeLocation(dst.ID, uuid.Nil, "Room", "")
			seededShelf := makeLocation(dst.ID, seededRoot.ID, "Shelf", "")
			rows, err := f.svc.Entities.ExportCSV(ctx, src.ID, "https://homebox.example")
			require.NoError(t, err)
			var file bytes.Buffer
			require.NoError(t, csv.NewWriter(&file).WriteAll(rows))
			ids := map[string]uuid.UUID{}
			for pass := range 2 {
				if pass == 1 {
					// Reverse non-header rows to verify reference-based parent ordering.
					for i, j := 1, len(rows)-1; i < j; i, j = i+1, j-1 {
						rows[i], rows[j] = rows[j], rows[i]
					}
					file.Reset()
					require.NoError(t, csv.NewWriter(&file).WriteAll(rows))
				}
				n, err := f.svc.Entities.CsvImport(ctx, dst.ID, bytes.NewReader(file.Bytes()))
				require.NoError(t, err)
				require.Equal(t, 8, n)
				fetch := func(ref string) repo.EntityOut {
					t.Helper()
					got, err := f.repos.Entities.GetByRef(ctx, dst.ID, ref)
					require.NoError(t, err)
					if id, seen := ids[ref]; seen {
						require.Equal(t, id, got.ID)
					}
					ids[ref] = got.ID
					return got
				}
				restoredRoot, aShelf, bShelf := fetch("room"), fetch("shelf-a"), fetch("shelf-b")
				aDrawer, bDrawer, aItem, bItem, nested := fetch("drawer-a"), fetch("drawer-b"), fetch("item-a"), fetch("item-b"), fetch("nested-part")
				require.Equal(t, seededRoot.ID, restoredRoot.ID)
				require.Contains(t, []uuid.UUID{aShelf.ID, bShelf.ID}, seededShelf.ID)
				require.NotEqual(t, aShelf.ID, bShelf.ID)
				require.Equal(t, restoredRoot.ID, aShelf.Parent.ID)
				require.Equal(t, restoredRoot.ID, bShelf.Parent.ID)
				require.Equal(t, aShelf.ID, aDrawer.Parent.ID)
				require.Equal(t, bShelf.ID, bDrawer.Parent.ID)
				require.Equal(t, aDrawer.ID, aItem.Parent.ID)
				require.Equal(t, bDrawer.ID, bItem.Parent.ID)
				require.Equal(t, aItem.ID, nested.Parent.ID)
				require.NotNil(t, nested.LocationID)
				require.Equal(t, bDrawer.ID, *nested.LocationID)
				all, err := f.repos.Entities.GetAll(ctx, dst.ID)
				require.NoError(t, err)
				require.Len(t, all, 8)
			}
			// A path-only import cannot guess which shelf is meant; the
			// whole sheet must roll back, including an earlier valid row.
			bad := "HB.name,HB.location\nProvisional,Room\nAmbiguous,Room / Shelf\n"
			n, err := f.svc.Entities.CsvImport(ctx, dst.ID, strings.NewReader(bad))
			require.ErrorContains(t, err, "ambiguous CSV location path")
			require.Zero(t, n)
			all, err := f.repos.Entities.GetAll(ctx, dst.ID)
			require.NoError(t, err)
			require.Len(t, all, 8)

			// A reference to an item is not a valid physical location.
			bad = "HB.name,HB.location_import_ref\nWrong kind,item-a\n"
			n, err = f.svc.Entities.CsvImport(ctx, dst.ID, strings.NewReader(bad))
			require.ErrorContains(t, err, "is not a location")
			require.Zero(t, n)
			bad = "HB.import_ref,HB.entity_kind,HB.name,HB.location_import_ref\ncycle-a,location,A,cycle-b\ncycle-b,location,B,cycle-a\n"
			n, err = f.svc.Entities.CsvImport(ctx, dst.ID, strings.NewReader(bad))
			require.ErrorContains(t, err, "cyclic CSV location references")
			require.Zero(t, n)
		})
	}
}
