package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var (
	// ErrWorkloadIdentityDisabled is returned when no issuer is allowed.
	ErrWorkloadIdentityDisabled = errors.New("workload identity federation is not enabled")
	// ErrIssuerNotAllowed is returned when a credential names an issuer the
	// administrator has not allowed.
	ErrIssuerNotAllowed = errors.New("issuer is not allowed on this server")
	// ErrInvalidFederatedCredential is returned for invalid normalized fields.
	ErrInvalidFederatedCredential = errors.New("invalid federated credential")
	// ErrReservedClaimCondition is returned for a claim condition on a claim
	// the credential already checks (iss, sub, aud) or on a time claim.
	ErrReservedClaimCondition = errors.New("claim conditions cannot use iss, sub, aud, exp, nbf, iat or jti")
	// ErrFederatedGrantInvalid is the single error a caller sees for any
	// token that does not satisfy the credential. The reason is logged, not
	// returned, so the endpoint does not help anyone probe credentials.
	ErrFederatedGrantInvalid = errors.New("the subject token is not valid for this credential")
	// ErrIssuerUnavailable is returned when the issuer's discovery document or
	// keys cannot be fetched. The token may well be valid; retry later.
	ErrIssuerUnavailable = errors.New("the token issuer is unavailable")
)

const (
	// issuerDiscoveryTimeout bounds each discovery request so a slow issuer
	// cannot hold exchange requests open.
	issuerDiscoveryTimeout = 10 * time.Second
	// issuerRetryCooldown stops a broken issuer being fetched on every
	// exchange attempt.
	issuerRetryCooldown = 30 * time.Second
	// issuerKeyFetchTimeout bounds the JWKS fetch the verifier does when it
	// sees a key ID it has not cached.
	issuerKeyFetchTimeout = 10 * time.Second
)

var reservedClaims = map[string]struct{}{
	"iss": {}, "sub": {}, "aud": {}, "exp": {}, "nbf": {}, "iat": {}, "jti": {},
}

// WorkloadIdentityService implements workload identity federation: users
// register federated credentials (trust rules), and workloads exchange a token
// from a trusted external issuer for a short-lived Homebox token.
type WorkloadIdentityService struct {
	repos  *repo.AllRepos
	cfg    config.WorkloadIdentityConf
	client *http.Client
	now    func() time.Time

	mu        sync.Mutex
	providers map[string]*issuerEntry
}

type issuerEntry struct {
	done     chan struct{}
	provider *oidc.Provider
	err      error
	retryAt  time.Time
}

// WorkloadIdentityConfigOut tells the UI whether the feature is on and which
// issuers a credential may use.
type WorkloadIdentityConfigOut struct {
	Enabled        bool     `json:"enabled"`
	AllowedIssuers []string `json:"allowedIssuers"`
	// MaxTokenLifetimeSeconds is the longest an exchanged token can live.
	MaxTokenLifetimeSeconds int64 `json:"maxTokenLifetimeSeconds"`
}

// FederatedTokenOut is an exchanged token. Raw is only ever returned to the
// workload that made the exchange.
type FederatedTokenOut struct {
	Raw       string
	ExpiresAt time.Time
	UserID    uuid.UUID
}

func NewWorkloadIdentityService(repos *repo.AllRepos, cfg config.WorkloadIdentityConf) *WorkloadIdentityService {
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = time.Hour
	}
	return &WorkloadIdentityService{
		repos:     repos,
		cfg:       cfg,
		client:    &http.Client{Timeout: issuerKeyFetchTimeout},
		now:       time.Now,
		providers: map[string]*issuerEntry{},
	}
}

func (svc *WorkloadIdentityService) Config() WorkloadIdentityConfigOut {
	issuers := svc.cfg.AllowedIssuers
	if issuers == nil {
		issuers = []string{}
	}
	return WorkloadIdentityConfigOut{
		Enabled:                 svc.cfg.Enabled(),
		AllowedIssuers:          issuers,
		MaxTokenLifetimeSeconds: int64(svc.cfg.TokenTTL / time.Second),
	}
}

