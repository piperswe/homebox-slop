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
	"unicode"
	"unicode/utf8"

	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
	"github.com/sysadminsmedia/homebox/backend/pkgs/htmltext"
	"golang.org/x/net/html"
)

// Link keeps the visible anchor separate from private model evidence.
type Link struct {
	URL, Text   string
	Context     string `json:"-"`
	HasAncestor bool   `json:"-"`
}

// Page carries the final address and readable portion of a research page.
type Page struct {
	URL, Title, Text, Via string
	Truncated             bool
	Heading               string `json:"-"`
	Links                 []Link `json:"-"`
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
	if offlineResearch && rawURL == "https://support.example.com/cord" {
		return Page{URL: rawURL, Title: "Fictum X10", Text: "Jacket color: Slate blue", Via: fetchSource}, nil
	}
	if r.Retrieval != nil {
		r.Retrieval.Attempted(rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Page{}, errors.New("invalid page URL")
	}
	resp, err := r.client.do(fetchSource, req, func(ctx context.Context, u *url.URL) error {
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
	p := Page{URL: resp.Request.URL.String(), Via: fetchSource}
	if bytes.HasPrefix(data, []byte("%PDF-")) || strings.HasPrefix(resp.Header.Get("Content-Type"), "application/pdf") {
		pdfCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		p.Text, err = docextract.PDFText(pdfCtx, data, 30)
	} else {
		err = p.readHTML(data, resp.Request.URL)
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

func (p *Page) readHTML(data []byte, base *url.URL) error {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return err
	}
	var anchors []*html.Node
	visible := htmltext.Walk(doc, func(n *html.Node) {
		if len(p.Links) < 500 {
			if target := anchorURL(base, n); target != "" {
				p.Links = append(p.Links, Link{URL: target})
				anchors = append(anchors, n)
			}
		}
	})
	p.Title, p.Text, p.Heading = visible.Title, visible.Text, visible.Heading
	for i, n := range anchors {
		link := &p.Links[i]
		own := contextText(visible.Content(n))
		link.Text = own
		link.Context = own
		for a := n.Parent; a != nil; a = a.Parent {
			if a.Data == "tr" || a.Data == "li" || a.Data == "dd" {
				link.HasAncestor = true
				link.Context = contextText(own + " " + contextText(visible.Content(a)))
				break
			}
		}
	}
	return nil
}

func anchorURL(base *url.URL, n *html.Node) string {
	for _, attr := range n.Attr {
		if attr.Key != "href" {
			continue
		}
		u, err := base.Parse(strings.TrimSpace(attr.Val))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != httpsScheme) {
			return ""
		}
		u.Fragment, u.RawFragment = "", ""
		return u.String()
	}
	return ""
}

func contextText(raw string) string {
	var result []rune
	space := false
	for _, r := range raw {
		if unicode.IsSpace(r) {
			space = len(result) > 0
			continue
		}
		if space {
			result = append(result, ' ')
			space = false
		}
		result = append(result, r)
		if len(result) >= 1000 {
			break
		}
	}
	return string(result[:min(1000, len(result))])
}
