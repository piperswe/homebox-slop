package docextract

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"

	// Register PNG decoding for image.Decode and image.DecodeConfig.
	_ "image/png"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/evanoberholster/imagemeta"
	"github.com/sysadminsmedia/homebox/backend/pkgs/utils"
	"golang.org/x/image/draw"
)

// Limits defines the input size allowed by a caller.
type Limits struct{ MaxFileBytes int }

// GarageLimits preserves the eight MiB capture limit.
var GarageLimits = Limits{8 << 20}

// ReceiptLimits allows originals up to 25 MiB.
var ReceiptLimits = Limits{25 << 20}

// Preparation limits apply across all source formats.
const (
	researchFileBytes = 8 << 20
	MaxSelectedPages  = 6
	MaxDocumentPages  = 40
	MaxImagePixels    = 12_000_000
	MaxImageEdge      = 1600
	MaxPageTextBytes  = 24 << 10
	MaxRenderedBytes  = 1 << 20
)

// Capture errors contain no source text or provider diagnostics.
var (
	ErrFile   = errors.New("capture requires a readable PDF, PNG, JPEG or EML file within the file, page and pixel limits")
	ErrPages  = errors.New("select up to six distinct pages from the original document")
	ErrPDF    = errors.New("PDF capture requires local Poppler tools and a readable, unencrypted PDF")
	ErrBusy   = errors.New("capture is busy or has reached its request budget; try again later")
	ErrModel  = errors.New("the selected capture model is unavailable or incompatible with this source")
	ErrOutput = errors.New("the capture provider returned an invalid or incomplete draft")
)

// Page holds either text or a metadata-free JPEG and its original page number.
type Page struct {
	Number int
	Text   string
	JPEG   []byte
}

// Describe validates the source before building a consent preview.
func Describe(ctx context.Context, data []byte, limits Limits) (kind string, count int, err error) {
	if len(data) == 0 || len(data) > limits.MaxFileBytes {
		return "", 0, ErrFile
	}
	ctx, release, err := admission(ctx, limits)
	if err != nil {
		return "", 0, err
	}
	defer release()
	if binarySource(data) {
		return describeBinary(ctx, data)
	}
	msg, err := readMessage(ctx, data)
	if err != nil {
		return "", 0, err
	}
	return "eml", 1 + len(msg.pages), nil
}

func binarySource(data []byte) bool {
	return bytes.HasPrefix(data, []byte("%PDF-")) || bytes.HasPrefix(data, []byte("\xff\xd8")) || bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
}

func describeBinary(ctx context.Context, data []byte) (string, int, error) {
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		info, err := poppler(ctx, data, 8192, "pdfinfo", "-")
		if err != nil {
			return "", 0, err
		}
		for _, line := range strings.Split(string(info), "\n") {
			value, ok := strings.CutPrefix(line, "Pages:")
			if !ok {
				continue
			}
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n < 1 || n > MaxDocumentPages {
				return "", 0, ErrFile
			}
			return "pdf", n, nil
		}
		return "", 0, ErrPDF
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || !validImageSize(cfg.Width, cfg.Height) {
		return "", 0, ErrFile
	}
	return "image", 1, nil
}

// Selected validates and sorts the approved one-based page numbers.
func Selected(pageCount int, requested []int) ([]int, error) {
	if len(requested) == 0 && pageCount <= MaxSelectedPages {
		requested = make([]int, pageCount)
		for i := range requested {
			requested[i] = i + 1
		}
	}
	if len(requested) == 0 || len(requested) > MaxSelectedPages {
		return nil, ErrPages
	}
	selected := slices.Clone(requested)
	slices.Sort(selected)
	for i, n := range selected {
		if n < 1 || n > pageCount || (i > 0 && n == selected[i-1]) {
			return nil, ErrPages
		}
	}
	return selected, nil
}

