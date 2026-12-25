package config

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestListenAddressForms(t *testing.T) {
	for _, c := range []struct {
		raw, stored string
		hosts       []string
	}{
		{`{}`, ``, []string{"0.0.0.0"}},
		{`{"listenAddress":""}`, ``, []string{"0.0.0.0"}},
		{`{"listenAddress":null}`, ``, []string{"0.0.0.0"}},
		{`{"listenAddress":"0.0.0.0"}`, `"0.0.0.0"`, []string{"0.0.0.0"}},
		{`{"listenAddress":"192.168.1.5"}`, `"192.168.1.5"`, []string{"192.168.1.5"}},
		{`{"listenAddress":"::ffff:192.168.1.5"}`, `"192.168.1.5"`, []string{"192.168.1.5"}},
		{`{"listenAddress":"fd00::5"}`, `"fd00::5"`, []string{"fd00::5"}},
		// The string form was a dual-stack socket before lists existed.
		{`{"listenAddress":"::"}`, `["0.0.0.0","::"]`, []string{"0.0.0.0", "::"}},
		{`{"listenAddress":["::"]}`, `["::"]`, []string{"::"}},
		{`{"listenAddress":["0.0.0.0","0:0::0"]}`, `["0.0.0.0","::"]`, []string{"0.0.0.0", "::"}},
		{`{"listenAddress":["192.168.1.5","fd00::5","fd00::6"]}`, `["192.168.1.5","fd00::5","fd00::6"]`, []string{"192.168.1.5", "fd00::5", "fd00::6"}},
		{`{"listenAddress":["192.168.1.5"]}`, `"192.168.1.5"`, []string{"192.168.1.5"}},
	} {
		parsed, err := Parse([]byte(c.raw))
		if err != nil {
			t.Errorf("%s: %v", c.raw, err)
			continue
		}
		// The stored form must read back as the same addresses.
		for range 2 {
			if got := parsed.ListenAddress.Hosts(); !reflect.DeepEqual([]string(got), c.hosts) {
				t.Errorf("%s: hosts %v, want %v", c.raw, got, c.hosts)
			}
			data, err := json.Marshal(parsed)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			json.Unmarshal(data, &fields)
			if string(fields["listenAddress"]) != c.stored {
				t.Errorf("%s: stored %s, want %s", c.raw, fields["listenAddress"], c.stored)
			}
			if parsed, err = Parse(data); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, raw := range []string{`[]`, `[""]`, `["::","0::0"]`, `["0.0.0.0","192.168.1.5"]`, `["::","fd00::1"]`, `"fe80::1%eth0"`, `["localhost"]`, `[1]`, `1`, `{}`, `"[::]"`} {
		if c, err := Parse([]byte(`{"listenAddress":` + raw + `}`)); err == nil {
			t.Errorf("accepted %s as %v", raw, c.ListenAddress)
		}
	}
}
func TestAllowlistIPv6Forms(t *testing.T) {
	c, err := Parse([]byte(`{"allowlist":{"tcp":{"22":["2001:db8::/32","fe80::1","::ffff:192.168.1.5","::ffff:10.0.0.0/104"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range c.Allowlist.Tcp[22] {
		got = append(got, n.String())
	}
	want := []string{"2001:db8::/32", "fe80::1/128", "192.168.1.5/32", "10.0.0.0/8"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, entry := range []string{"fe80::1%eth0", "fe80::%12/64"} {
		_, err := Parse([]byte(`{"allowlist":{"tcp":{"22":["` + entry + `"]}}}`))
		if err == nil || !strings.Contains(err.Error(), "zone") {
			t.Errorf("%s: %v", entry, err)
		}
	}
}
