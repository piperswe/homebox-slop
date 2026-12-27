package otel

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	signalTraces  = "traces"
	signalMetrics = "metrics"
	signalLogs    = "logs"
)

func effectiveOTLPProtocol(cfg *config.OTelConfig, signal string) string {
	protocol := strings.TrimSpace(cfg.Protocol)
	if protocol == "" {
		protocol = os.Getenv("OTEL_EXPORTER_OTLP_" + strings.ToUpper(signal) + "_PROTOCOL")
	}
	if protocol == "" {
		protocol = os.Getenv("OTEL_EXPORTER_OTLP_PROTOCOL")
	}
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "", "grpc":
		return "grpc"
	case "http", "http/protobuf":
		return "http"
	default:
		return protocol
	}
}

// configuredEndpoint distinguishes the legacy SDK host:port setting from an
// explicit HTTP(S) URL. URLs are validated rather than silently falling back
// to the SDK's default endpoint.
func configuredEndpoint(raw string) (*url.URL, error) {
	if raw == "" || !strings.Contains(raw, "://") {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("invalid OTLP endpoint URL; use an HTTP(S) URL without credentials, query or fragment")
	}
	return u, nil
}

// httpSignalPath returns an explicit path only when Homebox has an endpoint or
// path-prefix override. Otherwise, the SDK retains complete control over the
// standard OTEL_EXPORTER_OTLP_* environment variables and default paths.
func httpSignalPath(cfg *config.OTelConfig, endpoint *url.URL, signal string) (string, error) {
	suffix := "/v1/" + signal
	prefix := strings.Trim(cfg.PathPrefix, " /")
	if cfg.Endpoint != "" {
		base := ""
		if endpoint != nil {
			base = endpoint.Path
			// A base that already ends in an OTLP signal path works for all
			// three configured signals without producing /v1/traces/v1/traces.
			for _, name := range []string{signalTraces, signalMetrics, signalLogs} {
				if strings.HasSuffix(strings.TrimRight(base, "/"), "/v1/"+name) {
					base = strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1/"+name)
					break
				}
			}
		}
		return path.Join("/", base, prefix, suffix), nil
	}
	if prefix == "" {
		return "", nil
	}

	// A signal-specific standard endpoint specifies an exact path. Preserve
	// that route and insert the Homebox prefix before its signal suffix (or
	// ahead of a custom signal-specific path).
	if raw := os.Getenv("OTEL_EXPORTER_OTLP_" + strings.ToUpper(signal) + "_ENDPOINT"); raw != "" {
		u, err := configuredEndpoint(raw)
		if err != nil || u == nil {
			return "", fmt.Errorf("invalid signal-specific OTLP endpoint")
		}
		exact := strings.TrimRight(u.Path, "/")
		if strings.HasSuffix(exact, suffix) {
			return path.Join("/", strings.TrimSuffix(exact, suffix), prefix, suffix), nil
		}
		if exact == "" {
			exact = suffix
		}
		return path.Join("/", prefix, exact), nil
	}
	base := ""
	if raw := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"); raw != "" {
		u, err := configuredEndpoint(raw)
		if err != nil || u == nil {
			return "", fmt.Errorf("invalid standard OTLP endpoint")
		}
		base = u.Path
	}
	return path.Join("/", base, prefix, suffix), nil
}
