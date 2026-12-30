package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"
)

func TestExportDownloadUsesOnlyCanonicalCollectionArtifact(t *testing.T) {
	a, router, token, _ := newFullPasskeyTestRouter(t, nil)
	ctx := t.Context()
	user, err := a.services.User.GetSelf(ctx, token.Raw)
	require.NoError(t, err)
	gid := user.DefaultGroupID
	exp, err := a.repos.Exports.Create(ctx, gid)
	require.NoError(t, err)
	artifact := gid.String() + "/exports/" + exp.ID.String() + ".zip"
	require.NoError(t, a.repos.Exports.ClaimCollectionExport(ctx, gid, exp.ID, artifact))
	bucket, err := blob.OpenBucket(ctx, a.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { require.NoError(t, bucket.Close()) }()
	payload := []byte("synthetic archive bytes")
	require.NoError(t, bucket.WriteAll(ctx, a.repos.Attachments.GetFullPath(artifact), payload, nil))
	require.NoError(t, a.repos.Exports.SetCompleted(ctx, gid, exp.ID, artifact, int64(len(payload))))

	download := func() *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/group/exports/"+exp.ID.String()+"/download", nil)
		req.Header.Set("Authorization", "Bearer "+token.Raw)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	good := download()
	require.Equal(t, http.StatusOK, good.Code, good.Body.String())
	require.Equal(t, payload, good.Body.Bytes())

	for _, incorrect := range []string{gid.String() + "/exports/./archive.zip", gid.String() + "/exports/..", "different/exports/archive.zip"} {
		require.NoError(t, a.db.Export.UpdateOneID(exp.ID).SetArtifactPath(incorrect).Exec(ctx))
		bad := download()
		require.Equal(t, http.StatusForbidden, bad.Code)
		require.Contains(t, bad.Body.String(), "this backup does not belong to the collection")
	}
}
