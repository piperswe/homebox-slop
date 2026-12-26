package catalog

import "fmt"

// Snapshot retains the source fact and owner-confirmed applicability at adoption.
// Local schedule settings live on the M4 revision; UUID relationships are typed
// database columns and never embedded in this exportable payload.
type Snapshot struct {
	Schema      int               `json:"schema"`
	Version     string            `json:"version"`
	CatalogHash string            `json:"catalogHash"`
	Rule        Rule              `json:"rule"`
	Vehicle     Vehicle           `json:"vehicle"`
	Answers     map[string]string `json:"answers"`
	Duty        string            `json:"duty"`
}

func (s Snapshot) Validate() error {
	if s.Schema != SchemaVersion || !keyPattern.MatchString(s.Version) || !ValidDigest(s.CatalogHash) ||
		(s.Duty != Normal && s.Duty != Severe) || !validIdentity(s.Vehicle.Kind, s.Vehicle.Make, s.Vehicle.Model, s.Vehicle.Market) ||
		(s.Vehicle.Year != 0 && (s.Vehicle.Year < 1800 || s.Vehicle.Year > 2200)) {
		return fmt.Errorf("%w: invalid source snapshot or vehicle identity", ErrInput)
	}
	if err := s.Rule.Validate(); err != nil {
		return err
	}
	if err := validateSelectors(s.Vehicle.Profile, profileKeys); err != nil {
		return err
	}
	if err := CheckAnswers(s.Answers); err != nil {
		return err
	}
	if missing, fits := s.Rule.Applies.Match(s.Vehicle, s.Answers, s.Duty); !fits || len(missing) != 0 {
		return fmt.Errorf("%w: snapshot applicability does not match its vehicle", ErrInput)
	}
	return nil
}

func CanonicalMarket(value string) string { return marketKey(value) }

func EqualLabel(left, right string) bool { return normalized(left) == normalized(right) }

func (c Component) Matches(make, model, assembly, position string) bool {
	if !EqualLabel(c.Make, make) || !EqualLabel(c.Model, model) || c.Assembly != assembly {
		return false
	}
	for _, allowed := range c.Positions {
		if position == allowed {
			return true
		}
	}
	return false
}
