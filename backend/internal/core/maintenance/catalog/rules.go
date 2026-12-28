package catalog

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

const ConditionMode = "condition"

var keyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,159}$`)

type Rule struct {
	Key               string       `json:"key"`
	Revision          int          `json:"revision"`
	Operation         string       `json:"operation"`
	OperationRevision int          `json:"operationRevision"`
	Effect            string       `json:"effect"`
	Mode              string       `json:"mode"`
	Applies           Scope        `json:"applies"`
	Limits            []Limit      `json:"limits"                 extensions:"x-nullable"`
	Condition         *Condition   `json:"condition,omitempty"`
	Group             string       `json:"group,omitempty"`
	PartialGroup      bool         `json:"partialGroup,omitempty"`
	Alternative       string       `json:"alternative,omitempty"`
	Sources           []FactSource `json:"sources"`
	Notes             []string     `json:"notes,omitempty"`
}

// Value retains the original numbers and units even when two values don't
// convert exactly. One published threshold is selected before evaluation.
type Value struct {
	Amount string `json:"amount"`
	Unit   string `json:"unit"`
}

type Limit struct {
	Variant   string           `json:"variant"`
	Calendar  []Value          `json:"calendar,omitempty"`
	Dimension garage.Dimension `json:"dimension,omitempty"`
	Usage     []Value          `json:"usage,omitempty"`
}

type Condition struct {
	Signal     string                            `json:"signal"`
	Comparison garage.ServiceConditionComparison `json:"comparison"`
	Threshold  *Value                            `json:"threshold,omitempty"`
}

func (r Rule) Namespace() string {
	prefix, _, _ := strings.Cut(r.Key, ".")
	return prefix
}

func validIdentity(kind, make, model, market string) bool {
	_, ok := garage.Definitions().Kind(kind)
	return ok && garage.ServiceText(make, 100, true) && garage.ServiceText(model, 160, true) && regexpMarket(market)
}

func regexpMarket(value string) bool {
	return len(value) == 2 && value[0] >= 'A' && value[0] <= 'Z' && value[1] >= 'A' && value[1] <= 'Z'
}

func sourceURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && garage.ServiceText(value, 1000, true)
}

func ValidDigest(value string) bool {
	_, err := hex.DecodeString(value)
	return len(value) == 64 && strings.ToLower(value) == value && err == nil
}

func (source FactSource) validate(namespace string) error {
	if !garage.ServiceText(source.Publisher, 160, true) || !garage.ServiceText(source.Document, 240, true) ||
		!garage.ServiceText(source.Edition, 200, true) || !garage.ServiceText(source.Locator, 350, true) || !sourceURL(source.URL) {
		return fmt.Errorf("%w: incomplete source citation", ErrInput)
	}
	if len(source.Related) > 6 {
		return fmt.Errorf("%w: too many related source citations", ErrInput)
	}
	for _, related := range source.Related {
		if !garage.ServiceText(related.Publisher, 160, true) || !garage.ServiceText(related.Document, 240, true) ||
			!garage.ServiceText(related.Locator, 350, true) || !sourceURL(related.URL) {
			return fmt.Errorf("%w: invalid related source citation", ErrInput)
		}
	}
	if namespace == LocalNamespace {
		if source.Evidence != "" || source.Fingerprint != "" || source.ReviewedBy != "" || source.ReviewedOn != "" {
			return fmt.Errorf("%w: local sources cannot assert Homebox review", ErrInput)
		}
		return nil
	}
	if _, err := time.Parse(time.DateOnly, source.ReviewedOn); err != nil || !ValidDigest(source.Fingerprint) ||
		!garage.ServiceText(source.ReviewedBy, 120, true) || !garage.ServiceText(source.Evidence, 255, true) {
		return fmt.Errorf("%w: incomplete independent-review provenance", ErrInput)
	}
	return nil
}

func (b Bundle) validate(namespace string) error {
	if b.Schema != SchemaVersion || b.Namespace != namespace || (namespace != BuiltinNamespace && namespace != LocalNamespace) ||
		!keyPattern.MatchString(b.Version) || len(b.Rules) > 6000 || len(b.Identities) > 45000 || b.Rules == nil || b.Identities == nil {
		return fmt.Errorf("%w: unsupported catalog schema, namespace or size", ErrInput)
	}
	identities := make(map[string]bool, len(b.Identities))
	for _, identity := range b.Identities {
		key := identity.sortKey()
		if !validIdentity(identity.Kind, identity.Make, identity.Model, identity.Market) || (identity.Year != 0 && (identity.Year < 1800 || identity.Year > 2200)) ||
			!garage.ServiceText(identity.Generation, 100, false) || !sourceURL(identity.SourceURL) || identities[key] ||
			!slices.Contains([]string{"regulator", "manufacturer", "factory_build", LocalNamespace}, identity.Basis) || ((identity.Basis == LocalNamespace) != (namespace == LocalNamespace)) {
			return fmt.Errorf("%w: invalid or duplicate identity for %s %s", ErrInput, identity.Make, identity.Model)
		}
		identities[key] = true
	}
	keys := make(map[string]bool, len(b.Rules))
	for _, rule := range b.Rules {
		if rule.Namespace() != namespace || keys[rule.Key] {
			return fmt.Errorf("%w: duplicate or wrong-namespace rule %q", ErrInput, rule.Key)
		}
		keys[rule.Key] = true
		if err := rule.Validate(); err != nil {
			return fmt.Errorf("rule %q: %w", rule.Key, err)
		}
	}
	return validateRuleOverlap(b.Rules)
}

func validateRuleOverlap(rules []Rule) error {
	byOperation := make(map[string][]Rule)
	for _, rule := range rules {
		bucket := rule.Applies.modelKey() + "\x00" + rule.Operation
		for _, peer := range byOperation[bucket] {
			if overlap(rule.Applies, peer.Applies) && (rule.Alternative == "" || rule.Alternative != peer.Alternative) {
				return fmt.Errorf("%w: overlapping rules %q and %q", ErrInput, peer.Key, rule.Key)
			}
		}
		byOperation[bucket] = append(byOperation[bucket], rule)
	}
	return nil
}

func (r Rule) Validate() error {
	namespace, name, hasNamespace := strings.Cut(r.Key, ".")
	if !hasNamespace || slices.Contains(strings.Split(name, "."), "") || !keyPattern.MatchString(r.Key) || (namespace != BuiltinNamespace && namespace != LocalNamespace) || r.Key == namespace || r.Revision < 1 ||
		len(r.Sources) == 0 || len(r.Sources) > 16 || (r.Group != "" && !keyPattern.MatchString(r.Group)) ||
		(r.Alternative != "" && !keyPattern.MatchString(r.Alternative)) || (r.PartialGroup && r.Group == "") || len(r.Notes) > 8 {
		return fmt.Errorf("%w: invalid rule identity or source records", ErrInput)
	}
	if err := r.Applies.validate(); err != nil {
		return err
	}
	op, ok := garage.BuiltinOperation(r.Operation)
	if !ok || op.Revision != r.OperationRevision || op.Effect != r.Effect || op.Effect == "expense_recorded" ||
		(len(op.Kinds) > 0 && !slices.Contains(op.Kinds, r.Applies.Kind)) {
		return fmt.Errorf("%w: unsupported operation, effect or vehicle kind", ErrInput)
	}
	if err := r.Applies.Component.validate(op.Positions); err != nil {
		return err
	}
	seenSources := map[string]bool{}
	for _, source := range r.Sources {
		if err := source.validate(namespace); err != nil {
			return err
		}
		id := source.Evidence + "\x00" + source.URL + "\x00" + source.Locator
		if seenSources[id] {
			return fmt.Errorf("%w: duplicate source citation", ErrInput)
		}
		seenSources[id] = true
	}
	for _, note := range r.Notes {
		if !garage.ServiceText(note, 300, true) {
			return fmt.Errorf("%w: invalid source limitation", ErrInput)
		}
	}
	return r.validateSchedule()
}

func (component *Component) validate(positions []string) error {
	if component == nil {
		return nil
	}
	if !garage.ServiceText(component.Make, 100, true) || !garage.ServiceText(component.Model, 160, true) ||
		!keyPattern.MatchString(component.Assembly) || len(component.Positions) == 0 ||
		slices.ContainsFunc(component.Positions, func(position string) bool { return !slices.Contains(positions, position) }) {
		return fmt.Errorf("%w: invalid installed assembly and position", ErrInput)
	}
	for i, pos := range component.Positions {
		if slices.Contains(component.Positions[:i], pos) {
			return fmt.Errorf("%w: repeated component position", ErrInput)
		}
	}
	return nil
}

func (r Rule) validateSchedule() error {
	id := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	target := garage.ServiceTarget{Operation: r.Operation, Effect: r.Effect}
	if r.Mode == ConditionMode {
		if r.Condition == nil || len(r.Limits) != 0 || !garage.ServiceText(r.Condition.Signal, 100, true) {
			return fmt.Errorf("%w: condition rule requires one signal and no intervals", ErrInput)
		}
		signal := r.Condition
		rule := garage.ServiceConditionRule{ID: id, RevisionID: id, Target: target, Signal: signal.Signal, Comparison: signal.Comparison}
		if v := signal.Threshold; v != nil {
			if !validCatalogConditionThreshold(signal.Signal, *v) {
				return fmt.Errorf("%w: unsupported condition amount or unit", ErrInput)
			}
			rule.Threshold, rule.Unit = v.Amount, v.Unit
		}
		return rule.Validate()
	}
	if r.Condition != nil || len(r.Limits) == 0 || len(r.Limits) > 4 {
		return fmt.Errorf("%w: invalid calendar or usage limits", ErrInput)
	}
	limits := map[string]garage.ServiceIntervalLimit{}
	for _, limit := range r.Limits {
		if !slices.Contains([]string{"initial", "subsequent", "severe_initial", "severe_subsequent"}, limit.Variant) ||
			(r.Applies.Duty != "" && strings.HasPrefix(limit.Variant, "severe_")) {
			return fmt.Errorf("%w: invalid interval variant", ErrInput)
		}
		if _, duplicate := limits[limit.Variant]; duplicate {
			return fmt.Errorf("%w: repeated interval variant", ErrInput)
		}
		months, days, err := limit.CalendarInterval()
		if err != nil {
			return err
		}
		definition := garage.ServiceIntervalLimit{}
		if months > 0 || days > 0 {
			definition.Calendar = &garage.ServiceCalendarInterval{Months: months, Days: days}
		}
		if err := limit.validateUsage(); err != nil {
			return err
		}
		if sourceValue, ok := limit.SelectUsage(""); ok {
			definition.Usage = &garage.ServiceUsageLimit{MeterID: id, Dimension: limit.Dimension, Unit: sourceValue.Unit, Amount: sourceValue.Amount}
		}
		limits[limit.Variant] = definition
	}
	for _, severe := range []bool{false, true} {
		repeat := limits["subsequent"]
		initial, haveInitial := limits["initial"]
		if severe {
			if value, ok := limits["severe_subsequent"]; ok {
				repeat = value
			}
			if value, ok := limits["severe_initial"]; ok {
				initial, haveInitial = value, true
			}
		}
		rule := garage.ServiceIntervalRule{ID: id, RevisionID: id, Target: target, Mode: garage.ServiceIntervalMode(r.Mode), Subsequent: repeat}
		if haveInitial {
			rule.Initial = &initial
		}
		if err := rule.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func validCatalogConditionThreshold(signal string, value Value) bool {
	if !positive(value.Amount) {
		return false
	}
	switch signal {
	case "cold_pressure", "tread_depth":
		_, _, err := garage.NormalizeWheelQuantity(signal, value.Amount, value.Unit)
		return err == nil
	default:
		return slices.Contains([]string{"mm", "in", "percent"}, value.Unit)
	}
}

func (l Limit) CalendarInterval() (months, days int, err error) {
	if len(l.Calendar) > 1 {
		return 0, 0, fmt.Errorf("%w: an interval can contain one published calendar threshold", ErrInput)
	}
	if len(l.Calendar) == 0 {
		return 0, 0, nil
	}
	value := l.Calendar[0]
	n, err := strconv.Atoi(value.Amount)
	if err != nil || n <= 0 || n > 36_600 || strconv.Itoa(n) != value.Amount {
		return 0, 0, fmt.Errorf("%w: invalid calendar amount", ErrInput)
	}
	switch value.Unit {
	case "day":
		return 0, n, nil
	case "week":
		if n <= 36_600/7 {
			return 0, 7 * n, nil
		}
	case "month":
		if n <= 1200 {
			return n, 0, nil
		}
	case "year":
		if n <= 1200/12 {
			return 12 * n, 0, nil
		}
	default:
		return 0, 0, fmt.Errorf("%w: invalid calendar unit", ErrInput)
	}
	return 0, 0, fmt.Errorf("%w: converted calendar interval is outside the supported range", ErrInput)
}

func (l Limit) validateUsage() error {
	if len(l.Usage) == 0 && l.Dimension == "" {
		return nil
	}
	if len(l.Usage) == 0 || len(l.Usage) > 2 || !slices.Contains([]garage.Dimension{garage.Distance, garage.Duration, garage.Cycles}, l.Dimension) {
		return fmt.Errorf("%w: invalid meter dimension", ErrInput)
	}
	for i, v := range l.Usage {
		if _, err := garage.NormalizeQuantity(v.Amount, v.Unit, l.Dimension); err != nil || !positive(v.Amount) ||
			slices.ContainsFunc(l.Usage[:i], func(p Value) bool { return p.Unit == v.Unit }) {
			return fmt.Errorf("%w: invalid published meter value", ErrInput)
		}
	}
	return nil
}

func positive(s string) bool {
	value, ok := new(big.Rat).SetString(s)
	return ok && value.Sign() > 0
}

func (l Limit) SelectUsage(preferred string) (Value, bool) {
	if len(l.Usage) == 0 {
		return Value{}, false
	}
	for _, value := range l.Usage {
		if value.Unit == preferred {
			return value, true
		}
	}
	return l.Usage[0], true
}
