package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	grantAuthorizationCode = "authorization_code"
	grantRefreshToken      = "refresh_token"

	codeTTL              = 5 * time.Minute
	signInTTLSeconds     = int64(10 * 60)
	pendingTTL           = 10 * time.Minute
	accessTTLSeconds     = int64(60 * 60)
	refreshTTLSeconds    = int64(30 * 24 * 60 * 60)
	maxRedirectURIs      = 5
	maxRedirectURILength = 512
	maxClientNameLength  = 100
	maxStateLength       = 512
	maxPendingRequests   = 1000
	minPKCEVerifierLen   = 43
	maxPKCEVerifierLen   = 128

	// IntentCookieName stores the MCP OAuth handle (and after OIDC initiation,
	// "<sha256(state)>.<handle>") across Homebox's OIDC redirect/callback flow.
	IntentCookieName = "homebox_mcp_oauth_req"
)

var loopbackHosts = map[string]bool{
	"localhost": true,
	"127.0.0.1": true,
	"::1":       true,
}

var reservedRedirectParams = map[string]bool{
	"code":              true,
	"state":             true,
	"error":             true,
	"error_description": true,
	"error_uri":         true,
}

// OAuthError represents a structured OAuth 2.0 error response.
type OAuthError struct {
	Code        string `json:"error"`
	Description string `json:"error_description,omitempty"`
	Status      int    `json:"-"`
}

func (e *OAuthError) Error() string {
	if e.Description != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Description)
	}
	return e.Code
}

// GrantSessionTTL is how long the Homebox session behind an MCP grant must live
// from consent, and again from each refresh, so it outlasts the refresh token.
const GrantSessionTTL = 30*24*time.Hour + time.Hour

// PendingRequest holds an in-flight OAuth authorization request stored
// server-side under an opaque random handle.
type PendingRequest struct {
	ClientID            string
	RedirectURI         string
	RedirectURISupplied bool
	CodeChallenge       string
	Resource            string
	Scopes              []string
	State               string
	Binding             string
}

// clone takes independent ownership of the request's mutable scope slice.
func (req PendingRequest) clone() PendingRequest {
	req.Scopes = slices.Clone(req.Scopes)
	return req
}

type pendingEntry struct {
	req            PendingRequest
	expiresAt      time.Time
	consentNonce   string
	consentUserID  uuid.UUID
	consentSession string
	approving      bool
}

// ClientMetadata describes a dynamically registered OAuth client.
type ClientMetadata struct {
	RedirectURIs            []string `json:"redirect_uris"`
	ClientName              string   `json:"client_name,omitempty"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method,omitempty"`
	GrantTypes              []string `json:"grant_types,omitempty"`
	ResponseTypes           []string `json:"response_types,omitempty"`
}

// ClientInfo is a full registered OAuth client returned by POST /register.
type ClientInfo struct {
	ClientID                string   `json:"client_id"`
	ClientSecret            string   `json:"client_secret,omitempty"`
	ClientSecretExpiresAt   *int64   `json:"client_secret_expires_at,omitempty"`
	RedirectURIs            []string `json:"redirect_uris"`
	ClientName              string   `json:"client_name,omitempty"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method,omitempty"`
	GrantTypes              []string `json:"grant_types,omitempty"`
	ResponseTypes           []string `json:"response_types,omitempty"`
}

// TokenResponse is returned by POST /token.
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// AuthInfo describes a verified, decrypted OAuth access token.
type AuthInfo struct {
	HomeboxToken string
	ClientID     string
	Resource     string
	Scopes       []string
	ExpiresAt    int64
}

// SessionUser represents an already-authenticated Homebox browser session.
type SessionUser struct {
	UserID uuid.UUID
	Email  string
	Token  string
}

