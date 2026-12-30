// Package services provides the core business logic for the application.
package services

import (
	"context"

	"github.com/sysadminsmedia/homebox/backend/internal/enrich"

	"github.com/sysadminsmedia/homebox/backend/internal/core/receipts"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/pkgs/mailer"
)

type AllServices struct {
	Receipts          *receipts.Service
	Enrich            *EnrichService
	Inbox             *InboxService
	AI                *ai.Runtime
	TagSuggestions    *TagSuggestions
	User              *UserService
	Group             *GroupService
	Entities          *EntityService
	BackgroundService *BackgroundService
	Exports           *ExportService
	Garage            *GarageService
	Currencies        *currencies.CurrencyRegistry
	WorkloadIdentity  *WorkloadIdentityService
	Passkeys          *PasskeyService
}

type OptionsFunc func(*options)

type options struct {
	barcode              config.BarcodeAPIConf
	ai                   *ai.Runtime
	decisions            config.DecisionsConf
	autoIncrementAssetID bool
	currencies           []currencies.Currency
	notifierConfig       *config.NotifierConf
	bus                  *eventbus.EventBus
	db                   *ent.Client
	storage              config.Storage
	pubSubConn           string
	dialect              string
	mailer               *mailer.Mailer
	workloadIdentity     config.WorkloadIdentityConf
	passkeys             config.PasskeysConf
	appOptions           config.Options
	oidcConfig           config.OIDCConf
	garage               config.GarageConf
	captureAuth          config.EmbeddingConf
	captureLimits        *embed.InferenceLimits
	catalog              *catalog.Catalog
}

func WithAutoIncrementAssetID(v bool) func(*options) {
	return func(o *options) {
		o.autoIncrementAssetID = v
	}
}

func WithCurrencies(v []currencies.Currency) func(*options) {
	return func(o *options) {
		o.currencies = v
	}
}

// WithDecisions configures opt-in item tag suggestions.
func WithDecisions(cfg config.DecisionsConf) OptionsFunc {
	return func(o *options) { o.decisions = cfg }
}

func WithCaptureProviderConfig(auth config.EmbeddingConf, limits *embed.InferenceLimits) OptionsFunc {
	return func(o *options) {
		o.captureAuth = auth
		o.captureLimits = limits
	}
}

func WithGarageConfig(cfg config.GarageConf) OptionsFunc {
	return func(o *options) { o.garage = cfg }
}

func WithScheduleCatalog(index *catalog.Catalog) OptionsFunc {
	return func(o *options) {
		if index != nil {
			o.catalog = index
		}
	}
}

func WithNotifierConfig(v *config.NotifierConf) func(*options) {
	return func(o *options) {
		if v != nil {
			o.notifierConfig = v
		}
	}
}

// WithExportPlumbing wires the dependencies the ExportService needs to dump
// raw SQL through the ent client and to publish job messages.
func WithExportPlumbing(bus *eventbus.EventBus, db *ent.Client, storage config.Storage, pubSubConn, dialect string) func(*options) {
	return func(o *options) {
		o.bus = bus
		o.db = db
		o.storage = storage
		o.pubSubConn = pubSubConn
		o.dialect = dialect
	}
}

// WithMailer hands the SMTP mailer to services that send mail (currently only
// password reset). A nil or unconfigured mailer disables those code paths
// rather than panicking.
func WithMailer(m *mailer.Mailer) func(*options) {
	return func(o *options) {
		o.mailer = m
	}
}

// WithWorkloadIdentity configures workload identity federation. Without it
// the feature stays disabled.
func WithWorkloadIdentity(cfg config.WorkloadIdentityConf) func(*options) {
	return func(o *options) {
		o.workloadIdentity = cfg
	}
}

// WithPasskeysConfig configures WebAuthn / passkey authentication.
func WithPasskeysConfig(cfg config.PasskeysConf, appOpts config.Options, oidcCfg config.OIDCConf) func(*options) {
	return func(o *options) {
		o.passkeys = cfg
		o.appOptions = appOpts
		o.oidcConfig = oidcCfg
	}
}

