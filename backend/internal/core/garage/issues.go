package garage

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

var ErrIssueInput = errors.New("invalid Garage issue, inspection, or restoration input")

type IssueState string

const (
	IssueOpen          IssueState = "open"
	IssueInvestigating IssueState = "investigating"
	IssueMonitoring    IssueState = "monitoring"
	IssueResolved      IssueState = "resolved"
	IssueReopened      IssueState = "reopened"
)

func (s IssueState) CanTransition(to IssueState) bool {
	switch s {
	case IssueOpen, IssueReopened, IssueInvestigating, IssueMonitoring:
		return to != s && slices.Contains([]IssueState{IssueInvestigating, IssueMonitoring, IssueResolved}, to)
	case IssueResolved:
		return to == IssueReopened
	default:
		return false
	}
}

func IssueText(name, value string, limit int, required bool) error {
	if required && strings.TrimSpace(value) == "" {
		return fmt.Errorf("%w: %s is required", ErrIssueInput, name)
	}
	if len(value) > limit || strings.ContainsRune(value, 0) {
		return fmt.Errorf("%w: %s must contain at most %d bytes without NUL", ErrIssueInput, name, limit)
	}
	return nil
}

func IssueDate(day, through string) error {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil || !HasInventoryDate(date) || (through != "" && day > through) {
		return fmt.Errorf("%w: %q is outside the allowed calendar dates", ErrIssueInput, day)
	}
	return nil
}

var inspectionDecimal = regexp.MustCompile(`^-?[0-9]{1,12}(\.[0-9]{1,6})?$`)

type InspectionCheck struct {
	Name   string `json:"name"`
	Unit   string `json:"unit"`
	Method string `json:"method"`
}

type InspectionAnswer struct {
	Outcome string `json:"outcome"`
	Value   string `json:"value"`
}

type InspectionResult struct {
	InspectionCheck
	InspectionAnswer
}

func ValidateInspectionChecks(checks []InspectionCheck) error {
	if len(checks) == 0 || len(checks) > 50 {
		return fmt.Errorf("%w: supply between 1 and 50 checklist items", ErrIssueInput)
	}
	seen := make(map[string]struct{}, len(checks))
	for _, check := range checks {
		if err := errors.Join(
			IssueText("check name", check.Name, 160, true),
			IssueText("check unit", check.Unit, 30, false),
			IssueText("measurement method", check.Method, 250, false),
		); err != nil {
			return err
		}
		name := strings.ToLower(strings.TrimSpace(check.Name))
		if _, exists := seen[name]; exists {
			return fmt.Errorf("%w: checklist names must be distinct", ErrIssueInput)
		}
		seen[name] = struct{}{}
	}
	return nil
}

func InspectionResults(checks []InspectionCheck, answers []InspectionAnswer) ([]InspectionResult, error) {
	if err := ValidateInspectionChecks(checks); err != nil {
		return nil, err
	}
	if len(checks) != len(answers) {
		return nil, fmt.Errorf("%w: each checklist item needs an outcome", ErrIssueInput)
	}
	results := make([]InspectionResult, len(checks))
	for i, answer := range answers {
		switch answer.Outcome {
		case "pass", "fail":
			if (strings.TrimSpace(checks[i].Unit) != "" && !inspectionDecimal.MatchString(answer.Value)) ||
				(strings.TrimSpace(checks[i].Unit) == "" && answer.Value != "") {
				return nil, fmt.Errorf("%w: %s must match its checklist measurement unit", ErrIssueInput, checks[i].Name)
			}
		case "not_checked":
			if answer.Value != "" {
				return nil, fmt.Errorf("%w: unchecked items cannot contain measurements", ErrIssueInput)
			}
		default:
			return nil, fmt.Errorf("%w: invalid checklist outcome", ErrIssueInput)
		}
		results[i] = InspectionResult{InspectionCheck: checks[i], InspectionAnswer: answer}
	}
	return results, nil
}