// Authenticator bridges the OAuth provider to Homebox's real user auth layer.
type Authenticator interface {
	SessionFromRequest(ctx context.Context, cookieToken string) (*SessionUser, bool)
	// NewGrantSession creates a session dedicated to an MCP grant for the user
	// signed in with cookieToken, so logging out of the browser does not end it.
	NewGrantSession(ctx context.Context, cookieToken string) (token string, err error)
	// RenewSession extends a grant's session. It reports false when the session
	// has expired or been revoked, and never revives one.
	RenewSession(ctx context.Context, token string) (bool, error)
}

type codeEntry struct {
	PendingRequest
	hbToken   string
	expiresAt time.Time
}

// Provider is an OAuth 2.0 authorization server provider backed by real Homebox
// user sessions. Pending authorization requests and short-lived unredeemed
// authorization codes are kept in memory under separate mutexes; access and
// refresh tokens are AES-256-GCM sealed with a key derived from
// HBOX_AUTH_API_KEY_PEPPER.
type Provider struct {
	Key []byte

	mu    sync.Mutex
	codes map[string]codeEntry

	pendingMu       sync.Mutex
	pendingRequests map[string]pendingEntry
}

// NewProvider constructs a Provider keyed from secret (HBOX_AUTH_API_KEY_PEPPER).
func NewProvider(secret string) *Provider {
	return &Provider{
		Key:             DeriveKey(secret),
		codes:           make(map[string]codeEntry),
		pendingRequests: make(map[string]pendingEntry),
	}
}

func (p *Provider) clientSecret(clientID string) string {
	return MAC("client secret "+clientID, p.Key)
}

func (p *Provider) clientHash(clientID string) string {
	return MAC(clientID, p.Key)
}

func (p *Provider) buildClientInfo(clientID string, redirectURIs []string, clientName, authMethod string) *ClientInfo {
	info := &ClientInfo{
		ClientID:                clientID,
		RedirectURIs:            redirectURIs,
		ClientName:              clientName,
		TokenEndpointAuthMethod: authMethod,
	}
	if authMethod != "none" {
		zero := int64(0)
		info.ClientSecret = p.clientSecret(clientID)
		info.ClientSecretExpiresAt = &zero
	}
	return info
}

func validRedirectCharacters(uri string) bool {
	_, suffix, _ := strings.Cut(uri, "://")
	pathStart := strings.IndexAny(suffix, "/?")
	authorityEnd := len(uri)
	if pathStart >= 0 {
		authorityEnd = len(uri) - len(suffix) + pathStart
	}
	for i := range len(uri) {
		ch := uri[i]
		if ('a' <= ch && ch <= 'z') || ('A' <= ch && ch <= 'Z') || ('0' <= ch && ch <= '9') ||
			strings.ContainsRune("-._~:/?@!$&'()*+,;=%", rune(ch)) {
			continue
		}
		if i >= authorityEnd || (ch != '[' && ch != ']') {
			return false
		}
	}
	return true
}

