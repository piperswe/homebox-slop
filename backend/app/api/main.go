package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/stages"

	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/analytics"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/otel"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/graceful"
	"github.com/riandyrn/otelchi"
	otelchimetric "github.com/riandyrn/otelchi/metric"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/rs/zerolog/pkgerrors"
	"go.balki.me/anyhttp"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/postgres"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"

	_ "gocloud.dev/pubsub/awssnssqs"
	_ "gocloud.dev/pubsub/azuresb"
	_ "gocloud.dev/pubsub/gcppubsub"
	_ "gocloud.dev/pubsub/kafkapubsub"
	_ "gocloud.dev/pubsub/mempubsub"
	_ "gocloud.dev/pubsub/natspubsub"
	_ "gocloud.dev/pubsub/rabbitpubsub"
)

var (
	version   = "nightly"
	commit    = "HEAD"
	buildTime = "now"
)

func build() string {
	short := commit
	if len(commit) > 7 {
		short = commit[:7]
	}

	return fmt.Sprintf("%s, commit %s, built at %s", version, short, buildTime)
}

func webAddress(host, port string) string {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	return net.JoinHostPort(host, port)
}

func validatePostgresSSLMode(sslMode string) bool {
	validModes := map[string]bool{
		"":            true,
		"disable":     true,
		"allow":       true,
		"prefer":      true,
		"require":     true,
		"verify-ca":   true,
		"verify-full": true,
	}
	return validModes[strings.ToLower(strings.TrimSpace(sslMode))]
}

//	@title						Homebox API
//	@version					1.0
//	@description				Track, Manage, and Organize your Things.
//	@contact.name				Homebox Team
//	@contact.url				https://discord.homebox.software
//	@schemes					https http
//	@BasePath					/api
//	@securityDefinitions.apikey	Bearer
//	@in							header
//	@name						Authorization
//	@description				"Type 'Bearer TOKEN' to correctly set the API Key"
//	@securityDefinitions.apikey	GarageConnector
//	@in							header
//	@name						Authorization
//	@description				Provide 'Bearer' followed by a scoped Garage connector secret.
//	@externalDocs.url			https://homebox.software/en/api

func main() {
	zerolog.ErrorStackMarshaler = pkgerrors.MarshalStack

	// Subcommand dispatch happens before config.New so the conf package never
	// sees positional args (which it would treat as an error).
	if handled, code := runResetPasswordCLI(os.Args); handled {
		os.Exit(code)
	}

	cfg, err := config.New(build(), "Homebox inventory management system")
	if err != nil {
		panic(err)
	}

	if err := run(cfg); err != nil {
		log.Error().Err(err).Msg("Homebox stopped with an error")
		os.Exit(1)
	}
}

