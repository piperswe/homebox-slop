package attachmentcatalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const MetadataVersion = 1

var DateKinds = []string{"issued", "captured", "released", "serviced", "effective", valueOther}

type Profile struct {
	ID     string            `json:"id"`
	Fields map[string]string `json:"fields"`
}

var Profiles = []Profile{
	{groupGeneral, map[string]string{"author": "text", "publisher": "text", "vendor": "text", "sourceUrl": "url", "language": "text", "referenceNumber": "text", "model": "text", "hardwareRevision": "text"}},
	{groupSoftware, map[string]string{"packageType": "text", "releaseChannel": "text", "releaseDate": "date", "supportEndDate": "date", "checksum": "text", "checksumAlgorithm": "text"}},
	{groupPurchase, map[string]string{"merchant": "text", "orderReference": "text", "policyReference": "text", "carrier": "text", "trackingNumber": "text", "coverageStart": "date", "coverageEnd": "date", "amount": "number", "currency": "currency"}},
	{groupTechnical, map[string]string{"partNumber": "text", "documentRevision": "text", "drawingNumber": "text", "boardNumber": "text", "units": "text", "scale": "text", "cadTool": "text", "cadToolVersion": "text"}},
	{groupMaintenance, map[string]string{"provider": "text", "technician": "text", "instrument": "text", "method": "text", "measuredValue": "number", "measuredUnit": "text", "result": "text", "nextDueDate": "date", "certificateNumber": "text", "workOrderNumber": "text"}},
	{"diagnostic", map[string]string{"sourceDevice": "text", "application": "text", "applicationVersion": "text", "environment": "text", "captureInterval": "text", "backupKind": "text", "restorePrerequisites": "text"}},
	{groupMedia, map[string]string{"creator": "text", "sender": "text", "recipient": "text", "subject": "text", "captureDate": "date", "sourcePublication": "text", "rights": "text"}},
}

func Normalize(value string) string {
	return norm.NFKC.String(cases.Fold().String(norm.NFKC.String(strings.TrimSpace(value))))
}

func NameKey(name, group string) (string, error) {
	key := Normalize(name)
	if !slices.Contains(Groups, group) || !ValidText(strings.TrimSpace(name), 100) || key == "" || !ValidText(key, 400) {
		return "", fmt.Errorf("invalid category name or group")
	}
	if key == "thumbnail" || slices.Contains(Groups, key) {
		return "", fmt.Errorf("reserved category name")
	}
	for _, category := range categories {
		if key == category.ID || key == Normalize(category.Label) || key == Normalize(category.Heading) {
			return "", fmt.Errorf("reserved category name")
		}
	}
	return key, nil
}

func ValidText(value string, max int) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= max &&
		strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) < 0
}

func Filename(value string) (string, error) {
	if !ValidText(value, 4096) || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("invalid filename")
	}
	value = path.Base(strings.ReplaceAll(value, "\\", "/"))
	if value == "." || value == ".." || value == "/" || strings.TrimSpace(value) == "" || !ValidText(value, 255) {
		return "", fmt.Errorf("invalid filename")
	}
	return value, nil
}

func ValidateCommon(description, date, kind, version string) error {
	if !ValidText(description, 4000) || !ValidText(version, 128) || (date != "" && !validDate(date)) ||
		(kind != "" && !slices.Contains(DateKinds, kind)) {
		return fmt.Errorf("invalid attachment description, date kind, date or version")
	}
	return nil
}

func validDate(value string) bool {
	date, err := time.Parse(time.DateOnly, value)
	return err == nil && date.Year() > 0 && date.Format(time.DateOnly) == value
}

var currencyPattern = regexp.MustCompile("^[A-Z]{3}$")

func KnownMetadataField(key string) bool {
	for _, profile := range Profiles {
		if _, ok := profile.Fields[key]; ok {
			return true
		}
	}
	return false
}

