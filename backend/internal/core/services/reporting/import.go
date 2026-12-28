package reporting

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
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
	ErrInvalidCSV             = errors.New("invalid CSV import")
	errCSVHeaderTooLong       = errors.New("CSV/TSV header exceeds 1 MiB")
	ErrNoHomeboxHeaders       = errors.New("no headers found")
	ErrMissingRequiredHeaders = errors.New("missing required headers `" + HeaderHBLocation + "` or `" + HeaderHBName + "`")
)

const maxCSVHeaderBytes = 1 << 20

// readCSVHeader counts delimiters in the first record, including multiline
// fields. Only a quote at the start of a field can open a quoted field.
func readCSVHeader(input *bufio.Reader) ([]byte, rune, error) {
	if prefix, _ := input.Peek(3); bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = input.Discard(3)
	}
	var header []byte
	quoted, fieldStart := false, true
	commas, tabs := 0, 0
	for {
		b, err := input.ReadByte()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, 0, err
		}
		if len(header) == maxCSVHeaderBytes {
			return nil, 0, fmt.Errorf("%w: %w", ErrInvalidCSV, errCSVHeaderTooLong)
		}
		header = append(header, b)
		if quoted {
			if b == '"' {
				next, _ := input.Peek(1)
				if len(next) == 1 && next[0] == '"' {
					if len(header) == maxCSVHeaderBytes {
						return nil, 0, fmt.Errorf("%w: %w", ErrInvalidCSV, errCSVHeaderTooLong)
					}
					_, _ = input.Discard(1)
					header = append(header, '"')
					continue
				}
				quoted = false
			}
			continue
		}
		if b == '\n' {
			break
		}
		quoted = b == '"' && fieldStart
		fieldStart = b == ',' || b == '\t'
		switch b {
		case ',':
			commas++
		case '\t':
			tabs++
		}
	}
	switch {
	case tabs > commas:
		return header, '\t', nil
	case commas > tabs:
		return header, ',', nil
	case commas == 0:
		return nil, 0, fmt.Errorf("%w: could not determine separator", ErrInvalidCSV)
	default:
		return nil, 0, fmt.Errorf("%w: ambiguous CSV/TSV separators in header", ErrInvalidCSV)
	}
}

func readRawCsv(r io.Reader) ([][]string, error) {
	input := bufio.NewReader(r)
	header, sep, err := readCSVHeader(input)
	if err != nil {
		return nil, err
	}
	reader := csv.NewReader(io.MultiReader(bytes.NewReader(header), input))
	reader.Comma = sep
	rows, err := reader.ReadAll()
	if errors.Is(err, csv.ErrBareQuote) || errors.Is(err, csv.ErrQuote) || errors.Is(err, csv.ErrFieldCount) {
		return nil, fmt.Errorf("%w: %w", ErrInvalidCSV, err)
	}
	return rows, err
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