// validateRedirectURI strictly validates an OAuth redirect URI per RFC 6749
// §3.1.2 and RFC 9700. Called at BOTH /register and /authorize so previously
// issued stateless client_id tokens cannot bypass hardened rules.
func validateRedirectURI(uri string) error {
	if uri == "" || len(uri) > maxRedirectURILength {
		return &OAuthError{
			Code:        errCodeInvalidClientMetadata,
			Description: "redirect_uri is invalid or too long",
			Status:      400,
		}
	}
	if strings.Contains(uri, "#") {
		return &OAuthError{
			Code:        errCodeInvalidClientMetadata,
			Description: "redirect_uri must not contain a fragment",
			Status:      400,
		}
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme == "" || u.Hostname() == "" || u.Host == "" {
		return &OAuthError{
			Code:        errCodeInvalidClientMetadata,
			Description: "redirect_uri must be a valid URL with host",
			Status:      400,
		}
	}
	if !validRedirectCharacters(uri) || strings.HasSuffix(u.Host, ":") {
		return invalidClientMetadata("redirect_uri contains invalid characters")
	}
	if strings.ContainsAny(u.Host, "[]:") {
		// A colon in the hostname is only valid inside an IPv6 literal.
		host := u.Hostname()
		if strings.HasPrefix(u.Host, "[") {
			ip, parseErr := netip.ParseAddr(host)
			if parseErr != nil || !ip.Is6() {
				return invalidClientMetadata("redirect_uri has an invalid IP literal")
			}
		} else if strings.ContainsAny(host, "[]:") {
			return invalidClientMetadata("redirect_uri has an invalid host")
		}
	}
	if port := u.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 {
			return invalidClientMetadata("redirect_uri has an invalid port")
		}
	}
	if u.User != nil {
		return &OAuthError{
			Code:        errCodeInvalidClientMetadata,
			Description: "redirect_uri must not contain userinfo",
			Status:      400,
		}
	}
	scheme := strings.ToLower(u.Scheme)
	secure := scheme == "https" || (scheme == "http" && loopbackHosts[strings.ToLower(u.Hostname())])
	if !secure {
		return &OAuthError{
			Code:        errCodeInvalidClientMetadata,
			Description: "redirect_uri must be an HTTPS or loopback HTTP URL",
			Status:      400,
		}
	}
	if u.RawQuery != "" {
		params, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return &OAuthError{
				Code:        errCodeInvalidClientMetadata,
				Description: "redirect_uri contains malformed query string",
				Status:      400,
			}
		}
		for k, vals := range params {
			if len(vals) > 1 {
				return &OAuthError{
					Code:        errCodeInvalidClientMetadata,
					Description: "redirect_uri must not contain duplicate query parameters",
					Status:      400,
				}
			}
			if reservedRedirectParams[strings.ToLower(k)] {
				return &OAuthError{
					Code:        errCodeInvalidClientMetadata,
					Description: "redirect_uri must not contain reserved OAuth response parameters",
					Status:      400,
				}
			}
		}
	}
	return nil
}

func invalidClientMetadata(message string) *OAuthError {
	return &OAuthError{Code: errCodeInvalidClientMetadata, Description: message, Status: 400}
}

func validMetadataList(values []string, supported ...string) bool {
	if len(values) > len(supported) {
		return false
	}
	for i, value := range values {
		if !slices.Contains(supported, value) || slices.Contains(values[:i], value) {
			return false
		}
	}
	return true
}

func validateClientMetadata(meta ClientMetadata) error {
	if len(meta.RedirectURIs) < 1 || len(meta.RedirectURIs) > maxRedirectURIs {
		return &OAuthError{
			Code:        errCodeInvalidClientMetadata,
			Description: fmt.Sprintf("redirect_uris must list 1 to %d URIs", maxRedirectURIs),
			Status:      400,
		}
	}
	for i, uri := range meta.RedirectURIs {
		if slices.Contains(meta.RedirectURIs[:i], uri) {
			return invalidClientMetadata("redirect_uris must not contain duplicates")
		}
		if err := validateRedirectURI(uri); err != nil {
			return err
		}
	}
	if len(meta.ClientName) > maxClientNameLength {
		return &OAuthError{
			Code:        errCodeInvalidClientMetadata,
			Description: fmt.Sprintf("client_name must be at most %d characters", maxClientNameLength),
			Status:      400,
		}
	}
	switch meta.TokenEndpointAuthMethod {
	case "", "client_secret_post", "none":
	default:
		return invalidClientMetadata("unsupported token_endpoint_auth_method")
	}
	if !validMetadataList(meta.GrantTypes, grantAuthorizationCode, grantRefreshToken) {
		return invalidClientMetadata("grant_types must list supported grant types without duplicates")
	}
	if !validMetadataList(meta.ResponseTypes, "code") {
		return invalidClientMetadata("response_types must list supported response types without duplicates")
	}
	return nil
}

