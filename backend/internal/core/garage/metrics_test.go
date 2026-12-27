package garage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestGarageMetricsWithoutRecordAttributes(t *testing.T) {
	ctx := t.Context()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	original := garageInstruments
	garageInstruments = newGarageMetrics(provider.Meter(garageMeterName))
	t.Cleanup(func() {
		garageInstruments = original
		require.NoError(t, provider.Shutdown(context.Background()))
	})

	CountRejectedReading(ctx)
	CountCalculationFailure(ctx)
	CountDeliveryRetries(ctx, 2)
	ObserveRetryQueueAge(ctx, 90*time.Second)

	var collected metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(ctx, &collected))
	require.Len(t, collected.ScopeMetrics, 1)
	scope := collected.ScopeMetrics[0]
	require.Equal(t, "homebox/garage", scope.Scope.Name)
	require.Len(t, scope.Metrics, 4)
	counters := map[string]int64{
		"homebox.garage.readings.rejected":    1,
		"homebox.garage.calculation.failures": 1,
		"homebox.garage.reminders.retries":    2,
	}
	for _, instrument := range scope.Metrics {
		if instrument.Name == "homebox.garage.reminders.queue.age" {
			histogram, ok := instrument.Data.(metricdata.Histogram[float64])
			require.True(t, ok)
			require.Equal(t, "s", instrument.Unit)
			require.Len(t, histogram.DataPoints, 1)
			require.Zero(t, histogram.DataPoints[0].Attributes.Len())
			require.Equal(t, uint64(1), histogram.DataPoints[0].Count)
			require.InDelta(t, 90, histogram.DataPoints[0].Sum, 0.0001)
			continue
		}
		expected, known := counters[instrument.Name]
		require.True(t, known, instrument.Name)
		counter, ok := instrument.Data.(metricdata.Sum[int64])
		require.True(t, ok)
		require.True(t, counter.IsMonotonic)
		require.Len(t, counter.DataPoints, 1)
		require.Zero(t, counter.DataPoints[0].Attributes.Len())
		require.Equal(t, expected, counter.DataPoints[0].Value)
		delete(counters, instrument.Name)
	}
	require.Empty(t, counters)
}
