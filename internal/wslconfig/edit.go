package wslconfig

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
)

// Edit is one change to a .wslconfig: the bytes from Start to End were
// replaced by Insert, and nothing else.
type Edit struct {
	Data       []byte
	Start, End int
	Insert     []byte
	Line       int    // of the setting, 1-based, in the new text
	Old        string // the replaced value; empty when Added
	Added      bool   // the setting was not there before
}

// Changed reports whether Data differs from the original.
func (e Edit) Changed() bool { return e.Start != e.End || len(e.Insert) > 0 }

// ManualError means the file is not safe to edit automatically.
type ManualError struct {
	Lines  []int
	Reason string
}

func (e *ManualError) Error() string {
	if len(e.Lines) == 0 {
		return e.Reason
	}
	text := make([]string, len(e.Lines))
	for i, n := range e.Lines {
		text[i] = fmt.Sprint(n)
	}
	return "line " + strings.Join(text, ", ") + ": " + e.Reason
}

// document is a .wslconfig as code units. Bytes above ASCII are never
// interpreted, so any ASCII-compatible encoding passes through unchanged.
type document struct {
	raw    []byte
	bom    int // length of the byte order mark
	width  int // bytes per unit
	order  binary.ByteOrder
	units  []uint16
	lines  []line
	modes  []setting
	wsl2   int // index of the first [wsl2] line, -1 without one
	ending []uint16
}

// line is a range of units without its line ending.
type line struct{ start, end int }

// setting is a networkingMode line with the range of its value.
type setting struct {
	line       int
	start, end int
	effective  bool
}

const modeKey = "networkingMode"

// SetMode sets networkingMode and keeps every other byte. Without the key it
// is added to [wsl2], and without that section at the end of the file.
func SetMode(data []byte, mode string) (Edit, error) {
	if mode != "" && strings.ContainsFunc(mode, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`"#\=`, r) }) {
		return Edit{}, fmt.Errorf("invalid network mode %q", mode)
	}
	d, used, err := parse(data)
	if err != nil {
		return Edit{}, err
	}
	if used != nil {
		old := d.text(used.start, used.end)
		if strings.EqualFold(old, mode) {
			return Edit{Data: data, Start: len(data), End: len(data), Old: old, Line: used.line + 1}, nil
		}
		e := d.replace(used.start, used.end, ascii(mode))
		e.Old, e.Line = old, used.line+1
		return e, nil
	}
	e := d.insert(ascii(modeKey + "=" + mode))
	e.Added = true
	// The lines around it can still change its meaning, such as a last line
	// that ends in a backslash.
	if value, set, err := Mode(e.Data); err != nil || !set || value != mode {
		return Edit{}, &ManualError{Reason: "there is no safe place to add " + modeKey}
	}
	return e, nil
}

// RemoveMode deletes the networkingMode line, for a file that had none.
func RemoveMode(data []byte) (Edit, error) {
	d, used, err := parse(data)
	if err != nil {
		return Edit{}, err
	}
	if used == nil {
		return Edit{Data: data, Start: len(data), End: len(data)}, nil
	}
	l := d.lines[used.line]
	start, end := l.start, len(d.units)
	if used.line+1 < len(d.lines) {
		end = d.lines[used.line+1].start
	}
	e := d.replace(start, end, nil)
	e.Old, e.Line = d.text(used.start, used.end), used.line+1
	return e, nil
}

// Mode returns the value WSL reads, as SetMode would replace it.
func Mode(data []byte) (value string, set bool, err error) {
	d, used, err := parse(data)
	if err != nil || used == nil {
		return "", false, err
	}
	return d.text(used.start, used.end), true, nil
}

func ascii(s string) []uint16 {
	out := make([]uint16, len(s))
	for i := range len(s) {
		out[i] = uint16(s[i])
	}
	return out
}

// text is only used on ranges where non-ASCII units do not matter.
func (d *document) text(start, end int) string {
	out := make([]byte, 0, end-start)
	for _, u := range d.units[start:end] {
		if u > 0x7f {
			u = '?'
		}
		out = append(out, byte(u))
	}
	return string(out)
}

func (d *document) encode(units []uint16) []byte {
	out := make([]byte, 0, len(units)*d.width)
	for _, u := range units {
		if d.width == 1 {
			out = append(out, byte(u))
			continue
		}
		var pair [2]byte
		d.order.PutUint16(pair[:], u)
		out = append(out, pair[:]...)
	}
	return out
}

func (d *document) replace(start, end int, units []uint16) Edit {
	from, to, insert := d.bom+start*d.width, d.bom+end*d.width, d.encode(units)
	return Edit{Data: slices.Concat(d.raw[:from], insert, d.raw[to:]), Start: from, End: to, Insert: insert}
}

func (d *document) insert(text []uint16) Edit {
	if d.wsl2 < 0 {
		at := len(d.units)
		var units []uint16
		if at > 0 && d.units[at-1] != '\n' {
			units = append(units, d.ending...)
		}
		added := slices.Concat(units, ascii("[wsl2]"), d.ending, text, d.ending)
		e := d.replace(at, at, added)
		e.Line = len(d.lines) + 2
		return e
	}
	at := len(d.units)
	if d.wsl2+1 < len(d.lines) {
		at = d.lines[d.wsl2+1].start
	}
	added := slices.Concat(text, d.ending)
	if d.units[at-1] != '\n' { // the section line ends the file
		added = slices.Concat(d.ending, text)
	}
	e := d.replace(at, at, added)
	e.Line = d.wsl2 + 2
	return e
}

