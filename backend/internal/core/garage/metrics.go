package garage

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

const garageMeterName = "homebox/garage"

var garageInstruments = newGarageMetrics(otel.Meter(garageMeterName))

type garageMetrics struct {
	rejectedReadings    metric.Int64Counter
	calculationFailures metric.Int64Counter
	deliveryRetries     metric.Int64Counter
	retryQueueAge       metric.Float64Histogram
}

func newGarageMetrics(meter metric.Meter) garageMetrics {
	var instruments garageMetrics
	instruments.rejectedReadings, _ = meter.Int64Counter("homebox.garage.readings.rejected",
		metric.WithDescription("Reading commands rejected by validation or a write conflict"))
	instruments.calculationFailures, _ = meter.Int64Counter("homebox.garage.calculation.failures",
		metric.WithDescription("Failed Garage schedule or reminder projections"))
	instruments.deliveryRetries, _ = meter.Int64Counter("homebox.garage.reminders.retries",
		metric.WithDescription("Reminder source retries with a persisted outcome"))
	instruments.retryQueueAge, _ = meter.Float64Histogram("homebox.garage.reminders.queue.age",
		metric.WithUnit("s"), metric.WithDescription("Delay past the scheduled retry time of the oldest ready reminder"))
	return instruments
}

// These measurements are process-wide. They carry no record identifiers,
// payloads, provider destinations or collection attributes.
func CountRejectedReading(ctx context.Context) { garageInstruments.rejectedReadings.Add(ctx, 1) }

func CountCalculationFailure(ctx context.Context) { garageInstruments.calculationFailures.Add(ctx, 1) }

func CountDeliveryRetries(ctx context.Context, count int64) {
	garageInstruments.deliveryRetries.Add(ctx, count)
}

func ObserveRetryQueueAge(ctx context.Context, age time.Duration) {
	garageInstruments.retryQueueAge.Record(ctx, age.Seconds())
}
