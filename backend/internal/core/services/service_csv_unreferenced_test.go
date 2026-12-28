package services

import (
	"bytes"
	"encoding/csv"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// Ordinary entities created by the API have no user-chosen import reference.
func TestStandardCSVPreservesDistinctSameNamedLocations(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := t.Context()
			src, err := f.repos.Groups.GroupCreate(ctx, "Unreferenced CSV source", uuid.Nil)
			require.NoError(t, err)
			dst, err := f.repos.Groups.GroupCreate(ctx, "Unreferenced CSV destination", uuid.Nil)
			require.NoError(t, err)
			typ, err := f.repos.EntityTypes.GetDefault(ctx, src.ID, true)
			require.NoError(t, err)
			makeEntity := func(name, ref string, parent, override uuid.UUID, isLocation bool) repo.EntityOut {
				t.Helper()
				input := repo.EntityCreate{Name: name, ImportRef: ref, Quantity: 1, ParentID: parent, LocationID: override}
				if isLocation {
					input.EntityTypeID = typ.ID
				}
				got, err := f.repos.Entities.Create(ctx, src.ID, input)
				require.NoError(t, err)
				require.Equal(t, ref, got.ImportRef)
				return got
			}
			room := makeEntity("Room", "", uuid.Nil, uuid.Nil, true)
			shelfA := makeEntity("Shelf", "", room.ID, uuid.Nil, true)
			shelfB := makeEntity("Shelf", "", room.ID, uuid.Nil, true)
			drawerA := makeEntity("Drawer", "", shelfA.ID, uuid.Nil, true)
			drawerB := makeEntity("Drawer", "", shelfB.ID, uuid.Nil, true)
			uniqueLeaf := makeEntity("Spare drawer", "", shelfB.ID, uuid.Nil, true)
			itemA := makeEntity("Alpha item", "", drawerA.ID, uuid.Nil, false)
			itemB := makeEntity("Beta item", "", uniqueLeaf.ID, uuid.Nil, false)
			// A preserved legacy ref may occupy another row's UUID-derived fallback.
			nested := makeEntity("Nested part", "homebox-export:"+shelfA.ID.String(), itemA.ID, drawerB.ID, false)
			rows, err := f.svc.Entities.ExportCSV(ctx, src.ID, "https://homebox.example")
			require.NoError(t, err)
			var file bytes.Buffer
			require.NoError(t, csv.NewWriter(&file).WriteAll(rows))
			raw := file.Bytes()
			n, err := f.svc.Entities.CsvImport(ctx, dst.ID, bytes.NewReader(raw))
			require.NoError(t, err)
			require.Equal(t, 9, n)
			refs := csvRefsByEntityID(t, rows)
			require.Equal(t, nested.ImportRef, refs[nested.ID])
			require.NotEqual(t, nested.ImportRef, refs[shelfA.ID])
			repeated, err := f.svc.Entities.ExportCSV(ctx, src.ID, "https://homebox.example")
			require.NoError(t, err)
			require.Equal(t, refs, csvRefsByEntityID(t, repeated))
			for _, original := range []repo.EntityOut{room, shelfA, shelfB, drawerA, drawerB, uniqueLeaf, itemA, itemB} {
				require.NotEmpty(t, refs[original.ID])
				current, err := f.repos.Entities.GetOneByGroup(ctx, src.ID, original.ID)
				require.NoError(t, err)
				require.Empty(t, current.ImportRef, "export itself must not modify the source")
			}
			require.NotEqual(t, refs[shelfA.ID], refs[shelfB.ID])
			require.NotEqual(t, refs[drawerA.ID], refs[drawerB.ID])
			gotIDs := map[uuid.UUID]uuid.UUID{}
			for pass := range 2 {
				if pass == 1 {
					n, err = f.svc.Entities.CsvImport(ctx, dst.ID, bytes.NewReader(raw))
					require.NoError(t, err)
					require.Equal(t, 9, n)
				}
				get := func(original repo.EntityOut) repo.EntityOut {
					t.Helper()
					got, err := f.repos.Entities.GetByRef(ctx, dst.ID, refs[original.ID])
					require.NoError(t, err)
					if id, ok := gotIDs[original.ID]; ok {
						require.Equal(t, id, got.ID)
					}
					gotIDs[original.ID] = got.ID
					return got
				}
				r, sa, sb := get(room), get(shelfA), get(shelfB)
				da, db, ul, ia, ib, np := get(drawerA), get(drawerB), get(uniqueLeaf), get(itemA), get(itemB), get(nested)
				require.NotEqual(t, sa.ID, sb.ID)
				require.Equal(t, r.ID, sa.Parent.ID)
				require.Equal(t, r.ID, sb.Parent.ID)
				require.Equal(t, sa.ID, da.Parent.ID)
				require.Equal(t, sb.ID, db.Parent.ID)
				require.Equal(t, sb.ID, ul.Parent.ID)
				require.Equal(t, da.ID, ia.Parent.ID)
				require.Equal(t, ul.ID, ib.Parent.ID)
				require.Equal(t, ia.ID, np.Parent.ID)
				require.NotNil(t, np.LocationID)
				require.Equal(t, db.ID, *np.LocationID)
				all, err := f.repos.Entities.GetAll(ctx, dst.ID)
				require.NoError(t, err)
				require.Len(t, all, 9)
			}
			// A distinct leaf name beneath duplicate ancestors still requires
			// the generated reference. A partial re-import must retain that
			// exact target if its display name and placement changed.
			target, err := f.repos.Entities.GetByRef(ctx, dst.ID, refs[uniqueLeaf.ID])
			require.NoError(t, err)
			update, err := target.AsUpdate()
			require.NoError(t, err)
			update.Name, update.ParentID = "Renamed drawer", gotIDs[room.ID]
			_, err = f.repos.Entities.UpdateByGroup(ctx, dst.ID, update)
			require.NoError(t, err)
			idCol := slices.Index(rows[0], "HB.id")
			refCol := slices.Index(rows[0], "HB.location_import_ref")
			require.GreaterOrEqual(t, idCol, 0)
			require.GreaterOrEqual(t, refCol, 0)
			for _, record := range rows[1:] {
				if record[idCol] != itemB.ID.String() {
					continue
				}
				require.Equal(t, refs[uniqueLeaf.ID], record[refCol])
				var partial bytes.Buffer
				require.NoError(t, csv.NewWriter(&partial).WriteAll([][]string{rows[0], record}))
				n, err = f.svc.Entities.CsvImport(ctx, dst.ID, &partial)
				require.NoError(t, err)
				require.Equal(t, 1, n)
			}
			retained, err := f.repos.Entities.GetByRef(ctx, dst.ID, refs[itemB.ID])
			require.NoError(t, err)
			require.Equal(t, target.ID, retained.Parent.ID)
			require.Equal(t, gotIDs[itemB.ID], retained.ID)
			// Binding refs before preflight is atomic: a later invalid row
			// cannot leave any provisional refs on the source.
			bad := append(append([][]string(nil), rows...), make([]string, len(rows[0])))
			var invalid bytes.Buffer
			require.NoError(t, csv.NewWriter(&invalid).WriteAll(bad))
			n, err = f.svc.Entities.CsvImport(ctx, src.ID, &invalid)
			require.Error(t, err)
			require.Zero(t, n)
			for _, original := range []repo.EntityOut{room, shelfA, shelfB, drawerA, drawerB, uniqueLeaf, itemA, itemB} {
				current, err := f.repos.Entities.GetOneByGroup(ctx, src.ID, original.ID)
				require.NoError(t, err)
				require.Empty(t, current.ImportRef)
			}
			// Importing one's own fresh export must not duplicate the original
			// entities or accidentally match a same-named sibling.
			n, err = f.svc.Entities.CsvImport(ctx, src.ID, bytes.NewReader(raw))
			require.NoError(t, err)
			require.Equal(t, 9, n)
			all, err := f.repos.Entities.GetAll(ctx, src.ID)
			require.NoError(t, err)
			require.Len(t, all, 9)
			for _, original := range []repo.EntityOut{room, shelfA, shelfB, drawerA, drawerB, uniqueLeaf, itemA, itemB, nested} {
				got, err := f.repos.Entities.GetByRef(ctx, src.ID, refs[original.ID])
				require.NoError(t, err)
				require.Equal(t, original.ID, got.ID)
			}
		})
	}
}

func csvRefsByEntityID(t *testing.T, rows [][]string) map[uuid.UUID]string {
	t.Helper()
	idColumn, refColumn := -1, -1
	for i, header := range rows[0] {
		switch header {
		case "HB.id":
			idColumn = i
		case "HB.import_ref":
			refColumn = i
		}
	}
	require.GreaterOrEqual(t, idColumn, 0)
	require.GreaterOrEqual(t, refColumn, 0)
	refs := make(map[uuid.UUID]string, len(rows)-1)
	for _, row := range rows[1:] {
		refs[uuid.MustParse(row[idColumn])] = row[refColumn]
	}
	return refs
}