// RegisterClient validates metadata and returns a stateless signed client registration.
func (p *Provider) RegisterClient(meta ClientMetadata) (*ClientInfo, error) {
	if err := validateClientMetadata(meta); err != nil {
		return nil, err
	}
	authMethod := "client_secret_post"
	if meta.TokenEndpointAuthMethod == "none" {
		authMethod = "none"
	}
	data := map[string]any{
		"redirect_uris":              meta.RedirectURIs,
		"token_endpoint_auth_method": authMethod,
	}
	if meta.ClientName != "" {
		data["client_name"] = meta.ClientName
	}
	if len(meta.GrantTypes) != 0 {
		data["grant_types"] = meta.GrantTypes
	}
	if len(meta.ResponseTypes) != 0 {
		data["response_types"] = meta.ResponseTypes
	}
	clientID := Sign(TokenClient, data, p.Key, nil)
	info := p.buildClientInfo(clientID, meta.RedirectURIs, meta.ClientName, authMethod)
	info.GrantTypes = registrationDefaults(meta.GrantTypes, grantAuthorizationCode, grantRefreshToken)
	info.ResponseTypes = registrationDefaults(meta.ResponseTypes, "code")
	return info, nil
}

func registrationDefaults(values []string, defaults ...string) []string {
	if len(values) == 0 {
		return defaults
	}
	return slices.Clone(values)
}

func registrationStrings(value any) []string {
	raw, _ := value.([]any)
	values := make([]string, 0, len(raw))
	for _, entry := range raw {
		if str, ok := entry.(string); ok {
			values = append(values, str)
		}
	}
	return values
}

// GetClient verifies a stateless client_id and reconstructs its ClientInfo.
func (p *Provider) GetClient(clientID string) (*ClientInfo, bool) {
	data, ok := Verify(TokenClient, clientID, p.Key)
	if !ok {
		return nil, false
	}
	uris := registrationStrings(data["redirect_uris"])
	clientName, _ := data["client_name"].(string)
	authMethod, _ := data["token_endpoint_auth_method"].(string)
	info := p.buildClientInfo(clientID, uris, clientName, authMethod)
	// Older registrations did not store these arrays and could use both grants.
	info.GrantTypes = registrationDefaults(registrationStrings(data["grant_types"]), grantAuthorizationCode, grantRefreshToken)
	info.ResponseTypes = registrationDefaults(registrationStrings(data["response_types"]), "code")
	return info, true
}

