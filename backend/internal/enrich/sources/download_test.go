package sources

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"codeberg.org/go-pdf/fpdf"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

const fileURL = "https://files.example.com/manual.pdf"

var trusted = []string{"example.com"}

type fixtureTransport struct{ server *httptest.Server }

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	local := r.Clone(r.Context())
	local.URL.Scheme = "http"
	local.URL.Host = f.server.Listener.Addr().String()
	resp, err := f.server.Client().Transport.RoundTrip(local)
	if resp != nil {
		resp.Request = r
	}
	return resp, err
}
func fixtureContext(t *testing.T, h http.HandlerFunc) context.Context {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return context.WithValue(t.Context(), TestTransportKey{}, fixtureTransport{s})
}
func staging(t *testing.T, h http.HandlerFunc, maxFile, maxTotal int64) (*Stager, context.Context) {
	c := localClient(NewGuard("PRIVATE123", "", "", "", nil, nil))
	s := NewStager(t.TempDir(), c, NewReader(c, nil), maxFile, maxTotal)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	return s, fixtureContext(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	})
}
func bodyHandler(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }
}
func TestHostAllowed(t *testing.T) {
	for _, host := range []string{"support.sony.com", "SONY.com", "Sony.com."} {
		require.True(t, HostAllowed(host, []string{"sony.com"}))
	}
	for _, host := range []string{"notsony.com", "sony.com.evil.test"} {
		require.False(t, HostAllowed(host, []string{"sony.com"}))
	}
}
func TestDownload_RejectsOtherHost(t *testing.T) {
	s, ctx := staging(t, bodyHandler("bad"), 0, 0)
	_, err := s.Download(ctx, fileURL, "pdf", nil)
	require.ErrorIs(t, err, ErrHostNotAllowed)
	code, ok := s.Refused(fileURL)
	require.True(t, ok)
	require.Equal(t, "files.example.com is not one of the collection's trusted download sites", code.Sentence("files.example.com"))
}
func TestDownload_RefusedHostMakesNoRequest(t *testing.T) {
	s, _ := staging(t, nil, 0, 0)
	ctx := fixtureContext(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	_, err := s.Download(ctx, fileURL, "pdf", nil)
	require.ErrorIs(t, err, ErrHostNotAllowed)
	for _, host := range []string{"127.0.0.1", "[::1]", "printer.lan", "localhost", "printer", "a.local", "a.internal", "a.invalid", "a.test"} {
		raw := "http://" + host + "/a.pdf"
		_, err = s.Download(ctx, raw, "pdf", nil)
		require.ErrorIs(t, err, httputil.ErrDestination)
		_, ok := s.Refused(raw)
		require.False(t, ok)
	}
}
func TestDownload_PublicHosts(t *testing.T) {
	s, ctx := staging(t, bodyHandler("%PDF-test"), 0, 0)
	for _, host := range []string{"www.ck", "FILES.EXAMPLE.COM", "d123.cloudfront.net", "vendor.github.io", "downloads.s3.amazonaws.com"} {
		_, err := s.Download(ctx, "https://"+host+"/a.pdf", "pdf", []string{host})
		require.NoError(t, err)
	}
}
func TestDownload_RejectsRedirectOffDomain(t *testing.T) {
	s, ctx := staging(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://other.org/a", http.StatusFound)
	}, 0, 0)
	_, err := s.Download(ctx, fileURL, "pdf", trusted)
	require.ErrorIs(t, err, ErrHostNotAllowed)
}
func TestStream_ChecksEveryHop(t *testing.T) {
	ctx := fixtureContext(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/manual.pdf" {
			t.Error("second request")
		}
		http.Redirect(w, r, "https://other.org/a", http.StatusFound)
	})
	req, _ := http.NewRequestWithContext(ctx, "GET", fileURL, nil)
	var hops []string
	//nolint:bodyclose // Stream closes the body on every path.
	_, _, err := localClient(Guard{}).Stream("download", req, func(_ context.Context, u *url.URL) error {
		hops = append(hops, u.Host)
		if !HostAllowed(u.Host, trusted) {
			return ErrHostNotAllowed
		}
		return nil
	}, io.Discard, 5)
	require.ErrorIs(t, err, ErrHostNotAllowed)
	require.Equal(t, []string{"files.example.com", "other.org"}, hops)
}
func TestDownload_RobotsRefusalIsRecorded(t *testing.T) {
	s, _ := staging(t, nil, 0, 0)
	ctx := fixtureContext(t, bodyHandler("User-agent: *\nDisallow: /\n"))
	_, err := s.Download(ctx, fileURL, "pdf", trusted)
	require.ErrorIs(t, err, ErrRobots)
	code, ok := s.Refused(fileURL)
	require.True(t, ok)
	require.Equal(t, Refusal("robots"), code)
}
func TestDownload_RobotsRedirectOffHostMakesNoSecondRequest(t *testing.T) {
	c := localClient(Guard{})
	reader := NewReader(c, nil)
	u, _ := url.Parse(fileURL)
	require.NoError(t, reader.allowed(fixtureContext(t, bodyHandler("User-agent: *\nAllow: /\n")), u))
	s := NewStager(t.TempDir(), c, reader, 0, 0)
	ctx := fixtureContext(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "files.example.com" || r.URL.Path != "/robots.txt" {
			t.Error("unexpected request")
			return
		}
		http.Redirect(w, r, "https://other.example.com/robots.txt", http.StatusFound)
	})
	_, err := s.Download(ctx, fileURL, "pdf", trusted)
	require.ErrorIs(t, err, ErrRobots)
}
func TestDownload_RejectsHTMLAndLoginPage(t *testing.T) {
	for _, body := range []string{"<html>login", " <!DOCTYPE HTML>", "not html"} {
		s, ctx := staging(t, func(w http.ResponseWriter, _ *http.Request) {
			if body == "not html" {
				w.Header().Set("Content-Type", "text/html; charset=UTF-8")
			} else {
				w.Header().Set("Content-Type", "application/pdf")
			}
			_, _ = io.WriteString(w, body)
		}, 0, 0)
		_, err := s.Download(ctx, fileURL, "pdf", trusted)
		require.ErrorIs(t, err, ErrNotAFile)
	}
}
func TestDownload_ErrorBodyWithFirmwareExtensionIsRefused(t *testing.T) {
	for _, status := range []int{401, 403, 404, 500, 206} {
		s, ctx := staging(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status); _, _ = io.WriteString(w, "oops") }, 0, 0)
		raw := fileURL + ".bin"
		_, err := s.Download(ctx, raw, firmwareKind, trusted)
		require.Error(t, err)
		code, _ := s.Refused(raw)
		if status == 401 || status == 403 {
			require.Equal(t, Refusal("sign_in"), code)
		} else {
			require.Equal(t, Refusal("failed"), code)
		}
	}
}
func TestDownload_ShortBodyIsRefused(t *testing.T) {
	s, ctx := staging(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "90")
		_, _ = io.WriteString(w, "%PDF-")
	}, 0, 0)
	_, err := s.Download(ctx, fileURL, "pdf", trusted)
	require.Error(t, err)
	code, _ := s.Refused(fileURL)
	require.Equal(t, Refusal("failed"), code)
}
func TestDownload_RejectsWrongType(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	_, err := z.Create("../../escape")
	require.NoError(t, err)
	require.NoError(t, z.Close())
	s, ctx := staging(t, bodyHandler(b.String()), 0, 0)
	_, err = s.Download(ctx, fileURL, "pdf", trusted)
	require.ErrorIs(t, err, ErrWrongType)
	f, err := s.Download(ctx, fileURL, installerKind, trusted)
	require.NoError(t, err)
	require.Equal(t, archiveKind, f.Kind)
}
func TestDownload_DamagedZip(t *testing.T) {
	s, ctx := staging(t, bodyHandler("PK\x03\x04bad"), 0, 0)
	_, err := s.Download(ctx, fileURL, archiveKind, trusted)
	require.ErrorIs(t, err, ErrDamaged)
}
func TestDownload_TooLargeByHeaderAndByStream(t *testing.T) {
	for _, flush := range []bool{true, false} {
		s, ctx := staging(t, func(w http.ResponseWriter, _ *http.Request) {
			if flush {
				w.(http.Flusher).Flush()
			}
			_, _ = io.WriteString(w, "123456")
		}, 5, 0)
		_, err := s.Download(ctx, fileURL, "text", trusted)
		require.ErrorIs(t, err, ErrTooLarge)
		entries, err := os.ReadDir(s.dir)
		require.NoError(t, err)
		require.Empty(t, entries)
	}
}
func TestDownload_CountAndTotalCaps(t *testing.T) {
	for _, limit := range []int64{0, 6} {
		s, ctx := staging(t, bodyHandler("abc"), 0, limit)
		n := 12
		if limit != 0 {
			n = 2
		}
		for range n {
			_, err := s.Download(ctx, fileURL, "text", trusted)
			require.NoError(t, err)
		}
		_, err := s.Download(fixtureContext(t, func(http.ResponseWriter, *http.Request) { t.Error("over cap") }), fileURL, "text", trusted)
		require.ErrorIs(t, err, ErrTooLarge)
	}
}
func TestDownload_RecordsHashSizeAndKind(t *testing.T) {
	s, ctx := staging(t, bodyHandler("abc"), 0, 0)
	f, err := s.Download(ctx, fileURL, "text", trusted)
	require.NoError(t, err)
	require.Regexp(t, "^[0-9a-f]{16}$", f.Handle)
	require.Equal(t, "text", f.Kind)
	require.EqualValues(t, 3, f.Size)
	require.Equal(t, fmt.Sprintf("%x", sha256.Sum256([]byte("abc"))), f.SHA256)
	got, ok := s.Lookup(f.Handle)
	require.True(t, ok)
	require.Equal(t, f, got)
	info, err := os.Stat(f.Path)
	require.NoError(t, err)
	require.EqualValues(t, 0600, info.Mode().Perm())
	require.NoError(t, s.Close())
	require.NoDirExists(t, s.dir)
}
func TestDownload_GuardBlocksSerialInURL(t *testing.T) {
	s, ctx := staging(t, nil, 0, 0)
	raw := fileURL + "?PRIVATE123"
	_, err := s.Download(ctx, raw, "pdf", trusted)
	require.ErrorIs(t, err, ErrPrivateOutbound)
	_, ok := s.Refused(raw)
	require.False(t, ok)
}
func TestDownload_PreviewIsBounded(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("requires Poppler")
	}
	p := fpdf.New("P", "mm", "Letter", "")
	p.SetFont("Helvetica", "", 10)
	p.AddPage()
	for i := range 60 {
		p.Text(10, float64(10+i*4), strings.Repeat("word ", 15))
	}
	var b bytes.Buffer
	require.NoError(t, p.Output(&b))
	s, ctx := staging(t, bodyHandler(b.String()), 0, 0)
	f, err := s.Download(ctx, fileURL, "pdf", trusted)
	require.NoError(t, err)
	require.Len(t, []rune(f.Preview), 2000)
}
func TestSniff(t *testing.T) {
	for kind, heads := range map[string][]string{archiveKind: {"7z\xbc\xaf\x27\x1c", "Rar!\x1a\x07", "\x1f\x8b", "\xfd7zXZ\x00", strings.Repeat(" ", 257) + "ustar"}, installerKind: {"MZ", "xar!", "!<arch>", "\xed\xab\xee\xdb", "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"}, imageKind: {"\x89PNG\r\n\x1a\n", "GIF89a", "\xff\xd8\xff", "RIFFabcdWEBP"}, "other": {"\x00\x01"}} {
		for _, head := range heads {
			mime, got := Sniff([]byte(head), "file", "")
			require.NotEmpty(t, mime)
			require.Equal(t, kind, got)
		}
	}
	for _, ext := range []string{"bin", "hex", "img", "fw", "rom", "cap", "uf2", "dfu", "dmg"} {
		_, kind := Sniff(nil, "file."+ext, "")
		if ext == "dmg" {
			require.Equal(t, installerKind, kind)
		} else {
			require.Equal(t, firmwareKind, kind)
		}
	}
}

