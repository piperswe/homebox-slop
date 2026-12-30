package receipts

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
)

var errVector = errors.New("invalid receipt embedding")

func validVector(v []float32, dim int) bool {
	if len(v) != dim {
		return false
	}
	nonzero := false
	for _, x := range v {
		if math.IsInf(float64(x), 0) || math.IsNaN(float64(x)) {
			return false
		}
		nonzero = nonzero || x != 0
	}
	return nonzero
}

// IndexNext submits one bounded batch outside database locks.
func (s *Service) IndexNext(ctx context.Context) (bool, error) {
	if s.runtime == nil {
		return false, nil
	}
	jobs, err := s.repo.ReceiptJobs(ctx, "parsed")
	if err != nil || len(jobs) == 0 {
		return false, err
	}
	skip := map[uuid.UUID]bool{}
	start := int((s.indexCursor.Add(1) - 1) % uint64(len(jobs)))
	for i := range jobs {
		j := jobs[(i+start)%len(jobs)]
		if skip[j.Group] {
			continue
		}
		b, f, e := s.binding(ctx, j, ai.FeatureReceiptsIndex)
		if e != nil || !b.Allows("receipts") || !b.Allows("query") {
			skip[j.Group] = true
			continue
		}
		p, key := b.Text(), b.VectorKey()
		if p.MaxBatchSize() < 1 {
			return false, errVector
		}
		lines, e := s.repo.Unindexed(ctx, j, key, p.MaxBatchSize())
		if e != nil {
			return false, e
		}
		if len(lines) == 0 {
			continue
		}
		docs := make([]string, len(lines))
		for k, l := range lines {
			if l.Edges.Receipt == nil {
				return false, nil
			}
			docs[k] = strings.Join([]string{l.Edges.Receipt.Merchant, l.Description, l.Sku}, " | ")
		}
		vectors, e := p.EmbedDocuments(ctx, docs)
		if e != nil {
			return false, e
		}
		if len(vectors) != len(lines) {
			return false, errVector
		}
		encoded := map[uuid.UUID][]byte{}
		for k, v := range vectors {
			if !validVector(v, p.Dimensions()) {
				return false, errVector
			}
			encoded[lines[k].ID] = embed.EncodeVector(v)
		}
		return true, s.repo.SaveVectors(ctx, j, key, encoded, f)
	}
	return false, nil
}

func cosine(a, b []float32) float64 {
	var dot, x, y float64
	for i, v := range a {
		u, w := float64(v), float64(b[i])
		dot += u * w
		x += u * u
		y += w * w
	}
	return dot / math.Sqrt(x*y)
}
func tokens(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
func tokenScore(query, desc, sku string) float64 {
	seen := map[string]bool{}
	for _, v := range tokens(desc + " " + sku) {
		seen[v] = true
	}
	var score float64
	for _, v := range tokens(query) {
		if !seen[v] || len([]rune(v)) < 3 {
			continue
		}
		delete(seen, v)
		score += .2
		if strings.IndexFunc(v, unicode.IsDigit) >= 0 {
			score += .2
		}
	}
	return score
}

// LineHit carries local evidence only. The tool projects a bounded subset.
type LineHit struct {
	Evidence repo.ReceiptEvidence
	Score    float64
}

// Search ranks all parsed lines in this collection, falling back to local tokens without an assignment.
func (s *Service) Search(ctx context.Context, g, u uuid.UUID, query string, limit int) ([]LineHit, error) {
	var q []float32
	var key string
	if s.runtime != nil && strings.TrimSpace(query) != "" {
		snap, err := s.runtime.Resolve(ctx, ai.Scope{Group: g, Actor: u})
		if err != nil {
			return nil, err
		}
		if b, e := snap.Lookup(ctx, ai.FeatureReceiptsIndex, ""); e == nil && b.Allows("receipts") && b.Allows("query") {
			key = b.VectorKey()
			q, err = b.Text().EmbedQuery(ctx, query)
			if err != nil {
				return nil, err
			}
			if !validVector(q, b.Text().Dimensions()) {
				return nil, errVector
			}
		}
	}
	rows, err := s.repo.SearchLines(ctx, g)
	if err != nil {
		return nil, err
	}
	hits := make([]LineHit, 0, len(rows))
	for _, row := range rows {
		l := row.Line
		score := tokenScore(query, l.Description, l.Sku)
		if len(q) > 0 && l.VectorModel == key {
			if v, e := embed.DecodeVector(l.Vector); e == nil && validVector(v, len(q)) {
				score += cosine(q, v)
			}
		}
		if score > 0 {
			hits = append(hits, LineHit{row, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	return hits[:min(len(hits), max(1, min(20, limit)))], nil
}
