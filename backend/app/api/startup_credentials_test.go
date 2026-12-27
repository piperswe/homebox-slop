package main

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

func TestStartupCredentialValidation(t *testing.T) {
	const fixturePepper = "unique-fixture-not-a-production-secret"
	for _, tc := range []struct {
		name     string
		mode     string
		pepper   string
		demo     bool
		password string
		wantErr  string
	}{
		{name: "missing pepper", mode: config.ModeProduction, wantErr: "api_key_pepper"},
		{name: "published pepper", mode: config.ModeProduction, pepper: legacyDevPepper, wantErr: "api_key_pepper"},
		{name: "published development pepper", mode: config.ModeDevelopment, pepper: legacyDevPepper, wantErr: "api_key_pepper"},
		{name: "missing production demo password", mode: config.ModeProduction, demo: true, pepper: fixturePepper, wantErr: demoPasswordEnv},
		{name: "default production demo password", mode: config.ModeProduction, demo: true, pepper: fixturePepper, password: demoPasswordDefault, wantErr: demoPasswordEnv},
		{name: "short production demo password", mode: config.ModeProduction, demo: true, pepper: fixturePepper, password: "short", wantErr: demoPasswordEnv},
		{name: "production demo valid", mode: config.ModeProduction, demo: true, pepper: fixturePepper, password: "valid long demo password"},
		{name: "development demo valid", mode: config.ModeDevelopment, demo: true, pepper: fixturePepper},
		{name: "no demo", mode: config.ModeProduction, pepper: fixturePepper},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(demoPasswordEnv, tc.password)
			cfg := &config.Config{Mode: tc.mode, Demo: tc.demo, Auth: config.AuthConfig{APIKeyPepper: tc.pepper}}
			err := validateStartupCredentials(cfg)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.ErrorContains(t, run(cfg), tc.wantErr, "startup rejects the config before creating services")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestExistingProductionDemoAccountRotatesPasswordAndSessions(t *testing.T) {
	a, tokens := newAuthTestApp(t)
	ctx := context.Background()
	usr, err := a.services.User.GetSelf(ctx, tokens.Raw)
	require.NoError(t, err)
	oldHash, err := hasher.HashPassword(demoPasswordDefault)
	require.NoError(t, err)
	_, err = a.repos.Users.Create(ctx, repo.UserCreate{
		Name: "Demo", Email: demoUserEmail, Password: &oldHash, DefaultGroupID: usr.DefaultGroupID,
	})
	require.NoError(t, err)
	old, err := a.services.User.Login(ctx, demoUserEmail, demoPasswordDefault, false)
	require.NoError(t, err)

	const nextPassword = "valid long demo password"
	t.Setenv(demoPasswordEnv, nextPassword)
	injected := errors.New("fixture token revocation failed")
	failDelete := true
	a.db.AuthTokens.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			if failDelete && mutation.Op().Is(ent.OpDelete) {
				return nil, injected
			}
			return next.Mutate(ctx, mutation)
		})
	})
	require.ErrorIs(t, a.ensureProductionDemoPassword(ctx), injected)
	// Both the password and old session must be unchanged after revocation
	// fails; a subsequent startup can then retry the entire rotation.
	persisted, err := a.repos.Users.GetOneEmailNoEdges(ctx, demoUserEmail)
	require.NoError(t, err)
	require.Equal(t, oldHash, persisted.PasswordHash)
	_, err = a.services.User.GetSelf(ctx, old.Raw)
	require.NoError(t, err)

	failDelete = false
	require.NoError(t, a.ensureProductionDemoPassword(ctx))
	_, err = a.services.User.GetSelf(ctx, old.Raw)
	require.Error(t, err)
	_, err = a.services.User.Login(ctx, demoUserEmail, demoPasswordDefault, false)
	require.Error(t, err)
	_, err = a.services.User.Login(ctx, demoUserEmail, nextPassword, false)
	require.NoError(t, err)
}
