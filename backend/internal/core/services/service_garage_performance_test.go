package services

import (
	"archive/zip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XSAM/otelsql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"gocloud.dev/blob"
)

// The sampler counts database calls without recording SQL text or allocating
// spans. Counts include prepared and direct queries/writes, excluding commits.
type garageStatementCounter struct{ count atomic.Uint64 }

func (c *garageStatementCounter) ShouldSample(p sdktrace.SamplingParameters) sdktrace.SamplingResult {
	switch p.Name {
	case string(otelsql.MethodConnQuery), string(otelsql.MethodConnExec), string(otelsql.MethodStmtQuery), string(otelsql.MethodStmtExec):
		c.count.Add(1)
	}
	return sdktrace.SamplingResult{Decision: sdktrace.Drop}
}

func (*garageStatementCounter) Description() string { return "Garage fixture SQL statement counter" }

func TestGarageReleasePerformance(t *testing.T) {
	vehicles, visitsPerVehicle, readingsPerVehicle := 4, 8, 20
	switch os.Getenv("HOMEBOX_GARAGE_PERF") {
	case "smoke":
	case "full":
		vehicles, visitsPerVehicle, readingsPerVehicle = 100, 100, 500
	default:
		t.Skip("set HOMEBOX_GARAGE_PERF=smoke or full to run the disposable measurement fixture")
	}
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			counter := &garageStatementCounter{}
			tracer := sdktrace.NewTracerProvider(sdktrace.WithSampler(counter))
			t.Cleanup(func() { require.NoError(t, tracer.Shutdown(context.Background())) })
			open := func(driver, dsn string) (*sql.DB, error) {
				return otelsql.Open(driver, dsn, otelsql.WithTracerProvider(tracer), otelsql.WithSpanOptions(otelsql.SpanOptions{DisableQuery: true}))
			}
			f := newGarageFixtureWithDB(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0, nil, open)
			sc, _ := usageFixture(t, f)
			first := time.Now()
			fleet := make([]garagePerformanceVehicle, 0, vehicles)
			for index := range vehicles {
				fleet = append(fleet, seedGaragePerformanceVehicle(t, f, sc, index, visitsPerVehicle, readingsPerVehicle))
			}
			t.Logf("fixture driver=%s go=%s os=%s/%s cpus=%d vehicles=%d visits=%d readings=%d seed=%s",
				dialect, runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.GOMAXPROCS(0), vehicles,
				vehicles*visitsPerVehicle, vehicles*readingsPerVehicle, time.Since(first))
			dest := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			verifyGaragePerformanceArchive(t, f, sc, dest, vehicles, vehicles*visitsPerVehicle, vehicles*readingsPerVehicle)
			measureGaragePerformance(t, f, sc, fleet, counter)
		})
	}
}

func verifyGaragePerformanceArchive(t *testing.T, src garageFixture, sc Context, dest garageFixture, vehicles, visits, readings int) {
	t.Helper()
	dc, placeholder := usageFixture(t, dest)
	require.NoError(t, dest.repos.Entities.DeleteWithGarageConfirmation(dc, dc.GID, placeholder.ID, true))
	job, err := src.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	start := time.Now()
	artifact, size, err := src.svc.Exports.buildArtifact(sc, job.ID, sc.GID)
	require.NoError(t, err)
	t.Logf("archive size_bytes=%d export=%s", size, time.Since(start))
	source, err := blob.OpenBucket(sc, src.repos.Attachments.GetConnString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = source.Close() })
	reader, err := source.NewReader(sc, src.repos.Attachments.GetFullPath(artifact), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reader.Close() })
	target, err := blob.OpenBucket(dc, dest.repos.Attachments.GetConnString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = target.Close() })
	upload := dc.GID.String() + "/imports/" + uuid.NewString() + ".zip"
	writer, err := target.NewWriter(dc, dest.repos.Attachments.GetFullPath(upload), nil)
	require.NoError(t, err)
	inspect, err := os.CreateTemp(t.TempDir(), "collection-*.zip")
	require.NoError(t, err)
	t.Cleanup(func() { _ = inspect.Close() })
	copied, err := io.Copy(io.MultiWriter(writer, inspect), reader)
	closeErr := writer.Close()
	require.NoError(t, err)
	require.NoError(t, closeErr)
	require.Equal(t, size, copied)
	packed, err := zip.NewReader(inspect, copied)
	require.NoError(t, err)
	var expanded, largest uint64
	for _, file := range packed.File {
		expanded += file.UncompressedSize64
		largest = max(largest, file.UncompressedSize64)
	}
	t.Logf("archive entries=%d expanded_bytes=%d largest_entry_bytes=%d", len(packed.File), expanded, largest)
	restore, err := dest.repos.Exports.CreateImport(dc, dc.GID, upload, size, "")
	require.NoError(t, err)
	start = time.Now()
	dest.svc.Exports.RunImport(dc, dc.GID, dc.UID, restore.ID)
	result, err := dest.repos.Exports.Get(dc, dc.GID, restore.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", result.Status, result.Error)
	t.Logf("archive restore=%s", time.Since(start))
	page, err := dest.svc.Garage.Vehicles(dc, repo.VehicleQuery{Limit: vehicles}, false, false)
	require.NoError(t, err)
	require.Len(t, page.Vehicles, vehicles)
	visitCount, err := dest.client.ServiceVisit.Query().Count(dc)
	require.NoError(t, err)
	require.Equal(t, visits, visitCount)
	readingCount, err := dest.client.UsageReading.Query().Count(dc)
	require.NoError(t, err)
	require.Equal(t, readings, readingCount)
}

