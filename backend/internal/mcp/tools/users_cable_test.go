package tools

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

func TestAccountUpdateRequiresInteractiveSession(t *testing.T) {
	ctx := services.SetUserCtx(context.Background(), &repo.UserOut{Email: "owner@example.test"}, "")
	for _, tool := range userTools(&Env{}) {
		if tool.Name != "users_self_update" {
			continue
		}
		for name, restricted := range map[string]context.Context{
			"static key":      services.SetAPIKeyAuth(ctx),
			"delegated grant": oauth.WithGrantScopes(ctx, []string{oauth.ScopeAccountWrite}),
		} {
			t.Run(name, func(t *testing.T) {
				_, err := tool.Handler(restricted, map[string]any{"email": "new@example.test"})
				require.ErrorContains(t, err, "interactive session")
			})
		}
		return
	}
	t.Fatal("missing users_self_update")
}
