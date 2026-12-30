package docextract

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/sysadminsmedia/homebox/backend/pkgs/htmltext"
	"golang.org/x/net/html/charset"
)

const (
	maxHeader      = 64 << 10
	maxBodyRunes   = 20000
	maxParts       = 200
	maxDepth       = 8
	maxAttachments = 10
)

type mailPage struct {
	data   []byte
	number int // Local PDF page, or zero for an image.
}

type message struct {
	header, plain, html           string
	pages                         []mailPage
	parts, attachments, remaining int
}

// readMessage constructs the same global page map for preview and extraction.
// Only the selected pages will be rendered.
func readMessage(ctx context.Context, data []byte) (*message, error) {
	m := &message{remaining: ReceiptLimits.MaxFileBytes}
	if err := m.walk(ctx, data, 0); err != nil {
		return nil, err
	}
	return m, nil
}

// Split before net/mail unfolds or allocates the header fields. Keep bodies
// as slices of the original message while descending multipart containers.
func splitHeader(data []byte) (mail.Header, []byte, error) {
	pos := 0
	for pos <= maxHeader {
		line, _, ok := bytes.Cut(data[pos:min(len(data), maxHeader+2)], []byte("\n"))
		if !ok {
			break
		}
		pos += len(line) + 1
		if len(bytes.TrimSuffix(line, []byte("\r"))) == 0 {
			msg, err := mail.ReadMessage(bytes.NewReader(data[:pos]))
			if err != nil {
				return nil, nil, ErrFile
			}
			return msg.Header, data[pos:], nil
		}
	}
	return nil, nil, ErrFile
}

func (m *message) walk(ctx context.Context, data []byte, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth > maxDepth || m.parts >= maxParts {
		return ErrFile
	}
	m.parts++
	h, body, err := splitHeader(data)
	if err != nil {
		return err
	}
	if depth == 0 {
		if err = m.readHeader(h); err != nil {
			return err
		}
	}
	media := "text/plain"
	var params map[string]string
	if v := h.Get("Content-Type"); v != "" {
		media, params, err = mime.ParseMediaType(v)
		if err != nil {
			return ErrFile
		}
	}
	if strings.HasPrefix(media, "message/") {
		return nil
	}
	if strings.HasPrefix(media, "multipart/") {
		return m.multipart(ctx, body, params["boundary"], depth)
	}
	disposition, opts, err := mime.ParseMediaType(h.Get("Content-Disposition"))
	if err != nil && h.Get("Content-Disposition") != "" {
		return ErrFile
	}
	inline := disposition != "attachment" && opts["filename"] == "" && params["name"] == "" && (media == "text/plain" || media == "text/html")
	if !inline {
		if m.attachments >= maxAttachments {
			return nil
		}
		m.attachments++
	}
	decoded, err := m.decode(body, h.Get("Content-Transfer-Encoding"))
	if err != nil {
		return err
	}
	if inline {
		return m.body(decoded, media, params["charset"])
	}
	return m.attach(ctx, decoded)
}

func (m *message) readHeader(h mail.Header) error {
	decoder := &mime.WordDecoder{CharsetReader: charset.NewReaderLabel}
	parser := mail.AddressParser{WordDecoder: decoder}
	from, err := parser.Parse(h.Get("From"))
	if err != nil || strings.TrimSpace(h.Get("Date")) == "" {
		return ErrFile
	}
	i := strings.LastIndexByte(from.Address, '@')
	if i < 1 {
		return ErrFile
	}
	domain := from.Address[i+1:]
	sender := domain
	if from.Name != "" && !strings.Contains(from.Name, "@") && from.Name != from.Address[:i] {
		sender = from.Name + " (" + domain + ")"
	}
	subject, err := decoder.DecodeHeader(h.Get("Subject"))
	if err != nil {
		return ErrFile
	}
	m.header = "From: " + sender + "\nSubject: " + subject + "\nDate: " + h.Get("Date") + "\n\n"
	return nil
}

