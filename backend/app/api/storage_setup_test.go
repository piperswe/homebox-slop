package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
	_ "gocloud.dev/blob/fileblob"
)

func TestStorageDirKeepsFileURLQuerySeparate(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	var cfg config.Config
	cfg.Storage.ConnString = "file:///./fixture%20bucket?no_tmp_dir=true"
	cfg.Storage.PrefixPath = "data"
	require.NoError(t, setupStorageDir(&cfg))
	require.DirExists(t, filepath.Join(root, "fixture bucket", "data"))
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	conn, _, _, err := config.ResolveFileStorage(cfg.Storage.ConnString)
	require.NoError(t, err)
	ctx := context.Background()
	bucket, err := blob.OpenBucket(ctx, conn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = bucket.Close() })
	require.NoError(t, bucket.WriteAll(ctx, "data/test.txt", []byte("fixture"), nil))
	require.FileExists(t, filepath.Join(root, "fixture bucket", "data", "test.txt"))
}
