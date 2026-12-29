package tools

import (
	"context"
	"errors"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

func userTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "users_self_get",
			Description: "Get the profile of the currently authenticated Homebox user.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				return sc.User, nil
			},
		},
		{
			Name:        "users_self_update",
			Description: "Update the current user’s name or email from an interactive session.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":  propStr(""),
				"email": propStr(""),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				if _, delegated := oauth.GrantScopesFromContext(ctx); delegated || services.IsAPIKeyAuth(ctx) {
					return nil, errors.New("an interactive session is required to update account details")
				}
				var upd repo.UserPatch
				if n, ok := getString(args, "name"); ok {
					n = strings.TrimSpace(n)
					if n == "" {
						return nil, NewStructuredError(errCodeValidation, "name is required")
					}
					upd.Name = &n
				}
				if e, ok := getString(args, "email"); ok {
					upd.Email = &e
				}
				return env.Services.User.PatchSelf(ctx, sc.UID, upd)
			},
		},
		{
			Name:        "users_self_delete",
			Description: "PERMANENTLY delete the currently authenticated user's account and all their data. Irreversible — only use when explicitly confirmed.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				if _, delegated := oauth.GrantScopesFromContext(ctx); delegated || services.IsAPIKeyAuth(ctx) {
					return nil, errors.New("an interactive session is required")
				}
				if env.Config.Demo {
					return nil, errors.New("deleting accounts is disabled in demo mode")
				}
				if err := env.Services.User.DeleteSelf(ctx, sc.UID); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": sc.UID.String()}, nil
			},
		},
		{
			Name:        "users_change_password",
			Description: "Change the currently authenticated user's password.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"current": propStr(""),
				"new":     propStr(""),
			}, "current", "new"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				if _, delegated := oauth.GrantScopesFromContext(ctx); delegated || services.IsAPIKeyAuth(ctx) {
					return nil, errors.New("an interactive session is required")
				}
				if env.Config.Demo {
					return nil, errors.New("changing passwords is disabled in demo mode")
				}
				current, _ := getString(args, "current")
				next, _ := getString(args, "new")
				if current == "" || next == "" {
					return nil, errors.New("current and new passwords are required")
				}
				if err := env.Services.User.ChangePasswordChecked(sc, current, next); err != nil {
					return nil, err
				}
				return map[string]any{resUpdated: true}, nil
			},
		},
		{
			Name:        "users_register",
			Description: "Register a new Homebox user account. Supply a group invitation token if open registration is disabled.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":     propStr(""),
				"email":    propStr(""),
				"password": propStr(""),
				"token":    propStr("Group invitation token"),
			}, "name", "email", "password"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				if _, err := denyWorkloadIdentity(ctx); err != nil {
					return nil, err
				}
				if !env.Config.AllowLocalLogin {
					return nil, errors.New("local login is not enabled")
				}
				if attempt := env.Config.RegisterAttempt; attempt != nil {
					if err := attempt(ctx); err != nil {
						return nil, err
					}
				}
				var reg services.UserRegistration
				if err := decodeInto(args, &reg); err != nil {
					return nil, err
				}
				// An invitation is enough to join even when open registration is off.
				if !env.Config.AllowRegistration && reg.GroupToken == "" {
					return nil, errors.New("user registration is disabled on this instance")
				}
				reg.Name = strings.TrimSpace(reg.Name)
				if reg.Name == "" {
					return nil, NewStructuredError(errCodeValidation, "name is required")
				}
				return env.Services.User.RegisterUser(ctx, reg)
			},
		},
	}
}
