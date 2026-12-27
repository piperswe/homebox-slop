package otel

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	tracecollector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type receivedOTLP struct {
	path   string
	header string
}

func localOTLPCollector(t *testing.T) (*httptest.Server, <-chan receivedOTLP) {
	t.Helper()
	seen := make(chan receivedOTLP, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		seen <- receivedOTLP{path: req.URL.Path, header: req.Header.Get("X-Fixture")}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv, seen
}

func testOTLPEnv(t *testing.T) {
	t.Helper()
	for _, env := range []string{
		"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT",
		"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "OTEL_EXPORTER_OTLP_HEADERS", "OTEL_EXPORTER_OTLP_TRACES_HEADERS",
		"OTEL_EXPORTER_OTLP_METRICS_HEADERS", "OTEL_EXPORTER_OTLP_LOGS_HEADERS",
		"OTEL_EXPORTER_OTLP_INSECURE", "OTEL_EXPORTER_OTLP_TRACES_INSECURE",
		"OTEL_EXPORTER_OTLP_PROTOCOL", "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL",
	} {
		t.Setenv(env, "")
	}
}

func TestOTLPEndpointURLAndPrefixReachAllSignalsAndProxy(t *testing.T) {
	testOTLPEnv(t)
	srv, seen := localOTLPCollector(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cfg := &config.OTelConfig{Endpoint: srv.URL + "/collector", PathPrefix: "/tenant/", Protocol: "http", Headers: "X-Fixture=explicit"}

	exporter, err := createOTLPExporter(ctx, cfg)
	require.NoError(t, err)
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	_, span := provider.Tracer("fixture").Start(ctx, "synthetic span")
	span.End()
	require.NoError(t, provider.Shutdown(ctx))
	require.Equal(t, receivedOTLP{"/collector/tenant/v1/traces", "explicit"}, <-seen)

	metricExporter, err := createOTLPMetricExporter(ctx, cfg)
	require.NoError(t, err)
	require.NoError(t, metricExporter.Export(ctx, &metricdata.ResourceMetrics{}))
	require.NoError(t, metricExporter.Shutdown(ctx))
	require.Equal(t, receivedOTLP{"/collector/tenant/v1/metrics", "explicit"}, <-seen)

	logExporter, err := createOTLPLogExporter(ctx, cfg)
	require.NoError(t, err)
	require.NoError(t, logExporter.Export(ctx, []sdklog.Record{{}}))
	require.NoError(t, logExporter.Shutdown(ctx))
	require.Equal(t, receivedOTLP{"/collector/tenant/v1/logs", "explicit"}, <-seen)

	proxy := &Provider{cfg: cfg}
	client, err := proxy.createProxyClient(ctx)
	require.NoError(t, err)
	require.NoError(t, client.UploadTraces(ctx, []*tracepb.ResourceSpans{{}}))
	require.NoError(t, client.Shutdown(ctx))
	require.Equal(t, receivedOTLP{"/collector/tenant/v1/traces", "explicit"}, <-seen)
}

func TestOTLPStandardEnvironmentAndHomeboxPrefix(t *testing.T) {
	testOTLPEnv(t)
	srv, seen := localOTLPCollector(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", srv.URL+"/base")
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "X-Fixture=environment")
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p := &Provider{cfg: &config.OTelConfig{PathPrefix: "tenant"}}
	client, err := p.createProxyClient(ctx)
	require.NoError(t, err)
	require.NoError(t, client.UploadTraces(ctx, []*tracepb.ResourceSpans{{}}))
	require.NoError(t, client.Shutdown(ctx))
	require.Equal(t, receivedOTLP{"/base/tenant/v1/traces", "environment"}, <-seen)

	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", srv.URL+"/exact/tracing")
	p.cfg.PathPrefix = ""
	client, err = p.createProxyClient(ctx)
	require.NoError(t, err)
	require.NoError(t, client.UploadTraces(ctx, []*tracepb.ResourceSpans{{}}))
	require.NoError(t, client.Shutdown(ctx))
	require.Equal(t, receivedOTLP{"/exact/tracing", "environment"}, <-seen)
}

type grpcOTLPFixture struct {
	tracecollector.UnimplementedTraceServiceServer
	seen chan string
}

func (s *grpcOTLPFixture) Export(ctx context.Context, _ *tracecollector.ExportTraceServiceRequest) (*tracecollector.ExportTraceServiceResponse, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	s.seen <- firstHeader(md.Get("x-fixture"))
	return &tracecollector.ExportTraceServiceResponse{}, nil
}

func firstHeader(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func TestOTLPGRPCProxyUsesURLAndHeaders(t *testing.T) {
	testOTLPEnv(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	fixture := &grpcOTLPFixture{seen: make(chan string, 1)}
	tracecollector.RegisterTraceServiceServer(srv, fixture)
	go func() { _ = srv.Serve(listener) }()
	t.Cleanup(srv.Stop)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p := &Provider{cfg: &config.OTelConfig{Protocol: "grpc", Endpoint: "http://" + listener.Addr().String(), Headers: "X-Fixture=grpc-token"}}
	client, err := p.createProxyClient(ctx)
	require.NoError(t, err)
	require.NoError(t, client.UploadTraces(ctx, []*tracepb.ResourceSpans{{}}))
	require.NoError(t, client.Shutdown(ctx))
	require.Equal(t, "grpc-token", <-fixture.seen)
}

func TestOTLPInvalidExplicitURLFailsClosed(t *testing.T) {
	_, err := createOTLPTraceClient(&config.OTelConfig{Protocol: "http", Endpoint: "http://"})
	require.Error(t, err)
	_, err = createOTLPTraceClient(&config.OTelConfig{Protocol: "http", Endpoint: "http://user:secret@example.test"})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "secret")
}
