package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

func TestStartupCredentialValidation(t *testing.T) {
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
		{name: "missing production demo password", mode: config.ModeProduction, demo: true, pepper: "unique-fixture-not-a-production-secret", wantErr: demoPasswordEnv},
		{name: "default production demo password", mode: config.ModeProduction, demo: true, pepper: "unique-fixture-not-a-production-secret", password: demoPasswordDefault, wantErr: demoPasswordEnv},
		{name: "short production demo password", mode: config.ModeProduction, demo: true, pepper: "unique-fixture-not-a-production-secret", password: "short", wantErr: demoPasswordEnv},
		{name: "production demo valid", mode: config.ModeProduction, demo: true, pepper: "unique-fixture-not-a-production-secret", password: "valid long demo password"},
		{name: "development demo valid", mode: config.ModeDevelopment, demo: true, pepper: "unique-fixture-not-a-production-secret"},
		{name: "no demo", mode: config.ModeProduction, pepper: "unique-fixture-not-a-production-secret"},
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
	require.NoError(t, a.ensureProductionDemoPassword(ctx))
	_, err = a.services.User.GetSelf(ctx, old.Raw)
	require.Error(t, err)
	_, err = a.services.User.Login(ctx, demoUserEmail, demoPasswordDefault, false)
	require.Error(t, err)
	_, err = a.services.User.Login(ctx, demoUserEmail, nextPassword, false)
	require.NoError(t, err)
}