func (svc *WorkloadIdentityService) ListCredentials(ctx context.Context, userID uuid.UUID) ([]repo.FederatedCredentialOut, error) {
	return svc.repos.FederatedCreds.GetByUser(ctx, userID)
}

func (svc *WorkloadIdentityService) DeleteCredential(ctx context.Context, userID, id uuid.UUID) error {
	return svc.repos.FederatedCreds.Delete(ctx, userID, id)
}

func (svc *WorkloadIdentityService) CreateCredential(ctx context.Context, userID uuid.UUID, in repo.FederatedCredentialCreate) (repo.FederatedCredentialOut, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.WorkloadIdentityService.CreateCredential",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	if !svc.cfg.Enabled() {
		return repo.FederatedCredentialOut{}, ErrWorkloadIdentityDisabled
	}

	in.Name = strings.TrimSpace(in.Name)
	in.Issuer = strings.TrimSpace(in.Issuer)
	in.Subject = strings.TrimSpace(in.Subject)
	in.Audience = strings.TrimSpace(in.Audience)
	if in.Name == "" || in.Subject == "" || in.Audience == "" {
		return repo.FederatedCredentialOut{}, fmt.Errorf("%w: name, subject and audience are required", ErrInvalidFederatedCredential)
	}
	if !svc.cfg.IsAllowedIssuer(in.Issuer) {
		return repo.FederatedCredentialOut{}, ErrIssuerNotAllowed
	}

	conditions := make(map[string]string, len(in.ClaimConditions))
	for k, v := range in.ClaimConditions {
		k = strings.TrimSpace(k)
		if k == "" {
			return repo.FederatedCredentialOut{}, fmt.Errorf("%w: claim condition names must not be empty", ErrInvalidFederatedCredential)
		}
		if _, reserved := reservedClaims[k]; reserved {
			return repo.FederatedCredentialOut{}, ErrReservedClaimCondition
		}
		if _, duplicate := conditions[k]; duplicate {
			return repo.FederatedCredentialOut{}, fmt.Errorf("%w: duplicate claim condition names after trimming", ErrInvalidFederatedCredential)
		}
		conditions[k] = v
	}
	in.ClaimConditions = conditions

	out, err := svc.repos.FederatedCreds.Create(ctx, userID, in)
	if err != nil {
		recordServiceSpanError(span, err)
		return repo.FederatedCredentialOut{}, err
	}
	log.Info().
		Str("user_id", userID.String()).
		Str("credential_id", out.ID.String()).
		Str("issuer", out.Issuer).
		Str("subject", out.Subject).
		Msg("federated credential created")
	return out, nil
}

