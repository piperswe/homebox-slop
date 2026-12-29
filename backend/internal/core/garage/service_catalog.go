package garage

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed operations.json
var serviceVocabulary []byte

var (
	ErrServiceInput = errors.New("invalid service record")
	serviceKey      = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,99}$`)
	serviceNumber   = regexp.MustCompile(`^-?[0-9]{1,12}(\.[0-9]{1,6})?$`)
	serviceInteger  = regexp.MustCompile(`^-?[0-9]{1,12}$`)
)

const MaxMinorUnits int64 = 1_000_000_000_000

// Limits shared by the service catalog validator and its request adapters.
const (
	MaxServiceFieldUnits         = 20
	MaxServiceFieldChoices       = 40
	MaxServiceOperationPositions = 25
	MaxServiceOperationFields    = 25
)

type ServiceField struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Units    []string `json:"units,omitempty"    extensions:"x-nullable,x-omitempty"`
	Choices  []string `json:"choices,omitempty"  extensions:"x-nullable,x-omitempty"`
	Required bool     `json:"required,omitempty" extensions:"x-nullable,x-omitempty"`
}

type OperationDefinition struct {
	Key       string         `json:"key"`
	Revision  int            `json:"revision"`
	Label     string         `json:"label"`
	Component string         `json:"component"`
	Category  string         `json:"category"`
	Action    string         `json:"action"`
	Effect    string         `json:"effect"`
	Kinds     []string       `json:"kinds,omitempty"     extensions:"x-nullable,x-omitempty"`
	Positions []string       `json:"positions,omitempty" extensions:"x-nullable,x-omitempty"`
	Fields    []ServiceField `json:"fields"`
}

type ServiceAnswer struct {
	Value string `json:"value"`
	Unit  string `json:"unit,omitempty" extensions:"x-nullable,x-omitempty"`
}

type embeddedOperation struct {
	OperationDefinition
	FieldIDs []string `json:"fields"`
}

func loadServiceOperations() []OperationDefinition {
	var vocabulary struct {
		Fields     []ServiceField      `json:"fields"`
		Operations []embeddedOperation `json:"operations"`
	}
	if err := json.Unmarshal(serviceVocabulary, &vocabulary); err != nil {
		panic(err)
	}
	fields := make(map[string]ServiceField, len(vocabulary.Fields))
	for _, field := range vocabulary.Fields {
		fields[field.ID] = field
	}
	operations := make([]OperationDefinition, 0, len(vocabulary.Operations))
	for _, embedded := range vocabulary.Operations {
		operation := embedded.OperationDefinition
		operation.Revision = 1
		operation.Fields = make([]ServiceField, 0, len(embedded.FieldIDs))
		for _, id := range embedded.FieldIDs {
			operation.Fields = append(operation.Fields, fields[id])
		}
		if err := operation.Validate(); err != nil {
			panic(err)
		}
		operations = append(operations, operation)
	}
	return operations
}

var serviceOperations = loadServiceOperations()

func Operations() []OperationDefinition {
	out := slices.Clone(serviceOperations)
	for i := range out {
		out[i] = cloneOperationDefinition(out[i])
	}
	return out
}

func BuiltinOperation(key string) (OperationDefinition, bool) {
	i, found := slices.BinarySearchFunc(serviceOperations, key, func(def OperationDefinition, key string) int {
		return strings.Compare(def.Key, key)
	})
	if !found {
		return OperationDefinition{}, false
	}
	return cloneOperationDefinition(serviceOperations[i]), true
}

func cloneOperationDefinition(definition OperationDefinition) OperationDefinition {
	definition.Kinds = slices.Clone(definition.Kinds)
	definition.Positions = slices.Clone(definition.Positions)
	definition.Fields = slices.Clone(definition.Fields)
	for i := range definition.Fields {
		definition.Fields[i].Units = slices.Clone(definition.Fields[i].Units)
		definition.Fields[i].Choices = slices.Clone(definition.Fields[i].Choices)
	}
	return definition
}

func (d OperationDefinition) Validate() error {
	if !serviceKey.MatchString(d.Key) || !serviceKey.MatchString(d.Component) ||
		!serviceKey.MatchString(d.Category) || !serviceKey.MatchString(d.Action) ||
		!serviceKey.MatchString(d.Effect) || d.Revision < 1 || !ServiceText(d.Label, 200, true) ||
		len(d.Fields) > MaxServiceOperationFields || len(d.Kinds) > 3 || len(d.Positions) > MaxServiceOperationPositions {
		return fmt.Errorf("%w: invalid operation definition %q", ErrServiceInput, d.Key)
	}
	for _, kind := range d.Kinds {
		if _, ok := Definitions().Kind(kind); !ok {
			return fmt.Errorf("%w: unknown item kind %q", ErrServiceInput, kind)
		}
	}
	if !uniqueServiceTokens(d.Kinds) || !uniqueServiceTokens(d.Positions) {
		return fmt.Errorf("%w: duplicate or invalid operation position or kind", ErrServiceInput)
	}
	seen := make(map[string]bool, len(d.Fields))
	for _, f := range d.Fields {
		if seen[f.ID] || !serviceKey.MatchString(f.ID) || !ServiceText(f.Label, 200, true) || !f.valid() {
			return fmt.Errorf("%w: invalid field %q in operation %q", ErrServiceInput, f.ID, d.Key)
		}
		seen[f.ID] = true
	}
	return nil
}

func uniqueServiceTokens(values []string) bool {
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		if seen[v] || !serviceKey.MatchString(v) {
			return false
		}
		seen[v] = true
	}
	return true
}

func (f ServiceField) valid() bool {
	if len(f.Units) > MaxServiceFieldUnits || len(f.Choices) > MaxServiceFieldChoices {
		return false
	}
	for _, values := range [][]string{f.Units, f.Choices} {
		for i, value := range values {
			if !ServiceText(value, 100, true) || slices.Contains(values[:i], value) {
				return false
			}
		}
	}
	switch f.Type {
	case "text", "date", "boolean":
		return len(f.Units) == 0 && len(f.Choices) == 0
	case "enum":
		return len(f.Units) == 0 && len(f.Choices) > 0
	case "number", "integer":
		return len(f.Choices) == 0
	default:
		return false
	}
}

func (d OperationDefinition) ValidateAnswers(answers map[string]ServiceAnswer) error {
	if len(answers) > len(d.Fields) {
		return fmt.Errorf("%w: too many operation answers", ErrServiceInput)
	}
	for id, a := range answers {
		i := slices.IndexFunc(d.Fields, func(f ServiceField) bool { return f.ID == id })
		if i < 0 || !d.Fields[i].accepts(a) {
			return fmt.Errorf("%w: invalid answer for %q", ErrServiceInput, id)
		}
	}
	for _, f := range d.Fields {
		if _, ok := answers[f.ID]; f.Required && !ok {
			return fmt.Errorf("%w: %q is required", ErrServiceInput, f.Label)
		}
	}
	return nil
}

func (f ServiceField) accepts(a ServiceAnswer) bool {
	if !ServiceText(a.Value, 1500, true) || (len(f.Units) == 0 && a.Unit != "") ||
		(len(f.Units) > 0 && !slices.Contains(f.Units, a.Unit)) {
		return false
	}
	switch f.Type {
	case "number":
		return serviceNumber.MatchString(a.Value)
	case "integer":
		return serviceInteger.MatchString(a.Value)
	case "date":
		return ValidServiceDay(a.Value)
	case "boolean":
		return a.Value == "true" || a.Value == "false"
	case "enum":
		return slices.Contains(f.Choices, a.Value)
	default:
		return true
	}
}

func ServiceText(s string, max int, required bool) bool {
	return len(s) <= max && utf8.ValidString(s) && !strings.ContainsRune(s, 0) &&
		(!required || strings.TrimSpace(s) != "")
}

func ValidServiceDay(s string) bool {
	if len(s) != len(time.DateOnly) {
		return false
	}
	day, err := time.Parse(time.DateOnly, s)
	return err == nil && HasInventoryDate(day)
}
