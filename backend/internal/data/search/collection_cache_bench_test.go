package search

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/pressly/goose/v3"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// BenchmarkCollectionPreparation compares the original per-request preparation
// with a warm revision-validated snapshot, using 1,000 synthetic inventory rows.
// It excludes provider inference and does not predict end-to-end latency.
func BenchmarkCollectionPreparation(b *testing.B) {
	db, err := sql.Open(config.DriverSqlite3, "file:"+b.Name()+"?mode=memory&cache=shared&_fk=1")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = db.Close() })
	fsys, err := migrations.Migrations(config.DriverSqlite3)
	if err != nil {
		b.Fatal(err)
	}
	goose.SetBaseFS(fsys)
	if err := goose.SetDialect(config.DriverSqlite3); err != nil {
		b.Fatal(err)
	}
	if err := goose.Up(db, config.DriverSqlite3); err != nil {
		b.Fatal(err)
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	ctx := context.Background()
	g := client.Group.Create().SetName("Synthetic collection").SaveX(ctx)
	kind := client.EntityType.Create().SetGroup(g).SetName("Equipment").SaveX(ctx)
	tag := client.Tag.Create().SetGroup(g).SetName("Photography").SaveX(ctx)
	rows := make([]*ent.EntityCreate, 1000)
	for i := range rows {
		rows[i] = client.Entity.Create().SetGroup(g).SetEntityType(kind).AddTag(tag).
			SetName(fmt.Sprintf("Synthetic camera %d", i)).SetDescription("Silver interchangeable lens camera with a weather resistant body").
			SetNotes("Synthetic local notes").SetManufacturer("Fixture optics")
	}
	for start := 0; start < len(rows); start += 100 {
		if _, err := client.Entity.CreateBulk(rows[start:min(start+100, len(rows))]...).Save(ctx); err != nil {
			b.Fatal(err)
		}
	}
	e := newEmbeddingEngineWithProvider(&fakeEmbedProvider{}, config.EmbeddingConf{Experimental: true}, client, nil, false)
	b.Cleanup(func() { _ = e.Close() })
	b.Run("rebuild", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := e.readCollection(ctx, g.ID); err != nil {
				b.Fatal(err)
			}
		}
	})
	if _, err := e.loadCollection(ctx, g.ID); err != nil {
		b.Fatal(err)
	}
	b.Run("warm_snapshot", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := e.loadCollection(ctx, g.ID); err != nil {
				b.Fatal(err)
			}
		}
	})
}
