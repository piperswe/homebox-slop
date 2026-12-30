package sources

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"codeberg.org/go-pdf/fpdf"
	"github.com/stretchr/testify/require"
)

func pageServer(t *testing.T, body string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestReader_HTMLToText(t *testing.T) {
	url := pageServer(t, `<title>Lamp</title><header>bad</header><style>bad</style><script>bad</script><nav>bad</nav><div hidden>bad</div><div style="display: none">bad</div><p>Good &amp; bright</p><footer>bad</footer>`)
	p, e := NewReader(localClient(Guard{}), nil).Read(t.Context(), url)
	require.NoError(t, e)
	require.Equal(t, "Lamp", p.Title)
	require.Equal(t, "Good & bright", p.Text)
}

func TestReader_TruncatesAt40000(t *testing.T) {
	p, e := NewReader(localClient(Guard{}), nil).Read(t.Context(), pageServer(t, strings.Repeat("é", 40001)))
	require.NoError(t, e)
	require.True(t, p.Truncated)
	require.Len(t, []rune(p.Text), 40000)
}

func TestReader_HonoursRobots(t *testing.T) {
	var count atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			count.Add(1)
			_, _ = fmt.Fprint(w, "User-agent: Homebox-Enrichment\nDisallow: /private\n")
		case "/":
			http.Redirect(w, r, "/private", http.StatusFound)
		default:
			t.Error("read disallowed page")
		}
	}))
	defer s.Close()
	reader := NewReader(localClient(Guard{}), nil)
	for _, path := range []string{"/private", "/"} {
		_, e := reader.Read(t.Context(), s.URL+path)
		require.ErrorContains(t, e, "disallowed")
	}
	require.Equal(t, int32(1), count.Load())
}

func TestReader_RefusesNonHTTP(t *testing.T) {
	for _, url := range []string{"file:///etc/passwd", "ftp://example.test"} {
		_, e := NewReader(localClient(Guard{}), nil).Read(t.Context(), url)
		require.Error(t, e)
	}
}

func TestReader_FallsBackToBrowserRun(t *testing.T) {
	url := pageServer(t, "thin")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer token" || string(b) != `{"url":"`+url+`"}` {
			t.Errorf("unexpected body %s", b)
		}
		_, _ = io.WriteString(w, `{"success":true,"result":"rendered"}`)
	}))
	defer s.Close()
	c := localClient(Guard{})
	c.ledger = &fakeLedger{}
	br := &BrowserRun{AccountID: "example", Secrets: keys{"browser_run": "token"}, Client: recordingRequester{t, c, s, "https://api.cloudflare.com/client/v4/accounts/example/browser-run/markdown"}}
	p, e := NewReader(c, br).Read(t.Context(), url)
	require.NoError(t, e)
	require.Equal(t, "browser_run", p.Via)
	require.Equal(t, "rendered", p.Text)
}

func TestReader_NoFallbackWhenNotConfigured(t *testing.T) {
	p, e := NewReader(localClient(Guard{}), nil).Read(t.Context(), pageServer(t, "thin"))
	require.NoError(t, e)
	require.Equal(t, "fetch", p.Via)
	require.Equal(t, "thin", p.Text)
}

type visits struct{ attempted, fetched []string }

func (v *visits) Attempted(u string) { v.attempted = append(v.attempted, u) }
func (v *visits) Fetched(u string)   { v.fetched = append(v.fetched, u) }

func TestReader_TracksEvidence(t *testing.T) {
	v := &visits{}
	r := NewReader(localClient(Guard{}), nil)
	r.Retrieval = v
	u := pageServer(t, "lamp")
	_, err := r.Read(t.Context(), u)
	require.NoError(t, err)
	_, err = r.Read(t.Context(), "file:///private")
	require.Error(t, err)
	require.Equal(t, []string{u, "file:///private"}, v.attempted)
	require.Equal(t, []string{u}, v.fetched)
}

func TestReader_PDF(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("requires Poppler")
	}
	pdf := fpdf.New("P", "mm", "Letter", "")
	pdf.SetFont("Helvetica", "", 12)
	for i := 1; i <= 31; i++ {
		pdf.AddPage()
		pdf.Text(20, 20, fmt.Sprintf("Fixture page %d", i))
	}
	var buf bytes.Buffer
	require.NoError(t, pdf.Output(&buf))
	p, e := NewReader(localClient(Guard{}), nil).Read(t.Context(), pageServer(t, buf.String()))
	require.NoError(t, e)
	require.Contains(t, p.Text, "Fixture page 30")
	require.NotContains(t, p.Text, "Fixture page 31")
}

func TestReader_LinkContext(t *testing.T) {
	raw := pageServer(t, `<h1>X10 <b>Series</b></h1><h1>ignore</h1>
 <table><tr><td>X100</td><td><a href="file#fragment">Download</a></td></tr></table>
 <a href="/x">Guide</a><li>Family <a href="//example.com/y">Info</a></li>
 <a href="mailto:a">mail</a><a href="javascript:bad">bad</a>
 <dl><dd>Body<a href="/d">More</a></dd></dl>`+strings.Repeat(`<a href="/more">`+strings.Repeat("a", 1001)+"</a>", 501))
	p, err := NewReader(localClient(Guard{}), nil).Read(t.Context(), raw)
	require.NoError(t, err)
	require.Equal(t, "X10 Series", p.Heading)
	require.Len(t, p.Links, 500)
	require.Equal(t, []Link{{raw + "/file", "Download", "Download X100 Download", true}, {raw + "/x", "Guide", "Guide", false}, {"http://example.com/y", "Info", "Info Family Info", true}, {raw + "/d", "More", "More Body More", true}}, p.Links[:4])
	require.Len(t, []rune(p.Links[4].Context), 1000)
}