type garagePerformanceVehicle struct{ item, meter uuid.UUID }

func seedGaragePerformanceVehicle(t *testing.T, f garageFixture, sc Context, index, visits, readings int) garagePerformanceVehicle {
	t.Helper()
	g := f.svc.Garage
	prefix := fmt.Sprintf("fixture-%d", index)
	item, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: prefix, Quantity: 1})
	require.NoError(t, err)
	_, err = g.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: catalogAutomobile, RequestKey: prefix + "-profile"}, usageTestNow)
	require.NoError(t, err)
	meter, err := g.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{RequestKey: prefix + "-meter", MeterSettings: repo.MeterSettings{
		Name: "Fixture distance counter", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi", PriorKnown: true, Primary: true,
	}}, usageTestNow)
	require.NoError(t, err)
	start := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range readings {
		day := start.AddDate(0, 0, i).Format(time.DateOnly)
		_, err = g.RecordReading(sc, testCounterReading(item.ID, meter.ID, day, strconv.Itoa(i*20), "mi", fmt.Sprintf("%s-reading-%d", prefix, i)), usageTestNow)
		require.NoError(t, err)
	}
	for i := range visits {
		day := start.AddDate(0, 0, 5*i).Format(time.DateOnly)
		_, err = g.SaveServiceVisit(sc, item.ID, uuid.Nil, repo.ServiceVisitInput{
			ServiceCommand: repo.ServiceCommand{RequestKey: fmt.Sprintf("%s-visit-%d", prefix, i)}, Title: "Oil service", Date: day,
			ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: testServiceActual, Currency: "usd", TotalMinor: new(int64(6200))},
			Lines:       []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
		}, false, usageTestNow)
		require.NoError(t, err)
	}
	plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
		RequestKey: prefix + "-plan", SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Oil interval", Basis: garage.ServicePlanPreventive, Enabled: true},
	}, usageTestNow)
	require.NoError(t, err)
	oil, ok := garage.BuiltinOperation(scheduleOil)
	require.True(t, ok)
	_, err = g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		RequestKey: prefix + "-rule", ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: "Oil interval", Target: garage.ServiceTarget{Operation: oil.Key, Effect: oil.Effect},
			Mode: string(garage.ServiceRolling), OperationRevision: oil.Revision, Confirmed: true,
			Baseline: garage.ServiceDateRange{Earliest: "2023-01-01", Latest: "2023-01-01"},
			Limits:   []repo.ScheduleLimitSettings{{Variant: catalogRepeat, Months: 12, Amount: "5000", Unit: "mi", MeterID: &meter.ID}},
		},
	}, usageTestNow)
	require.NoError(t, err)
	return garagePerformanceVehicle{item: item.ID, meter: meter.ID}
}