// A caller that passes no limit, or one above the ceiling, is still bounded.
func TestStager_LimitsCannotBeSwitchedOff(t *testing.T) {
	client := NewPublicClient(10, 1<<20, Guard{}, nil, nil)
	for _, limit := range []int64{0, -1, HardFileCeiling * 16} {
		s := NewStager(t.TempDir(), client, nil, limit, limit)
		require.Equal(t, HardFileCeiling, s.maxFile)
		require.Equal(t, HardTotalCeiling, s.maxTotal)
	}
	s := NewStager(t.TempDir(), client, nil, 10, 20)
	require.Equal(t, int64(10), s.maxFile)
	require.Equal(t, int64(20), s.maxTotal)
}

func TestCheckZip_BoundsTheDirectory(t *testing.T) {
	build := func(n int) []byte {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		for i := 0; i < n; i++ {
			_, err := w.Create(fmt.Sprintf("f%06d", i))
			require.NoError(t, err)
		}
		require.NoError(t, w.Close())
		return b.Bytes()
	}
	small := build(3)
	require.NoError(t, checkZip(bytes.NewReader(small), int64(len(small))))

	many := build(maxZipEntries + 1)
	require.ErrorIs(t, checkZip(bytes.NewReader(many), int64(len(many))), ErrDamaged)

	zip64 := build(70000)
	require.ErrorIs(t, checkZip(bytes.NewReader(zip64), int64(len(zip64))), ErrDamaged)

	// A directory that claims to be small but starts far from the end is refused
	// before the parser walks it.
	lying := append([]byte{}, many...)
	at := bytes.LastIndex(lying, []byte{0x50, 0x4b, 0x05, 0x06})
	binary.LittleEndian.PutUint16(lying[at+8:], 3)
	binary.LittleEndian.PutUint16(lying[at+10:], 3)
	binary.LittleEndian.PutUint32(lying[at+12:], 100)
	pad := append(make([]byte, 0, len(lying)+maxZipDirectory), lying[:at]...)
	pad = append(pad, make([]byte, maxZipDirectory)...)
	pad = append(pad, lying[at:]...)
	require.ErrorIs(t, checkZip(bytes.NewReader(pad), int64(len(pad))), ErrDamaged)

	require.ErrorIs(t, checkZip(bytes.NewReader([]byte("PK")), 2), ErrDamaged)
}
