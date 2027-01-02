package main

import (
	"embed"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog/log"
	httpSwagger "github.com/swaggo/http-swagger/v2" // http-swagger middleware
	"github.com/sysadminsmedia/homebox/backend/app/api/handlers/debughandlers"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers"
	docs "github.com/sysadminsmedia/homebox/backend/app/api/static/docs"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authroles"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const prefix = "/api"

var (
	ErrDir = errors.New("path is dir")

	//go:embed all:static/public/*
	public embed.FS
)

func (a *app) debugRouter() *http.ServeMux {
	dbg := http.NewServeMux()
	debughandlers.New(dbg)

	return dbg
}

// swaggerDocHandler serves the OpenAPI document, rewriting its `host` so the
// Swagger UI's "Base URL" reflects the instance actually being used rather than
// a value baked in at build time.
//
// That host is the target of every "Try it out" request the Swagger UI issues,
// Authorization header included, and this route is unauthenticated. Honoring a
// raw X-Forwarded-Host therefore let any unauthenticated client mint a spec
// pointing wherever they liked; behind a cache that does not key on that header,
// the poisoned document would then be served to operators. Defer to
// SecureBaseURL, which accepts only the operator's configured hostname. The
// fallback is r.Host, which caches already key on; X-Forwarded-Host never
// selects a destination for the document.
func (a *app) swaggerDocHandler(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if trusted := v1.SecureBaseURL(r, &a.conf.Options); trusted != "" {
		if u, err := url.Parse(trusted); err == nil && u.Host != "" {
			host = u.Host
		}
	}

	spec := *docs.SwaggerInfo
	spec.Host = host
	spec.BasePath = strings.TrimSuffix(a.conf.Web.AppBase, "/") + prefix
	doc := spec.ReadDoc()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(doc))
}