func measureGaragePerformance(t *testing.T, f garageFixture, sc Context, fleet []garagePerformanceVehicle, count *garageStatementCounter) {
	t.Helper()
	g := f.svc.Garage
	type budget struct {
		queries uint64
		median  time.Duration
		alloc   uint64
	}
	const mib = 1 << 20
	observe := func(name string, samples int, limit budget, run func(int)) uint64 {
		t.Helper()
		startCount := count.count.Load()
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		latencies := make([]time.Duration, 0, samples)
		for attempt := range samples {
			start := time.Now()
			run(attempt)
			latencies = append(latencies, time.Since(start))
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		slices.Sort(latencies)
		queries := count.count.Load() - startCount
		require.Positive(t, queries)
		median := latencies[samples/2]
		allocated := (after.TotalAlloc - before.TotalAlloc) / uint64(samples)
		retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
		t.Logf("%s samples=%d p50=%s max=%s sql/sample=%.2f alloc_bytes/sample=%d retained_heap_delta_bytes=%d",
			name, samples, median, latencies[samples-1], float64(queries)/float64(samples), allocated, retained)
		assertGaragePerformanceBudget(t, name, queries, median, allocated, retained,
			limit.queries*uint64(samples), limit.median, limit.alloc)
		return queries
	}
	for _, size := range []int{1, len(fleet)} {
		observe(fmt.Sprintf("garage-list-%d", size), 5, budget{5, 500 * time.Millisecond, 2 * mib}, func(int) {
			page, err := g.Vehicles(sc, repo.VehicleQuery{Limit: size}, false, false)
			require.NoError(t, err)
			require.Len(t, page.Vehicles, size)
		})
		observe(fmt.Sprintf("maintenance-first-page-request-%d", size), 5, budget{32, 3 * time.Second, 32 * mib}, func(int) {
			page, err := g.ServiceUpcoming(sc, uuid.Nil, size, usageTestNow)
			require.NoError(t, err)
			require.NotEmpty(t, page.Items)
			for _, item := range page.Items {
				require.False(t, item.ProjectionLimited)
				require.NotEmpty(t, item.Upcoming)
			}
		})
	}
	observe("garage-detail", 5, budget{64, 2 * time.Second, 16 * mib}, func(int) {
		_, err := g.Vehicle(sc, fleet[0].item, false, true)
		require.NoError(t, err)
		_, err = g.ServiceSchedules(sc, fleet[0].item, usageTestNow)
		require.NoError(t, err)
		_, err = g.ServiceHistory(sc, fleet[0].item, uuid.Nil, uuid.Nil, 30, usageTestNow)
		require.NoError(t, err)
	})
	observe("parallel-readings", 5, budget{36, 2 * time.Second, 24 * mib}, func(attempt int) {
		done := make(chan error, 2)
		for index, record := range fleet[:2] {
			go func() {
				reading := testCounterReading(record.item, record.meter, "2026-12-22", strconv.Itoa(20000+attempt), "mi", fmt.Sprintf("parallel-%d-%d", attempt, index))
				reading.Update.At.Order = attempt + 1
				_, err := g.RecordReading(sc, reading, usageTestNow)
				done <- err
			}()
		}
		for range 2 {
			require.NoError(t, <-done)
		}
	})
	for _, record := range fleet[:2] {
		history, err := g.MeterHistory(sc, record.item, record.meter, uuid.Nil, 10, usageTestNow)
		require.NoError(t, err)
		require.NotNil(t, history.Latest)
		require.Equal(t, "20004", history.Latest.Known)
	}
	store, _ := setupReleaseReminder(t, f, sc, fleet[0].item)
	sorted := slices.Clone(fleet)
	slices.SortFunc(sorted, func(a, b garagePerformanceVehicle) int { return strings.Compare(a.item.String(), b.item.String()) })
	const projectionSamples = 5
	single := observe("reminder-projection-1", projectionSamples, budget{34, 2 * time.Second, 16 * mib}, func(int) {
		page, _, err := store.Page(sc, sc.GID, sorted[len(sorted)-2].item, usageTestNow)
		require.NoError(t, err)
		require.Len(t, page, 1)
	})
	firstPage := observe("reminder-projection-page", projectionSamples, budget{34, 6 * time.Second, 160 * mib}, func(int) {
		page, _, err := store.Page(sc, sc.GID, uuid.Nil, usageTestNow)
		require.NoError(t, err)
		require.Greater(t, len(page), 1)
	})
	// All vehicles have the same kinds of evidence. The wider page may need one
	// cursor query, but must not add a query for each vehicle it projects.
	require.LessOrEqual(t, firstPage, single+projectionSamples)
	// Delivery bookkeeping is per notice. The ceiling here includes all stored
	// notices as well as the paged projection measured above.
	observe("reminder-daily", 3, budget{200 + 45*uint64(len(fleet)), 90 * time.Second, 768 * mib}, func(attempt int) {
		now := func() time.Time { return usageTestNow.AddDate(0, 0, attempt) }
		sent := 0
		send := func(context.Context, reminders.Dispatch) reminders.Result {
			sent++
			return reminders.Accepted
		}
		require.NoError(t, f.svc.BackgroundService.sweepGarageReminders(sc, now, send, false))
		if attempt == 0 {
			require.Equal(t, len(fleet), sent)
		} else {
			require.Zero(t, sent)
		}
	})
}

func assertGaragePerformanceBudget(t *testing.T, operation string, queries uint64, median time.Duration, allocated uint64, retained int64,
	maxQueries uint64, maxMedian time.Duration, maxAllocated uint64) {
	t.Helper()
	require.LessOrEqual(t, queries, maxQueries, operation+" SQL statement budget")
	if os.Getenv("HOMEBOX_GARAGE_PERF") == "full" {
		require.LessOrEqual(t, median, maxMedian, operation+" median latency budget")
		require.LessOrEqual(t, allocated, maxAllocated, operation+" allocated bytes budget")
		require.LessOrEqual(t, retained, int64(32<<20), operation+" retained heap growth budget")
	}
}
