package v1

import (
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/samber/lo"
)

func queryUUIDList(params url.Values, key string) []uuid.UUID {
	return lo.FilterMap(params[key], func(id string, _ int) (uuid.UUID, bool) {
		uid, err := uuid.Parse(id)
		return uid, err == nil
	})
}

// queryEntityTypeIDs keeps an ID that is none as one that matches nothing.
// Dropping it would widen the search a link or saved search asks for.
func queryEntityTypeIDs(params url.Values) []uuid.UUID {
	return lo.FilterMap(params["entityTypeIds"], func(id string, _ int) (uuid.UUID, bool) {
		if uuid.Validate(id) != nil {
			// Parse is no check: it can return part of a broken ID, or ignore what
			// surrounds a good one.
			return uuid.Nil, id != ""
		}
		return uuid.MustParse(id), true
	})
}

func queryIntOrNegativeOne(s string) int {
	i, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return i
}

func queryBool(s string) bool {
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false
	}
	return b
}

// queryOptionalBool returns nil when the parameter is absent or not a boolean.
func queryOptionalBool(s string) *bool {
	b, err := strconv.ParseBool(s)
	if err != nil {
		return nil
	}
	return &b
}
