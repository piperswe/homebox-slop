package services

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestCSVProductBarcode(t *testing.T) {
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
			field := func(item repo.EntityOut, name string) []repo.EntityFieldData {
				var out []repo.EntityFieldData
				for _, f := range item.Fields {
					if f.Name == name {
						out = append(out, f)
					}
				}
				return out
			}

			// A leading zero survives import, export and import again.
			apply("HB.import_ref,HB.name,HB.location,HB.product_barcode\nbc,Soup,Pantry,012345678905\n")
			require.Equal(t, "012345678905", load("bc").ProductBarcode)
			exported, err := f.svc.Entities.ExportCSV(sc, sc.GID, "")
			require.NoError(t, err)
			col := -1
			for i, header := range exported[0] {
				if header == "HB.product_barcode" {
					col = i
				}
			}
			require.NotEqual(t, -1, col, "export has no HB.product_barcode column")
			var cell string
			for _, row := range exported[1:] {
				if row[col] != "" {
					cell = row[col]
				}
			}
			require.Equal(t, "012345678905", cell)

			// An import that updates another column leaves the barcode.
			apply("HB.import_ref,HB.notes\nbc,restocked\n")
			item := load("bc")
			require.Equal(t, "restocked", item.Notes)
			require.Equal(t, "012345678905", item.ProductBarcode)

			// Any spelling is stored canonically; an invalid code is refused.
			apply("HB.import_ref,HB.product_barcode\nbc,0360-0029-1452\n")
			require.Equal(t, "036000291452", load("bc").ProductBarcode)
			_, err = f.svc.Entities.CsvImport(sc, sc.GID, strings.NewReader("HB.import_ref,HB.product_barcode\nbc,999\n"))
			require.Error(t, err)
			require.Equal(t, "036000291452", load("bc").ProductBarcode)

			// An empty cell clears it.
			apply("HB.import_ref,HB.product_barcode\nbc,\n")
			require.Empty(t, load("bc").ProductBarcode)

			// An old sheet's custom-field column fills the native column when it parses.
			apply("HB.import_ref,HB.name,HB.location,HB.field.Product Barcode\nold,Beans,Pantry,0036000291452\n")
			old := load("old")
			require.Equal(t, "036000291452", old.ProductBarcode)
			require.Empty(t, field(old, repo.ProductBarcodeFieldName))

			// A value that does not parse stays an ordinary custom field.
			apply("HB.import_ref,HB.name,HB.location,HB.field.Product Barcode\nbad,Rice,Pantry,not-a-code\n")
			bad := load("bad")
			require.Empty(t, bad.ProductBarcode)
			require.Len(t, field(bad, repo.ProductBarcodeFieldName), 1)
			require.Equal(t, "not-a-code", field(bad, repo.ProductBarcodeFieldName)[0].TextValue)

			// Two such columns, or a typed one, are never promoted.
			apply("HB.import_ref,HB.name,HB.location,HB.field.Product Barcode,HB.field.Product Barcode\ntwo,Oats,Pantry,036000291452,4006381333931\n")
			two := load("two")
			require.Empty(t, two.ProductBarcode)
			require.Len(t, field(two, repo.ProductBarcodeFieldName), 2)
			apply("HB.import_ref,HB.name,HB.location,HB.typed_field.number.Product Barcode\nnum,Salt,Pantry,96385074\n")
			num := load("num")
			require.Empty(t, num.ProductBarcode)
			require.Len(t, field(num, repo.ProductBarcodeFieldName), 1)
			require.Equal(t, 96385074, field(num, repo.ProductBarcodeFieldName)[0].NumberValue)

			// An explicit native column wins, even when empty, and nothing is promoted.
			apply("HB.import_ref,HB.name,HB.location,HB.product_barcode,HB.field.Product Barcode\nboth,Tea,Pantry,,036000291452\n")
			both := load("both")
			require.Empty(t, both.ProductBarcode)
			require.Len(t, field(both, repo.ProductBarcodeFieldName), 1)
		})
	}
}
