package wslconfig

import (
	"encoding/binary"
	"reflect"
	"testing"
	"unicode/utf16"
)

func encode16(s string, order binary.AppendByteOrder) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune("\ufeff" + s)) {
		out = order.AppendUint16(out, u)
	}
	return out
}

func TestNetworkingModes(t *testing.T) {
	plain := "[wsl2]\r\nnetworkingMode=mirrored\r\n"
	mirrored := []Entry{{Section: "wsl2", Value: "mirrored", Line: 2}}
	for _, tc := range []struct {
		name string
		data []byte
		want []Entry
	}{
		{"plain", []byte(plain), mirrored},
		{"empty", nil, nil},
		{"UTF-8 BOM", []byte("\ufeff" + plain), mirrored},
		{"UTF-16 LE", encode16(plain, binary.LittleEndian), mirrored},
		{"UTF-16 BE", encode16(plain, binary.BigEndian), mirrored},
		{"case, spaces and comment", []byte("# x\n[WSL2] # y\n  NetworkingMode = \"Mirrored\" # z"), []Entry{{Section: "wsl2", Value: "Mirrored", Line: 3}}},
		{"non-UTF-8 comment", []byte("[wsl2]\n# \xb2\xe2\nnetworkingMode=nat"), []Entry{{Section: "wsl2", Value: "nat", Line: 3}}},
		{"commented out", []byte("[wsl2]\n#networkingMode=mirrored"), nil},
		{"other keys", []byte("[wsl2]\nmemory=4GB\nnetworkingModeX=nat"), nil},
		{"duplicates and sections", []byte("networkingMode=a\n[wsl2]\nnetworkingMode=nat\n[experimental]\nnetworkingMode=mirrored"),
			[]Entry{{Value: "a", Line: 1}, {Section: "wsl2", Value: "nat", Line: 3}, {Section: "experimental", Value: "mirrored", Line: 5}}},
		{"swallowed by a continuation", []byte("[wsl2]\nkernel=C:\\\\k\\\nnetworkingMode=nat"), []Entry{{Section: "wsl2", Value: "nat", Line: 3, Continued: true}}},
		{"escaped backslash is no continuation", []byte("[wsl2]\nkernel=C:\\\\\nnetworkingMode=nat"), []Entry{{Section: "wsl2", Value: "nat", Line: 3}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NetworkingModes(tc.data)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
	if _, err := NetworkingModes([]byte("[\x00w\x00")); err == nil {
		t.Fatal("accepted UTF-16 without a BOM")
	}
}

func TestIgnoredPorts(t *testing.T) {
	for text, want := range map[string][]int64{
		"": nil, "[wsl2]\nmemory=4GB": nil,
		"[experimental]\nignoredPorts=3000,9000, 9090 # why\n":              {3000, 9000, 9090},
		"[wsl2]\nIGNOREDPORTS = \"80\"\n[experimental]\nignoredPorts=81,x,": {80, 81},
	} {
		if got, err := IgnoredPorts([]byte(text)); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v %v", text, got, err)
		}
	}
}
