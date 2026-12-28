package garage

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

//go:embed operation_search.json
var operationSearchJSON []byte

type operationSearch struct {
	Aliases    []string `json:"aliases"`
	Propulsion []string `json:"propulsion"`
	FinalDrive []string `json:"finalDrive"`
	Suspension []string `json:"suspension"`
}

var operationSearchData = func() map[string]operationSearch {
	var data map[string]operationSearch
	if err := json.Unmarshal(operationSearchJSON, &data); err != nil {
		panic(err)
	}
	return data
}()

func OperationAliases(key string) []string {
	return slices.Clone(operationSearchData[key].Aliases)
}

func OperationEquipmentMatches(key, propulsion, finalDrive, suspension string) bool {
	metadata := operationSearchData[key]
	matches := func(value string, allowed []string) bool {
		return value == "" || value == "other" || len(allowed) == 0 || slices.Contains(allowed, value)
	}
	return matches(propulsion, metadata.Propulsion) &&
		matches(finalDrive, metadata.FinalDrive) && matches(suspension, metadata.Suspension)
}

func SearchOperation(def OperationDefinition, aliases []string, query string) bool {
	normalize := func(text string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case unicode.IsLetter(r), unicode.IsDigit(r):
				return r
			case unicode.IsMark(r):
				return -1
			default:
				return ' '
			}
		}, cases.Fold().String(norm.NFKD.String(text)))
	}
	words := strings.Fields(normalize(query))
	if len(words) == 0 {
		return true
	}
	search := normalize(strings.Join(append([]string{def.Label, def.Key, def.Category}, aliases...), " "))
	for _, word := range words {
		if !strings.Contains(search, word) {
			return false
		}
	}
	return true
}
