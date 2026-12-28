package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const banner = "/* post-processed by ./scripts/process-types.go */\n"

type token struct {
	value      string
	start, end int
}

type replacement struct {
	start, end int
	value      string
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "Please provide a file path as an argument")
		os.Exit(1)
	}
	if err := processFile(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func processFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	stat, err := os.Stat(path)
	if err != nil {
		return err
	}
	stage, err := os.CreateTemp(filepath.Dir(path), ".typegen-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(stage.Name()) }()
	defer func() { _ = stage.Close() }()
	if _, err = stage.WriteString(process(string(data))); err != nil {
		return err
	}
	if err = stage.Chmod(stat.Mode().Perm()); err != nil {
		return err
	}
	if err = stage.Close(); err != nil {
		return err
	}
	return os.Rename(stage.Name(), path)
}

// The generator emits ordinary identifiers, comments, literals and punctuation.
// Keep offsets so edits never reformat unrelated text.
func tokenize(source string) []token {
	var tokens []token
	for i := 0; i < len(source); {
		start := i
		switch {
		case strings.ContainsRune(" \t\r\n", rune(source[i])):
			i++
			continue
		case strings.HasPrefix(source[i:], "//"):
			if end := strings.IndexByte(source[i:], '\n'); end >= 0 {
				i += end
				continue
			}
			return tokens
		case strings.HasPrefix(source[i:], "/*"):
			if end := strings.Index(source[i+2:], "*/"); end >= 0 {
				i += end + 4
				continue
			}
			return tokens
		case strings.ContainsRune("'\""+string(rune(96)), rune(source[i])):
			quote := source[i]
			for i++; i < len(source); i++ {
				if source[i] == '\\' && i+1 < len(source) {
					i++
				} else if source[i] == quote {
					i++
					break
				}
			}
		case identifierByte(source[i]):
			for i++; i < len(source) && identifierByte(source[i]); i++ {
			}
		default:
			i++
		}
		tokens = append(tokens, token{source[start:i], start, i})
	}
	return tokens
}

func identifierByte(ch byte) bool {
	return ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '$'
}

func shortName(name string) string {
	for _, prefix := range []string{"Repo", "Services", "V1"} {
		if rest, found := strings.CutPrefix(name, prefix); found {
			name = rest
			break
		}
	}
	return strings.Replace(name, "PaginationResultRepo", "PaginationResult", 1)
}

func typeNames(tokens []token) map[string]string {
	declared := make(map[string]bool)
	targets := make(map[string][]string)
	for i, tok := range tokens {
		if tok.value != "export" || i+2 >= len(tokens) {
			continue
		}
		switch tokens[i+1].value {
		case "interface", "enum", "type":
			name := tokens[i+2].value
			declared[name] = true
			short := shortName(name)
			targets[short] = append(targets[short], name)
		}
	}
	replacements := make(map[string]string)
	for short, names := range targets {
		if declared[short] {
			continue
		}
		if len(names) == 1 {
			replacements[names[0]] = short
		} else if slices.Contains(names, "V1"+short) {
			// Prefer the HTTP response's existing public name in a collision.
			replacements["V1"+short] = short
		}
	}
	return replacements
}

var dateFields = []string{
	"createdAt", "updatedAt", "soldDate", "purchaseDate", "estimatedMarketValueDate",
	"warrantyExpires", "expiresAt", "date", "completedDate", "scheduledDate",
	"estimated_market_value_date", "garage_disposition_date", "purchase_date", "sold_date", "scheduled_date",
}

func propertyColon(tokens []token, i int) int {
	if !identifierByte(tokens[i].value[0]) || i == 0 {
		return -1
	}
	switch tokens[i-1].value {
	case "{", ";":
	default:
		return -1
	}
	j := i + 1
	if j < len(tokens) && tokens[j].value == "?" {
		j++
	}
	if j < len(tokens) && tokens[j].value == ":" {
		return j
	}
	return -1
}

func nullableType(tokens []token) bool {
	depth := 0
	union, null := false, false
	for _, tok := range tokens {
		switch tok.value {
		case "(", "[", "{", "<":
			depth++
		case ")", "]", "}", ">":
			if depth == 0 {
				return union && null
			}
			depth--
		case "null":
			null = null || depth == 0
		case "|":
			union = union || depth == 0
		case ";":
			if depth == 0 {
				return union && null
			}
		}
	}
	return union && null
}

func process(source string) string {
	tokens := tokenize(source)
	names := typeNames(tokens)
	var edits []replacement
	var interfaceName string
	for i, tok := range tokens {
		if i > 0 && tokens[i-1].value == "export" && i+1 < len(tokens) && (tok.value == "interface" || tok.value == "type") {
			interfaceName = names[tokens[i+1].value]
			if interfaceName == "" {
				interfaceName = tokens[i+1].value
			}
		}
		if colon := propertyColon(tokens, i); colon >= 0 {
			optional := nullableType(tokens[colon+1:]) || (interfaceName == "AttachmentCategoryResponse" &&
				slices.Contains([]string{"label", "heading", "name", "archived", "revision"}, tok.value))
			if colon == i+1 && optional {
				edits = append(edits, replacement{tok.end, tok.end, "?"})
			} else if colon != i+1 && !optional {
				marker := tokens[i+1]
				edits = append(edits, replacement{marker.start, marker.end, ""})
			}
			value := colon + 1
			if value < len(tokens) && tokens[value].value == "string" && slices.Contains(dateFields, tok.value) &&
				(tok.value != "date" || interfaceName != "AttachmentDetails") &&
				(value+1 == len(tokens) || tokens[value+1].value == ";" || tokens[value+1].value == "|" || tokens[value+1].value == "}") {
				edits = append(edits, replacement{tokens[value].start, tokens[value].end, "Date | string"})
			}
			continue
		}
		if name, exists := names[tok.value]; exists {
			edits = append(edits, replacement{tok.start, tok.end, name})
		}
	}
	var output strings.Builder
	if !strings.HasPrefix(source, banner) {
		output.WriteString(banner)
	}
	start := 0
	for _, edit := range edits {
		output.WriteString(source[start:edit.start])
		output.WriteString(edit.value)
		start = edit.end
	}
	output.WriteString(source[start:])
	return output.String()
}
