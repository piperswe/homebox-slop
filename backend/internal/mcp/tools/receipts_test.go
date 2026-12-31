package tools

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"image"
	"image/png"
	"testing"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/ent/runtime"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

func TestReceiptsUploadTool_ReturnsDuplicateFlag(t *testing.T) {
	db, err := sql.Open("sqlite3", t.TempDir()+"/tools.db?_fk=1&_time_format=sqlite")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	fs, err := migrations.Migrations("sqlite3")
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect("sqlite3"))
	require.NoError(t, goose.Up(db, "sqlite3"))
	client := ent.NewClient(ent.Driver(entsql.OpenDB("sqlite3", db)))
	bus := eventbus.New()
	go func() { _ = bus.Run(t.Context()) }()
	r := repo.New(client, bus, config.Storage{PrefixPath: "/", ConnString: "file://" + t.TempDir()}, "mem://{{ .Topic }}", config.Thumbnail{}, nil)
	ctx := t.Context()
	group, err := r.Groups.GroupCreate(ctx, "Workshop", uuid.Nil)
	require.NoError(t, err)
	user, err := r.Users.Create(ctx, repo.UserCreate{Name: "Rey", Email: "rey@example.test", DefaultGroupID: group.ID, Password: new("fictional-password")})
	require.NoError(t, err)

	ctx = services.SetUserCtx(ctx, &user, "")
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	for _, tool := range receiptTools(&Env{Repos: r}) {
		if tool.Name != "receipts_upload" {
			continue
		}
		for _, duplicate := range []bool{false, true} {
			out, err := tool.Handler(ctx, map[string]any{attachmentFilenameKey: "file.png", "contentBase64": base64.StdEncoding.EncodeToString(b.Bytes())})
			require.NoError(t, err)
			require.Equal(t, duplicate, out.(map[string]any)["duplicate"])
		}
		return
	}
	t.Fatal("missing tool")
}