// Exchange verifies subjectToken against the federated credential and, if it
// matches, issues a short-lived token acting as the credential's owner.
//
// The token must be signed by a key published by the credential's issuer and
// carry exactly the credential's issuer, a subject matching the credential's
// subject pattern (see subjectMatches), the credential's
// audience among its audiences, an unexpired exp, and every claim condition.
func (svc *WorkloadIdentityService) Exchange(ctx context.Context, credentialID uuid.UUID, subjectToken string) (FederatedTokenOut, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.WorkloadIdentityService.Exchange",
		trace.WithAttributes(attribute.String("federated_credential.id", credentialID.String())))
	defer span.End()

	reject := func(reason string, err error) (FederatedTokenOut, error) {
		span.SetAttributes(attribute.String("exchange.outcome", reason))
		ev := log.Warn().Str("credential_id", credentialID.String()).Str("reason", reason)
		if err != nil {
			ev = ev.Err(err)
		}
		ev.Msg("workload identity token exchange rejected")
		return FederatedTokenOut{}, ErrFederatedGrantInvalid
	}

	if !svc.cfg.Enabled() {
		return FederatedTokenOut{}, ErrWorkloadIdentityDisabled
	}

	cred, usr, err := svc.repos.FederatedCreds.GetWithUser(ctx, credentialID)
	if err != nil {
		if ent.IsNotFound(err) {
			return reject("credential_not_found", nil)
		}
		recordServiceSpanError(span, err)
		return FederatedTokenOut{}, err
	}

	// The allow list may have shrunk since the credential was created.
	if !svc.cfg.IsAllowedIssuer(cred.Issuer) {
		return reject("issuer_no_longer_allowed", nil)
	}

	provider, err := svc.provider(ctx, cred.Issuer)
	if err != nil {
		if ctx.Err() != nil {
			return FederatedTokenOut{}, ctx.Err()
		}
		span.SetAttributes(attribute.String("exchange.outcome", "issuer_unavailable"))
		log.Warn().Err(err).Str("issuer", cred.Issuer).Msg("workload identity issuer discovery failed")
		return FederatedTokenOut{}, ErrIssuerUnavailable
	}

	verifyCtx, cancel := context.WithTimeout(oidc.ClientContext(ctx, svc.client), issuerKeyFetchTimeout)
	defer cancel()
	verifier := provider.Verifier(&oidc.Config{
		ClientID: cred.Audience,
		Now:      svc.now,
	})
	tok, err := verifier.Verify(verifyCtx, subjectToken)
	if err != nil {
		// go-oidc v3.22.0 flattens RemoteKeySet errors instead of wrapping
		// them. Match only its fixed key-fetch prefix, never the remote body.
		if strings.HasPrefix(err.Error(), "failed to verify signature: fetching keys ") {
			if ctx.Err() != nil {
				return FederatedTokenOut{}, ctx.Err()
			}
			span.SetAttributes(attribute.String("exchange.outcome", "issuer_unavailable"))
			log.Warn().Str("issuer", cred.Issuer).Msg("workload identity issuer keys unavailable")
			return FederatedTokenOut{}, ErrIssuerUnavailable
		}
		return reject("token_verification_failed", err)
	}

	if tok.Subject == "" || !subjectMatches(cred.Subject, tok.Subject) {
		return reject("subject_mismatch", nil)
	}

	if len(cred.ClaimConditions) > 0 {
		// Read the verified JSON without converting numbers to float64. The
		// decoder preserves every digit, including integer IDs beyond 2^53.
		var raw json.RawMessage
		if err := tok.Claims(&raw); err != nil {
			return reject("claims_unreadable", err)
		}
		var claims map[string]any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&claims); err != nil {
			return reject("claims_unreadable", err)
		}
		for name, want := range cred.ClaimConditions {
			got, ok := claimString(claims[name], len(want))
			if !ok || got != want {
				return reject("claim_condition_failed:"+name, nil)
			}
		}
	}

	now := svc.now()
	expiresAt := now.Add(svc.cfg.TokenTTL)
	if tok.Expiry.Before(expiresAt) {
		expiresAt = tok.Expiry
	}
	if !expiresAt.After(now) {
		return reject("token_expired", nil)
	}

	issued := hasher.GenerateFederatedTokenCtx(ctx)
	if err := svc.repos.FederatedCreds.CreateToken(ctx, cred.ID, issued.Hash, expiresAt); err != nil {
		recordServiceSpanError(span, err)
		return FederatedTokenOut{}, err
	}
	if err := svc.repos.FederatedCreds.TouchLastUsed(ctx, cred.ID, now); err != nil {
		log.Warn().Err(err).Str("credential_id", cred.ID.String()).Msg("failed to update federated credential last_used_at")
	}

	span.SetAttributes(
		attribute.String("exchange.outcome", "issued"),
		attribute.String("user.id", usr.ID.String()),
		attribute.String("exchange.expires_at", expiresAt.Format(time.RFC3339)),
	)
	log.Info().
		Str("credential_id", cred.ID.String()).
		Str("user_id", usr.ID.String()).
		Str("issuer", cred.Issuer).
		Str("subject", cred.Subject).
		Time("expires_at", expiresAt).
		Msg("workload identity token issued")

	return FederatedTokenOut{Raw: issued.Raw, ExpiresAt: expiresAt, UserID: usr.ID}, nil
}