func run(cfg *config.Config) error {
	// Fail before creating services or listening on the network.
	if err := validateStartupCredentials(cfg); err != nil {
		return err
	}
	app := new(cfg)
	app.setupLogger()
	hasher.SetAPIKeyPepper([]byte(cfg.Auth.APIKeyPepper))

	// Backstop only: harden http.DefaultClient so any redirect made through it is
	// re-validated against the notifier SSRF policy. Notifier delivery itself goes
	// through validate.SendNotifierMessage, which supplies its own guarded client —
	// shoutrrr builds its own clients and never touches http.DefaultClient, so a
	// guard installed here alone never ran on the delivery path.
	validate.InstallNotifierRedirectGuard(&cfg.Notifier)

	// =========================================================================
	// Initialize OpenTelemetry
	otelProvider, err := otel.NewProvider(context.Background(), &cfg.Otel, version)
	if err != nil {
		log.Error().Err(err).Msg("failed to initialize OpenTelemetry")
		return fmt.Errorf("failed to initialize OpenTelemetry: %w", err)
	}
	app.otel = otelProvider

	// Wire zerolog to OTel logs if enabled
	app.setupOtelZerologBridge()

	// =========================================================================
	// Initialize Database & Repos
	c, sqlDialect, err := setupDatabase(cfg, otelProvider)
	if err != nil {
		return err
	}
	defer func(c *ent.Client) {
		err := c.Close()
		if err != nil {
			log.Error().Err(err).Msg("failed to close database connection")
		}
	}(c)

	collectFuncs, err := loadCurrencies(cfg)
	if err != nil {
		return err
	}

	currencyData, err := currencies.CollectionCurrencies(collectFuncs...)
	if err != nil {
		log.Error().
			Err(err).
			Msg("failed to collect currencies")
		return err
	}

	app.bus = eventbus.New()
	app.db = c

	captureLimits := inferenceLimits(cfg)
	aiCtx, stopAI := context.WithCancel(context.Background())
	defer stopAI()
	if os.Getenv("HBOX_AI_POLICY_PATH") != "" {
		log.Warn().Msg("HBOX_AI_POLICY_PATH is ignored. Configure AI in collection settings.")
	}
	managed := ai.Open(c.Sql(), cfg, captureLimits, search.IndexCapacity(c.Dialect(), cfg.AI.IndexBytes))
	searchEngine, err := search.NewEngine(cfg.Search, c, app.bus, managed)
	if err != nil {
		log.Error().Err(err).Str("driver", cfg.Search.Driver).Msg("failed to create search engine")
		return err
	}
	if closer, ok := searchEngine.(io.Closer); ok {
		defer func() {
			if err := closer.Close(); err != nil {
				log.Error().Err(err).Msg("failed to close search engine")
			}
		}()
	}
	app.repos = repo.New(c, app.bus, cfg.Storage, cfg.Database.PubSubConnString, cfg.Thumbnail, searchEngine)
	app.repos.Groups.EnableStatsCache()

	// Attachment-key escaping in fileblob only flattens paths on Windows
	// (where os.PathSeparator is "\"), so the legacy-path rename is a Windows-
	// only concern; skip the disk scan everywhere else.
	if runtime.GOOS == "windows" {
		if err := app.repos.Attachments.MigrateLegacyFlatPaths(); err != nil {
			log.Error().Err(err).Msg("failed to migrate legacy attachment file paths")
		}
	}

	maintenanceCatalog, err := catalog.Load(cfg.Garage.CatalogPath)
	if err != nil {
		return fmt.Errorf("load Garage maintenance catalog: %w", err)
	}
	go managed.RunCatalogs(aiCtx)
	go managed.Maintain(aiCtx)
	if embedding, ok := searchEngine.(*search.EmbeddingEngine); ok {
		// Start continuous grounded photo indexing only after startup storage
		// migrations (e.g. Windows legacy path rename) have completed.
		embedding.StartPhotoWorker()
	}
	app.services = services.New(
		app.repos,
		services.WithAutoIncrementAssetID(cfg.Options.AutoIncrementAssetID),
		services.WithCurrencies(currencyData),
		services.WithNotifierConfig(&cfg.Notifier),
		services.WithGarageConfig(cfg.Garage),
		services.WithDecisions(cfg.Decisions),
		services.WithAI(managed),
		services.WithEnrichBarcode(cfg.Barcode),
		services.WithCaptureProviderConfig(cfg.Search.Embedding, captureLimits),
		services.WithScheduleCatalog(maintenanceCatalog),
		services.WithExportPlumbing(app.bus, app.db, cfg.Storage, cfg.Database.PubSubConnString, sqlDialect),
		services.WithMailer(&app.mailer),
		services.WithWorkloadIdentity(cfg.Auth.WorkloadIdentity),
		services.WithPasskeysConfig(cfg.Auth.Passkeys, cfg.Options, cfg.OIDC),
	)

	// A previously seeded demo account may still have the published
	// development password. Rotate it before the server accepts requests.
	if cfg.Demo && cfg.Mode == config.ModeProduction {
		if err := app.ensureProductionDemoPassword(context.Background()); err != nil {
			return fmt.Errorf("prepare production demo credentials: %w", err)
		}
	}

	if cfg.Auth.WorkloadIdentity.Enabled() {
		log.Info().
			Int("issuer_count", len(cfg.Auth.WorkloadIdentity.AllowedIssuers)).
			Dur("token_ttl", cfg.Auth.WorkloadIdentity.TokenTTL).
			Msg("workload identity federation enabled")
	}

	moveLegacyBarcodes(app)
	ensureAssetIDs(app)

	// =========================================================================
	// Start Server

	logger := log.With().Caller().Logger()

	router := chi.NewMux()

	if otelProvider.IsEnabled() && cfg.Otel.EnableHTTPTracing {
		otelChiBaseCfg := otelchimetric.NewBaseConfig(cfg.Otel.ServiceName, otelchimetric.WithMeterProvider(otelProvider.MeterProvider()))
		router.Use(
			otelchi.Middleware(cfg.Otel.ServiceName, otelchi.WithChiRoutes(router)),
			otelchimetric.NewServerResponseBodySize(otelChiBaseCfg),
			otelchimetric.NewServerActiveRequests(otelChiBaseCfg),
		)
	}

	router.Use(
		middleware.RequestID,
		// middleware.RealIP is intentionally omitted: it unconditionally rewrites
		// r.RemoteAddr from X-Forwarded-For / X-Real-IP / True-Client-IP headers,
		// which is spoofable and bypasses our trustProxy gate. Client IP is
		// resolved instead by extractClientIP, which only trusts those headers
		// when the operator has enabled trustProxy.
		mid.Logger(logger),
		mid.SecurityHeaders(),
		// Restrict the max body size to the upload limit + 1MB (for overhead).
		// Collection-import uploads carry the full inventory zip and have
		// their own much larger cap; everything else falls through to the
		// default. The key includes the app base path, because requests
		// arrive here with the full URL path.
		mid.MaxBodySizeByPath(cfg.Web.MaxUploadSize+1, map[string]int64{
			strings.TrimSuffix(cfg.Web.AppBase, "/") + "/api/v1/group/import": cfg.Web.MaxImportSize + 1,
			strings.TrimSuffix(cfg.Web.AppBase, "/") + "/api/v1/receipts":     26,
		}),
		middleware.Recoverer,
		middleware.StripSlashes,
	)

	chain := errchain.New(mid.Errors(logger))

	app.mountRoutes(router, chain, app.repos)

	runner := graceful.NewRunner(graceful.WithTimeout(shutdownBudget))

	enrich.RegisterTools()
	stages.RegisterAll()
	repo.SetEnrichCollectionCeiling(cfg.Enrich.MaxCollectionGB << 30)
	repo.SetEnrichInstanceCeiling(cfg.Enrich.MaxInstanceGB << 30)
	worker := enrich.NewRunner(enrich.Deps{GarageEmergencyStop: cfg.Garage.EmergencyStop, Currencies: app.services.Currencies, Repos: app.repos, Runtime: managed, Barcode: cfg.Barcode})
	runner.AddFunc("receipts", app.services.Receipts.Run)
	runner.AddFunc("enrichment-notifications", app.services.Enrich.RunNotifications)
	runner.AddFunc("enrichment", func(ctx context.Context) error { worker.Run(ctx); return nil })

	// Add OpenTelemetry shutdown
	if otelProvider.IsEnabled() {
		runner.AddFunc("otel-shutdown", func(ctx context.Context) error {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownComponentBudget)
			defer cancel()
			return otelProvider.Shutdown(shutdownCtx)
		})
	}

	// Flush and close the export service's cached publisher topics on exit
	// so buffered messages are not silently dropped.
	runner.AddFunc("export-topics-shutdown", func(ctx context.Context) error {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownComponentBudget)
		defer cancel()
		return app.services.Exports.Shutdown(shutdownCtx)
	})

	runner.AddFunc("server", func(ctx context.Context) error {
		httpserver := http.Server{
			Addr:         webAddress(cfg.Web.Host, cfg.Web.Port),
			Handler:      router,
			ReadTimeout:  cfg.Web.ReadTimeout,
			WriteTimeout: cfg.Web.WriteTimeout,
			IdleTimeout:  cfg.Web.IdleTimeout,
		}

		listener, err := activationListener(cfg.Web.Host)
		if err != nil {
			return err
		}
		if listener != nil {
			defer func() {
				if err := listener.Close(); err != nil {
					log.Error().Err(err).Msg("failed to close listener")
				}
			}()
			log.Info().Msgf("Server is running on %s", cfg.Web.Host)
			return serveUntilCanceled(ctx, &httpserver, func() error { return httpserver.Serve(listener) }, shutdownComponentBudget)
		}
		log.Info().Msgf("Server is running on %s", webAddress(cfg.Web.Host, cfg.Web.Port))
		return serveUntilCanceled(ctx, &httpserver, httpserver.ListenAndServe, shutdownComponentBudget)
	})

	// Start Reoccurring Tasks
	registerRecurringTasks(app, cfg, runner)

	// Send analytics if enabled at around midnight UTC
	if cfg.Options.AllowAnalytics {
		analyticsTime := time.Second
		runner.AddPlugin(NewTask("send-analytics", analyticsTime, func(ctx context.Context) {
			for {
				now := time.Now().UTC()
				nextMidnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
				dur := time.Until(nextMidnight)
				analyticsTime = dur
				select {
				case <-ctx.Done():
					return
				case <-time.After(dur):
					log.Debug().Msg("running send analytics")
					err := analytics.Send(version, build())
					if err != nil {
						log.Error().Err(err).Msg("failed to send analytics")
					}
				}
			}
		}))
	}

	return runner.Start(context.Background())
}

