package genesis

// Ordered JSON support: the Python original used json.loads/json.dumps, which
// preserve object member order. The genesis blocks patched into
// network_params.cpp must keep the node CLI's member order, so this file
// implements a small order-preserving JSON parser and a renderer that matches
// json.dumps(value, indent=2) (with Python's default ensure_ascii=True).

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Value kinds: *Object, Array, string, RawNumber, bool, nil.

// Object is a JSON object that remembers its member order.
type Object struct {
	Keys   []string
	Values map[string]any
}

// NewObject returns an empty ordered object.
func NewObject() *Object {
	return &Object{Values: map[string]any{}}
}

// Set assigns value to key, keeping the first position of the key.
func (o *Object) Set(key string, value any) {
	if _, exists := o.Values[key]; !exists {
		o.Keys = append(o.Keys, key)
	}
	o.Values[key] = value
}

// Get returns the value stored for key.
func (o *Object) Get(key string) (any, bool) {
	value, exists := o.Values[key]
	return value, exists
}

// Has reports whether key is present.
func (o *Object) Has(key string) bool {
	_, exists := o.Values[key]
	return exists
}

// Array is a JSON array.
type Array []any

// RawNumber keeps a JSON number exactly as it appeared in the source text.
type RawNumber string

// UnmarshalOrdered parses a single JSON value, preserving member order.
func UnmarshalOrdered(data []byte) (any, error) {
	value, _, err := parseValue(data, 0)
	if err != nil {
		return nil, err
	}
	return value, nil
}

// ScanBlocks mirrors the Python original's stdout scan: it tries to decode an
// object at every '{' and keeps the ones carrying "type" and "source".
func ScanBlocks(stdout string) []*Object {
	data := []byte(stdout)
	var blocks []*Object
	for i := 0; i < len(data); i++ {
		if data[i] != '{' {
			continue
		}
		value, _, err := parseValue(data, i)
		if err != nil {
			continue
		}
		object, ok := value.(*Object)
		if !ok {
			continue
		}
		if object.Has("type") && object.Has("source") {
			blocks = append(blocks, object)
		}
	}
	return blocks
}

// Marshal renders value the way Python's json.dumps(value, indent=2) would.
func Marshal(value any) string {
	var out strings.Builder
	marshal(&out, value, 0)
	return out.String()
}

func marshal(out *strings.Builder, value any, depth int) {
	switch typed := value.(type) {
	case *Object:
		if len(typed.Keys) == 0 {
			out.WriteString("{}")
			return
		}
		out.WriteString("{\n")
		for i, key := range typed.Keys {
			if i > 0 {
				out.WriteString(",\n")
			}
			out.WriteString(strings.Repeat(" ", 2*(depth+1)))
			out.WriteString(quoteString(key))
			out.WriteString(": ")
			marshal(out, typed.Values[key], depth+1)
		}
		out.WriteString("\n" + strings.Repeat(" ", 2*depth) + "}")
	case Array:
		if len(typed) == 0 {
			out.WriteString("[]")
			return
		}
		out.WriteString("[\n")
		for i, item := range typed {
			if i > 0 {
				out.WriteString(",\n")
			}
			out.WriteString(strings.Repeat(" ", 2*(depth+1)))
			marshal(out, item, depth+1)
		}
		out.WriteString("\n" + strings.Repeat(" ", 2*depth) + "]")
	case string:
		out.WriteString(quoteString(typed))
	case RawNumber:
		out.WriteString(string(typed))
	case bool:
		if typed {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case nil:
		out.WriteString("null")
	default:
		out.WriteString(fmt.Sprintf("%v", typed))
	}
}

// quoteString escapes s the way Python's json.dumps does for a str member:
// quotes and backslashes are escaped, control characters use \uXXXX, and
// non-ASCII characters are escaped as \uXXXX (ensure_ascii default).
func quoteString(s string) string {
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		default:
			if r < 0x20 {
				out.WriteString(fmt.Sprintf(`\u%04x`, r))
			} else if r < 0x7f {
				out.WriteRune(r)
			} else if r > 0xffff {
				high, low := utf16.EncodeRune(r)
				out.WriteString(fmt.Sprintf(`\u%04x\u%04x`, high, low))
			} else {
				out.WriteString(fmt.Sprintf(`\u%04x`, r))
			}
		}
	}
	out.WriteByte('"')
	return out.String()
}

