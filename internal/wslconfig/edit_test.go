package wslconfig

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestSetMode(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"value only", "[wsl2]\r\nnetworkingMode=nat\r\nmemory=4GB\r\n", "[wsl2]\r\nnetworkingMode=mirrored\r\nmemory=4GB\r\n"},
		{"case, spaces, comment", " [WSL2] # a\n\t NetworkingMode  =  NAT \t # nat\nx=1", " [WSL2] # a\n\t NetworkingMode  =  mirrored \t # nat\nx=1"},
		{"quotes stay", "[wsl2]\nnetworkingMode=\"nat\"#c", "[wsl2]\nnetworkingMode=\"mirrored\"#c"},
		{"mixed line endings", "[wsl2]\nmemory=4GB\r\nnetworkingMode=nat\nswap=0\r\n", "[wsl2]\nmemory=4GB\r\nnetworkingMode=mirrored\nswap=0\r\n"},
		{"no final newline", "[wsl2]\nnetworkingMode=nat", "[wsl2]\nnetworkingMode=mirrored"},
		{"empty value", "[wsl2]\nnetworkingMode=\n", "[wsl2]\nnetworkingMode=mirrored\n"},
		{"unknown value", "[wsl2]\nnetworkingMode=foo bar\n", "[wsl2]\nnetworkingMode=mirrored\n"},
		{"old section", "[experimental]\nnetworkingMode=nat\n[wsl2]\n", "[experimental]\nnetworkingMode=mirrored\n[wsl2]\n"},
		{"already set", "[wsl2]\nnetworkingMode=Mirrored\n", "[wsl2]\nnetworkingMode=Mirrored\n"},
		{"non-UTF-8 comment", "[wsl2]\n# \xb2\xe2\x5c\xff\nnetworkingMode=nat # \xb2", "[wsl2]\n# \xb2\xe2\x5c\xff\nnetworkingMode=mirrored # \xb2"},
		{"missing key", "# x\r\n[wsl2]\r\nmemory=4GB\r\n", "# x\r\n[wsl2]\r\nnetworkingMode=mirrored\r\nmemory=4GB\r\n"},
		{"missing key, header last", "[wsl2]", "[wsl2]\r\nnetworkingMode=mirrored"},
		{"missing key, LF file", "[wsl2]\nmemory=4GB\n", "[wsl2]\nnetworkingMode=mirrored\nmemory=4GB\n"},
		{"missing section", "[a]\nx=1", "[a]\nx=1\n[wsl2]\nnetworkingMode=mirrored\n"},
		{"empty", "", "[wsl2]\r\nnetworkingMode=mirrored\r\n"},
		{"commented out", "[wsl2]\n#networkingMode=nat\n", "[wsl2]\nnetworkingMode=mirrored\n#networkingMode=nat\n"},
		{"outside the sections", "networkingMode=nat\n[wsl2]\n", "networkingMode=nat\n[wsl2]\nnetworkingMode=mirrored\n"},
		{"unrelated continuation", "[wsl2]\nkernel=C:\\\\a\\\n  b\nnetworkingMode=nat\n", "[wsl2]\nkernel=C:\\\\a\\\n  b\nnetworkingMode=mirrored\n"},
	} {
		for encoding, encode := range map[string]func(string) []byte{
			"plain": func(s string) []byte { return []byte(s) },
			"BOM":   func(s string) []byte { return []byte("\ufeff" + s) },
			"LE":    func(s string) []byte { return encode16(s, binary.LittleEndian) },
			"BE":    func(s string) []byte { return encode16(s, binary.BigEndian) },
		} {
			if strings.Contains(tc.in, "\xff") && encoding[1] == 'E' {
				continue // not text in UTF-16
			}
			in := encode(tc.in)
			e, err := SetMode(in, "mirrored")
			if err != nil || !bytes.Equal(e.Data, encode(tc.want)) {
				t.Errorf("%s, %s: %q %v", tc.name, encoding, e.Data, err)
				continue
			}
			if value, set, err := Mode(e.Data); err != nil || !set || !strings.EqualFold(value, "mirrored") || e.Changed() != (tc.in != tc.want) {
				t.Errorf("%s, %s: reads back as %q %v %v", tc.name, encoding, value, set, err)
			}
			if entries, err := NetworkingModes(e.Data); err != nil || !slices.ContainsFunc(entries, func(entry Entry) bool { return entry.Line == e.Line && entry.Effective() }) {
				t.Errorf("%s, %s: line %d, entries %+v", tc.name, encoding, e.Line, entries)
			}
		}
	}
}

func TestSetModeRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		lines    []int
	}{
		{"twice", "[wsl2]\nnetworkingMode=nat\nnetworkingMode=nat", []int{2, 3}},
		{"both sections", "[wsl2]\nnetworkingMode=nat\n[experimental]\nnetworkingMode=nat", []int{2, 4}},
		{"continued", "[wsl2]\nnetworkingMode=nat\\\n", []int{2}},
		{"after a continuation", "[wsl2]\nkernel=a\\\nnetworkingMode=nat", []int{3}},
		{"after a comment ending in a backslash", "[wsl2]\n# a\\\nnetworkingMode=nat", []int{3}},
		{"section after a continuation", "x=a\\\n[wsl2]\n", []int{2}},
		{"section without an end", "[wsl2\nx=1", []int{1}},
		{"text after the section", "[wsl2] memory=1\n", []int{1}},
		{"open quote", "[wsl2]\nnetworkingMode=\"nat\n", []int{2}},
		{"old Mac line endings", "[wsl2]\rnetworkingMode=nat\r", []int{1}},
		{"UTF-16 without a mark", "[\x00w\x00", nil},
		{"UTF-32", "\xff\xfe\x00\x00[\x00\x00\x00", nil},
		{"odd UTF-16", "\xff\xfe[", nil},
	} {
		var manual *ManualError
		if e, err := SetMode([]byte(tc.in), "mirrored"); !errors.As(err, &manual) || !slices.Equal(manual.Lines, tc.lines) {
			t.Errorf("%s: %q %v", tc.name, e.Data, err)
		}
	}
	for _, mode := range []string{"a b", "nat\n", "a#", "é"} {
		if _, err := SetMode(nil, mode); err == nil {
			t.Errorf("mode %q accepted", mode)
		}
	}
}

func TestRemoveMode(t *testing.T) {
	for in, want := range map[string]string{
		"[wsl2]\r\nnetworkingMode=mirrored # x\r\nmemory=1\r\n": "[wsl2]\r\nmemory=1\r\n",
		"[wsl2]\nnetworkingMode=mirrored":                       "[wsl2]\n",
		"[wsl2]\nmemory=1":                                      "[wsl2]\nmemory=1",
	} {
		if e, err := RemoveMode([]byte(in)); err != nil || string(e.Data) != want {
			t.Errorf("%q: %q %v", in, e.Data, err)
		}
	}
}

// Whatever the file contains, an edit touches only the value it reports, and
// setting the old value again gives back the same bytes.
func FuzzSetMode(f *testing.F) {
	for _, seed := range []string{
		"", "[wsl2]\r\nnetworkingMode=nat\r\n", "\ufeff[WSL2]\n NetworkingMode = \"Mirrored\" # x\nmemory=4GB",
		"[experimental]\nnetworkingMode=none", "[wsl2]", "[a]\nx=1", "networkingMode=nat\n[wsl2]\nx=\\\ny", "[wsl2]\n# \xb2\xe2\nnetworkingMode=nat",
		string(encode16("[wsl2]\r\nnetworkingMode=nat # é\r\n", binary.LittleEndian)), string(encode16("[wsl2]\n", binary.BigEndian)), "[wsl2]\nnetworkingMode=a\nnetworkingMode=b",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		original := bytes.Clone(data)
		oldValue, wasSet, _ := Mode(data)
		e, err := SetMode(data, "mirrored")
		if !bytes.Equal(data, original) {
			t.Fatal("the input was modified")
		}
		if err != nil {
			return
		}
		if !bytes.Equal(e.Data[:e.Start], data[:e.Start]) || !bytes.Equal(e.Data[e.Start+len(e.Insert):], data[e.End:]) {
			t.Fatalf("other bytes changed: %q -> %q", data, e.Data)
		}
		// UTF-16 stores each ASCII letter with a zero byte.
		plain := func(b []byte) string { return strings.ReplaceAll(string(b), "\x00", "") }
		if !wasSet && e.Start != e.End {
			t.Fatalf("something was removed: %q", data[e.Start:e.End])
		}
		if wasSet && e.Changed() && (plain(e.Insert) != "mirrored" || len(plain(data[e.Start:e.End])) < len(oldValue)) {
			t.Fatalf("replaced %q by %q", data[e.Start:e.End], e.Insert)
		}
		if !wasSet && !slices.Contains([]string{"networkingMode=mirrored", "[wsl2]\r\nnetworkingMode=mirrored", "[wsl2]\nnetworkingMode=mirrored"}, strings.TrimSpace(plain(e.Insert))) {
			t.Fatalf("inserted %q", e.Insert)
		}
		if value, set, err := Mode(e.Data); err != nil || !set || !strings.EqualFold(value, "mirrored") {
			t.Fatalf("%q reads back as %q %v %v", e.Data, value, set, err)
		}
		if !wasSet {
			return
		}
		back, err := SetMode(e.Data, oldValue)
		if err == nil && !strings.Contains(oldValue, "?") && !bytes.Equal(back.Data, data) {
			t.Fatalf("%q came back as %q", data, back.Data)
		}
	})
}