// isActivationAddress reports whether host selects one of anyhttp's socket
// activation modes. It mirrors anyhttp's own parsing — an address whose URL
// path is "unix" or "sysd" — so the gate can never disagree with what
// GetListener would have decided. Everything else, including the empty
// default, is a plain TCP address we bind ourselves.
func isActivationAddress(host string) bool {
	u, err := url.Parse(host)
	if err != nil {
		// anyhttp treats an unparseable address as TCP; so do we.
		return false
	}
	return u.Path == "unix" || u.Path == "sysd"
}

// activationListener returns a listener to Serve when Web.Host selects systemd
// socket activation or a unix socket, and nil when the caller should bind
// Web.Host:Web.Port itself.
//
// The gate runs *before* anyhttp is called, and that ordering is the whole
// point. anyhttp.GetListener binds a TCP socket for any non-activation address
// before it returns, and when Web.Host is empty (the default) that socket is
// port 80, because anyhttp maps "" to ":http". Homebox never serves it, so the
// process would sit on :80 for its entire lifetime without accepting anything:
// under host networking that denies :80 to every other service, and clients
// that do connect reach a socket nobody answers, so they hang rather than being
// refused. Opening it and closing it again would still lose a startup race
// against another service, so the only safe thing is never to ask for it.
// See issue #1656.
func activationListener(host string) (net.Listener, error) {
	if !isActivationAddress(host) {
		return nil, nil
	}

	listener, addrType, addrCfg, err := anyhttp.GetListener(host)
	if err != nil {
		return nil, fmt.Errorf("open activation listener: %w", err)
	}

	switch addrType {
	case anyhttp.SystemdFD:
		sysdCfg := addrCfg.(*anyhttp.SysdConfig)
		if sysdCfg.IdleTimeout != nil {
			closeUnusedListener(listener)
			log.Error().Msg("idle timeout not yet supported. Please remove and try again")
			return nil, errors.New("idle timeout not yet supported. Please remove and try again")
		}
		return listener, nil
	case anyhttp.UnixSocket:
		return listener, nil
	default:
		// Unreachable given the gate above, but if anyhttp ever hands back a
		// TCP listener for a unix/sysd address, don't hold the socket.
		closeUnusedListener(listener)
		return nil, nil
	}
}