func randomHandle(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

// StorePendingRequest saves req under a fresh opaque handle in a bounded map.
// Expired entries are pruned before enforcing maxPendingRequests.
func (p *Provider) StorePendingRequest(req PendingRequest) (string, time.Time, error) {
	if len(req.State) > maxStateLength {
		return "", time.Time{}, &OAuthError{
			Code:        errCodeInvalidRequest,
			Description: "state parameter is too long",
			Status:      400,
		}
	}

	p.pendingMu.Lock()
	defer p.pendingMu.Unlock()

	now := time.Now()
	if len(p.pendingRequests) >= maxPendingRequests {
		p.sweepExpiredPendingLocked(now)
		if len(p.pendingRequests) >= maxPendingRequests {
			return "", time.Time{}, &OAuthError{
				Code:        "temporarily_unavailable",
				Description: "Too many pending authorization requests",
				Status:      503,
			}
		}
	}

	handle := randomHandle(32)
	exp := now.Add(pendingTTL)
	p.pendingRequests[handle] = pendingEntry{
		req:       req.clone(),
		expiresAt: exp,
	}
	return handle, exp, nil
}

// SweepExpiredPending removes expired pending requests. Safe to run periodically.
func (p *Provider) SweepExpiredPending() int {
	p.pendingMu.Lock()
	defer p.pendingMu.Unlock()
	return p.sweepExpiredPendingLocked(time.Now())
}

func (p *Provider) sweepExpiredPendingLocked(now time.Time) int {
	removed := 0
	for k, e := range p.pendingRequests {
		if !e.expiresAt.After(now) {
			delete(p.pendingRequests, k)
			removed++
		}
	}
	return removed
}

// PeekPendingRequest returns a value copy of the pending request if it exists
// and has not expired. Does not consume it.
func (p *Provider) PeekPendingRequest(handle string) (PendingRequest, time.Time, bool) {
	if handle == "" {
		return PendingRequest{}, time.Time{}, false
	}
	p.pendingMu.Lock()
	defer p.pendingMu.Unlock()
	entry, ok := p.pendingRequests[handle]
	if !ok {
		return PendingRequest{}, time.Time{}, false
	}
	if !entry.expiresAt.After(time.Now()) {
		delete(p.pendingRequests, handle)
		return PendingRequest{}, time.Time{}, false
	}
	return entry.req.clone(), entry.expiresAt, true
}

// bindConsentNonce gives repeated reads in the same authenticated session
// the same consent nonce for the lifetime of a pending request.
func (p *Provider) bindConsentNonce(handle string, userID uuid.UUID, session string) (string, bool) {
	if handle == "" || userID == uuid.Nil || session == "" {
		return "", false
	}
	p.pendingMu.Lock()
	defer p.pendingMu.Unlock()
	entry, ok := p.pendingRequests[handle]
	if !ok || !entry.expiresAt.After(time.Now()) {
		if ok {
			delete(p.pendingRequests, handle)
		}
		return "", false
	}
	if entry.consentNonce != "" && entry.consentUserID == userID && entry.consentSession == session {
		return entry.consentNonce, true
	}
	if entry.approving {
		return "", false
	}
	nonce := randomHandle(24)
	entry.consentNonce = nonce
	entry.consentUserID = userID
	entry.consentSession = session
	p.pendingRequests[handle] = entry
	return nonce, true
}

// approvePending reserves the authorized request until the grant is persisted.
// A persistence failure releases the reservation without extending its expiry.
func (p *Provider) approvePending(handle, nonce string, userID uuid.UUID, session string, persist func() error) (PendingRequest, bool, bool, error) {
	if handle == "" || nonce == "" || userID == uuid.Nil || session == "" {
		return PendingRequest{}, false, false, nil
	}
	p.pendingMu.Lock()
	entry, ok := p.pendingRequests[handle]
	if !ok || !entry.expiresAt.After(time.Now()) || entry.approving {
		p.pendingMu.Unlock()
		return PendingRequest{}, false, false, nil
	}
	if entry.consentNonce == "" || !SafeEqual(entry.consentNonce, nonce) || entry.consentUserID != userID || entry.consentSession != session {
		p.pendingMu.Unlock()
		return PendingRequest{}, true, false, nil
	}
	entry.approving = true
	p.pendingRequests[handle] = entry
	p.pendingMu.Unlock()

	var retry bool
	defer func() {
		p.pendingMu.Lock()
		defer p.pendingMu.Unlock()
		if !retry || !entry.expiresAt.After(time.Now()) {
			delete(p.pendingRequests, handle)
		} else {
			entry.approving = false
			p.pendingRequests[handle] = entry
		}
	}()
	// A panic leaves the grant write indeterminate. Discard that approval
	// rather than issuing a second grant for an uncertain result.
	err := persist()
	retry = err != nil
	return entry.req, true, true, err
}

// ConsumePendingRequest atomically removes and returns the pending request.
func (p *Provider) ConsumePendingRequest(handle string) (PendingRequest, bool) {
	if handle == "" {
		return PendingRequest{}, false
	}
	p.pendingMu.Lock()
	defer p.pendingMu.Unlock()
	entry, ok := p.pendingRequests[handle]
	if !ok || !entry.expiresAt.After(time.Now()) || entry.approving {
		return PendingRequest{}, false
	}
	delete(p.pendingRequests, handle)
	return entry.req, true
}

// IssueCode creates and stores a short-lived single-use authorization code bound
// to an authenticated Homebox session token.
func (p *Provider) IssueCode(req PendingRequest, hbToken string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for k, e := range p.codes {
		if !e.expiresAt.After(now) {
			delete(p.codes, k)
		}
	}
	code := randomHandle(32)
	p.codes[code] = codeEntry{
		PendingRequest: req.clone(),
		hbToken:        hbToken,
		expiresAt:      now.Add(codeTTL),
	}
	return code
}

func randomID() string {
	return randomHandle(12)
}

func (p *Provider) issueTokens(clientHash, resource, hbToken string, scopes []string) TokenResponse {
	accessTTL := accessTTLSeconds
	refreshTTL := refreshTTLSeconds
	scope := strings.Join(scopes, " ")
	return TokenResponse{
		TokenType:    "Bearer",
		ExpiresIn:    accessTTL,
		AccessToken:  Seal(TokenAccess, map[string]any{"client": clientHash, "resource": resource, "scope": scope, "hb": hbToken, "id": randomID()}, p.Key, &accessTTL),
		RefreshToken: Seal(TokenRefresh, map[string]any{"client": clientHash, "resource": resource, "scope": scope, "hb": hbToken, "id": randomID()}, p.Key, &refreshTTL),
		Scope:        scope,
	}
}

// validatePKCEChallenge checks RFC 7636 S256 canonical encoding: exact length
// 43 chars, decoding to exact 32 bytes, and identical canonical re-encoding
// (rejects CR/LF, whitespace, padding, and non-canonical trailing bits).
func validatePKCEChallenge(challenge string) bool {
	if len(challenge) != 43 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(challenge)
	if err != nil || len(raw) != 32 {
		return false
	}
	return base64.RawURLEncoding.EncodeToString(raw) == challenge
}

// validatePKCEVerifier checks RFC 7636 §4.1: 43..128 chars of unreserved alphabet.
func validatePKCEVerifier(verifier string) bool {
	if len(verifier) < minPKCEVerifierLen || len(verifier) > maxPKCEVerifierLen {
		return false
	}
	for i := range len(verifier) {
		c := verifier[i]
		isAlpha := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		isDigit := c >= '0' && c <= '9'
		isPunct := c == '-' || c == '.' || c == '_' || c == '~'
		if !isAlpha && !isDigit && !isPunct {
			return false
		}
	}
	return true
}

func verifyPKCES256(verifier, challenge string) bool {
	if !validatePKCEVerifier(verifier) || !validatePKCEChallenge(challenge) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return SafeEqual(computed, challenge)
}

// ExchangeAuthorizationCode redeems an authorization code with PKCE verification.
func (p *Provider) ExchangeAuthorizationCode(client *ClientInfo, code, codeVerifier, redirectURI, requestedResource string) (*TokenResponse, error) {
	p.mu.Lock()
	entry, ok := p.codes[code]
	if !ok || entry.ClientID != client.ClientID || !entry.expiresAt.After(time.Now()) {
		p.mu.Unlock()
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Invalid or expired authorization code", Status: 400}
	}
	if entry.RedirectURISupplied {
		if redirectURI == "" || redirectURI != entry.RedirectURI {
			p.mu.Unlock()
			return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "redirect_uri does not match the authorization request", Status: 400}
		}
	} else if redirectURI != "" && redirectURI != entry.RedirectURI {
		p.mu.Unlock()
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "redirect_uri does not match the authorization request", Status: 400}
	}
	resource := canonicalResource(entry.Resource)
	if resource == "" || (requestedResource != "" && canonicalResource(requestedResource) != resource) {
		p.mu.Unlock()
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Unknown resource", Status: 400}
	}
	if !verifyPKCES256(codeVerifier, entry.CodeChallenge) {
		p.mu.Unlock()
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Invalid code_verifier", Status: 400}
	}
	delete(p.codes, code)
	p.mu.Unlock()

	resp := p.issueTokens(p.clientHash(client.ClientID), resource, entry.hbToken, entry.Scopes)
	return &resp, nil
}

