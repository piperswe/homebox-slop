package sources

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"golang.org/x/net/html"
)

// Page carries the final address and readable portion of a research page.
type Page struct {
	URL, Title, Text, Via string
	Truncated             bool
}

// Retrieval records failed attempts separately from usable evidence.
type Retrieval interface {
	Attempted(rawURL string)
	Fetched(rawURL string)
}

// Reader shares an origin-specific robots cache for one run.
type Reader struct {
	client    *Client
	browser   *BrowserRun
	mu        sync.Mutex
	cache     map[string]robotsEntry
	Retrieval Retrieval
}

// NewReader optionally enables rendering of thin HTML pages.
func NewReader(client *Client, br *BrowserRun) *Reader {
	return &Reader{client: client, browser: br, cache: map[string]robotsEntry{}}
}

// Read records evidence only after a successful response and extraction.
func (r *Reader) Read(ctx context.Context, rawURL string) (Page, error) {
	if r.Retrieval != nil {
		r.Retrieval.Attempted(rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Page{}, errors.New("invalid page URL")
	}
	resp, err := r.client.do("fetch", req, func(ctx context.Context, u *url.URL) error {
		if r.Retrieval != nil && u.String() != rawURL {
			r.Retrieval.Attempted(u.String())
		}
		return r.allowed(ctx, u)
	})
	if err != nil {
		return Page{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Page{}, fmt.Errorf("page returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return Page{}, err
	}
	p := Page{URL: resp.Request.URL.String(), Via: "fetch"}
	if bytes.HasPrefix(data, []byte("%PDF-")) || strings.HasPrefix(resp.Header.Get("Content-Type"), "application/pdf") {
		pdfCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		p.Text, err = capture.PDFText(pdfCtx, data, 30)
	} else {
		p.Title, p.Text, err = readHTML(data)
		if err == nil && r.browser != nil && utf8.RuneCountInString(p.Text) < 500 {
			p.Text, err = r.browser.render(ctx, p.URL)
			p.Via = "browser_run"
		}
	}
	if err != nil {
		return Page{}, err
	}
	if utf8.RuneCountInString(p.Text) > 40000 {
		p.Truncated = true
		p.Text = string([]rune(p.Text)[:40000])
	}
	if r.Retrieval != nil && strings.TrimSpace(p.Text) != "" {
		r.Retrieval.Fetched(p.URL)
	}
	return p, nil
}

func readHTML(data []byte) (string, string, error) {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return "", "", err
	}
	var title, text strings.Builder
	var walk func(*html.Node, *strings.Builder)
	walk = func(n *html.Node, out *strings.Builder) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "nav", "header", "footer", "template", "noscript":
				return
			case "title":
				out = &title
			}
			if hidden(n) {
				return
			}
		}
		if n.Type == html.TextNode {
			out.WriteString(n.Data)
			out.WriteByte(' ')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, out)
		}
	}
	walk(doc, &text)
	return strings.Join(strings.Fields(title.String()), " "), strings.Join(strings.Fields(text.String()), " "), nil
}

func hidden(n *html.Node) bool {
	for _, attr := range n.Attr {
		v := strings.ToLower(strings.Join(strings.Fields(attr.Val), ""))
		if attr.Key == "hidden" || attr.Key == "aria-hidden" && v == "true" || attr.Key == "style" && (strings.Contains(v, "display:none") || strings.Contains(v, "visibility:hidden")) {
			return true
		}
	}
	return false
}
