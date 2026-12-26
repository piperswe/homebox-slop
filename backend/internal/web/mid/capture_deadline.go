package mid

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
)

// WithCaptureWriteDeadline extends the response deadline only when the
// capture service admits the request. Body reads keep their server deadline.
func WithCaptureWriteDeadline(ctx context.Context, w http.ResponseWriter) context.Context {
	return services.WithCaptureResponseDeadline(ctx, func(deadline time.Time) {
		if err := http.NewResponseController(w).SetWriteDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
			log.Warn().Err(err).Msg("could not extend response write deadline for Garage capture")
		}
	})
}