func ValidateMetadata(fields map[string]any) (string, error) {
	if fields == nil {
		fields = map[string]any{}
	}
	for key, value := range fields {
		var kind string
		for _, profile := range Profiles {
			if candidate, ok := profile.Fields[key]; ok {
				kind = candidate
				break
			}
		}
		text, isString := value.(string)
		valid := false
		switch kind {
		case "text":
			valid = isString && ValidText(text, 4000)
		case "date":
			valid = isString && validDate(text)
		case "currency":
			valid = isString && currencyPattern.MatchString(text)
		case "url":
			u, err := url.Parse(text)
			valid = isString && ValidText(text, 2048) && err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http")
		case "number":
			n, ok := value.(float64)
			valid = ok && !math.IsNaN(n) && !math.IsInf(n, 0)
		}
		if !valid {
			return "", fmt.Errorf("invalid metadata field %q", key)
		}
	}
	encoded, err := json.Marshal(fields)
	if err != nil || len(encoded) > 32<<10 {
		return "", fmt.Errorf("attachment metadata exceeds 32 KiB")
	}
	return string(encoded), nil
}

type Target struct {
	Platform          string   `json:"platform,omitempty"`
	PlatformOther     string   `json:"platformOther,omitempty"`
	OS                string   `json:"os,omitempty"`
	OSOther           string   `json:"osOther,omitempty"`
	OSVersion         string   `json:"osVersion,omitempty"`
	Architecture      string   `json:"architecture,omitempty"`
	ArchitectureOther string   `json:"architectureOther,omitempty"`
	DeviceModel       string   `json:"deviceModel,omitempty"`
	HardwareRevision  string   `json:"hardwareRevision,omitempty"`
	DeviceIDs         []string `json:"deviceIds,omitempty"`
}

func (target *Target) UnmarshalJSON(data []byte) error {
	type rawTarget Target
	var decoded rawTarget
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	*target = Target(decoded)
	return nil
}

var Platforms = []string{"pc", "mac", "server", "embedded", valueOther, "universal"}
var OperatingSystems = []string{"windows", "macos", "linux", "bsd", "android", "ios", valueOther, "universal"}
var Architectures = []string{"x86", "x86_64", "arm", "arm64", "riscv64", valueOther, "universal"}

func (t Target) Normalize() (Target, string, error) {
	t.Platform, t.OS, t.Architecture = Normalize(t.Platform), Normalize(t.OS), Normalize(t.Architecture)
	switch t.Architecture {
	case "amd64", "x64", "x86-64":
		t.Architecture = "x86_64"
	case "aarch64":
		t.Architecture = "arm64"
	}
	for _, entry := range []struct {
		value, other string
		allowed      []string
	}{
		{t.Platform, t.PlatformOther, Platforms}, {t.OS, t.OSOther, OperatingSystems},
		{t.Architecture, t.ArchitectureOther, Architectures},
	} {
		if (entry.value != "" && !slices.Contains(entry.allowed, entry.value)) ||
			(entry.value == valueOther) != (strings.TrimSpace(entry.other) != "") {
			return Target{}, "", fmt.Errorf("invalid platform, OS or architecture")
		}
	}
	deviceIDs := append([]string(nil), t.DeviceIDs...)
	if len(deviceIDs) > 64 {
		return Target{}, "", fmt.Errorf("too many device IDs")
	}
	for i, id := range deviceIDs {
		if !ValidText(id, 128) || Normalize(id) == "" {
			return Target{}, "", fmt.Errorf("invalid device ID")
		}
		deviceIDs[i] = Normalize(id)
	}
	slices.Sort(deviceIDs)
	t.DeviceIDs = slices.Compact(deviceIDs)
	canonical := t
	for _, field := range []*string{&canonical.PlatformOther, &canonical.OSOther, &canonical.OSVersion, &canonical.ArchitectureOther, &canonical.DeviceModel, &canonical.HardwareRevision} {
		if !ValidText(*field, 128) {
			return Target{}, "", fmt.Errorf("invalid compatibility target")
		}
		*field = Normalize(*field)
	}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return Target{}, "", err
	}
	sum := sha256.Sum256(encoded)
	return t, hex.EncodeToString(sum[:]), nil
}
