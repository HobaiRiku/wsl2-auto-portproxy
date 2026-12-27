// Package wslconfig reads the network mode from a .wslconfig file.
package wslconfig

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Entry is one line that sets a value.
type Entry struct {
	Section string // lower case, empty before the first section
	Value   string
	Line    int // 1-based
	// Continued means a trailing backslash joins this line with a neighbor,
	// so its meaning is unclear.
	Continued bool
}

// Effective reports whether WSL reads the entry: [wsl2], or the older
// [experimental] location.
func (e Entry) Effective() bool { return e.Section == "wsl2" || e.Section == "experimental" }

// NetworkingModes returns every networkingMode line in file order.
func NetworkingModes(data []byte) ([]Entry, error) { return lines(data, "networkingMode") }

// IgnoredPorts returns every port listed in ignoredPorts, wherever it is set:
// a port too many only means that wslpp does not forward to it.
func IgnoredPorts(data []byte) ([]int64, error) {
	entries, err := lines(data, "ignoredPorts")
	if err != nil {
		return nil, err
	}
	var ports []int64
	for _, e := range entries {
		for _, text := range strings.Split(e.Value, ",") {
			if port, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64); err == nil {
				ports = append(ports, port)
			}
		}
	}
	return ports, nil
}

func lines(data []byte, setting string) ([]Entry, error) {
	text, err := decode(data)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	section, continued := "", false
	for i, line := range strings.Split(text, "\n") {
		joined := continued
		line = strings.TrimSpace(stripComment(line))
		trailing := len(line) - len(strings.TrimRight(line, `\`))
		continued = trailing%2 == 1
		if strings.HasPrefix(line, "[") && !joined {
			name, _, _ := strings.Cut(line[1:], "]")
			section = strings.ToLower(strings.TrimSpace(name))
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), setting) {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		entries = append(entries, Entry{Section: section, Value: value, Line: i + 1, Continued: joined || continued})
	}
	return entries, nil
}

// stripComment cuts at the first # outside double quotes.
func stripComment(line string) string {
	quoted := false
	for i, r := range line {
		if r == '"' {
			quoted = !quoted
		}
		if r == '#' && !quoted {
			return line[:i]
		}
	}
	return line
}

// decode handles UTF-8 and UTF-16 with a BOM. Other ASCII-compatible encodings
// pass through, since the parts that matter are ASCII.
func decode(data []byte) (string, error) {
	if rest, ok := bytes.CutPrefix(data, []byte{0xef, 0xbb, 0xbf}); ok {
		return string(rest), nil
	}
	if rest, ok := bytes.CutPrefix(data, []byte{0xff, 0xfe}); ok {
		return decodeUTF16(rest, binary.LittleEndian), nil
	}
	if rest, ok := bytes.CutPrefix(data, []byte{0xfe, 0xff}); ok {
		return decodeUTF16(rest, binary.BigEndian), nil
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", errors.New("unknown text encoding")
	}
	return string(data), nil
}

func decodeUTF16(data []byte, order binary.ByteOrder) string {
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = order.Uint16(data[i*2:])
	}
	return string(utf16.Decode(units))
}