// Prepare sends only embedded text or a resampled picture of each approved
// page. Encoding the image anew drops EXIF and other source metadata.
func Prepare(ctx context.Context, data []byte, kind string, selected []int, limits Limits) ([]Page, error) {
	if len(data) == 0 || len(data) > limits.MaxFileBytes {
		return nil, ErrFile
	}
	ctx, release, err := admission(ctx, limits)
	if err != nil {
		return nil, err
	}
	defer release()
	if kind == "eml" {
		msg, err := readMessage(ctx, data)
		if err != nil {
			return nil, err
		}
		return msg.prepare(ctx, selected)
	}
	actual, count, err := describeBinary(ctx, data)
	if err != nil {
		return nil, err
	}
	selected, err = Selected(count, selected)
	if err != nil {
		return nil, err
	}
	if actual != kind {
		return nil, ErrFile
	}
	if kind == "image" {
		jpeg, err := safeJPEG(data)
		if err != nil {
			return nil, err
		}
		return []Page{{Number: 1, JPEG: jpeg}}, nil
	}
	pages := make([]Page, 0, len(selected))
	for _, n := range selected {
		page, err := preparePDFPage(ctx, data, n)
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	return pages, nil
}

func preparePDFPage(ctx context.Context, data []byte, n int) (Page, error) {
	number := strconv.Itoa(n)
	page := Page{Number: n}
	text, err := poppler(ctx, data, MaxPageTextBytes, "pdftotext", "-f", number, "-l", number, "-layout", "-enc", "UTF-8", "-", "-")
	if err != nil {
		return Page{}, err
	}
	page.Text = strings.TrimSpace(string(bytes.ToValidUTF8(text, nil)))
	if usableText(page.Text) {
		// A usable text layer does not prove the entire page is text. A short
		// invoice header can sit above a scanned receipt or image-only table.
		// Inventory only the selected page's images locally, without saving
		// originals or sending image metadata to the provider.
		list, err := poppler(ctx, data, MaxPageTextBytes, "pdfimages", "-f", number, "-l", number, "-list", "-")
		if err != nil {
			return Page{}, err
		}
		// The listing contains a column header and separator, followed by
		// one row per embedded image (including masks and inline images).
		lines := strings.Split(strings.TrimSpace(string(list)), "\n")
		if len(lines) < 2 {
			return Page{}, ErrPDF
		}
		if len(lines) == 2 {
			return page, nil
		}
	}
	page.Text = ""
	page.JPEG, err = poppler(ctx, data, MaxRenderedBytes, "pdftoppm", "-f", number, "-l", number, "-scale-to", strconv.Itoa(MaxImageEdge), "-jpeg", "-singlefile", "-")
	if err != nil {
		return Page{}, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(page.JPEG))
	if err != nil || format != "jpeg" || !validImageSize(cfg.Width, cfg.Height) || max(cfg.Width, cfg.Height) > MaxImageEdge {
		return Page{}, ErrPDF
	}
	return page, nil
}

func usableText(text string) bool {
	letters := 0
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			letters++
		}
	}
	return letters >= 24
}

func validImageSize(width, height int) bool {
	return width > 0 && height > 0 && width <= MaxImagePixels/height
}

func safeJPEG(data []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || !validImageSize(cfg.Width, cfg.Height) {
		return nil, ErrFile
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrFile
	}
	target := source
	width, height := cfg.Width, cfg.Height
	if edge := max(width, height); edge > MaxImageEdge {
		width = max(1, width*MaxImageEdge/edge)
		height = max(1, height*MaxImageEdge/edge)
	}
	if format == "png" || width != cfg.Width || height != cfg.Height {
		// JPEG has no alpha channel. Composite transparent PNG pixels over
		// white before encoding so dark text is visible; scale directly
		// into the bounded opaque canvas instead of allocating a second
		// full-resolution image. Opaque inputs retain their original color.
		resized := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(resized, resized.Bounds(), image.White, image.Point{}, draw.Src)
		draw.ApproxBiLinear.Scale(resized, resized.Bounds(), source, source.Bounds(), draw.Over, nil)
		target = resized
	}
	if metadata, err := imagemeta.Decode(bytes.NewReader(data)); err == nil {
		target = utils.ApplyOrientation(target, uint16(metadata.IFD0.Orientation))
	}
	out := boundedBuffer{left: MaxRenderedBytes}
	if err := jpeg.Encode(&out, target, &jpeg.Options{Quality: 82}); err != nil {
		return nil, ErrFile
	}
	return out.buf.Bytes(), nil
}

type boundedBuffer struct {
	buf  bytes.Buffer
	left int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.left {
		return 0, io.ErrShortWrite
	}
	b.left -= len(p)
	return b.buf.Write(p)
}

func poppler(ctx context.Context, data []byte, limit int, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = bytes.NewReader(data)
	out := boundedBuffer{left: limit}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Poppler diagnostics can contain private document text or metadata.
		return nil, ErrPDF
	}
	if out.buf.Len() == 0 && name != "pdftotext" {
		return nil, ErrPDF
	}
	return out.buf.Bytes(), nil
}

// ValidText rejects oversized, damaged or NUL-containing text.
func ValidText(s string, limit int) bool {
	return len(s) <= limit && utf8.ValidString(s) && !strings.ContainsAny(s, "\x00\uFFFD")
}

// PDFText extracts only the first maxPages pages without rendering images.
func PDFText(ctx context.Context, data []byte, maxPages int) (string, error) {
	if len(data) > researchFileBytes || !bytes.HasPrefix(data, []byte("%PDF-")) || maxPages < 1 || maxPages > MaxDocumentPages {
		return "", ErrFile
	}
	text, err := poppler(ctx, data, maxPages*MaxPageTextBytes, "pdftotext", "-f", "1", "-l", strconv.Itoa(maxPages), "-enc", "UTF-8", "-", "-")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(text)), nil
}
