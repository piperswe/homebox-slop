package services

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/catalogcomponentobservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/catalogobservationline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// Exercise real collection exports and imports, not just manifest validation.
// Older builds supported the single accounted-line FK; newer builds also wrote
// the junction table without advancing its archive version.
func TestCatalogArchiveLegacyObservationLines(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) { testCatalogArchiveLegacyObservationLines(t, dialect) })
	}
}

func testCatalogArchiveLegacyObservationLines(t *testing.T, dialect string) {
	t.Helper()
	f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	sc, item := usageFixture(t, f)
	g, role, observation := seedCatalogReminderObservation(t, f, sc, item.ID)
	first := replaceReminderCaliper(t, g, sc, item.ID, nil, "legacy-single-line")
	second := replaceReminderCaliper(t, g, sc, item.ID, &role, "new-junction-line")
	observation.ExpectedRevision, observation.RequestKey, observation.ObservedOn = 1, "archive-compat-confirm", reminderCatalogReplacementDay
	observation.AccountedLineID = &first.Lines[0].ID
	observation.AccountedLineIDs = []uuid.UUID{second.Lines[0].ID}
	_, err := g.SaveCatalogObservation(sc, item.ID, role, observation, usageTestNow)
	require.NoError(t, err)
	raw := exportReminderFixture(t, f, sc)
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)
	mf, err := readManifest(archive, newImportReadBudget(maxImportManifestBytes))
	require.NoError(t, err)
	require.Equal(t, ExportSchemaVersion, mf.SchemaVersion)
	require.GreaterOrEqual(t, mf.SchemaVersion, 20)
	require.Equal(t, 1, mf.Counts[catalogobservationline.Table])
	require.NoError(t, validateImportManifest(archive, mf))

	for version := 7; version <= 20; version++ {
		legacy := garageArchiveForVersion(t, raw, version)
		for _, present := range []bool{false, true} {
			if version == 20 && !present {
				continue // Version 20 requires the table; rejection is exercised below.
			}
			t.Run(fmt.Sprintf("v%d/junction_present=%t", version, present), func(t *testing.T) {
				archive := legacy
				if !present {
					archive = rewriteCatalogArchiveTable(t, legacy, false, false, 0)
				}
				dst, err := f.repos.Groups.GroupCreate(sc, "Catalog compatibility destination", sc.UID)
				require.NoError(t, err)
				dest := sc
				dest.GID = dst.ID
				result := importReminderFixture(t, f, dest, archive)
				require.Equal(t, "completed", result.Status, result.Error)
				restored, err := f.client.CatalogComponentObservation.Query().Where(
					catalogcomponentobservation.HasRoleWith(equipmentrole.HasEntityWith(entity.HasGroupWith(group.ID(dst.ID)))),
					catalogcomponentobservation.Revision(2),
				).WithAccountedLines().Only(sc)
				require.NoError(t, err)
				require.NotNil(t, restored.AccountedLineID)
				require.NotEqual(t, first.Lines[0].ID, *restored.AccountedLineID)
				if present {
					require.Len(t, restored.Edges.AccountedLines, 1)
					require.NotEqual(t, second.Lines[0].ID, restored.Edges.AccountedLines[0].LineID)
					require.NotEqual(t, *restored.AccountedLineID, restored.Edges.AccountedLines[0].LineID)
				} else {
					require.Empty(t, restored.Edges.AccountedLines)
				}
			})
		}
	}
	verifyCatalogArchiveTableRejection(t, f, sc, raw)
}

func verifyCatalogArchiveTableRejection(t *testing.T, f garageFixture, sc Context, raw []byte) {
	t.Helper()
	const missing = "archive is missing table " + catalogobservationline.Table + " or its row count"
	for _, version := range []int{7, 19, 20} {
		legacy := garageArchiveForVersion(t, raw, version)
		type rejection struct {
			name        string
			file, count bool
			rows        int
			want        string
		}
		cases := []rejection{
			{"file-only", true, false, 0, missing},
			{"count-only", false, true, 1, missing},
			{"negative-count", true, true, -1, missing},
			{"incorrect-count", true, true, 0, "row count mismatch for " + catalogobservationline.Table},
		}
		if version == 20 {
			cases = append(cases, rejection{"missing-both", false, false, 0, missing})
		}
		for _, tc := range cases {
			t.Run(fmt.Sprintf("v%d/%s", version, tc.name), func(t *testing.T) {
				bad := rewriteCatalogArchiveTable(t, legacy, tc.file, tc.count, tc.rows)
				dst, err := f.repos.Groups.GroupCreate(sc, "Invalid catalog archive destination", sc.UID)
				require.NoError(t, err)
				dest := sc
				dest.GID = dst.ID
				result := importReminderFixture(t, f, dest, bad)
				require.Equal(t, "failed", result.Status)
				require.Contains(t, result.Error, tc.want)
				ready, err := f.svc.Exports.IsGroupReadyForImport(sc, dst.ID)
				require.NoError(t, err)
				require.True(t, ready, "failed import must not change the destination")
			})
		}
	}
}

func rewriteCatalogArchiveTable(t *testing.T, raw []byte, keepFile, keepCount bool, count int) []byte {
	t.Helper()
	return rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		if name == catalogobservationline.Table+".json" && !keepFile {
			return nil
		}
		if name != manifestFile {
			return data
		}
		var mf Manifest
		require.NoError(t, json.Unmarshal(data, &mf))
		if keepCount {
			mf.Counts[catalogobservationline.Table] = count
		} else {
			delete(mf.Counts, catalogobservationline.Table)
		}
		out, err := json.Marshal(mf)
		require.NoError(t, err)
		return out
	})
}
