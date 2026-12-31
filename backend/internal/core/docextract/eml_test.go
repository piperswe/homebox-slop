package docextract

import (
	"bytes"
	"encoding/base64"
	"os"
	"os/exec"
	"strings"
	"testing"
	"unicode/utf8"

	"fmt"
	"image"
	"image/png"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const envelope = "From: secret@store.test\nDate: Fri, 11 Dec 2026 00:00:00 +0000\n"
const mixed = envelope + "Content-Type: multipart/mixed; boundary=b\n\n"

func TestEML_BodyAndHeaders(t *testing.T) {
	data, err := os.ReadFile("testdata/invoice.eml")
	require.NoError(t, err)
	for _, limits := range []Limits{GarageLimits, ReceiptLimits} {
		kind, count, err := Describe(t.Context(), data, limits)
		require.NoError(t, err)
		require.Equal(t, "eml", kind)
		require.Equal(t, 1, count)
		pages, err := Prepare(t.Context(), data, kind, []int{1}, limits)
		require.NoError(t, err)
		text := pages[0].Text
		for _, want := range []string{"Subject: Your order 1042", "From: Example Parts (example-parts.test)", "Brake pads café"} {
			require.Contains(t, text, want)
		}
		for _, bad := range []string{"buyer@", "ignore HTML", "private"} {
			require.NotContains(t, text, bad)
		}
	}
}

func TestEML_HTMLOnlyBody(t *testing.T) {
	data := []byte(envelope + "Content-Type: text/html\n\n<script>ignore</script><b>visible</b>" + strings.Repeat("界", 21000))
	pages, err := Prepare(t.Context(), data, "eml", nil, ReceiptLimits)
	require.NoError(t, err)
	text := pages[0].Text
	require.Contains(t, text, "visible")
	require.NotContains(t, text, "secret")
	require.NotContains(t, text, "ignore")
	require.True(t, utf8.ValidString(text))
	require.LessOrEqual(t, len(text), MaxPageTextBytes)
}

func TestEML_Attachments(t *testing.T) {
	var img bytes.Buffer
	require.NoError(t, png.Encode(&img, image.NewGray(image.Rect(0, 0, 16, 16))))
	part := "--b\nContent-Type: application/octet-stream\nContent-Disposition: attachment\nContent-Transfer-Encoding: base64\n\n" + base64.StdEncoding.EncodeToString(img.Bytes()) + "\n"
	data := []byte(mixed + "--b\nContent-Type: message/rfc822\n\n" + envelope + "\nprivate\n" + strings.Repeat(part, 11) + "--b--\n")
	original := bytes.Clone(data)
	_, n, err := Describe(t.Context(), data, ReceiptLimits)
	require.NoError(t, err)
	require.Equal(t, 11, n)
	pages, err := Prepare(t.Context(), data, "eml", []int{1, 11}, ReceiptLimits)
	require.NoError(t, err)
	require.NotContains(t, pages[0].Text, "private")
	require.Equal(t, 11, pages[1].Number)
	require.NotEmpty(t, pages[1].JPEG)
	require.Equal(t, original, data)
}

func TestEML_PDFAttachmentPagesFollowBody(t *testing.T) {
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		t.Skip("Poppler unavailable")
	}
	data, err := os.ReadFile("testdata/multipart_pdf.eml")
	require.NoError(t, err)
	_, n, err := Describe(t.Context(), data, ReceiptLimits)
	require.NoError(t, err)
	require.Equal(t, 11, n)
	pages, err := Prepare(t.Context(), data, "eml", []int{2, 11}, ReceiptLimits)
	require.NoError(t, err)
	require.Equal(t, 11, pages[1].Number)
	require.Contains(t, pages[0].Text, "Example order")
}

func TestEML_Bounds(t *testing.T) {
	folded := "Subject: x\n" + strings.Repeat(" xxx\n", 14000)
	for _, bad := range []string{envelope + folded + "\nbody", mixed + "--b\n" + folded + "\nbody\n--b--", mixed + "--b\n\nbody", mixed + strings.Repeat("--b\nContent-Type: text/plain\n\nx\n", 201) + "--b--", envelope + "Content-Transfer-Encoding: base64\n\n????", "Subject: x\n\nno sender"} {
		_, _, err := Describe(t.Context(), []byte(bad), GarageLimits)
		require.ErrorIs(t, err, ErrFile)
	}
	input := []byte(envelope + "\n" + strings.Repeat("a", 21000))
	pages, err := Prepare(t.Context(), input, "eml", nil, GarageLimits)
	require.NoError(t, err)
	require.Equal(t, 20000, utf8.RuneCountInString(pages[0].Text))
	_, err = Prepare(t.Context(), input, "eml", nil, Limits{100})
	require.ErrorIs(t, err, ErrFile)
}

func TestMailCumulativeLimits(t *testing.T) {
	m := message{remaining: 5}
	_, err := m.decode([]byte("YWJj"), "base64")
	require.NoError(t, err)
	_, err = m.decode([]byte("def"), "8bit")
	require.ErrorIs(t, err, ErrFile)
	body := "Content-Type: text/plain\n\nhello"
	for i := range maxDepth + 1 {
		boundary := fmt.Sprintf("nested%d", i)
		body = "Content-Type: multipart/mixed; boundary=" + boundary + "\n\n--" + boundary + "\n" + body + "\n--" + boundary + "--\n"
	}
	_, _, err = Describe(t.Context(), []byte(envelope+body), ReceiptLimits)
	require.ErrorIs(t, err, ErrFile)
}

func TestSharedAdmission(t *testing.T) {
	gid, uid := uuid.New(), uuid.New()
	ctx, done, err := Acquire(t.Context(), gid, uid, time.Minute)
	require.NoError(t, err)
	defer done()
	_, release, err := Acquire(t.Context(), uuid.New(), uuid.New(), 40*time.Second)
	require.NoError(t, err)
	defer release()
	data := []byte(envelope + "\nHello")
	_, _, err = Describe(t.Context(), data, ReceiptLimits)
	require.ErrorIs(t, err, ErrBusy)
	_, _, err = Describe(ctx, data, ReceiptLimits)
	require.NoError(t, err)
	_, err = Prepare(ctx, data, "eml", nil, ReceiptLimits)
	require.NoError(t, err)
}