// registerRoutes registers all the routes for the API
func (a *app) mountRoutes(r *chi.Mux, chain *errchain.ErrChain, repos *repo.AllRepos) {
	registerMimes()

	base := a.conf.Web.AppBase

	r.Get(base+"swagger/doc.json", a.swaggerDocHandler)
	r.Get(base+"swagger", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, base+"swagger/index.html", http.StatusFound)
	})

	r.Get(base+"swagger/*", httpSwagger.Handler(
		httpSwagger.URL(base+"swagger/doc.json"),
	))

	// =========================================================================
	// API Version 1

	v1Ctrl := v1.NewControllerV1(
		a.services,
		a.repos,
		a.bus,
		a.conf,
		v1.WithMaxUploadSize(a.conf.Web.MaxUploadSize),
		v1.WithMaxImportSize(a.conf.Web.MaxImportSize),
		v1.WithMaxParseMemory(a.conf.Web.MaxParseMemory),
		v1.WithRegistration(a.conf.Options.AllowRegistration),
		v1.WithDemoStatus(a.conf.Demo), // Disable Password Change in Demo Mode
		v1.WithURL(webAddress(a.conf.Web.Host, a.conf.Web.Port)),
	)
	a.v1Ctrl = v1Ctrl

	r.Route(strings.TrimRight(base, "/")+prefix+"/v1", func(r chi.Router) {
		r.Get("/status", chain.ToHandlerFunc(v1Ctrl.HandleBase(func() bool { return true }, v1.Build{
			Version:   version,
			Commit:    commit,
			BuildTime: buildTime,
		})))

		r.Get("/currencies", chain.ToHandlerFunc(v1Ctrl.HandleCurrency()))

		r.Get("/public/contact", chain.ToHandlerFunc(v1Ctrl.HandlePublicContact(), a.mwPublicContactRateLimit))

		providers := []v1.AuthProvider{
			providers.NewLocalProvider(a.services.User),
		}

		r.Post("/users/register", chain.ToHandlerFunc(v1Ctrl.HandleUserRegistration(), a.mwRegisterRateLimit))
		r.Post("/users/login", chain.ToHandlerFunc(v1Ctrl.HandleAuthLogin(providers...), a.mwCSRFOriginCheck(false), a.mwAuthRateLimit))
		r.Post("/users/login/passkey/begin", chain.ToHandlerFunc(v1Ctrl.HandlePasskeyLoginBegin(), a.mwCSRFOriginCheck(false), a.mwPasskeyLoginBeginLimit))
		r.Post("/users/login/passkey/finish", chain.ToHandlerFunc(v1Ctrl.HandlePasskeyLoginFinish(), a.mwCSRFOriginCheck(true), a.mwAuthRateLimit))
		r.Post("/users/forgot-password", chain.ToHandlerFunc(v1Ctrl.HandleForgotPassword(), a.mwAuthAttemptRateLimit))
		r.Post("/users/reset-password", chain.ToHandlerFunc(v1Ctrl.HandleResetPassword(), a.mwAuthAttemptRateLimit))
		r.Post("/users/token-exchange", chain.ToHandlerFunc(v1Ctrl.HandleTokenExchange(), a.mwAuthRateLimit))

		if a.conf.OIDC.Enabled {
			r.Get("/users/login/oidc", chain.ToHandlerFunc(v1Ctrl.HandleOIDCLogin(), a.mwAuthAttemptRateLimit))
			r.Get("/users/login/oidc/callback", chain.ToHandlerFunc(v1Ctrl.HandleOIDCCallback(), a.mwAuthAttemptRateLimit))
		}

		userMW := []errchain.Middleware{
			a.mwAuthToken,
			a.mwTenant,
			a.mwRoles(RoleModeOr, authroles.RoleUser.String()),
		}

		// ownerMW additionally requires role=owner on the tenant collection.
		// Use it for anything that administers the collection itself rather
		// than its contents — an invited member must not be able to rename,
		// re-share, or delete a collection they were merely given access to.
		ownerMW := []errchain.Middleware{
			a.mwAuthToken,
			a.mwTenant,
			a.mwRoles(RoleModeOr, authroles.RoleUser.String()),
			a.mwGroupOwner,
		}

		// accountMW / accountOwnerMW additionally refuse tokens issued by
		// workload identity federation. Use them for anything that reads or
		// changes the account, creates or manages credentials or sessions,
		// manages notifier credentials, or manages collection membership: a
		// workload acting as a user gets its inventory, not its account. Clipped
		// so later appends never share a backing array.
		accountMW := slices.Clip(append(slices.Clone(userMW), a.mwDenyWorkloadIdentity))
		accountOwnerMW := slices.Clip(append(slices.Clone(ownerMW), a.mwDenyWorkloadIdentity))
		// sessionOnlyMW additionally rejects static API keys so only a genuine
		// interactive session can administer the account or sensitive credentials.
		sessionOnlyMW := slices.Clip(append(slices.Clone(accountMW), a.mwRequireInteractiveSession))

		r.Get("/ws/events", chain.ToHandlerFunc(v1Ctrl.HandleCacheWS(), append([]errchain.Middleware{a.mwCSRFOriginCheck(false), a.mwAllowQuerySessionToken}, userMW...)...))

		// User management endpoints
		r.Get("/users/self", chain.ToHandlerFunc(v1Ctrl.HandleUserSelf(), accountMW...))
		r.Put("/users/self", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfUpdate(), sessionOnlyMW...))
		r.Delete("/users/self", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfDelete(), sessionOnlyMW...))
		r.Get("/users/self/settings", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfSettingsGet(), accountMW...))
		r.Put("/users/self/settings", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfSettingsUpdate(), accountMW...))
		r.Post("/users/logout", chain.ToHandlerFunc(v1Ctrl.HandleAuthLogout(), accountMW...))
		r.Post("/users/logout/all", chain.ToHandlerFunc(v1Ctrl.HandleAuthLogoutAll(), sessionOnlyMW...))
		r.Get("/users/refresh", chain.ToHandlerFunc(v1Ctrl.HandleAuthRefresh(), accountMW...))
		r.Put("/users/self/change-password", chain.ToHandlerFunc(v1Ctrl.HandleUserSelfChangePassword(), append(slices.Clone(sessionOnlyMW), a.mwAuthRateLimit)...))
		// Linking and unlinking an SSO identity both check the current password, so
		// they share the auth rate limit to slow guessing with a stolen session.
		r.Post("/users/self/oidc/link", chain.ToHandlerFunc(v1Ctrl.HandleOIDCLinkStart(), append(accountMW, a.mwAuthRateLimit)...))
		r.Post("/users/self/oidc/unlink", chain.ToHandlerFunc(v1Ctrl.HandleOIDCUnlink(), append(accountMW, a.mwAuthRateLimit)...))

		// User API keys (static tokens that authenticate as the owning user)
		r.Get("/users/self/api-keys", chain.ToHandlerFunc(v1Ctrl.HandleUserAPIKeysList(), accountMW...))
		r.Post("/users/self/api-keys", chain.ToHandlerFunc(v1Ctrl.HandleUserAPIKeyCreate(), sessionOnlyMW...))
		r.Delete("/users/self/api-keys/{id}", chain.ToHandlerFunc(v1Ctrl.HandleUserAPIKeyDelete(), accountMW...))

		// User passkeys (interactive session only — API keys and workload tokens rejected)
		r.Get("/users/self/passkeys", chain.ToHandlerFunc(v1Ctrl.HandlePasskeysList(), sessionOnlyMW...))
		r.Post("/users/self/passkeys/register/begin", chain.ToHandlerFunc(v1Ctrl.HandlePasskeyRegisterBegin(), append(slices.Clone(sessionOnlyMW), a.mwCSRFOriginCheck(false), a.mwPasskeyRegBeginLimit)...))
		r.Post("/users/self/passkeys/register/finish", chain.ToHandlerFunc(v1Ctrl.HandlePasskeyRegisterFinish(), append(slices.Clone(sessionOnlyMW), a.mwCSRFOriginCheck(true), a.mwAuthRateLimit)...))
		r.Delete("/users/self/passkeys/{id}", chain.ToHandlerFunc(v1Ctrl.HandlePasskeyDelete(), append(slices.Clone(sessionOnlyMW), a.mwCSRFOriginCheck(false))...))

		// Workload identity federation: trust rules that let an external
		// workload exchange its OIDC token for a short-lived token.
		r.Get("/users/self/federated-credentials/config", chain.ToHandlerFunc(v1Ctrl.HandleWorkloadIdentityConfig(), accountMW...))
		r.Get("/users/self/federated-credentials", chain.ToHandlerFunc(v1Ctrl.HandleFederatedCredentialsList(), accountMW...))
		r.Post("/users/self/federated-credentials", chain.ToHandlerFunc(v1Ctrl.HandleFederatedCredentialCreate(), sessionOnlyMW...))
		r.Delete("/users/self/federated-credentials/{id}", chain.ToHandlerFunc(v1Ctrl.HandleFederatedCredentialDelete(), accountMW...))

		// Group management endpoints
		aiOwnerMW := slices.Clip(append(slices.Clone(accountOwnerMW), a.mwRequireInteractiveSession))
		aiEditMW := slices.Clip(append(slices.Clone(aiOwnerMW), a.mwCSRFOriginCheck(true)))
		r.Get("/groups/ai", chain.ToHandlerFunc(v1Ctrl.HandleAIState(), aiOwnerMW...))
		r.Get("/groups/ai/providers", chain.ToHandlerFunc(v1Ctrl.HandleAIProviders(), aiOwnerMW...))
		r.Put("/groups/ai/draft", chain.ToHandlerFunc(v1Ctrl.HandleAIDraft(), aiEditMW...))
		r.Post("/groups/ai/connections/{id}/credentials", chain.ToHandlerFunc(v1Ctrl.HandleAICredential(), aiEditMW...))
		r.Post("/groups/ai/connections/{id}/disable", chain.ToHandlerFunc(v1Ctrl.HandleAIDisable(), aiEditMW...))
		r.Get("/groups/ai/connections/{id}/models", chain.ToHandlerFunc(v1Ctrl.HandleAIModels(), aiOwnerMW...))
		r.Post("/groups/ai/connections/{id}/models", chain.ToHandlerFunc(v1Ctrl.HandleAIRefresh(), aiEditMW...))
		r.Put("/groups/ai/profiles/{id}/overrides", chain.ToHandlerFunc(v1Ctrl.HandleAIOverride(), aiEditMW...))
		r.Post("/groups/ai/profiles/{id}/probe", chain.ToHandlerFunc(v1Ctrl.HandleAIProbe(), aiEditMW...))
		r.Post("/groups/ai/compare", chain.ToHandlerFunc(v1Ctrl.HandleAICompare(), aiEditMW...))
		r.Post("/groups/ai/plan", chain.ToHandlerFunc(v1Ctrl.HandleAIPlan(), aiEditMW...))
		r.Post("/groups/ai/apply", chain.ToHandlerFunc(v1Ctrl.HandleAIApply(), aiEditMW...))
		r.Post("/groups/ai/rollback", chain.ToHandlerFunc(v1Ctrl.HandleAIRollback(), aiEditMW...))
		r.Get("/groups/ai/usage", chain.ToHandlerFunc(v1Ctrl.HandleAIUsage(), aiOwnerMW...))
		r.Post("/groups/ai/index/jobs", chain.ToHandlerFunc(v1Ctrl.HandleAIJob(), aiEditMW...))
		r.Get("/groups/ai/index/jobs", chain.ToHandlerFunc(v1Ctrl.HandleAIProgress(), aiOwnerMW...))

		// The collection shares dismissals and snoozes. Visibility depends on the caller.
		r.Get("/inbox", chain.ToHandlerFunc(v1Ctrl.HandleInboxList(), userMW...))
		r.Get("/inbox/count", chain.ToHandlerFunc(v1Ctrl.HandleInboxCount(), userMW...))
		r.Post("/inbox/dismiss", chain.ToHandlerFunc(v1Ctrl.HandleInboxDismiss(), append(slices.Clone(userMW), a.mwCSRFOriginCheck(true))...))
		r.Post("/inbox/act", chain.ToHandlerFunc(v1Ctrl.HandleInboxAct(), append(slices.Clone(userMW), a.mwCSRFOriginCheck(true))...))
		r.Post("/inbox/snooze", chain.ToHandlerFunc(v1Ctrl.HandleInboxSnooze(), append(slices.Clone(userMW), a.mwCSRFOriginCheck(true))...))

		receiptWriteMW := append(slices.Clone(userMW), a.mwCSRFOriginCheck(false))
		r.Post("/receipts", chain.ToHandlerFunc(v1Ctrl.HandleReceiptUpload(), receiptWriteMW...))
		r.Get("/receipts", chain.ToHandlerFunc(v1Ctrl.HandleReceiptList(), userMW...))
		r.Get("/receipts/status", chain.ToHandlerFunc(v1Ctrl.HandleReceiptStatus(), userMW...))
		r.Get("/receipts/contains", chain.ToHandlerFunc(v1Ctrl.HandleReceiptContains(), userMW...))
		r.Get("/receipts/{id}", chain.ToHandlerFunc(v1Ctrl.HandleReceiptGet(), userMW...))
		r.Get("/receipts/{id}/original", chain.ToHandlerFunc(v1Ctrl.HandleReceiptOriginal(), userMW...))
		r.Post("/receipts/{id}/reparse", chain.ToHandlerFunc(v1Ctrl.HandleReceiptReparse(), receiptWriteMW...))
		r.Delete("/receipts/{id}", chain.ToHandlerFunc(v1Ctrl.HandleReceiptDelete(), append(slices.Clone(ownerMW), a.mwCSRFOriginCheck(false))...))

		// Enrichment settings follow the AI settings rules: an owner's
		// interactive session only, and same-origin JSON for the write.
		r.Get("/enrichment/settings", chain.ToHandlerFunc(v1Ctrl.HandleEnrichSettingsGet(), aiOwnerMW...))
		r.Put("/enrichment/settings", chain.ToHandlerFunc(v1Ctrl.HandleEnrichSettingsPut(), aiEditMW...))
		enrichEditMW := append(slices.Clone(userMW), a.mwCSRFOriginCheck(true))
		enrichActionMW := append(slices.Clone(userMW), a.mwCSRFOriginCheck(false))
		enrichDeleteMW := append(slices.Clone(aiOwnerMW), a.mwCSRFOriginCheck(false))
		r.Get("/enrichment/sources", chain.ToHandlerFunc(v1Ctrl.HandleEnrichSources(), aiOwnerMW...))
		r.Put("/enrichment/secrets/{name}", chain.ToHandlerFunc(v1Ctrl.HandleEnrichSecretPut(), aiEditMW...))
		r.Put("/enrichment/sources/{name}/secrets", chain.ToHandlerFunc(v1Ctrl.HandleEnrichSecretsPut(), aiEditMW...))
		r.Delete("/enrichment/cache", chain.ToHandlerFunc(v1Ctrl.HandleEnrichCacheDelete(), enrichDeleteMW...))
		r.Delete("/enrichment/secrets/{name}", chain.ToHandlerFunc(v1Ctrl.HandleEnrichSecretDelete(), enrichDeleteMW...))
		r.Delete("/enrichment/sources/{name}/secrets", chain.ToHandlerFunc(v1Ctrl.HandleEnrichSecretsDelete(), enrichDeleteMW...))
		r.Get("/enrichment/revalue", chain.ToHandlerFunc(v1Ctrl.HandleRevaluePreview(), userMW...))
		r.Post("/enrichment/revalue", chain.ToHandlerFunc(v1Ctrl.HandleStartRevaluation(), enrichEditMW...))
		r.Post("/enrichment/estimate", chain.ToHandlerFunc(v1Ctrl.HandleEnrichEstimate(), enrichEditMW...))
		r.Post("/enrichment/batches", chain.ToHandlerFunc(v1Ctrl.HandleEnrichStart(), enrichEditMW...))
		r.Get("/enrichment/batches", chain.ToHandlerFunc(v1Ctrl.HandleEnrichBatches(), userMW...))
		r.Get("/enrichment/batches/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEnrichBatch(), userMW...))
		r.Get("/enrichment/batches/{id}/runs", chain.ToHandlerFunc(v1Ctrl.HandleEnrichRuns(), userMW...))
		r.Get("/enrichment/runs/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEnrichRun(), userMW...))
		r.Get("/enrichment/runs/{id}/attempts", chain.ToHandlerFunc(v1Ctrl.HandleEnrichAttempts(), userMW...))
		r.Get("/enrichment/attempts/{id}/transcript", chain.ToHandlerFunc(v1Ctrl.HandleEnrichTranscript(), userMW...))
		r.Get("/entities/{id}/enrichment/runs", chain.ToHandlerFunc(v1Ctrl.HandleEnrichItemRuns(), userMW...))
		r.Get("/entities/{id}/enrichment", chain.ToHandlerFunc(v1Ctrl.HandleEnrichItemStatus(), userMW...))
		r.Post("/enrichment/runs/{id}/undo", chain.ToHandlerFunc(v1Ctrl.HandleEnrichUndo(), enrichActionMW...))
		r.Post("/enrichment/batches/{id}/pause", chain.ToHandlerFunc(v1Ctrl.HandleEnrichPause(), enrichActionMW...))
		r.Post("/enrichment/batches/{id}/resume", chain.ToHandlerFunc(v1Ctrl.HandleEnrichResume(), enrichActionMW...))
		r.Post("/enrichment/batches/{id}/cancel", chain.ToHandlerFunc(v1Ctrl.HandleEnrichCancel(), enrichActionMW...))
		r.Get("/enrichment/questions", chain.ToHandlerFunc(v1Ctrl.HandleEnrichQuestions(), userMW...))
		r.Post("/enrichment/questions/{id}/answer", chain.ToHandlerFunc(v1Ctrl.HandleEnrichAnswer(), enrichEditMW...))
		r.Post("/enrichment/batches/{id}/answer-all", chain.ToHandlerFunc(v1Ctrl.HandleEnrichAnswerAll(), enrichEditMW...))

		r.Get("/groups/all", chain.ToHandlerFunc(v1Ctrl.HandleGroupsGetAll(), userMW...))
		r.Post("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupCreate(), accountMW...))
		r.Get("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupGet(), userMW...))
		r.Put("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupUpdate(), accountOwnerMW...))
		r.Delete("/groups", chain.ToHandlerFunc(v1Ctrl.HandleGroupDelete(), accountOwnerMW...))

		r.Put("/groups/members/{id}/cables", chain.ToHandlerFunc(v1Ctrl.HandleCableMemberAccess(), append(slices.Clone(accountOwnerMW), a.mwRequireInteractiveSession)...))
		r.Get("/groups/members", chain.ToHandlerFunc(v1Ctrl.HandleGroupMembersGetAll(), accountMW...))
		// The service allows an ordinary member to leave only their own membership.
		r.Delete("/groups/members/{user_id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupMemberRemove(), accountMW...))

		r.Get("/groups/invitations", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsGetAll(), accountMW...))
		r.Post("/groups/invitations", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsCreate(), accountOwnerMW...))
		r.Delete("/groups/invitations/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsDelete(), accountOwnerMW...))
		r.Post("/groups/invitations/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGroupInvitationsAccept(), accountMW...))

		// Collection export/import (group-scoped)
		r.Post("/group/exports", chain.ToHandlerFunc(v1Ctrl.HandleExportsCreate(), userMW...))
		r.Get("/group/exports", chain.ToHandlerFunc(v1Ctrl.HandleExportsList(), userMW...))
		r.Get("/group/exports/{id}", chain.ToHandlerFunc(v1Ctrl.HandleExportGet(), userMW...))
		// Existing schema-v1 artifacts may predate notifier-secret omission.
		r.Get("/group/exports/{id}/download", chain.ToHandlerFunc(v1Ctrl.HandleExportDownload(), accountMW...))
		r.Delete("/group/exports/{id}", chain.ToHandlerFunc(v1Ctrl.HandleExportDelete(), userMW...))
		// Imports accept notifier rows from legacy archives, so they share the
		// notifier/account boundary even though current exports omit those rows.
		r.Post("/group/import", chain.ToHandlerFunc(v1Ctrl.HandleCollectionImport(), accountMW...))

		r.Get("/groups/statistics", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatistics(), userMW...))
		r.Get("/groups/statistics/search-index", chain.ToHandlerFunc(v1Ctrl.HandleSearchIndexProgress(), userMW...))
		r.Get("/groups/statistics/purchase-price", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatisticsPriceOverTime(), userMW...))
		r.Get("/groups/statistics/locations", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatisticsLocations(), userMW...))
		r.Get("/groups/statistics/tags", chain.ToHandlerFunc(v1Ctrl.HandleGroupStatisticsTags(), userMW...))

		r.Get("/coverage", chain.ToHandlerFunc(v1Ctrl.HandleCoverageReport(), userMW...))

		r.Get("/garage", chain.ToHandlerFunc(v1Ctrl.HandleVehicles(), userMW...))
		r.Get("/garage/definitions", chain.ToHandlerFunc(v1Ctrl.HandleVehicleDefinitions(), userMW...))
		r.Get("/garage/warranties", chain.ToHandlerFunc(v1Ctrl.HandleGarageWarrantyOverview(), userMW...))
		r.Get("/entities/{id}/garage-ownership", chain.ToHandlerFunc(v1Ctrl.HandleGarageOwnership(), userMW...))
		r.Get("/entities/{id}/garage-ownership/documents", chain.ToHandlerFunc(v1Ctrl.HandleGarageDocuments(), userMW...))
		r.Post("/entities/{id}/garage-ownership/documents", chain.ToHandlerFunc(v1Ctrl.HandleCreateGarageDocument(), userMW...))
		r.Put("/entities/{id}/garage-ownership/documents/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateGarageDocument(), userMW...))
		r.Delete("/entities/{id}/garage-ownership/documents/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleRemoveGarageDocument(), userMW...))
		r.Post("/entities/{id}/garage-ownership/documents/{recordId}/links", chain.ToHandlerFunc(v1Ctrl.HandleLinkGarageDocument(), userMW...))
		r.Delete("/entities/{id}/garage-ownership/documents/{recordId}/links", chain.ToHandlerFunc(v1Ctrl.HandleUnlinkGarageDocument(), userMW...))
		r.Post("/entities/{id}/garage-ownership/renewals", chain.ToHandlerFunc(v1Ctrl.HandleCreateGarageRenewal(), userMW...))
		r.Put("/entities/{id}/garage-ownership/renewals/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateGarageRenewal(), userMW...))
		r.Post("/entities/{id}/garage-ownership/plates", chain.ToHandlerFunc(v1Ctrl.HandleCreateGaragePlate(), userMW...))
		r.Put("/entities/{id}/garage-ownership/plates/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateGaragePlate(), userMW...))
		r.Post("/entities/{id}/garage-ownership/warranties", chain.ToHandlerFunc(v1Ctrl.HandleCreateGarageWarranty(), userMW...))
		r.Post("/entities/{id}/garage-ownership/warranties/adopt-wheel", chain.ToHandlerFunc(v1Ctrl.HandleAdoptGarageWheelWarranty(), userMW...))
		r.Post("/entities/{id}/garage-ownership/warranties/legacy", chain.ToHandlerFunc(v1Ctrl.HandleEnrollGarageLegacy(), userMW...))
		r.Put("/entities/{id}/garage-ownership/warranties/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateGarageWarranty(), userMW...))
		r.Post("/entities/{id}/garage-ownership/provenance", chain.ToHandlerFunc(v1Ctrl.HandleCreateGarageProvenance(), userMW...))
		r.Put("/entities/{id}/garage-ownership/provenance/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateGarageProvenance(), userMW...))
		r.Get("/garage/capture", chain.ToHandlerFunc(v1Ctrl.HandleCaptureOptions(), userMW...))
		r.Get("/entities/{id}/capture", chain.ToHandlerFunc(v1Ctrl.HandleCaptureDrafts(), userMW...))
		r.Get("/entities/{id}/capture/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleCaptureDraft(), userMW...))
		r.Post("/entities/{id}/capture/preview", chain.ToHandlerFunc(v1Ctrl.HandlePreviewCapture(), userMW...))
		r.Post("/entities/{id}/capture", chain.ToHandlerFunc(v1Ctrl.HandleRunCapture(), userMW...))
		r.Post("/entities/{id}/capture/csv", chain.ToHandlerFunc(v1Ctrl.HandleCaptureCSV(), userMW...))
		r.Post("/entities/{id}/capture/{recordId}/confirm", chain.ToHandlerFunc(v1Ctrl.HandleConfirmCapture(), userMW...))
		r.Post("/entities/{id}/capture/{recordId}/matches", chain.ToHandlerFunc(v1Ctrl.HandleCaptureMatches(), userMW...))
		r.Delete("/entities/{id}/capture/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleDismissCapture(), userMW...))
		r.Get("/entities/{id}/detail-edit", chain.ToHandlerFunc(v1Ctrl.HandleDetailDraft(), userMW...))
		r.Put("/entities/{id}/detail-edit", chain.ToHandlerFunc(v1Ctrl.HandleDetailEdit(), userMW...))
		r.Get("/entities/{id}/detail-context", chain.ToHandlerFunc(v1Ctrl.HandleItemDetail(), userMW...))
		r.Get("/entities/{id}/detail-context/activity", chain.ToHandlerFunc(v1Ctrl.HandleDetailActivity(), userMW...))
		r.Get("/entities/{id}/detail-context/references", chain.ToHandlerFunc(v1Ctrl.HandleDetailReferences(), userMW...))
		r.Get("/entities/{id}/vehicle", chain.ToHandlerFunc(v1Ctrl.HandleVehicleGet(), userMW...))
		r.Put("/entities/{id}/vehicle", chain.ToHandlerFunc(v1Ctrl.HandleVehiclePut(), userMW...))
		r.Post("/entities/{id}/vehicle/preview", chain.ToHandlerFunc(v1Ctrl.HandleVehiclePreview(), userMW...))
		r.Get("/entities/{id}/meters", chain.ToHandlerFunc(v1Ctrl.HandleMeters(), userMW...))
		r.Post("/entities/{id}/meters", chain.ToHandlerFunc(v1Ctrl.HandleMeterCreate(), userMW...))
		r.Get("/entities/{id}/meters/{meterId}", chain.ToHandlerFunc(v1Ctrl.HandleMeterHistory(), userMW...))
		r.Put("/entities/{id}/meters/{meterId}", chain.ToHandlerFunc(v1Ctrl.HandleMeterUpdate(), userMW...))
		r.Post("/entities/{id}/meters/{meterId}/readings", chain.ToHandlerFunc(v1Ctrl.HandleReadingCreate(), userMW...))
		r.Post("/entities/{id}/meters/{meterId}/readings/preview", chain.ToHandlerFunc(v1Ctrl.HandleReadingPreview(), userMW...))
		r.Put("/entities/{id}/meters/{meterId}/readings/{readingId}", chain.ToHandlerFunc(v1Ctrl.HandleReadingCorrect(), userMW...))
		r.Post("/entities/{id}/meters/{meterId}/readings/{readingId}/preview", chain.ToHandlerFunc(v1Ctrl.HandleReadingCorrectionPreview(), userMW...))
		r.Get("/entities/{id}/meters/{meterId}/readings/{readingId}/corrections", chain.ToHandlerFunc(v1Ctrl.HandleReadingCorrections(), userMW...))

		r.Get("/entities/{id}/energy", chain.ToHandlerFunc(v1Ctrl.HandleEnergyHistory(), userMW...))
		r.Get("/entities/{id}/energy/sources", chain.ToHandlerFunc(v1Ctrl.HandleEnergySources(), userMW...))
		r.Get("/entities/{id}/energy/{eventId}", chain.ToHandlerFunc(v1Ctrl.HandleEnergyGet(), userMW...))
		r.Post("/entities/{id}/energy", chain.ToHandlerFunc(v1Ctrl.HandleEnergyCreate(), userMW...))
		r.Put("/entities/{id}/energy/{eventId}", chain.ToHandlerFunc(v1Ctrl.HandleEnergyUpdate(), userMW...))
		r.Delete("/entities/{id}/energy/{eventId}", chain.ToHandlerFunc(v1Ctrl.HandleEnergyRemove(), userMW...))

		connectorOwnerMW := slices.Clip(append(slices.Clone(accountOwnerMW), a.mwRequireInteractiveSession))
		r.Get("/entities/{id}/connectors", chain.ToHandlerFunc(v1Ctrl.HandleGarageConnectors(), connectorOwnerMW...))
		r.Post("/entities/{id}/connectors", chain.ToHandlerFunc(v1Ctrl.HandleGarageConnectorIssue(), append(connectorOwnerMW, a.mwCSRFOriginCheck(true))...))
		r.Post("/entities/{id}/connectors/{connectorId}/rotate", chain.ToHandlerFunc(v1Ctrl.HandleGarageConnectorRotate(), append(connectorOwnerMW, a.mwCSRFOriginCheck(true))...))
		r.Delete("/entities/{id}/connectors/{connectorId}", chain.ToHandlerFunc(v1Ctrl.HandleGarageConnectorRevoke(), append(connectorOwnerMW, a.mwCSRFOriginCheck(false))...))
		r.Delete("/entities/{id}/connector-drafts/{draftId}", chain.ToHandlerFunc(v1Ctrl.HandleGarageConnectorDraftDismiss(), append(connectorOwnerMW, a.mwCSRFOriginCheck(false))...))
		r.Post("/entities/{id}/connector-drafts/{draftId}/confirm", chain.ToHandlerFunc(v1Ctrl.HandleGarageConnectorDiagnosticConfirm(), append(connectorOwnerMW, a.mwCSRFOriginCheck(true))...))
		r.Post("/garage/integration/readings", chain.ToHandlerFunc(v1Ctrl.HandleGarageConnectorReadingIngest()))
		r.Post("/garage/integration/diagnostic-drafts", chain.ToHandlerFunc(v1Ctrl.HandleGarageConnectorDiagnosticIngest()))
		r.Get("/garage/integration/summary", chain.ToHandlerFunc(v1Ctrl.HandleGarageConnectorSummary()))

		// Garage maintenance catalog.
		r.Get("/garage/catalog/identities", chain.ToHandlerFunc(v1Ctrl.HandleCatalogIdentities(), userMW...))
		r.Post("/entities/{id}/catalog/matches", chain.ToHandlerFunc(v1Ctrl.HandleCatalogMatches(), userMW...))
		r.Post("/entities/{id}/catalog/preview", chain.ToHandlerFunc(v1Ctrl.HandlePreviewCatalog(), userMW...))
		r.Post("/entities/{id}/catalog/adopt", chain.ToHandlerFunc(v1Ctrl.HandleAdoptCatalog(), userMW...))
		r.Post("/entities/{id}/catalog/observations/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleSaveCatalogObservation(), userMW...))

		// Garage schedules and derived status.
		r.Get("/garage/upcoming-maintenance", chain.ToHandlerFunc(v1Ctrl.HandleUpcomingService(), userMW...))
		r.Get("/garage/reminders", chain.ToHandlerFunc(v1Ctrl.HandleGarageReminderStatus(), userMW...))
		r.Get("/entities/{id}/schedules", chain.ToHandlerFunc(v1Ctrl.HandleServiceSchedules(), userMW...))
		r.Get("/entities/{id}/schedules/{planId}/rules/{ruleId}/revisions", chain.ToHandlerFunc(v1Ctrl.HandleScheduleRuleRevisions(), userMW...))
		r.Post("/entities/{id}/schedules", chain.ToHandlerFunc(v1Ctrl.HandleCreateSchedulePlan(), userMW...))
		r.Put("/entities/{id}/schedules/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateSchedulePlan(), userMW...))
		r.Post("/entities/{id}/schedules/{recordId}/clone", chain.ToHandlerFunc(v1Ctrl.HandleCloneSchedulePlan(), userMW...))
		r.Delete("/entities/{id}/schedules/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleDeleteSchedulePlan(), userMW...))
		r.Post("/entities/{id}/schedules/{planId}/rules", chain.ToHandlerFunc(v1Ctrl.HandleCreateScheduleRule(), userMW...))
		r.Put("/entities/{id}/schedules/{planId}/rules/{ruleId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateScheduleRule(), userMW...))
		r.Post("/entities/{id}/schedules/{planId}/rules/preview", chain.ToHandlerFunc(v1Ctrl.HandlePreviewScheduleRule(), userMW...))
		r.Post("/entities/{id}/schedules/{planId}/rules/{ruleId}/preview", chain.ToHandlerFunc(v1Ctrl.HandlePreviewScheduleRuleEdit(), userMW...))
		r.Post("/entities/{id}/schedules/events", chain.ToHandlerFunc(v1Ctrl.HandleCreateScheduleContext(), userMW...))
		r.Put("/entities/{id}/schedules/events/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateScheduleContext(), userMW...))
		r.Delete("/entities/{id}/schedules/events/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleDeleteScheduleContext(), userMW...))
		r.Post("/entities/{id}/schedules/conditions", chain.ToHandlerFunc(v1Ctrl.HandleCreateScheduleCondition(), userMW...))
		r.Put("/entities/{id}/schedules/conditions/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateScheduleCondition(), userMW...))
		r.Delete("/entities/{id}/schedules/conditions/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleDeleteScheduleCondition(), userMW...))
		r.Post("/entities/{id}/schedules/decisions", chain.ToHandlerFunc(v1Ctrl.HandleApplyScheduleDecision(), userMW...))
		r.Post("/entities/{id}/schedules/completions", chain.ToHandlerFunc(v1Ctrl.HandleLinkScheduleCompletion(), userMW...))

		r.Get("/entities/{id}/appointments", chain.ToHandlerFunc(v1Ctrl.HandleServiceAppointments(), userMW...))
		r.Post("/entities/{id}/appointments", chain.ToHandlerFunc(v1Ctrl.HandleCreateServiceAppointment(), userMW...))
		r.Get("/entities/{id}/appointments/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleServiceAppointment(), userMW...))
		r.Put("/entities/{id}/appointments/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateServiceAppointment(), userMW...))
		r.Post("/entities/{id}/appointments/{recordId}/cancel", chain.ToHandlerFunc(v1Ctrl.HandleCancelServiceAppointment(), userMW...))
		r.Post("/entities/{id}/appointments/{recordId}/complete", chain.ToHandlerFunc(v1Ctrl.HandleCompleteServiceAppointment(), userMW...))
		r.Post("/entities/{id}/appointments/{recordId}/complete/preview", chain.ToHandlerFunc(v1Ctrl.HandlePreviewServiceAppointmentCompletion(), userMW...))

		// Garage issues, inspection results, and restoration projects.
		r.Post("/entities/{id}/issues", chain.ToHandlerFunc(v1Ctrl.HandleCreateIssue(), userMW...))
		r.Put("/entities/{id}/issues/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateIssue(), userMW...))
		r.Post("/entities/{id}/issues/{recordId}/transitions", chain.ToHandlerFunc(v1Ctrl.HandleTransitionIssue(), userMW...))
		r.Post("/entities/{id}/issues/{recordId}/observations", chain.ToHandlerFunc(v1Ctrl.HandleRecordIssueObservation(), userMW...))
		r.Post("/entities/{id}/issues/{recordId}/visits", chain.ToHandlerFunc(v1Ctrl.HandleLinkIssueVisit(), userMW...))
		r.Post("/entities/{id}/issues/{parentId}/followups", chain.ToHandlerFunc(v1Ctrl.HandleCreateIssueFollowup(), userMW...))
		r.Put("/entities/{id}/issues/{parentId}/followups/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateIssueFollowup(), userMW...))
		r.Post("/entities/{id}/inspection-checklists", chain.ToHandlerFunc(v1Ctrl.HandleCreateIssueChecklist(), userMW...))
		r.Put("/entities/{id}/inspection-checklists/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateIssueChecklist(), userMW...))
		r.Post("/entities/{id}/inspections", chain.ToHandlerFunc(v1Ctrl.HandleRecordIssueInspection(), userMW...))
		r.Post("/entities/{id}/restoration-projects", chain.ToHandlerFunc(v1Ctrl.HandleCreateRestorationProject(), userMW...))
		r.Put("/entities/{id}/restoration-projects/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateRestorationProject(), userMW...))
		r.Post("/entities/{id}/restoration-projects/{parentId}/tasks", chain.ToHandlerFunc(v1Ctrl.HandleCreateRestorationTask(), userMW...))
		r.Put("/entities/{id}/restoration-projects/{parentId}/tasks/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateRestorationTask(), userMW...))
		r.Get("/entities/{id}/issues", chain.ToHandlerFunc(v1Ctrl.HandleIssues(), userMW...))
		r.Get("/entities/{id}/issues/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleIssueHistory(), userMW...))
		r.Get("/entities/{id}/issues/{recordId}/customer-history", chain.ToHandlerFunc(v1Ctrl.HandleCustomerIssueHistory(), userMW...))
		r.Get("/entities/{id}/inspections", chain.ToHandlerFunc(v1Ctrl.HandleIssueInspections(), userMW...))
		r.Get("/entities/{id}/restoration-projects", chain.ToHandlerFunc(v1Ctrl.HandleRestorationProjects(), userMW...))
		r.Get("/entities/{id}/restoration-projects/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleRestorationProject(), userMW...))

		r.Post("/entities/{id}/issues/{parentId}/documents", chain.ToHandlerFunc(v1Ctrl.HandleLinkIssueDocument(), userMW...))
		r.Post("/entities/{id}/issues/{parentId}/documents/{recordId}/unlink", chain.ToHandlerFunc(v1Ctrl.HandleUnlinkIssueDocument(), userMW...))
		r.Post("/entities/{id}/restoration-projects/{parentId}/documents", chain.ToHandlerFunc(v1Ctrl.HandleLinkRestorationDocument(), userMW...))
		r.Post("/entities/{id}/restoration-projects/{parentId}/documents/{recordId}/unlink", chain.ToHandlerFunc(v1Ctrl.HandleUnlinkRestorationDocument(), userMW...))

		// Structured Garage maintenance
		r.Get("/garage/providers", chain.ToHandlerFunc(v1Ctrl.HandleServiceProviders(), userMW...))
		r.Post("/garage/providers", chain.ToHandlerFunc(v1Ctrl.HandleCreateServiceProvider(), userMW...))
		r.Put("/garage/providers/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateServiceProvider(), userMW...))
		r.Get("/garage/operations", chain.ToHandlerFunc(v1Ctrl.HandleServiceCatalog(), userMW...))
		r.Get("/entities/{id}/service-operations", chain.ToHandlerFunc(v1Ctrl.HandleItemServiceCatalog(), userMW...))
		r.Get("/entities/{id}/service-operations/answers", chain.ToHandlerFunc(v1Ctrl.HandleServiceAnswerSuggestion(), userMW...))
		r.Post("/garage/operations", chain.ToHandlerFunc(v1Ctrl.HandleSaveServiceOperation(), userMW...))
		r.Get("/entities/{id}/equipment-roles", chain.ToHandlerFunc(v1Ctrl.HandleEquipmentRoles(), userMW...))
		r.Post("/entities/{id}/equipment-roles", chain.ToHandlerFunc(v1Ctrl.HandleCreateEquipmentRole(), userMW...))
		r.Put("/entities/{id}/equipment-roles/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateEquipmentRole(), userMW...))
		r.Get("/garage/service-history", chain.ToHandlerFunc(v1Ctrl.HandleAllServiceHistory(), userMW...))
		r.Get("/entities/{id}/service-history", chain.ToHandlerFunc(v1Ctrl.HandleItemServiceHistory(), userMW...))
		r.Get("/entities/{id}/installations", chain.ToHandlerFunc(v1Ctrl.HandleInstallations(), userMW...))
		r.Get("/entities/{id}/installations/usage", chain.ToHandlerFunc(v1Ctrl.HandleComponentUsage(), userMW...))
		r.Get("/entities/{id}/components", chain.ToHandlerFunc(v1Ctrl.HandleComponents(), userMW...))
		r.Get("/entities/{id}/components/work", chain.ToHandlerFunc(v1Ctrl.HandleComponentWork(), userMW...))
		r.Put("/entities/{id}/components", chain.ToHandlerFunc(v1Ctrl.HandleSaveComponent(), userMW...))
		r.Get("/entities/{id}/components/compatibility", chain.ToHandlerFunc(v1Ctrl.HandleComponentCompatibility(), userMW...))
		r.Post("/entities/{id}/components/compatibility", chain.ToHandlerFunc(v1Ctrl.HandleCreateCompatibility(), userMW...))
		r.Put("/entities/{id}/components/compatibility/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleEditCompatibility(), userMW...))
		r.Post("/garage/installations", chain.ToHandlerFunc(v1Ctrl.HandleInstallationChange(), userMW...))
		r.Post("/garage/installations/preview", chain.ToHandlerFunc(v1Ctrl.HandleInstallationPreview(), userMW...))
		r.Get("/entities/{id}/tire-sets", chain.ToHandlerFunc(v1Ctrl.HandleTireSets(), userMW...))
		r.Get("/entities/{id}/wheel-item", chain.ToHandlerFunc(v1Ctrl.HandleWheelItem(), userMW...))
		r.Put("/entities/{id}/wheel-item", chain.ToHandlerFunc(v1Ctrl.HandleSaveWheelItem(), userMW...))
		r.Get("/entities/{id}/wheel-measurements", chain.ToHandlerFunc(v1Ctrl.HandleWheelMeasurements(), userMW...))
		r.Post("/entities/{id}/wheel-measurements", chain.ToHandlerFunc(v1Ctrl.HandleCreateWheelMeasurement(), userMW...))
		r.Put("/entities/{id}/wheel-measurements/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateWheelMeasurement(), userMW...))
		r.Post("/garage/wheel-fitments", chain.ToHandlerFunc(v1Ctrl.HandleWheelFitment(), userMW...))
		r.Post("/garage/wheel-fitments/preview", chain.ToHandlerFunc(v1Ctrl.HandleWheelFitmentPreview(), userMW...))
		r.Get("/entities/{id}/visits/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleServiceVisit(), userMW...))
		r.Post("/entities/{id}/visits", chain.ToHandlerFunc(v1Ctrl.HandleCreateServiceVisit(), userMW...))
		r.Put("/entities/{id}/visits/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateServiceVisit(), userMW...))
		r.Post("/entities/{id}/visits/preview", chain.ToHandlerFunc(v1Ctrl.HandlePreviewServiceVisit(), userMW...))
		r.Post("/entities/{id}/visits/{recordId}/preview", chain.ToHandlerFunc(v1Ctrl.HandlePreviewServiceVisitEdit(), userMW...))
		r.Delete("/entities/{id}/visits/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleDeleteServiceVisit(), userMW...))
		r.Get("/entities/{id}/historical-services/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleHistoricalService(), userMW...))
		r.Post("/entities/{id}/historical-services", chain.ToHandlerFunc(v1Ctrl.HandleCreateHistoricalService(), userMW...))
		r.Put("/entities/{id}/historical-services/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateHistoricalService(), userMW...))
		r.Delete("/entities/{id}/historical-services/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleDeleteHistoricalService(), userMW...))
		r.Post("/entities/{id}/historical-services/{recordId}/reconcile", chain.ToHandlerFunc(v1Ctrl.HandleReconcileHistoricalService(), userMW...))
		r.Post("/entities/{id}/historical-services/{recordId}/undo-reconciliation", chain.ToHandlerFunc(v1Ctrl.HandleUndoServiceReconciliation(), userMW...))
		r.Get("/garage/receipt-details", chain.ToHandlerFunc(v1Ctrl.HandleServiceReceiptCatalog(), userMW...))
		r.Get("/garage/service-packages", chain.ToHandlerFunc(v1Ctrl.HandleServicePackages(), userMW...))
		r.Post("/garage/service-packages", chain.ToHandlerFunc(v1Ctrl.HandleCreateServicePackage(), userMW...))
		r.Put("/garage/service-packages/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateServicePackage(), userMW...))
		r.Get("/garage/service-invoices/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleServiceInvoice(), userMW...))
		r.Post("/garage/service-invoices", chain.ToHandlerFunc(v1Ctrl.HandleCreateServiceInvoice(), userMW...))
		r.Put("/garage/service-invoices/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateServiceInvoice(), userMW...))
		r.Delete("/garage/service-invoices/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleDeleteServiceInvoice(), userMW...))

		r.Get("/garage/ownership-costs", chain.ToHandlerFunc(v1Ctrl.HandleCollectionOwnershipCosts(), userMW...))
		r.Get("/garage/ownership-costs/csv", chain.ToHandlerFunc(v1Ctrl.HandleCollectionOwnershipCSV(), userMW...))
		r.Get("/entities/{id}/ownership-costs", chain.ToHandlerFunc(v1Ctrl.HandleItemOwnershipCosts(), userMW...))
		r.Get("/entities/{id}/ownership-costs/csv", chain.ToHandlerFunc(v1Ctrl.HandleItemOwnershipCSV(), userMW...))
		r.Get("/entities/{id}/ownership-costs/expenses/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleGarageExpense(), userMW...))
		r.Post("/entities/{id}/ownership-costs/expenses", chain.ToHandlerFunc(v1Ctrl.HandleCreateGarageExpense(), userMW...))
		r.Put("/entities/{id}/ownership-costs/expenses/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleEditGarageExpense(), userMW...))
		r.Delete("/entities/{id}/ownership-costs/expenses/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleDeleteGarageExpense(), userMW...))
		r.Post("/entities/{id}/ownership-costs/valuations", chain.ToHandlerFunc(v1Ctrl.HandleCreateOwnershipValuation(), userMW...))
		r.Put("/entities/{id}/ownership-costs/valuations/{recordId}", chain.ToHandlerFunc(v1Ctrl.HandleEditOwnershipValuation(), userMW...))
		r.Get("/entities/{id}/ownership-costs/sale-checklist", chain.ToHandlerFunc(v1Ctrl.HandleGarageSaleChecklist(), userMW...))
		r.Put("/entities/{id}/ownership-costs/purchase", chain.ToHandlerFunc(v1Ctrl.HandleGaragePurchase(), userMW...))
		r.Put("/entities/{id}/ownership-costs/sale", chain.ToHandlerFunc(v1Ctrl.HandleGarageSale(), userMW...))
		r.Put("/entities/{id}/ownership-costs/disposition", chain.ToHandlerFunc(v1Ctrl.HandleGarageDisposition(), userMW...))
		r.Delete("/entities/{id}/ownership-costs/disposition", chain.ToHandlerFunc(v1Ctrl.HandleGarageDispositionClear(), userMW...))
		r.Post("/entities/{id}/buyer-history/preview", chain.ToHandlerFunc(v1Ctrl.HandleBuyerHistoryPreview(), userMW...))
		r.Post("/entities/{id}/buyer-history/download", chain.ToHandlerFunc(v1Ctrl.HandleBuyerHistoryDownload(), userMW...))

		r.Get("/value", chain.ToHandlerFunc(v1Ctrl.HandleValueReport(), userMW...))
		r.Post("/value/history", chain.ToHandlerFunc(v1Ctrl.HandleValueHistoryImport(), userMW...))
		r.Delete("/value/history/{date}", chain.ToHandlerFunc(v1Ctrl.HandleValueHistoryDelete(), userMW...))

		// Action endpoints
		r.Post("/actions/ensure-asset-ids", chain.ToHandlerFunc(v1Ctrl.HandleEnsureAssetID(), userMW...))
		r.Post("/actions/zero-item-time-fields", chain.ToHandlerFunc(v1Ctrl.HandleItemDateZeroOut(), userMW...))
		r.Post("/actions/ensure-import-refs", chain.ToHandlerFunc(v1Ctrl.HandleEnsureImportRefs(), userMW...))
		r.Post("/actions/set-primary-photos", chain.ToHandlerFunc(v1Ctrl.HandleSetPrimaryPhotos(), userMW...))
		r.Post("/actions/create-missing-thumbnails", chain.ToHandlerFunc(v1Ctrl.HandleCreateMissingThumbnails(), userMW...))
		r.Post("/actions/wipe-inventory", chain.ToHandlerFunc(v1Ctrl.HandleWipeInventory(), userMW...))
		r.Post("/actions/copy-barcodes", chain.ToHandlerFunc(v1Ctrl.HandleCopyBarcodes(), ownerMW...))

		// Tags endpoints
		r.Get("/tags/suggestions", chain.ToHandlerFunc(v1Ctrl.HandleSuggestionModel(), userMW...))
		r.Post("/tags/review", chain.ToHandlerFunc(v1Ctrl.HandleTagReview(), userMW...))
		r.Post("/tags/suggestions", chain.ToHandlerFunc(v1Ctrl.HandleTagSuggestions(), userMW...))
		r.Get("/tags", chain.ToHandlerFunc(v1Ctrl.HandleTagsGetAll(), userMW...))
		r.Post("/tags", chain.ToHandlerFunc(v1Ctrl.HandleTagsCreate(), userMW...))
		r.Get("/tags/{id}", chain.ToHandlerFunc(v1Ctrl.HandleTagGet(), userMW...))
		r.Put("/tags/{id}", chain.ToHandlerFunc(v1Ctrl.HandleTagUpdate(), userMW...))
		r.Delete("/tags/{id}", chain.ToHandlerFunc(v1Ctrl.HandleTagDelete(), userMW...))

		// Entity Type endpoints
		r.Get("/entity-types", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeGetAll(), userMW...))
		r.Post("/entity-types", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeCreate(), userMW...))
		r.Put("/entity-types/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeUpdate(), userMW...))
		r.Delete("/entity-types/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTypeDelete(), userMW...))

		// Entity endpoints (primary)
		r.Get("/entities", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesGetAll(), userMW...))
		r.Get("/entities/name-counts", chain.ToHandlerFunc(v1Ctrl.HandleEntityNameCounts(), userMW...))
		r.Get("/entities/maintenance-picker", chain.ToHandlerFunc(v1Ctrl.HandleMaintenancePicker(), userMW...))
		r.Get("/entities/ids", chain.ToHandlerFunc(v1Ctrl.HandleEntityIDs(), userMW...))
		r.Get("/entities/selection", chain.ToHandlerFunc(v1Ctrl.HandleEntitySelection(), userMW...))
		r.Post("/entities/search/image/selection", chain.ToHandlerFunc(v1Ctrl.HandleEntitySelection(), userMW...))
		r.Get("/entities/search/image", chain.ToHandlerFunc(v1Ctrl.HandleImageSearchCapability(), userMW...))
		r.Post("/entities/search/image", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesGetAll(), userMW...))
		r.Post("/entities", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesCreate(), userMW...))
		r.Post("/entities/import", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesImport(), userMW...))
		r.Get("/entities/export", chain.ToHandlerFunc(v1Ctrl.HandleEntitiesExport(), userMW...))
		r.Get("/entities/fields", chain.ToHandlerFunc(v1Ctrl.HandleGetAllCustomFieldNames(), userMW...))
		r.Get("/entities/fields/values", chain.ToHandlerFunc(v1Ctrl.HandleGetAllCustomFieldValues(), userMW...))
		r.Get("/entities/tree", chain.ToHandlerFunc(v1Ctrl.HandleLocationTreeQuery(), userMW...))

		r.Get("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityGet(), userMW...))
		r.Get("/entities/{id}/path", chain.ToHandlerFunc(v1Ctrl.HandleEntityFullPath(), userMW...))
		r.Put("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityUpdate(), userMW...))
		r.Patch("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityPatch(), userMW...))
		r.Get("/cable-definitions", chain.ToHandlerFunc(v1Ctrl.HandleCableCatalog(), userMW...))
		r.Post("/cables/search", chain.ToHandlerFunc(v1Ctrl.HandleCableSearch(), userMW...))
		r.Post("/cables/find", chain.ToHandlerFunc(v1Ctrl.HandleCableFinder(), userMW...))
		r.Get("/cables/counts", chain.ToHandlerFunc(v1Ctrl.HandleCableCounts(), userMW...))
		r.Put("/cable-definitions", chain.ToHandlerFunc(v1Ctrl.HandleCableDefinitionSave(), userMW...))
		r.Get("/entities/{id}/wire-stock", chain.ToHandlerFunc(v1Ctrl.HandleCableStock(), userMW...))
		r.Get("/entities/{id}/cable-connections", chain.ToHandlerFunc(v1Ctrl.HandleCableConnections(), userMW...))
		r.Get("/entities/{id}/cable-tests", chain.ToHandlerFunc(v1Ctrl.HandleCableHistory(), userMW...))
		r.Post("/entities/{id}/wire-stock", chain.ToHandlerFunc(v1Ctrl.HandleCableMeasure(), userMW...))
		r.Post("/entities/{id}/cable-connections", chain.ToHandlerFunc(v1Ctrl.HandleCableConnectionChange(), userMW...))
		r.Post("/entities/{id}/wire-cuts", chain.ToHandlerFunc(v1Ctrl.HandleCableCut(), userMW...))
		r.Post("/entities/{id}/cable-batches", chain.ToHandlerFunc(v1Ctrl.HandleCableBatch(), userMW...))
		r.Post("/entities/{id}/cable-tests", chain.ToHandlerFunc(v1Ctrl.HandleCableTest(), userMW...))
		r.Get("/entities/{id}/cable-profile", chain.ToHandlerFunc(v1Ctrl.HandleCableGet(), userMW...))
		r.Put("/entities/{id}/cable-profile", chain.ToHandlerFunc(v1Ctrl.HandleCableSave(), userMW...))
		r.Get("/entities/{id}/deletion-preview", chain.ToHandlerFunc(v1Ctrl.HandleEntityDeletionPreview(), userMW...))
		r.Delete("/entities/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityDelete(), userMW...))
		r.Post("/entities/{id}/duplicate", chain.ToHandlerFunc(v1Ctrl.HandleEntityDuplicate(), userMW...))
		r.Delete("/entities/{id}/ai-description", chain.ToHandlerFunc(v1Ctrl.HandleEntityAIDescriptionClear(), userMW...))
		r.Get("/entities/{id}/history", chain.ToHandlerFunc(v1Ctrl.HandleEntityHistory(), userMW...))

		// Entity attachment endpoints
		r.Get("/attachment-categories", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentCatalog(), userMW...))
		r.Get("/attachment-categories/{category}", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentCategoryGet(), userMW...))
		r.Post("/attachment-categories", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentCategoryCreate(), accountOwnerMW...))
		r.Patch("/attachment-categories/{id}", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentCategory(nil, true), accountOwnerMW...))
		archiveCategory, restoreCategory := true, false
		r.Post("/attachment-categories/{id}/archive", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentCategory(&archiveCategory, true), accountOwnerMW...))
		r.Post("/attachment-categories/{id}/restore", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentCategory(&restoreCategory, true), accountOwnerMW...))
		r.Post("/attachment-categories/suggestions", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentSuggestions(), userMW...))
		r.Get("/attachment-preferences", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentPreferencesGet(), accountMW...))
		r.Put("/attachment-preferences", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentPreferences(), accountMW...))
		r.Delete("/attachment-preferences", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentPreferencesReset(), accountMW...))
		r.Get("/attachments/search", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentsSearch(false), userMW...))
		r.Get("/entities/{id}/attachments", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentsSearch(true), userMW...))
		r.Post("/entities/{id}/attachments/{attachment_id}/replacement", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentReplace(), userMW...))
		r.Get("/entities/{id}/attachments/{attachment_id}/metadata", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentDetailsGet(), userMW...))
		r.Patch("/entities/{id}/attachments/{attachment_id}/metadata", chain.ToHandlerFunc(v1Ctrl.HandleAttachmentDetails(), userMW...))
		r.Post("/entities/{id}/attachments", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentCreate(), userMW...))
		r.Post("/entities/{id}/attachments/external", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentExternalCreate(), userMW...))
		r.Put("/entities/{id}/attachments/{attachment_id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentUpdate(), userMW...))
		r.Delete("/entities/{id}/attachments/{attachment_id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentDelete(), userMW...))

		// Entity maintenance endpoints
		r.Get("/entities/{id}/maintenance", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceLogGet(), userMW...))
		r.Post("/entities/{id}/maintenance", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceEntryCreate(), userMW...))

		r.Get("/assets/{id}", chain.ToHandlerFunc(v1Ctrl.HandleAssetGet(), userMW...))

		// Entity Templates
		r.Get("/templates", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesGetAll(), userMW...))
		r.Post("/templates", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesCreate(), userMW...))
		r.Get("/templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesGet(), userMW...))
		r.Put("/templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesUpdate(), userMW...))
		r.Delete("/templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesDelete(), userMW...))
		r.Post("/templates/{id}/create-item", chain.ToHandlerFunc(v1Ctrl.HandleEntityTemplatesCreateItem(), userMW...))

		// Label Templates
		r.Get("/label-templates", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesGetAll(), userMW...))
		r.Post("/label-templates", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesCreate(), userMW...))
		r.Get("/label-templates/presets", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPresets(), userMW...))
		r.Get("/label-templates/barcode-formats", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesBarcodeFormats(), userMW...))
		r.Get("/label-templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesGet(), userMW...))
		r.Put("/label-templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesUpdate(), userMW...))
		r.Delete("/label-templates/{id}", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesDelete(), userMW...))
		r.Post("/label-templates/{id}/duplicate", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesDuplicate(), userMW...))
		r.Get("/label-templates/{id}/preview", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPreview(), userMW...))
		r.Post("/label-templates/{id}/render", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesRender(), userMW...))
		r.Post("/label-templates/{id}/print", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPrint(), userMW...))
		r.Post("/label-templates/{id}/render-assets", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesRenderAssets(), userMW...))
		r.Post("/label-templates/{id}/render-locations", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesRenderLocations(), userMW...))
		r.Post("/label-templates/{id}/print-locations", chain.ToHandlerFunc(v1Ctrl.HandleLabelTemplatesPrintLocations(), userMW...))

		// Maintenance
		r.Get("/maintenance", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceGetAll(), userMW...))
		r.Put("/maintenance/{id}", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceEntryUpdate(), userMW...))
		r.Post("/maintenance/{id}/complete", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceEntryComplete(), userMW...))
		r.Delete("/maintenance/{id}", chain.ToHandlerFunc(v1Ctrl.HandleMaintenanceEntryDelete(), userMW...))

		// Notifiers
		r.Get("/notifiers", chain.ToHandlerFunc(v1Ctrl.HandleGetUserNotifiers(), accountMW...))
		r.Post("/notifiers", chain.ToHandlerFunc(v1Ctrl.HandleCreateNotifier(), accountMW...))
		r.Put("/notifiers/{id}", chain.ToHandlerFunc(v1Ctrl.HandleUpdateNotifier(), accountMW...))
		r.Delete("/notifiers/{id}", chain.ToHandlerFunc(v1Ctrl.HandleDeleteNotifier(), accountMW...))
		r.Post("/notifiers/test", chain.ToHandlerFunc(v1Ctrl.HandlerNotifierTest(), append(accountMW, a.notifierTestLimiter.middleware)...))

		// Asset-Like endpoints
		assetMW := []errchain.Middleware{
			a.mwAuthToken,
			a.mwTenant,
			a.mwRoles(RoleModeOr, authroles.RoleUser.String(), authroles.RoleAttachments.String()),
		}

		r.Get("/products/search-from-barcode", chain.ToHandlerFunc(v1Ctrl.HandleProductSearchFromBarcode(a.conf.Barcode), userMW...))

		r.Get("/qrcode", chain.ToHandlerFunc(v1Ctrl.HandleGenerateQRCode(), assetMW...))
		r.Get(
			"/entities/{id}/attachments/{attachment_id}",
			chain.ToHandlerFunc(v1Ctrl.HandleEntityAttachmentGet(), assetMW...),
		)

		// Labelmaker
		r.Get("/labelmaker/entity/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetItemLabel(), userMW...))
		r.Get("/labelmaker/location/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetLocationLabel(), userMW...))
		r.Get("/labelmaker/item/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetItemLabel(), userMW...))
		r.Get("/labelmaker/asset/{id}", chain.ToHandlerFunc(v1Ctrl.HandleGetAssetLabel(), userMW...))

		// Reporting Services
		r.Get("/reporting/bill-of-materials", chain.ToHandlerFunc(v1Ctrl.HandleBillOfMaterialsExport(), userMW...))

		// OpenTelemetry proxy endpoint for frontend telemetry (requires auth)
		if a.otel != nil && a.otel.IsEnabled() && a.conf.Otel.ProxyEnabled {
			r.Post("/telemetry", chain.ToHandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
				a.otel.ProxyHandler().ServeHTTP(w, r)
				return nil
			}, userMW...))
		}

		r.NotFound(http.NotFound)
	})

	a.mountMCPRoutes(r, v1Ctrl.OIDCInitialized)

	r.NotFound(chain.ToHandlerFunc(notFoundHandler(public, base)))
}

func registerMimes() {
	err := mime.AddExtensionType(".js", "application/javascript")
	if err != nil {
		panic(err)
	}

	err = mime.AddExtensionType(".mjs", "application/javascript")
	if err != nil {
		panic(err)
	}
}

const attachmentWorkerCSP = "default-src 'none'; connect-src 'none'; script-src 'wasm-unsafe-eval'; worker-src 'none'"

// notFoundHandler perform the main logic around handling the internal SPA embed and ensuring that
// the client side routing is handled correctly.
func notFoundHandler(fsys fs.FS, base string) errchain.HandlerFunc {
	tryRead := func(fsys fs.FS, prefix, requestedPath string, w http.ResponseWriter) error {
		f, err := fsys.Open(path.Join(prefix, requestedPath))
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()

		stat, _ := f.Stat()
		if stat.IsDir() {
			return ErrDir
		}

		extension := filepath.Ext(requestedPath)
		contentType := mime.TypeByExtension(extension)
		if strings.HasPrefix(requestedPath, "/attachment-decoders/") {
			switch extension {
			case ".js":
				contentType = "text/javascript; charset=utf-8"
				w.Header().Set("Content-Security-Policy", attachmentWorkerCSP)
			case ".wasm":
				contentType = "application/wasm"
			}
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if extension == ".js" || extension == ".wasm" {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		_, err = io.Copy(w, f)
		return err
	}

	// Pre-build the patched index.html with <base href> and config script.
	// Safety: base is validated by normalizePath (alphanumeric + /.-_ only),
	// but we HTML-escape anyway as defense in depth.
	var indexHTML []byte
	if f, err := fsys.Open("static/public/index.html"); err == nil {
		raw, _ := io.ReadAll(f)
		_ = f.Close()
		escaped := html.EscapeString(base)
		injection := `<base href="` + escaped + `"><script>window.__HOMEBOX_BASE__="` + escaped + `";</script>`
		content := strings.Replace(string(raw), "<head>", "<head>"+injection, 1)
		if base != "/" && !strings.Contains(content, `baseURL:"`+base+`"`) {
			// Patch Nuxt's runtime config so Vue Router knows the app's base path.
			// Without this, client-side routing breaks on page reload (router sees
			// /homebox/home but expects /home). This relies on the exact string format
			// Nuxt produces — if it changes, the warning below fires.
			content = strings.Replace(content, `baseURL:"/"`, `baseURL:"`+base+`"`, 1)
			if !strings.Contains(content, `baseURL:"`+base+`"`) {
				log.Warn().Msg("could not patch baseURL in index.html — Nuxt router may not work under subpath")
			}
		}
		indexHTML = []byte(content)
	} else {
		log.Error().Err(err).Msg("failed to open embedded index.html — SPA fallback will not work")
	}

	return func(w http.ResponseWriter, r *http.Request) error {
		// Redirect root to app base when running under a subpath
		if base != "/" && (r.URL.Path == "/" || r.URL.Path == strings.TrimSuffix(base, "/")) {
			target := (&url.URL{Path: base, RawQuery: r.URL.RawQuery, ForceQuery: r.URL.ForceQuery}).String()
			http.Redirect(w, r, target, http.StatusFound)
			return nil
		}

		// Reject requests outside the base path with 404
		if base != "/" && !strings.HasPrefix(r.URL.Path, base) {
			http.NotFound(w, r)
			return nil
		}

		// Strip the base prefix for file lookups
		filePath := r.URL.Path
		if base != "/" && strings.HasPrefix(filePath, base) {
			filePath = "/" + strings.TrimPrefix(filePath, base)
		}

		const decoderAssets = "/attachment-decoders/"
		cleanPath := path.Clean(filePath)
		if filePath != cleanPath && (strings.HasPrefix(filePath, decoderAssets) || strings.HasPrefix(cleanPath, decoderAssets)) {
			http.NotFound(w, r)
			return nil
		}

		// Try to serve the actual file. index.html is never served raw, it
		// goes to the SPA fallback below to get the patched version.
		err := fs.ErrNotExist
		if filePath != "/index.html" {
			err = tryRead(fsys, "static/public", filePath, w)
		}
		if err != nil {
			cleanPath := path.Clean(filePath)
			if cleanPath == "/attachment-decoders" || strings.HasPrefix(cleanPath, "/attachment-decoders/") ||
				strings.HasPrefix(cleanPath, "/_nuxt/") {
				http.NotFound(w, r)
				return nil
			}
			// SPA fallback: serve patched index.html
			if indexHTML == nil {
				http.Error(w, "index.html not available", http.StatusInternalServerError)
				return nil
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(indexHTML)))
			_, err = w.Write(indexHTML)
			return err
		}
		return nil
	}
}