type refreshGrant struct {
	clientHash, resource, hbToken string
	scopes                        []string
}

func (p *Provider) openRefreshToken(client *ClientInfo, refreshToken, requestedResource string) (*refreshGrant, error) {
	grant, ok := Open(TokenRefresh, refreshToken, p.Key)
	if !ok {
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Invalid or expired refresh token", Status: 400}
	}
	gc, _ := grant["client"].(string)
	gr, _ := grant["resource"].(string)
	gr = canonicalResource(gr)
	hb, _ := grant["hb"].(string)
	rawScope, _ := grant["scope"].(string)
	scopes, validScopes := parseTokenScopes(rawScope)
	if gc != p.clientHash(client.ClientID) || hb == "" || gr == "" || !validScopes {
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Invalid or expired refresh token", Status: 400}
	}
	if requestedResource != "" && canonicalResource(requestedResource) != gr {
		return nil, &OAuthError{Code: errCodeInvalidGrant, Description: "Unknown resource", Status: 400}
	}
	return &refreshGrant{clientHash: gc, resource: gr, hbToken: hb, scopes: scopes}, nil
}

// RefreshSessionToken returns the Homebox session wrapped by a valid refresh
// token, so the caller can check it is still alive before exchanging.
func (p *Provider) RefreshSessionToken(client *ClientInfo, refreshToken, requestedResource string) (string, error) {
	grant, err := p.openRefreshToken(client, refreshToken, requestedResource)
	if err != nil {
		return "", err
	}
	return grant.hbToken, nil
}

