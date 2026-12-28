package repo

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type AssetID int64

func (aid AssetID) Nil() bool {
	return int64(aid) <= 0
}

func ParseAssetIDBytes(d []byte) (AssetID, bool) {
	return ParseAssetID(string(d))
}

func ParseAssetID(s string) (AssetID, bool) {
	digits, suffix, separated := strings.Cut(s, "-")
	if separated && (digits == "" || suffix == "") {
		return -1, false
	}
	digits += suffix
	if strings.ContainsFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) {
		return -1, false
	}
	id, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return -1, false
	}
	return AssetID(id), true
}

func (aid AssetID) String() string {
	if aid.Nil() {
		return ""
	}

	aidStr := fmt.Sprintf("%06d", aid)
	aidStr = fmt.Sprintf("%s-%s", aidStr[:3], aidStr[3:])
	return aidStr
}

func (aid AssetID) MarshalJSON() ([]byte, error) {
	return []byte(`"` + aid.String() + `"`), nil
}

func (aid *AssetID) UnmarshalJSON(d []byte) error {
	value := string(d)
	if strings.HasPrefix(value, "\"") {
		if err := json.Unmarshal(d, &value); err != nil {
			return err
		}
	}
	return aid.UnmarshalCSV(value)
}

func (aid AssetID) MarshalCSV() (string, error) {
	return aid.String(), nil
}

func (aid *AssetID) UnmarshalCSV(d string) error {
	if d == "" {
		*aid = 0
		return nil
	}
	id, ok := ParseAssetID(d)
	if !ok {
		return fmt.Errorf("invalid asset ID %q", d)
	}
	*aid = id
	return nil
}
