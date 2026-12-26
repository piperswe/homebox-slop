package garage

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

var (
	garageMeter         = otel.Meter("homebox/garage")
	rejectedReadings, _ = garageMeter.Int64Counter("homebox.garage.readings.rejected",
		metric.WithDescription("Reading commands rejected by validation or a write conflict"))
	calculationFailures, _ = garageMeter.Int64Counter("homebox.garage.calculation.failures",
		metric.WithDescription("Failed Garage schedule or reminder projections"))
	deliveryRetries, _ = garageMeter.Int64Counter("homebox.garage.reminders.retries",
		metric.WithDescription("Reminder source retries with a persisted outcome"))
	retryQueueAge, _ = garageMeter.Float64Histogram("homebox.garage.reminders.queue.age",
		metric.WithUnit("s"), metric.WithDescription("Delay past the scheduled retry time of the oldest ready reminder"))
)

// These measurements are process-wide. They carry no record identifiers,
// payloads, provider destinations or collection attributes.
func CountRejectedReading(ctx context.Context) { rejectedReadings.Add(ctx, 1) }

func CountCalculationFailure(ctx context.Context) { calculationFailures.Add(ctx, 1) }

func CountDeliveryRetries(ctx context.Context, count int64) { deliveryRetries.Add(ctx, count) }

func ObserveRetryQueueAge(ctx context.Context, age time.Duration) {
	retryQueueAge.Record(ctx, age.Seconds())
}
