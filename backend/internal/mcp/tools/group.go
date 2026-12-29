package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const currencyField = "currency"

func groupTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	return []ToolDef{
		{
			Name:        "group_get",
			Description: "Get details of the current group/collection.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.GroupByID(ctx, sc.GID)
			},
		},
		{
			Name:        "group_list_all",
			Description: "List all groups/collections accessible to the current user.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.GetAllGroups(ctx, sc.UID)
			},
		},
		{
			Name:        "group_create",
			Description: "Create a new group/collection owned by the current user.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name": propStr(""),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				name, _ := getString(args, "name")
				return env.Services.Group.CreateGroup(sc, name)
			},
		},
		{
			Name:        "group_update",
			Description: "Update collection name, currency, Cable Library or Garage preferences (owner only).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":                  propStr(""),
				currencyField:           propStr(""),
				"cablesEnabled":         propBool("Enable or hide Cable Library without deleting history"),
				"garageEnabled":         propBool("Enable or hide Garage without deleting history"),
				"garageTimeZone":        propStr("IANA time zone, for example America/Chicago"),
				"garageRemindersPaused": propBool("Pause or resume Garage reminders"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				upd := repo.GroupSettingsPatch{}
				if n, ok := getString(args, "name"); ok {
					upd.Name = &n
				}
				if c, ok := getString(args, currencyField); ok {
					if !env.Services.Currencies.IsSupported(c) {
						return nil, fmt.Errorf("currency %q is not supported", c)
					}
					upd.Currency = &c
				}
				if v, ok := getBool(args, "cablesEnabled"); ok {
					upd.CablesEnabled = &v
				}
				garage := &repo.GarageSettingsUpdate{}
				if v, ok := getBool(args, "garageEnabled"); ok {
					garage.Enabled = &v
				}
				if v, ok := getString(args, "garageTimeZone"); ok {
					garage.TimeZone = &v
				}
				if v, ok := getBool(args, "garageRemindersPaused"); ok {
					garage.RemindersPaused = &v
				}
				if garage.Enabled != nil || garage.TimeZone != nil || garage.RemindersPaused != nil {
					upd.Garage = garage
				}

				return env.Services.Group.PatchGroupSettings(sc, upd)
			},
		},
		{
			Name:        "group_delete",
			Description: "PERMANENTLY delete the current group/collection (owner only).",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				if err := env.Services.Group.EnsureCanDeleteGroup(sc); err != nil {
					return nil, err
				}
				if err := env.Services.Group.DeleteGroup(sc); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": sc.GID.String()}, nil
			},
		},
		{
			Name:        "group_statistics",
			Description: "Get summary statistics for the current group. totalItems and totalItemPrice cover owned item records: not archived, sold or disposed of. Each is valued at its estimatedMarketValue when present, otherwise its purchasePrice.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.StatsGroup(ctx, sc.GID)
			},
		},
		{
			Name:        "group_statistics_locations",
			Description: "Get the total value of owned items stored directly in each location (not archived, sold or disposed of; uses estimatedMarketValue when present, otherwise purchasePrice).",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.StatsLocationsByPurchasePrice(ctx, sc.GID)
			},
		},
		{
			Name:        "group_statistics_tags",
			Description: "Get the total value of owned items by tag (not archived, sold or disposed of; uses estimatedMarketValue when present, otherwise purchasePrice). An item counts under each of its tags.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.StatsTagsByPurchasePrice(ctx, sc.GID)
			},
		},
		{
			Name:        "group_statistics_purchase_price",
			Description: "Get what the items owned today add up to over time, by when each was added (not archived, sold or disposed of; uses estimatedMarketValue when present, otherwise purchasePrice).",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"start": propStr("Optional RFC3339 instant or YYYY-MM-DD UTC start day"),
				"end":   propStr("Optional exclusive RFC3339 instant or inclusive YYYY-MM-DD UTC end day"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				// Same calendar-date semantics and defaults as the HTTP report,
				// while preserving the MCP tool's exact timestamp support.
				startText, _ := getString(args, "start")
				endText, _ := getString(args, "end")
				start, end, err := repo.PurchasePriceRange(startText, endText, time.Now(), true)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.StatsPurchasePrice(ctx, sc.GID, start, end)
			},
		},
		{
			Name:        "group_member_remove",
			Description: "Remove a member from the current group (owner only).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"userId": propSafeID(""),
			}, "userId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				uid, err := requireUUID(args, "userId")
				if err != nil {
					return nil, err
				}
				if err := env.Services.Group.RemoveMember(sc, uid); err != nil {
					return nil, err
				}
				return map[string]any{"removed": true, "userId": uid.String()}, nil
			},
		},
		{
			Name:        "group_invitations_list",
			Description: "List invitations for the current group.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Groups.InvitationGetAll(ctx, sc.GID)
			},
		},
		{
			Name:        "group_invitations_create",
			Description: "Create a group invitation token (owner only).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"uses":      propInt("Number of allowed uses", intPtr(1), intPtr(100)),
				"expiresAt": propStr("Optional RFC3339 expiration timestamp (defaults to 24 hours)"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				uses := 1
				if u, ok := getInt(args, "uses"); ok && u > 0 {
					uses = min(u, 100)
				}
				expiresAt, err := timeArg(args, "expiresAt", time.Now().Add(24*time.Hour))
				if err != nil {
					return nil, err
				}
				inv, rawToken, err := env.Services.Group.NewInvitation(sc, uses, expiresAt)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"invitation": inv,
					"token":      rawToken,
				}, nil
			},
		},
		{
			Name:        "group_invitations_delete",
			Description: "Delete a group invitation by ID (owner only).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID(""),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				if err := env.Services.Group.DeleteInvitation(sc, id); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
		{
			Name:        "group_invitations_accept",
			Description: "Accept a group invitation token as the current user.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"token": propStr(""),
			}, "token"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				token, _ := getString(args, "token")
				return env.Services.Group.AcceptInvitation(sc, token)
			},
		},
	}
}
