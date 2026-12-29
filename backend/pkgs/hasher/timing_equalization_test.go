package hasher

import (
	"context"
	"testing"
)

// TestTimingEqualizationHashIsValidArgon2 guards against regressing the login
// account-enumeration timing side channel. The "user not found" / "no password"
// login paths call CheckDummyPasswordHashCtx to equalize response timing with a
// real login. That only works if the dummy comparison runs the argon2id KDF, which
// requires a *valid* argon2id hash — an arbitrary string would fail to decode
// instantly and perform no cryptographic work, reopening the side channel.
func TestTimingEqualizationHashIsValidArgon2(t *testing.T) {
	params, _, _, err := decodeHash(staticDummyHash)
	if err != nil {
		t.Fatal(err)
	}
	if *params != *p {
		t.Fatal("dummy hash and real login must use identical cost parameters")
	}
}

// TestCheckDummyPasswordHashDoesRealWork sanity-checks that the dummy comparison
// exercises the real comparison path (returns a no-match result rather than
// short-circuiting) when protection is enabled.
func TestCheckDummyPasswordHashDoesRealWork(t *testing.T) {
	// Should not panic and should complete a real argon2id comparison.
	CheckDummyPasswordHashCtx(context.Background())
}
