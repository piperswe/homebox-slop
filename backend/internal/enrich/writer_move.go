package enrich

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

var (
	sectionMarker = regexp.MustCompile(`(?im)^[ \t]*(?:#{1,6}[ \t]*)?\**AI Researched:?\**:?[ \t]*\r?$`)
	headingLine   = regexp.MustCompile(`(?m)^[ \t]*(?:#{1,6}(?:[ \t]+|$)|\*\*[^\r\n]+\*\*:?[ \t]*\r?$)`)
)

type sectionMove struct {
	Original string `json:"original"`
	Before   string `json:"before"`
	Rest     string `json:"rest"`
	Body     string `json:"body"`
	Review   bool   `json:"review"`
}

func sectionBounds(text string) (int, int, int, bool) {
	markers := sectionMarker.FindAllStringIndex(text, -1)
	if len(markers) == 0 {
		return -1, 0, 0, false
	}
	start, body := markers[0][0], markers[0][1]
	if body < len(text) {
		body++
	}
	end := len(text)
	if next := headingLine.FindStringIndex(text[body:]); next != nil {
		end = body + next[0]
	}
	if len(markers) > 1 {
		end = min(end, markers[1][0])
	}
	return start, body, end, len(markers) == 1
}

// SplitAIResearched returns the exact bytes surrounding the unique section.
// A subsequent heading stays in rest and forces review in the writer.
func SplitAIResearched(description string) (rest, section string, ok bool) {
	start, _, end, unique := sectionBounds(description)
	if !unique {
		return description, "", false
	}
	return description[:start] + description[end:], description[start:end], true
}

func planMove(text, previous string) *sectionMove {
	start, body, end, unique := sectionBounds(text)
	if start < 0 {
		return nil
	}
	return &sectionMove{Original: text, Before: previous, Rest: text[:start] + text[end:], Body: text[body:end], Review: !unique || end != len(text)}
}

func composeSection(generated, body string) string {
	if generated == "" {
		return body
	}
	if strings.Contains(strings.TrimSpace(generated), strings.TrimSpace(body)) {
		return generated
	}
	return generated + "\n\n" + body
}

func (s *stageWrite) moveSection(p proposal, ask bool) error {
	m := s.move
	generated := asText(p.Value)
	if generated == "" {
		generated = m.Before
	} else if m.Before != "" && !ask {
		// New text replaces what is there. As with any other field, that
		// needs a question unless an enrichment run on record wrote it.
		own, err := ownsCurrent(s.tx, p.Change, m.Before)
		if err != nil {
			return err
		}
		ask = !own
	}
	value := composeSection(generated, m.Body)
	p.Move = m
	p.Value = writerJSON(value)
	p.Basis = Basis(spec.QuestionMoveAIResearched)
	if s.rc.Guard.Check(value) != nil || s.rc.Guard.Check(m.Original) != nil {
		s.reject(p.Change, "private identifier")
		return nil
	}
	if m.Original != s.item.Description || m.Before != asText(s.in.Values[aiText]) || s.stale || p.staleEvidence(s.item) || m.Review || utf8.RuneCountInString(value) > repo.MaxAIDescriptionRunes || ask {
		return s.ask(spec.QuestionMoveAIResearched, aiText, writerJSON(m.Before), p, []Evidence{p.Source})
	}
	desc := Change{Field: descriptionField, Value: writerJSON(m.Rest), Basis: p.Basis, Source: Evidence{Kind: heldItem, Field: descriptionField}}
	s.decision.Applied = append(s.decision.Applied, classified(desc, ""), classified(p.Change, ""))
	if s.rc.DryRun {
		return nil
	}
	return applyMove(s.tx, p, string(p.Basis))
}

func applyMove(tx *repo.EnrichWrite, p proposal, basis string) error {
	tx.HistoryBasis(basis, writerJSON(Evidence{Kind: heldItem, Field: descriptionField}))
	if err := tx.SetColumn(descriptionField, p.Move.Rest); err != nil {
		return err
	}
	tx.HistoryBasis(basis, writerJSON(p.Source))
	return tx.SetAIDescription(asText(p.Value))
}
