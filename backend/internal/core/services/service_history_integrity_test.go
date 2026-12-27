package services

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageServiceHistoryIntegrity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			t.Run("confirmed separate reading", func(t *testing.T) { checkSeparateServiceReading(t, f) })
			t.Run("latest service answer", func(t *testing.T) { checkLatestServiceAnswer(t, f) })
		})
	}
}

func checkSeparateServiceReading(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := garageOwnershipFixture(t, f)
	g := f.svc.Garage
	meter, err := g.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{
		MeterSettings: repo.MeterSettings{Name: testOdometerLabel, Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi"},
		RequestKey:    "same-day-meter",
	}, usageTestNow)
	require.NoError(t, err)
	const day = "2025-04-15"
	first, err := g.RecordReading(sc, testCounterReading(item.ID, meter.ID, day, "100", "mi", "first-observation"), usageTestNow)
	require.NoError(t, err)
	observation := garage.UsageObservation{At: garage.UsagePoint{Date: day, Order: 2}, RawValue: "100", Unit: "mi"}
	input := repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "second-visit"}, Title: "Separate same-day service", Date: day,
		ServiceCost: garage.ServiceCost{Payer: testServiceUnknown, CostKind: testServiceUnknown},
		Reading:     &repo.VisitReading{MeterID: &meter.ID, Observation: &observation, ConfirmSameDay: true},
	}
	visit, err := g.SaveServiceVisit(sc, item.ID, uuid.Nil, input, false, usageTestNow)
	require.NoError(t, err)
	require.NotNil(t, visit.Reading)
	require.NotEqual(t, first.ID, visit.Reading.ID)
	history, err := g.MeterHistory(sc, item.ID, meter.ID, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, history.Readings, 2)
	var second repo.ReadingView
	for _, reading := range history.Readings {
		if reading.ID == visit.Reading.ID {
			second = reading
		}
	}
	require.Equal(t, 2, second.At.Order)
	observation.RawValue = "101"
	_, err = g.RecordReading(sc, repo.UsageReadingChange{
		ItemID: item.ID, MeterID: meter.ID, ReadingID: second.ID,
		Update: repo.ReadingUpdate{UsageObservation: observation, RequestKey: "correct-second", ExpectedRevision: second.Revision,
			Reason: "Checked the separate observation"},
	}, usageTestNow)
	require.NoError(t, err)
	history, err = g.MeterHistory(sc, item.ID, meter.ID, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	for _, reading := range history.Readings {
		if reading.ID == first.ID {
			require.Equal(t, first.RawValue, reading.RawValue)
			require.Equal(t, first.Revision, reading.Revision)
		}
	}
}

func checkLatestServiceAnswer(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := garageOwnershipFixture(t, f)
	g := f.svc.Garage
	const operation = "engine_oil.replace"
	save := func(day, product, key string) repo.ServiceVisit {
		t.Helper()
		line := serviceLine(operation, nil)
		line.Answers = map[string]garage.ServiceAnswer{"product": {Value: product}}
		row, err := g.SaveServiceVisit(sc, item.ID, uuid.Nil, repo.ServiceVisitInput{
			ServiceCommand: repo.ServiceCommand{RequestKey: key}, Title: product, Date: day,
			ServiceCost: garage.ServiceCost{Payer: testServiceUnknown, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{line},
		}, false, usageTestNow)
		require.NoError(t, err)
		return row
	}
	latest := save("2025-09-01", "Latest oil", "latest-service")
	older := save("2025-01-01", "Older oil", "older-service")
	source, err := f.client.ServiceLine.Get(sc, older.Lines[0].ID)
	require.NoError(t, err)
	seedCatalogServiceLines(t, f.client, sc, older.ID, source, source.Effect, 101)
	suggested, err := g.ServiceAnswerSuggestion(sc, item.ID, operation, 1, uuid.Nil)
	require.NoError(t, err)
	require.Equal(t, latest.Date, suggested.Date)
	require.Equal(t, "Latest oil", suggested.Answers["product"].Value)
}
