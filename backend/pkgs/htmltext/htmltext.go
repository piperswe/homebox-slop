// Package htmltext extracts visible text without fetching external resources.
package htmltext

import (
	"errors"
	"io"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

func normalize(text string) string { return strings.Join(strings.Fields(text), " ") }

func hidden(tag string, attrs []html.Attribute) bool {
	switch tag {
	case "script", "style", "nav", "header", "footer", "template", "noscript":
		return true
	}
	for _, attr := range attrs {
		v := strings.ToLower(strings.Join(strings.Fields(attr.Val), ""))
		if attr.Key == "hidden" || attr.Key == "aria-hidden" && v == "true" || attr.Key == "style" && (strings.Contains(v, "display:none") || strings.Contains(v, "visibility:hidden")) {
			return true
		}
	}
	return false
}

// FromHTML bounds both input bytes and output runes. Tokenizing instead of
// building a DOM keeps a message containing many tiny elements inexpensive.
func FromHTML(r io.Reader, limit int) (string, bool) {
	input := &io.LimitedReader{R: r, N: 2 << 20}
	z := html.NewTokenizer(input)
	var out strings.Builder
	var skip string
	depth := 0
	space := false
	for {
		switch z.Next() {
		case html.CommentToken, html.DoctypeToken, html.SelfClosingTagToken:
			continue
		case html.ErrorToken:
			return out.String(), input.N == 0 || !errors.Is(z.Err(), io.EOF)
		case html.StartTagToken:
			tok := z.Token()
			if skip != "" {
				if tok.Data == skip {
					depth++
				}
				continue
			}
			if !void(tok.Data) && (hidden(tok.Data, tok.Attr) || tok.Data == "head" || tok.Data == "title") {
				skip = tok.Data
				depth = 1
			}
		case html.EndTagToken:
			if skip != "" {
				tag, _ := z.TagName()
				if string(tag) == skip {
					depth--
					if depth == 0 {
						skip = ""
					}
				}
			}
		case html.TextToken:
			if skip != "" {
				continue
			}
			for _, c := range string(z.Text()) {
				if unicode.IsSpace(c) {
					space = out.Len() != 0
					continue
				}
				if space {
					if limit < 2 {
						return out.String(), true
					}
					out.WriteByte(' ')
					limit--
					space = false
				}
				if limit <= 0 {
					return out.String(), true
				}
				out.WriteRune(c)
				limit--
			}
			space = out.Len() > 0
		}
	}
}

func void(tag string) bool {
	switch tag {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	}
	return false
}

// Document preserves visible text spans for research link context. Mail uses
// the streaming reader above and never parses a tree or resolves anchors.
type Document struct {
	Title, Text, Heading string
	Content              func(*html.Node) string
}

// Walk visits visible links in document order.
func Walk(doc *html.Node, anchor func(*html.Node)) Document {
	var title, text strings.Builder
	var heading *html.Node

	spans := map[*html.Node][2]int{}
	var walk func(*html.Node, *strings.Builder)
	walk = func(n *html.Node, out *strings.Builder) {
		if n.Type == html.ElementNode {
			if hidden(n.Data, n.Attr) {
				return
			}
			switch n.Data {
			case "title":
				out = &title
			case "h1":
				if heading == nil {
					heading = n
				}
			case "a":
				if anchor != nil {
					anchor(n)
				}
			}
		}
		start := out.Len()
		if n.Type == html.TextNode {
			out.WriteString(n.Data)
			out.WriteByte(' ')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, out)
		}
		if n.Type == html.ElementNode && out == &text {
			switch n.Data {
			case "tr", "li", "dd", "a", "h1":
				spans[n] = [2]int{start, out.Len()}
			}
		}
	}
	walk(doc, &text)
	content := func(n *html.Node) string {
		span := spans[n]
		return text.String()[span[0]:span[1]]
	}
	return Document{Title: normalize(title.String()), Text: normalize(text.String()), Heading: normalize(content(heading)), Content: content}
}