// ExchangeRefreshToken validates a sealed refresh token and mints a fresh pair.
func (p *Provider) ExchangeRefreshToken(client *ClientInfo, refreshToken, requestedResource string) (*TokenResponse, error) {
	grant, err := p.openRefreshToken(client, refreshToken, requestedResource)
	if err != nil {
		return nil, err
	}
	resp := p.issueTokens(grant.clientHash, grant.resource, grant.hbToken, grant.scopes)
	return &resp, nil
}

// VerifyAccessToken decrypts and validates a bearer OAuth access token.
// The token's resource claim must match a valid expected resource.
func (p *Provider) VerifyAccessToken(token, expectedResource string) (*AuthInfo, error) {
	grant, ok := Open(TokenAccess, token, p.Key)
	if !ok {
		return nil, &OAuthError{Code: "invalid_token", Description: "Invalid or expired access token", Status: 401}
	}
	gr, _ := grant["resource"].(string)
	hb, _ := grant["hb"].(string)
	rawScope, _ := grant["scope"].(string)
	scopes, validScopes := parseTokenScopes(rawScope)
	if hb == "" || gr == "" || !validScopes {
		return nil, &OAuthError{Code: "invalid_token", Description: "Invalid or expired access token", Status: 401}
	}
	if expected := canonicalResource(expectedResource); expected == "" || canonicalResource(gr) != expected {
		return nil, &OAuthError{Code: "invalid_token", Description: "Invalid or expired access token", Status: 401}
	}
	cid, _ := grant["client"].(string)
	exp, hasExpiry := grant["exp"].(float64)
	if strings.TrimSpace(cid) == "" || !hasExpiry {
		return nil, &OAuthError{Code: "invalid_token", Description: "Invalid or expired access token", Status: 401}
	}
	// Open has already validated the required whole-second expiration.
	return &AuthInfo{
		HomeboxToken: hb,
		ClientID:     cid,
		Resource:     gr,
		Scopes:       scopes,
		ExpiresAt:    int64(exp),
	}, nil
}

// ExtractBearerToken parses an Authorization header value for a Bearer token.
func ExtractBearerToken(header string) string {
	parts := strings.Fields(header)
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}

// AsOAuthError returns err as *OAuthError if it is one.
func AsOAuthError(err error) (*OAuthError, bool) {
	var oe *OAuthError
	if errors.As(err, &oe) {
		return oe, true
	}
	return nil, false
}
