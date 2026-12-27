package providers

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Derive a domain-separated flow authentication key from the deployment's
// stable server secret. Development without a configured secret uses an
// ephemeral random key, so restarts invalidate outstanding flows rather than
// accepting unsigned or predictable state.
func newOIDCFlowKey(secret string) ([]byte, error) {
	if secret == "" {
		key := make([]byte, sha256.Size)
		_, err := rand.Read(key)
		return key, err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("homebox/oidc-flow/v1"))
	return mac.Sum(nil), nil
}

func linkCookieValue(r *http.Request) string {
	c, err := r.Cookie(oidcLinkCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

func (p *OIDCProvider) flowMAC(state, nonce, pkce string, uid uuid.UUID) []byte {
	mac := hmac.New(sha256.New, p.flowKey)
	_, _ = mac.Write([]byte(strings.Join([]string{state, nonce, pkce, uid.String()}, "\x00")))
	return mac.Sum(nil)
}

// The public state includes a random nonce, purpose, expiration and a MAC;
// the account UID stays in its HttpOnly cookie and is covered by the MAC,
// together with the nonce and PKCE verifier. A login flow cannot be promoted
// to a link flow, and pieces of different transactions cannot be mixed.
func (p *OIDCProvider) signFlowState(random, nonce, pkce string, uid uuid.UUID, expires time.Time) string {
	purpose := "login"
	if uid != uuid.Nil {
		purpose = "link"
	}
	state := strings.Join([]string{random, purpose, strconv.FormatInt(expires.UnixMilli(), 10)}, ".")
	return state + "." + base64.RawURLEncoding.EncodeToString(p.flowMAC(state, nonce, pkce, uid))
}

func (p *OIDCProvider) verifyFlowState(state, nonce, pkce, linkUID string) (uuid.UUID, bool) {
	if len(p.flowKey) == 0 || nonce == "" || pkce == "" {
		return uuid.Nil, false
	}
	parts := strings.Split(state, ".")
	if len(parts) != 4 || parts[0] == "" {
		return uuid.Nil, false
	}
	expires, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || expires <= time.Now().UnixMilli() {
		return uuid.Nil, false
	}
	uid := uuid.Nil
	switch parts[1] {
	case "login":
		// Ignore a stray legacy or forged link cookie on a signed login flow.
	case "link":
		uid, err = uuid.Parse(linkUID)
		if err != nil || uid == uuid.Nil {
			return uuid.Nil, false
		}
	default:
		return uuid.Nil, false
	}
	got, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil || !hmac.Equal(got, p.flowMAC(strings.Join(parts[:3], "."), nonce, pkce, uid)) {
		return uuid.Nil, false
	}
	return uid, true
}