// provider returns the cached OIDC provider for issuer, discovering it on
// first use. A failed discovery is remembered for issuerRetryCooldown.
func (svc *WorkloadIdentityService) provider(ctx context.Context, issuer string) (*oidc.Provider, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	svc.mu.Lock()
	entry := svc.providers[issuer]
	if entry == nil || (entry.err != nil && !svc.now().Before(entry.retryAt)) {
		entry = &issuerEntry{done: make(chan struct{})}
		svc.providers[issuer] = entry
		go svc.discoverIssuer(context.WithoutCancel(ctx), issuer, entry)
	}
	svc.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-entry.done:
		return entry.provider, entry.err
	}
}

func (svc *WorkloadIdentityService) discoverIssuer(ctx context.Context, issuer string, entry *issuerEntry) {
	discovery, cancel := context.WithTimeout(oidc.ClientContext(ctx, svc.client), issuerDiscoveryTimeout)
	defer cancel()
	provider, err := oidc.NewProvider(discovery, issuer)
	svc.mu.Lock()
	defer svc.mu.Unlock()
	entry.provider = provider
	if err != nil {
		entry.err = fmt.Errorf("discovering %s: %w", issuer, err)
		entry.retryAt = svc.now().Add(issuerRetryCooldown)
	}
	close(entry.done)
}

// subjectMatches reports whether subject matches pattern. Every "*" in the
// pattern matches any run of characters, including none and including ":" and
// "/"; all other characters must match exactly. A pattern without "*" is an
// exact comparison. Matching is linear in the input, so a crafted subject or
// pattern cannot make it slow.
func subjectMatches(pattern, subject string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == subject
	}

	first, last := parts[0], parts[len(parts)-1]
	if len(subject) < len(first)+len(last) ||
		!strings.HasPrefix(subject, first) ||
		!strings.HasSuffix(subject, last) {
		return false
	}

	// Match the middle pieces in order, leftmost first, within the part of
	// the subject between the fixed prefix and suffix.
	rest := subject[len(first) : len(subject)-len(last)]
	for _, part := range parts[1 : len(parts)-1] {
		i := strings.Index(rest, part)
		if i < 0 {
			return false
		}
		rest = rest[i+len(part):]
	}
	return true
}

// claimString renders a scalar claim for comparison with a claim condition.
// Arrays and objects never match.
func claimString(v any, maxLen int) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case bool:
		return strconv.FormatBool(t), true
	case json.Number:
		return exactDecimalClaim(t, maxLen)
	default:
		return "", false
	}
}

// exactDecimalClaim renders a verified JSON number as a plain decimal string,
// just as the old scalar contract did, but without binary floating-point
// rounding. Exponent expansion is bounded by the condition's length; a huge
// exponent cannot force allocation of a huge decimal representation.
func exactDecimalClaim(n json.Number, maxLen int) (string, bool) {
	raw := n.String()
	sign := ""
	if strings.HasPrefix(raw, "-") {
		sign = "-"
		raw = raw[1:]
	}
	mantissa, expText := raw, ""
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		mantissa, expText = raw[:i], raw[i+1:]
	}
	whole, frac, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+frac, "0")
	if digits == "" {
		return sign + "0", true
	}

	var exp int64
	if expText != "" {
		var err error
		exp, err = strconv.ParseInt(expText, 10, 64)
		// If the exponent is greater than the combined lengths of both
		// strings, the rendered nonzero number cannot fit the condition.
		limit := int64(maxLen) + int64(len(raw))
		if err != nil || exp < -limit || exp > limit {
			return "", false
		}
	}
	scale := int64(len(frac)) - exp
	trimmed := strings.TrimRight(digits, "0")
	scale -= int64(len(digits) - len(trimmed))
	digits = trimmed
	length := int64(len(digits))
	available := int64(maxLen - len(sign))
	switch {
	case scale <= 0:
		if length-scale > available {
			return "", false
		}
		return sign + digits + strings.Repeat("0", int(-scale)), true
	case scale >= length:
		if scale+2 > available { // "0." plus all fractional digits
			return "", false
		}
		return sign + "0." + strings.Repeat("0", int(scale-length)) + digits, true
	default:
		if length+1 > available {
			return "", false
		}
		i := int(length - scale)
		return sign + digits[:i] + "." + digits[i:], true
	}
}