// split fills in the units and lines, or refuses an encoding it is not sure of.
func split(data []byte) (*document, error) {
	d := &document{raw: data, width: 1, wsl2: -1}
	for _, mark := range []struct {
		bytes string
		width int
		order binary.ByteOrder
	}{{"\xef\xbb\xbf", 1, nil}, {"\xff\xfe", 2, binary.LittleEndian}, {"\xfe\xff", 2, binary.BigEndian}} {
		if bytes.HasPrefix(data, []byte(mark.bytes)) {
			d.bom, d.width, d.order = len(mark.bytes), mark.width, mark.order
			break
		}
	}
	body := data[d.bom:]
	if len(body)%d.width != 0 {
		return nil, &ManualError{Reason: "the text encoding is not clear"}
	}
	for i := 0; i < len(body); i += d.width {
		u := uint16(body[i])
		if d.width == 2 {
			u = d.order.Uint16(body[i:])
		}
		if u == 0 {
			return nil, &ManualError{Reason: "the text encoding is not clear"}
		}
		d.units = append(d.units, u)
	}
	start, crlf, lf := 0, 0, 0
	for i, u := range d.units {
		if u == '\r' && (i+1 == len(d.units) || d.units[i+1] != '\n') {
			return nil, &ManualError{Lines: []int{len(d.lines) + 1}, Reason: "the line ending is not clear"}
		}
		if u != '\n' {
			continue
		}
		end := i
		if i > start && d.units[i-1] == '\r' {
			end, crlf = i-1, crlf+1
		} else {
			lf++
		}
		d.lines = append(d.lines, line{start, end})
		start = i + 1
	}
	if start < len(d.units) {
		d.lines = append(d.lines, line{start, len(d.units)})
	}
	d.ending = ascii("\r\n")
	if lf > crlf {
		d.ending = ascii("\n")
	}
	return d, nil
}

// parse finds the one setting that WSL reads, nil if there is none, and
// refuses a file in which that is not certain.
func parse(data []byte) (*document, *setting, error) {
	d, err := split(data)
	if err != nil {
		return nil, nil, err
	}
	section, joined := "", false
	var continued, unclear []int
	for i, l := range d.lines {
		start, end := l.start, d.commentStart(l)
		for start < end && blank(d.units[start]) {
			start++
		}
		for end > start && blank(d.units[end-1]) {
			end--
		}
		// A backslash that ends the line counts in a comment too, because it
		// is not documented whether WSL ignores it there.
		before := joined
		joined = l.end > l.start && d.units[l.end-1] == '\\' || end > start && d.units[end-1] == '\\'
		text := d.text(start, end)
		if strings.HasPrefix(text, "[") {
			name, rest, closed := strings.Cut(text[1:], "]")
			section = strings.ToLower(strings.TrimSpace(name))
			relevant := section == "wsl2" || section == "experimental"
			if relevant && (before || joined) {
				continued = append(continued, i+1)
			}
			if relevant && (!closed || strings.TrimSpace(rest) != "") {
				unclear = append(unclear, i+1)
			}
			if section == "wsl2" && d.wsl2 < 0 {
				d.wsl2 = i
			}
			continue
		}
		key, _, ok := strings.Cut(text, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), modeKey) {
			continue
		}
		s := setting{line: i, start: start + len(key) + 1, end: end, effective: section == "wsl2" || section == "experimental"}
		for s.start < s.end && blank(d.units[s.start]) {
			s.start++
		}
		if s.end-s.start >= 2 && d.units[s.start] == '"' && d.units[s.end-1] == '"' {
			s.start, s.end = s.start+1, s.end-1
		}
		if before || joined {
			continued = append(continued, i+1)
		}
		if slices.ContainsFunc(d.units[s.start:s.end], func(u uint16) bool { return u == '"' || u == '\\' || u < ' ' }) {
			unclear = append(unclear, i+1)
		}
		d.modes = append(d.modes, s)
	}
	if len(continued) > 0 {
		return nil, nil, &ManualError{Lines: continued, Reason: "a trailing backslash joins this line with another"}
	}
	if len(unclear) > 0 {
		return nil, nil, &ManualError{Lines: unclear, Reason: "the line is not written in the usual form"}
	}
	var used []setting
	var lines []int
	for _, s := range d.modes {
		if s.effective {
			used, lines = append(used, s), append(lines, s.line+1)
		}
	}
	if len(used) > 1 {
		return nil, nil, &ManualError{Lines: lines, Reason: modeKey + " is set more than once"}
	}
	// The reader used everywhere else has to see the same thing.
	entries, err := NetworkingModes(data)
	if err != nil {
		return nil, nil, err
	}
	seen := slices.DeleteFunc(entries, func(e Entry) bool { return !e.Effective() })
	if len(seen) != len(used) || len(used) == 1 && (seen[0].Line != lines[0] || seen[0].Continued) {
		return nil, nil, &ManualError{Reason: "the networkingMode setting is not clear"}
	}
	if len(used) == 0 {
		return d, nil, nil
	}
	return d, &used[0], nil
}

// commentStart is the first # outside double quotes, or the end of the line.
func (d *document) commentStart(l line) int {
	quoted := false
	for i := l.start; i < l.end; i++ {
		if d.units[i] == '"' {
			quoted = !quoted
		}
		if d.units[i] == '#' && !quoted {
			return i
		}
	}
	return l.end
}

func blank(u uint16) bool { return u == ' ' || u == '\t' }