// ReprJSON formats a decoded JSON value the way Python's repr() prints the
// dict it produced, for the error messages the original prints.
func ReprJSON(value any) string {
	switch typed := value.(type) {
	case *Object:
		if len(typed.Keys) == 0 {
			return "{}"
		}
		var parts []string
		for _, key := range typed.Keys {
			parts = append(parts, reprString(key)+": "+ReprJSON(typed.Values[key]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case Array:
		var parts []string
		for _, item := range typed {
			parts = append(parts, ReprJSON(item))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case string:
		return reprString(typed)
	case RawNumber:
		return string(typed)
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case nil:
		return "None"
	default:
		return fmt.Sprintf("%v", typed)
	}
}

// ReprString formats s the way Python's repr() would, for the error
// messages the original prints.
func ReprString(s string) string {
	return reprString(s)
}

func reprString(s string) string {
	var out strings.Builder
	out.WriteByte('\'')
	for _, r := range s {
		switch r {
		case '\'':
			out.WriteString(`\'`)
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if r < 0x20 {
				out.WriteString(fmt.Sprintf(`\x%02x`, r))
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('\'')
	return out.String()
}

// --- parser ---

func skipSpace(data []byte, pos int) int {
	for pos < len(data) {
		switch data[pos] {
		case ' ', '\t', '\n', '\r':
			pos++
		default:
			return pos
		}
	}
	return pos
}

func parseValue(data []byte, pos int) (any, int, error) {
	pos = skipSpace(data, pos)
	if pos >= len(data) {
		return nil, pos, fmt.Errorf("unexpected end of JSON input")
	}
	switch data[pos] {
	case '{':
		return parseObject(data, pos)
	case '[':
		return parseArray(data, pos)
	case '"':
		return parseString(data, pos)
	case 't':
		if bytesAt(data, pos, "true") {
			return true, pos + 4, nil
		}
	case 'f':
		if bytesAt(data, pos, "false") {
			return false, pos + 5, nil
		}
	case 'n':
		if bytesAt(data, pos, "null") {
			return nil, pos + 4, nil
		}
	}
	return parseNumber(data, pos)
}

func bytesAt(data []byte, pos int, word string) bool {
	return pos+len(word) <= len(data) && string(data[pos:pos+len(word)]) == word
}

func parseObject(data []byte, pos int) (any, int, error) {
	if data[pos] != '{' {
		return nil, pos, fmt.Errorf("expected '{'")
	}
	object := NewObject()
	pos++
	pos = skipSpace(data, pos)
	if pos < len(data) && data[pos] == '}' {
		return object, pos + 1, nil
	}
	for {
		pos = skipSpace(data, pos)
		if pos >= len(data) || data[pos] != '"' {
			return nil, pos, fmt.Errorf("expected string key")
		}
		key, next, err := parseString(data, pos)
		if err != nil {
			return nil, next, err
		}
		pos = skipSpace(data, next)
		if pos >= len(data) || data[pos] != ':' {
			return nil, pos, fmt.Errorf("expected ':' after key")
		}
		value, next, err := parseValue(data, pos+1)
		if err != nil {
			return nil, next, err
		}
		object.Set(key, value)
		pos = skipSpace(data, next)
		if pos >= len(data) {
			return nil, pos, fmt.Errorf("unexpected end of JSON object")
		}
		if data[pos] == '}' {
			return object, pos + 1, nil
		}
		if data[pos] != ',' {
			return nil, pos, fmt.Errorf("expected ',' or '}' in object")
		}
		pos++
	}
}

func parseArray(data []byte, pos int) (any, int, error) {
	if data[pos] != '[' {
		return nil, pos, fmt.Errorf("expected '['")
	}
	array := Array{}
	pos++
	pos = skipSpace(data, pos)
	if pos < len(data) && data[pos] == ']' {
		return array, pos + 1, nil
	}
	for {
		value, next, err := parseValue(data, pos)
		if err != nil {
			return nil, next, err
		}
		array = append(array, value)
		pos = skipSpace(data, next)
		if pos >= len(data) {
			return nil, pos, fmt.Errorf("unexpected end of JSON array")
		}
		if data[pos] == ']' {
			return array, pos + 1, nil
		}
		if data[pos] != ',' {
			return nil, pos, fmt.Errorf("expected ',' or ']' in array")
		}
		pos++
	}
}

func parseString(data []byte, pos int) (string, int, error) {
	if data[pos] != '"' {
		return "", pos, fmt.Errorf("expected '\"'")
	}
	pos++
	var out strings.Builder
	for pos < len(data) {
		c := data[pos]
		if c == '"' {
			return out.String(), pos + 1, nil
		}
		if c == '\\' {
			pos++
			if pos >= len(data) {
				return "", pos, fmt.Errorf("unexpected end of JSON string")
			}
			switch data[pos] {
			case '"':
				out.WriteByte('"')
			case '\\':
				out.WriteByte('\\')
			case '/':
				out.WriteByte('/')
			case 'b':
				out.WriteByte('\b')
			case 'f':
				out.WriteByte('\f')
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case 'u':
				if pos+4 >= len(data) {
					return "", pos, fmt.Errorf("truncated \\u escape")
				}
				code, err := strconv.ParseUint(string(data[pos+1:pos+5]), 16, 32)
				if err != nil {
					return "", pos, fmt.Errorf("invalid \\u escape")
				}
				pos += 4
				r := rune(code)
				if utf16.IsSurrogate(r) && pos+6 < len(data) && data[pos+1] == '\\' && data[pos+2] == 'u' {
					low, err := strconv.ParseUint(string(data[pos+3:pos+7]), 16, 32)
					if err == nil {
						if combined := utf16.DecodeRune(r, rune(low)); combined != utf8.RuneError {
							r = combined
							pos += 6
						}
					}
				}
				out.WriteRune(r)
			default:
				return "", pos, fmt.Errorf("invalid escape \\%c", data[pos])
			}
			pos++
			continue
		}
		if c < 0x20 {
			return "", pos, fmt.Errorf("invalid control character in string")
		}
		out.WriteByte(c)
		pos++
	}
	return "", pos, fmt.Errorf("unexpected end of JSON string")
}

func parseNumber(data []byte, pos int) (any, int, error) {
	start := pos
	if pos < len(data) && (data[pos] == '-' || data[pos] == '+') {
		pos++
	}
	digits := 0
	for pos < len(data) && data[pos] >= '0' && data[pos] <= '9' {
		pos++
		digits++
	}
	if pos < len(data) && data[pos] == '.' {
		pos++
		for pos < len(data) && data[pos] >= '0' && data[pos] <= '9' {
			pos++
			digits++
		}
	}
	if digits > 0 && pos < len(data) && (data[pos] == 'e' || data[pos] == 'E') {
		pos++
		if pos < len(data) && (data[pos] == '+' || data[pos] == '-') {
			pos++
		}
		for pos < len(data) && data[pos] >= '0' && data[pos] <= '9' {
			pos++
		}
	}
	if digits == 0 || pos == start {
		return nil, pos, fmt.Errorf("invalid JSON value")
	}
	return RawNumber(data[start:pos]), pos, nil
}
