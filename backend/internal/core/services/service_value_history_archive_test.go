package services

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/valuesnapshot"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type historyPoint struct {
	date      string
	total     float64
	estimated float64 // -1 is unknown
	automatic bool
	newRule   bool
}

func addHistory(t *testing.T, f garageFixture, gid uuid.UUID, points []historyPoint) {
	t.Helper()
	for _, p := range points {
		create := f.client.ValueSnapshot.Create().SetGroupID(gid).SetDate(p.date).SetTotal(p.total).SetItemCount(1).
			SetAutomatic(p.automatic).SetIncludesPurchasePrices(p.newRule)
		if p.estimated >= 0 {
			create.SetEstimated(p.estimated)
		}
		require.NoError(t, create.Exec(t.Context()))
	}
}

func readHistory(t *testing.T, f garageFixture, gid uuid.UUID) []historyPoint {
	t.Helper()
	rows, err := f.client.ValueSnapshot.Query().Where(valuesnapshot.GroupID(gid)).
		Order(ent.Asc(valuesnapshot.FieldDate)).All(t.Context())
	require.NoError(t, err)
	out := make([]historyPoint, 0, len(rows))
	for _, row := range rows {
		p := historyPoint{date: row.Date, total: row.Total, estimated: -1, automatic: row.Automatic, newRule: row.IncludesPurchasePrices}
		if row.Estimated != nil {
			p.estimated = *row.Estimated
		}
		out = append(out, p)
	}
	return out
}

// withoutBasisColumns makes an archive look like one written before points
// recorded what their total covers.
func withoutBasisColumns(t *testing.T, data []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, file := range zr.File {
		r, err := file.Open()
		require.NoError(t, err)
		body, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		if file.Name == "value_snapshots.json" {
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(body, &rows))
			require.NotEmpty(t, rows)
			for _, row := range rows {
				require.Contains(t, row, "estimated")
				delete(row, "estimated")
				delete(row, "includes_purchase_prices")
			}
			body, err = json.Marshal(rows)
			require.NoError(t, err)
		}
		writeZipEntry(t, zw, file.Name, body)
	}
	require.NoError(t, zw.Close())
	return out.Bytes()
}

func TestValueHistoryArchiveKeepsBasis(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"sqlite", config.DriverSqlite3, config.DriverSqlite3},
		{"sqlite to postgres", config.DriverSqlite3, config.DriverPostgres},
		{"postgres to sqlite", config.DriverPostgres, config.DriverSqlite3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dsn := os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN")
			src := newGarageFixture(t, tc.from, dsn, 0)
			dst := newGarageFixture(t, tc.to, dsn, 0)
			merge := func(existing, archived []historyPoint, change func([]byte) []byte) []historyPoint {
				t.Helper()
				from, _ := usageFixture(t, src)
				to, placeholder := usageFixture(t, dst)
				require.NoError(t, dst.repos.Entities.DeleteWithGarageConfirmation(to, to.GID, placeholder.ID, true))
				addHistory(t, src, from.GID, archived)
				addHistory(t, dst, to.GID, existing)
				data := exportReminderFixture(t, src, from)
				if change != nil {
					data = change(data)
				}
				result := importReminderFixture(t, dst, to, data)
				require.Equal(t, "completed", result.Status, result.Error)
				return readHistory(t, dst, to.GID)
			}

			january := historyPoint{"2026-01-31", 90, 90, true, false}
			lastOld := historyPoint{"2026-02-10", 100, 100, true, false}
			firstNew := historyPoint{"2026-02-28", 140, 100, true, true}
			imported := historyPoint{"2025-12-31", 70, -1, false, false}

			// A restore keeps every point, the month with one of each included.
			all := []historyPoint{imported, january, lastOld, firstNew}
			require.Equal(t, all, merge(nil, all, nil))

			// An older archive says nothing about the basis. It is what the
			// migration gives the same rows.
			old := []historyPoint{imported, january, lastOld}
			require.Equal(t, old, merge(nil, old, func(data []byte) []byte { return withoutBasisColumns(t, data) }))

			// Merged into a collection that has points of its own, either way
			// round: the same date keeps the stored point, and only one point of
			// a month and rule stays automatic.
			ownNew := historyPoint{"2026-02-20", 200, 50, true, true}
			clash := historyPoint{"2026-01-31", 1, -1, false, false}
			fixed := firstNew
			fixed.automatic = false
			require.Equal(t, []historyPoint{imported, clash, lastOld, ownNew, fixed},
				merge([]historyPoint{clash, ownNew}, all, nil))
			fixedOld := lastOld
			fixedOld.automatic = false
			ownOld := historyPoint{"2026-02-05", 5, 5, true, false}
			require.Equal(t, []historyPoint{imported, january, ownOld, fixedOld, ownNew},
				merge([]historyPoint{ownOld, ownNew}, old, func(data []byte) []byte { return withoutBasisColumns(t, data) }))
			require.Equal(t, []historyPoint{january, lastOld, ownNew},
				merge([]historyPoint{january, lastOld}, []historyPoint{ownNew}, nil))
		})
	}
}
