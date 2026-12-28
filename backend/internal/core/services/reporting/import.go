package reporting

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"strings"

	"github.com/samber/lo"
)

// Required column headers in CSV/TSV imports. Exported so tests and other
// packages share the same canonical strings.
const (
	HeaderHBLocation = "HB.location"
	HeaderHBName     = "HB.name"
)

var (
	ErrNoHomeboxHeaders       = errors.New("no headers found")
	ErrMissingRequiredHeaders = errors.New("missing required headers `" + HeaderHBLocation + "` or `" + HeaderHBName + "`")
)

// determineSeparator determines the separator used in the CSV file
// It returns the separator as a rune and an error if it could not be determined
//
// It is assumed that the first row is the header row and that the separator is the same
// for all rows.
//
// Supported separators are `,` and `\t`
func determineSeparator(data []byte) (rune, error) {
	// Count only separators outside quoted fields. Quotes may contain either
	// separator and even newlines; doubled quotes do not close the field.
	var quoted bool
	commas, tabs := 0, 0
	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '"':
			if quoted && i+1 < len(data) && data[i+1] == '"' {
				i++
			} else {
				quoted = !quoted
			}
		case '\n':
			if !quoted {
				i = len(data)
			}
		case ',':
			if !quoted {
				commas++
			}
		case '\t':
			if !quoted {
				tabs++
			}
		}
	}
	switch {
	case tabs > commas:
		return '\t', nil
	case commas > tabs:
		return ',', nil
	case commas == 0:
		return 0, errors.New("could not determine separator")
	default:
		return 0, errors.New("ambiguous CSV/TSV separators in header")
	}
}

// readRawCsv detects the delimiter in the full first record, then replays
// that record to encoding/csv along with the rest of the buffered input.
func readRawCsv(r io.Reader) ([][]string, error) {
	input := bufio.NewReader(r)
	var header []byte
	quoted := false
	for {
		line, err := input.ReadBytes('\n')
		header = append(header, line...)
		if bytes.Count(line, []byte{'"'})%2 != 0 {
			quoted = !quoted
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if !quoted || errors.Is(err, io.EOF) {
			break
		}
	}
	header = bytes.TrimPrefix(header, []byte{0xef, 0xbb, 0xbf})
	sep, err := determineSeparator(header)
	if err != nil {
		return nil, err
	}
	reader := csv.NewReader(io.MultiReader(bytes.NewReader(header), input))
	reader.Comma = sep
	return reader.ReadAll()
}

// parseHeaders parses the homebox headers from the CSV file and returns a map of the headers
// and their column index as well as a list of the field headers (HB.field.*) in the order
// they appear in the CSV file
//
// It returns an error if no homebox headers are found
func parseHeaders(headers []string) (hbHeaders map[string]int, fieldHeaders []string, err error) {
	hbHeaders = map[string]int{} // initialize map

	for col, h := range headers {
		if strings.HasPrefix(h, "HB.field.") {
			fieldHeaders = append(fieldHeaders, h)
		}

		if strings.HasPrefix(h, "HB.") {
			hbHeaders[h] = col
		}
	}

	if len(hbHeaders) == 0 {
		return nil, nil, ErrNoHomeboxHeaders
	}

	required := []string{HeaderHBLocation, HeaderHBName}
	if !lo.EveryBy(required, func(h string) bool {
		return lo.HasKey(hbHeaders, h)
	}) {
		return nil, nil, ErrMissingRequiredHeaders
	}

	return hbHeaders, fieldHeaders, nil
}