// Scan complete delimiter lines so oversized child headers are rejected
// before parsing, including on nested multiparts and folded fields.
func (m *message) multipart(ctx context.Context, data []byte, boundary string, depth int) error {
	if boundary == "" || len(boundary) > 70 {
		return ErrFile
	}
	mark := []byte("--" + boundary)
	start := -1
	for pos := 0; pos < len(data); {
		line, _, nl := bytes.Cut(data[pos:], []byte("\n"))
		next := pos + len(line)
		if nl {
			next++
		}
		if bytes.HasPrefix(line, mark) {
			suffix := bytes.TrimRight(line[len(mark):], " \t\r")
			end := bytes.Equal(suffix, []byte("--"))
			if end || len(suffix) == 0 {
				if start >= 0 {
					part := bytes.TrimSuffix(data[start:pos], []byte("\n"))
					part = bytes.TrimSuffix(part, []byte("\r"))
					if err := m.walk(ctx, part, depth+1); err != nil {
						return err
					}
				}
				if end {
					if start < 0 {
						return ErrFile
					}
					return nil
				}
				start = next
			}
		}
		pos = next
	}
	return ErrFile
}

func (m *message) decode(data []byte, transfer string) ([]byte, error) {
	var r io.Reader = bytes.NewReader(data)
	switch strings.ToLower(strings.TrimSpace(transfer)) {
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		r = quotedprintable.NewReader(r)
	case "", "7bit", "8bit", "binary":
		if len(data) > m.remaining {
			return nil, ErrFile
		}
		m.remaining -= len(data)
		return data, nil
	default:
		return nil, ErrFile
	}
	out, err := io.ReadAll(io.LimitReader(r, int64(m.remaining)+1))
	if err != nil || len(out) > m.remaining {
		return nil, ErrFile
	}
	m.remaining -= len(out)
	return out, nil
}

func (m *message) body(data []byte, media, label string) error {
	var r io.Reader = bytes.NewReader(data)
	if label != "" && !strings.EqualFold(label, "utf-8") && !strings.EqualFold(label, "us-ascii") {
		converted, err := charset.NewReaderLabel(label, r)
		if err != nil {
			return ErrFile
		}
		r = converted
	}
	if media == "text/html" {
		if m.html == "" && m.plain == "" {
			m.html, _ = htmltext.FromHTML(r, maxBodyRunes)
		}
		return nil
	}
	if m.plain == "" {
		text, err := io.ReadAll(io.LimitReader(r, MaxPageTextBytes))
		if err != nil {
			return ErrFile
		}
		m.plain = strings.TrimSpace(string(text))
	}
	return nil
}

func (m *message) attach(ctx context.Context, data []byte) error {
	if !binarySource(data) {
		return nil
	}
	kind, count, err := describeBinary(ctx, data)
	if err != nil {
		return err
	}
	if 1+len(m.pages)+count > MaxDocumentPages {
		return ErrFile
	}
	for i := 1; i <= count; i++ {
		p := mailPage{data: data}
		if kind == "pdf" {
			p.number = i
		}
		m.pages = append(m.pages, p)
	}
	return nil
}

func (m *message) text() string {
	body := m.plain
	if body == "" {
		body = m.html
	}
	text := strings.ToValidUTF8(m.header+body, "")
	n := 0
	for i, r := range text {
		if n == maxBodyRunes || i+utf8.RuneLen(r) > MaxPageTextBytes {
			return text[:i]
		}
		n++
	}
	return text
}

func (m *message) prepare(ctx context.Context, requested []int) ([]Page, error) {
	selected, err := Selected(1+len(m.pages), requested)
	if err != nil {
		return nil, err
	}
	pages := make([]Page, 0, len(selected))
	for _, n := range selected {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var p Page
		if n == 1 {
			p.Text = m.text()
		} else {
			a := m.pages[n-2]
			if a.number == 0 {
				p.JPEG, err = safeJPEG(a.data)
			} else {
				p, err = preparePDFPage(ctx, a.data, a.number)
			}
			if err != nil {
				return nil, err
			}
		}
		p.Number = n
		pages = append(pages, p)
	}
	return pages, nil
}
