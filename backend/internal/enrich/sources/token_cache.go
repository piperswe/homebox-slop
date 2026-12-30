package sources

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

type tokenKey struct {
	group              uuid.UUID
	source, generation string
}
type cachedToken struct {
	value   string
	expires time.Time
}

// TokenCache shares short-lived tokens across attempts on one runner.
// It never stores the client credentials used to obtain a token.
type TokenCache struct {
	mu     sync.Mutex
	tokens map[tokenKey]cachedToken
}

// Lookup leaves a minute for the request to complete before expiry.
func (c *TokenCache) Lookup(group uuid.UUID, source, generation string, now time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := tokenKey{group, source, generation}
	t := c.tokens[key]
	if !now.Add(time.Minute).Before(t.expires) {
		delete(c.tokens, key)
		return ""
	}
	return t.value
}

// Store replaces any older generation of this collection's source.
func (c *TokenCache) Store(group uuid.UUID, source, generation, value string, expires time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tokens == nil {
		c.tokens = make(map[tokenKey]cachedToken)
	}
	for k, t := range c.tokens {
		if (k.group == group && k.source == source) || time.Now().After(t.expires) {
			delete(c.tokens, k)
		}
	}
	c.tokens[tokenKey{group, source, generation}] = cachedToken{value, expires}
}
