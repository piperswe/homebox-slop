package config

import (
	"net/url"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveFileStorageOptions(t *testing.T) {
	want, err := filepath.Abs("directory with spaces")
	require.NoError(t, err)
	for _, conn := range []string{
		"file:///./directory%20with%20spaces?no_tmp_dir=true&metadata=skip",
		"file://./directory%20with%20spaces?no_tmp_dir=true&metadata=skip",
	} {
		bucket, directory, relative, err := ResolveFileStorage(conn)
		require.NoError(t, err)
		require.True(t, relative)
		require.Equal(t, want, directory)
		u, err := url.Parse(bucket)
		require.NoError(t, err)
		require.Equal(t, []string{"true"}, u.Query()["no_tmp_dir"])
		require.Equal(t, "skip", u.Query().Get("metadata"))
		require.NotContains(t, u.Path, "?")
	}
	bucket, _, relative, err := ResolveFileStorage("file:///./")
	require.NoError(t, err)
	require.True(t, relative)
	u, err := url.Parse(bucket)
	require.NoError(t, err)
	require.Equal(t, "true", u.Query().Get("no_tmp_dir"))

	const remote = "s3://example?region=us-west-2"
	bucket, dir, relative, err := ResolveFileStorage(remote)
	require.NoError(t, err)
	require.Equal(t, remote, bucket)
	require.Empty(t, dir)
	require.False(t, relative)
}