// defaultNotifierConf returns a NotifierConf with safe defaults matching the conf tags.
// This ensures SSRF protections are enabled when WithNotifierConfig is not provided.
func defaultNotifierConf() *config.NotifierConf {
	return &config.NotifierConf{
		BlockLocalhost:     true,
		BlockBogonNets:     true,                                       // default:true per conf tag
		BlockCloudMetadata: true,                                       // default:true per conf tag
		Dns64Nets:          []string{"64:ff9b::/96", "64:ff9b:1::/48"}, // default per conf tag
	}
}

func New(repos *repo.AllRepos, opts ...OptionsFunc) *AllServices {
	if repos == nil {
		panic("repos cannot be nil")
	}

	defaultCurrencies, err := currencies.CollectionCurrencies(
		currencies.CollectDefaults(),
	)
	if err != nil {
		panic("failed to collect default currencies")
	}

	options := &options{
		autoIncrementAssetID: true,
		catalog:              catalog.BuiltIn(),
		currencies:           defaultCurrencies,
		notifierConfig:       defaultNotifierConf(),
	}

	for _, opt := range opts {
		opt(options)
	}

	if options.captureLimits == nil {
		options.captureLimits = embed.NewInferenceLimits(2)
	}
	userSvc := &UserService{repos: repos, mailer: options.mailer}
	currencyRegistry := currencies.NewCurrencyService(options.currencies)
	tags := newTagSuggestions(repos, options.decisions, options.captureAuth, options.captureLimits)
	tags.runtime = options.ai
	garage := newGarageCapture(options.garage.Capture, options.captureAuth, options.captureLimits)
	garage.runtime = options.ai
	enrichment := NewEnrichService(repos, options.ai, options.barcode, func(ctx context.Context, rawURL, message string) error {
		return validate.SendNotifierMessageContext(ctx, rawURL, message, options.notifierConfig)
	}, enrich.WriterOptions{Currencies: currencyRegistry, GarageEmergencyStop: options.garage.EmergencyStop})
	garageService := &GarageService{repos: repos, emergencyStop: options.garage.EmergencyStop, currencies: currencyRegistry, catalog: options.catalog,
		autoIncrementAssetID: options.autoIncrementAssetID,
		capture:              garage}
	return &AllServices{Receipts: receipts.NewService(repos, options.ai, currencyRegistry), Inbox: NewInboxService(repos, enrichment, garageService), Enrich: enrichment, AI: options.ai, TagSuggestions: tags,
		User:   userSvc,
		Group:  &GroupService{repos},
		Garage: garageService,
		Entities: &EntityService{
			currencies:           currencyRegistry,
			repo:                 repos,
			autoIncrementAssetID: options.autoIncrementAssetID,
		},
		BackgroundService: &BackgroundService{
			repos:               repos,
			latest:              Latest{},
			notifierConfig:      options.notifierConfig,
			garageEmergencyStop: options.garage.EmergencyStop,
		},
		Exports: &ExportService{
			db:         options.db,
			repos:      repos,
			bus:        options.bus,
			storage:    options.storage,
			pubSubConn: options.pubSubConn,
			dialect:    options.dialect,
		},
		Currencies:       currencyRegistry,
		WorkloadIdentity: NewWorkloadIdentityService(repos, options.workloadIdentity),
		Passkeys:         NewPasskeyService(repos, userSvc, options.passkeys, options.appOptions, options.oidcConfig),
	}
}

// WithAI shares a group-aware resolver across member features and owner settings.
func WithAI(rt *ai.Runtime) OptionsFunc { return func(o *options) { o.ai = rt } }

// WithEnrichBarcode makes operator-provided source keys available to enrichment.
func WithEnrichBarcode(cfg config.BarcodeAPIConf) OptionsFunc {
	return func(o *options) { o.barcode = cfg }
}