func closeUnusedListener(listener net.Listener) {
	if err := listener.Close(); err != nil {
		log.Error().Err(err).Msg("failed to close unused listener")
	}
}

// moveLegacyBarcodes moves product barcodes out of the custom field that held
// them before items had a barcode of their own. Each collection is moved once.
func moveLegacyBarcodes(app *app) {
	moved, err := app.repos.Entities.MoveLegacyBarcodesAtStartup(context.Background())
	if err != nil {
		log.Warn().Err(err).Msg("failed to move legacy product barcodes")
	}
	for gid, n := range moved {
		log.Info().Int("count", n).Str("group", gid.String()).Msg("moved legacy product barcodes")
	}
}

// ensureAssetIDs assigns asset IDs to any entities that don't have one,
// covering locations that were migrated from the old schema. Collections that
// still hold only their starter rows are skipped.
func ensureAssetIDs(app *app) {
	assigned, err := app.services.Entities.EnsureAssetIDsAtStartup(context.Background())
	if err != nil {
		log.Warn().Err(err).Msg("failed to ensure asset IDs")
	}
	for gid, n := range assigned {
		log.Info().Int("count", n).Str("group", gid.String()).Msg("assigned asset IDs to entities")
	}
}

func inferenceLimits(cfg *config.Config) *embed.InferenceLimits {
	capacity := 2
	if strings.EqualFold(strings.TrimSpace(cfg.Search.Driver), search.DriverEmbedding) {
		capacity = cfg.Search.Embedding.IndexConcurrency
		if capacity <= 0 {
			capacity = 4
		}
	}
	return embed.NewInferenceLimits(capacity)
}
