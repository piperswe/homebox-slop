package reporting

import (
	"strings"

	"github.com/samber/lo"
)

func parseSeparatedString(s string, sep string) ([]string, error) {
	list := strings.Split(s, sep)

	trimmed := lo.Map(list, func(s string, _ int) string {
		return strings.TrimSpace(s)
	})

	return lo.Filter(trimmed, func(s string, _ int) bool {
		return s != ""
	}), nil
}
