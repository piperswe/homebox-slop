package enrich

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

const parentWarning = "The parent's value already includes its parts."
const includesChildren = "includes_children"
const includedPart = "included_in_parent"
const guideOnly = "Based on a price guide, not a current listing."

// ValueProposal names attempt-local records. The model cannot supply their prices or links.
type ValueProposal struct {
	Amount      string   `json:"amount"`
	Currency    string   `json:"currency"`
	Basis       string   `json:"basis"`
	Listings    []string `json:"listings"`
	Limitation  string   `json:"limitation"`
	Adjustments string   `json:"adjustments"`
	Scope       string   `json:"scope"`
	Ownership   string   `json:"ownership"`
}

// Valuation is the checked record kept with the grouped history change.
type Valuation struct {
	ValueProposal
	Minor         int64             `json:"minor"`
	Exponent      int               `json:"exponent"`
	Records       []sources.Listing `json:"records"`
	Family        bool              `json:"family"`
	Day           types.Date        `json:"day"`
	PreviousScope string            `json:"previousScope"`
}

var valueDecimal = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
var unsupportedClaim = regexp.MustCompile(`(?i)\bsold\b|://|www\.|\b[\w-]+\.[a-z]{2,}\b|\p{Sc}|\b[a-z]{3}\s*\d|\d\s*[a-z]{3}\b|\d[.,]\d`)

func valueMinor(raw string, exp int) (int64, bool) {
	if exp < 0 || exp > 9 || !valueDecimal.MatchString(raw) {
		return 0, false
	}
	whole, frac, _ := strings.Cut(raw, ".")
	if len(frac) > exp {
		return 0, false
	}
	n, err := strconv.ParseInt(whole+frac+strings.Repeat("0", exp-len(frac)), 10, 64)
	return n, err == nil && int64(math.Round(float64(n)/math.Pow10(exp)*math.Pow10(exp))) == n
}

func (v Valuation) amount() float64 { return float64(v.Minor) / math.Pow10(v.Exponent) }

func evidenceBasis(v *Valuation, rc *RunContext) (string, error) {
	seen := map[string]bool{}
	asking, guide := false, false
	for _, h := range v.Listings {
		l, ok := rc.Retrieved.Listing(h)
		if !ok || !l.SafeForModel(rc.Guard) || seen[h] {
			return "", errors.New("invalid listing evidence")
		}
		seen[h] = true
		asking = asking || l.IsItemPage()
		guide = guide || l.Kind == "guide"
		l.Title, l.Condition = "", ""
		v.Records = append(v.Records, l)
	}
	v.Listings = nil
	switch {
	case asking && guide:
		return "mixed", nil
	case asking:
		return "asking", nil
	case !rc.Retrieved.SuccessfulSearch():
		return "", errors.New("a successful search is required")
	case guide:
		v.Limitation = strings.TrimSpace(guideOnly + " " + v.Limitation)
		return "guide", nil
	case v.Limitation != "":
		return "limited", nil
	default:
		return "", errors.New("a value needs a listing or a stated limitation")
	}
}

// CheckValue validates the entire proposal before classification.
func CheckValue(p ValueProposal, s ValueSnapshot, rc *RunContext) (Valuation, error) {
	v := Valuation{ValueProposal: p, Exponent: s.Exponent, Family: rc.Identity != nil && rc.Identity.Level == "family"}
	n, ok := valueMinor(p.Amount, s.Exponent)
	if !ok || p.Currency == "" || p.Currency != s.Currency {
		return v, errors.New("invalid collection amount")
	}
	v.Minor = n
	v.Limitation = strings.TrimSpace(p.Limitation)
	v.Adjustments = strings.TrimSpace(p.Adjustments)
	if len(p.Limitation) > 300 || len(p.Adjustments) > 500 || len(p.Listings) > 3 {
		return v, errors.New("too much valuation evidence")
	}
	for _, text := range []string{p.Limitation, p.Adjustments} {
		if unsupportedClaim.MatchString(text) || rc.Guard.Check(text) != nil {
			return v, errors.New("unsupported claim in value explanation")
		}
	}
	switch p.Scope {
	case "standalone", includesChildren:
	case includedPart:
		if s.Parent == nil {
			return v, errors.New("no item parent")
		}
	default:
		return v, errors.New("invalid scope")
	}
	if p.Ownership != "personal" && p.Ownership != "employer" && p.Ownership != "other" {
		return v, errors.New("invalid ownership")
	}
	if (p.Scope == includedPart || p.Ownership == "employer") && (n != 0 || v.Adjustments == "") {
		return v, errors.New("a zero and reason are required")
	}
	basis, err := evidenceBasis(&v, rc)
	if err != nil {
		return v, err
	}
	if basis != v.Basis {
		return v, errors.New("basis does not match evidence")
	}
	return v, nil
}

// Label distinguishes the valuation method from the history actor.
func (v Valuation) Label() string {
	return map[string]string{"limited": "Limited evidence", "guide": "Price guide", "asking": "Asking prices", "mixed": "Asking prices and price guide"}[v.Basis]
}

// ComposeJustification retains every fixed line within the column's byte limit.
func ComposeJustification(v Valuation, day types.Date, note string) (string, error) {
	heading := v.Label() + ", as of " + day.String() + "."
	if v.Family {
		heading = "Family-level best guess. " + heading
	}
	lines := []string{heading}
	if v.Ownership == "employer" {
		lines = append(lines, "Employer-owned: no personal resale value.")
	}
	switch v.Scope {
	case includesChildren:
		lines = append(lines, "Includes its parts.")
	case includedPart:
		lines = append(lines, "Included in its parent.")
	}
	if v.Scope == includedPart || v.Ownership == "employer" {
		lines = append(lines, v.Adjustments)
		v.Adjustments = ""
	}
	if strings.TrimSpace(note) != "" {
		lines = append(lines, strings.TrimSpace(note))
	}
	for _, l := range v.Records {
		lines = append(lines, fmt.Sprintf("%s %s (%s) %s", l.Amount(), l.Currency, l.Kind, l.URL))
	}
	if v.Limitation != "" {
		lines = append(lines, "Limitation: "+v.Limitation)
	}
	fixed := strings.Join(lines, "\n")
	if len(fixed) > 1000 {
		return "", errors.New("valuation evidence exceeds the character limit")
	}
	extra := v.Adjustments[:min(len(v.Adjustments), max(0, 999-len(fixed)))]
	for !utf8.ValidString(extra) {
		extra = extra[:len(extra)-1]
	}
	if extra != "" {
		fixed += "\n" + extra
	}
	return fixed, nil
}
