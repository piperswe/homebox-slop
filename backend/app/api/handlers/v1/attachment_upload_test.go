package v1

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func TestAttachmentUploadLimits(t *testing.T) {
	const size = 5 << 20
	for _, tc := range []struct {
		name, query   string
		limit, length int64
		status        int
	}{
		{"large allowed", "", 5120, size, 0},
		{"exact", "", 5, size, 0},
		{"file too large", "", 5, size + 1, 413},
		{"request too large", "", 5, size + 1<<20, 413},
		{"bad query", "?x=%zz", 5, size, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			var body bytes.Buffer
			m := multipart.NewWriter(&body)
			part, err := m.CreateFormFile("file", "test.bin")
			require.NoError(t, err)
			_, err = part.Write(make([]byte, tc.length))
			require.NoError(t, err)
			require.NoError(t, m.WriteField("name", "test.bin"))
			require.NoError(t, m.Close())
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/attachments"+tc.query, &body)
			r.Header.Set("Content-Type", m.FormDataContentType())
			r.Body = http.MaxBytesReader(w, r.Body, (tc.limit+1)<<20)
			ctrl := V1Controller{maxParseMemory: 64, maxUploadSize: tc.limit}
			err = ctrl.HandleEntityAttachmentCreate()(w, r)
			if tc.status == 0 {
				// A missing route ID stops the handler after successful file validation.
				require.True(t, validate.IsInvalidRouteKeyError(err))
			} else {
				var re *validate.RequestError
				require.ErrorAs(t, err, &re)
				require.Equal(t, tc.status, re.Status)
			}
			if r.MultipartForm != nil {
				// An in-memory part would still be readable after RemoveAll.
				f, err := r.MultipartForm.File["file"][0].Open()
				if f != nil {
					_ = f.Close()
				}
				require.ErrorIs(t, err, os.ErrNotExist)
			}
			files, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Empty(t, files)
		})
	}
}
