package service

import (
	"context"
	"encoding/binary"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseListeners(t *testing.T) {
	out := `tcp LISTEN 0 128 0.0.0.0:22 0.0.0.0:* ino:1 sk:1 <->
tcp LISTEN 0 128 *:8080 *:* ino:2 sk:2 v6only:0 <->
tcp LISTEN 0 128 [::]:8081 [::]:* ino:3 sk:3 v6only:1 <->
udp UNCONN 0 0 127.0.0.53%lo:53 0.0.0.0:* uid:101
udp UNCONN 0 0 [fe80::1]%eth0:546 [::]:*
udp UNCONN 0 0 [fe80::2%eth1]:547 [::]:*
`
	want := []Listener{
		{Protocol: "tcp", Address: "0.0.0.0", Port: 22},
		{Protocol: "tcp", Address: "*", Port: 8080, V6Only: "0"},
		{Protocol: "tcp", Address: "::", Port: 8081, V6Only: "1"},
		{Protocol: "udp", Address: "127.0.0.53", Zone: "lo", Port: 53},
		{Protocol: "udp", Address: "fe80::1", Zone: "eth0", Port: 546},
		{Protocol: "udp", Address: "fe80::2", Zone: "eth1", Port: 547},
	}
	got, err := ParseListeners(out)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
}

// NAT forwarding must keep ignoring sockets bound to one interface.
func TestLinuxPortsIgnoreInterfaceBoundSockets(t *testing.T) {
	got, err := ParseLinuxPorts("udp UNCONN 0 0 10.0.0.2%eth0:68 0.0.0.0:*\ntcp LISTEN 0 1 0.0.0.0%eth0:80 0.0.0.0:*\ntcp LISTEN 0 1 [::]%eth0:81 [::]:*\n", "10.0.0.2")
	if err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestMirroredScan(t *testing.T) {
	host := func() Host { return Host{ListenersError: "denied"} }
	for _, tc := range []struct {
		name, probe, portsError string
		listeners               int
	}{
		{"ports", "@@mode mirrored\n@@uptime 60.5 100.0\n@@ports\ntcp LISTEN 0 128 127.0.0.1:80 0.0.0.0:*\n", "", 1},
		{"no ports", "@@mode mirrored\n@@uptime 60.5 1\n@@ports\n", "", 0},
		{"ss missing", "@@mode mirrored\n@@uptime 60.5 1\n@@ports\nsh: ss: not found\n@@ports-failed\n", "ss: not found", 0},
		{"garbage", "@@mode mirrored\n@@uptime 60.5 1\n@@ports\nwhat\n", "invalid ss output", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := (Scanner{Runner: &fixtureRunner{running: "Ubuntu Test", probe: tc.probe}, Host: host}).Scan(context.Background(), "")
			if err != nil || s.NetworkMode != "mirrored" || s.State != "running" || len(s.Listeners) != tc.listeners || s.Host.ListenersError != "denied" || len(s.Ports) != 0 {
				t.Fatalf("%+v %v", s, err)
			}
			if (tc.portsError == "") != (s.ListenersError == "") || !strings.Contains(s.ListenersError, tc.portsError) {
				t.Fatalf("ports error %q", s.ListenersError)
			}
			if s.StartedAt == nil || time.Since(*s.StartedAt) < time.Minute || time.Since(*s.StartedAt) > 2*time.Minute {
				t.Fatalf("started %v", s.StartedAt)
			}
		})
	}
}

func TestScanModeDetails(t *testing.T) {
	scan := func(probe string) Snapshot {
		s, err := (Scanner{Runner: &fixtureRunner{running: "Ubuntu Test", probe: probe}}).Scan(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := scan("@@inferred\n" + natProbe); !s.ModeInferred || s.NetworkMode != "nat" || s.StartedAt != nil {
		t.Fatalf("%+v", s)
	}
	if s := scan("@@mode none\n@@uptime \n"); s.ModeInferred || s.NetworkMode != "none" || s.StartedAt != nil {
		t.Fatalf("%+v", s)
	}
	if s := scan("@@mode warning\n"); s.NetworkMode != "unknown" {
		t.Fatalf("%+v", s)
	}
}

func TestOthersRunning(t *testing.T) {
	for running, want := range map[string]bool{"": false, "There are no running distributions.": false, "Debian\r\n": true} {
		s, err := (Scanner{Runner: &fixtureRunner{running: running}}).State(context.Background(), "")
		if err != nil || s.State != "stopped" || s.OthersRunning != want {
			t.Fatalf("%q: %+v %v", running, s, err)
		}
	}
}

// probeScript runs with real sh and fake WSL tools.
func TestProbeScript(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil || os.PathSeparator != '/' {
		t.Skip("needs a POSIX system")
	}
	for _, tc := range []struct{ name, wslinfo, ss, mode, want string }{
		{"warning before the mode", "echo wsl: some warning; echo mirrored", "echo tcp $*", "mirrored", "tcp -H -l -n -t -u -e"},
		{"mirrored ss fails", "echo mirrored", "echo broken; exit 1", "mirrored", "broken"},
		{"nat keeps its commands", "echo nat", "echo tcp $*", "nat", "tcp -H -l -n -t -u\n"},
		{"no wslinfo", "exit 127", "echo tcp $*", "nat", "tcp -H -l -n -t -u\n"},
		{"other modes stop early", "echo none", "echo tcp $*", "none", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range map[string]string{"wslinfo": tc.wslinfo, "ss": tc.ss, "ip": "echo []", "cat": "echo 12.5 3"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(sh, "-c", probeScript)
			cmd.Env = []string{"PATH=" + dir}
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			sections, err := parseProbe(string(out))
			if err != nil || sections["mode"] != tc.mode || sections["uptime"] != "12.5 3" && sections["uptime"] != "12.5 3\n" || !strings.HasPrefix(sections["ports"], tc.want) {
				t.Fatalf("%q %v", out, err)
			}
			_, inferred := sections["inferred"]
			_, failed := sections["ports-failed"]
			if inferred != (tc.name == "no wslinfo") || failed != (tc.name == "mirrored ss fails") {
				t.Fatalf("%q", out)
			}
		})
	}
}

type outputRunner struct {
	out []byte
	err error
}

func (r outputRunner) Output(context.Context, ...string) ([]byte, error) { return r.out, r.err }

func TestVersion(t *testing.T) {
	for _, tc := range []struct {
		out  []byte
		err  error
		want string
	}{
		{[]byte("WSL version: 2.4.11.0\nKernel version: 5.15.167.4-1\n"), nil, "2.4.11.0"},
		{utf16le("WSL 版本： 2.0.9.0\r\n内核版本： 5.15\r\n", false), nil, "2.0.9.0"},
		{[]byte("Copyright (c) Microsoft\nversion 1.2.3"), nil, ""},
		{nil, nil, ""},
		{nil, errors.New("invalid option"), ""},
	} {
		got, err := (Scanner{Runner: outputRunner{tc.out, tc.err}}).Version(context.Background())
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%q: %q %v", tc.out, got, err)
		}
	}
}

func TestParseWindowsTables(t *testing.T) {
	v6 := netip.MustParseAddr("fe80::1").As16()
	for _, l := range []tableLayout{tcp4Layout, tcp6Layout, udp4Layout, udp6Layout} {
		address := v6[:]
		if l.addressSize == 4 {
			address = []byte{192, 168, 1, 5}
		}
		table := binary.LittleEndian.AppendUint32(nil, 2)
		for i := range 2 {
			row := make([]byte, l.size)
			copy(row[l.address:], address)
			binary.BigEndian.PutUint16(row[l.port:], uint16(8080+i))
			binary.LittleEndian.PutUint32(row[l.pid:], uint32(100+i))
			table = append(table, row...)
		}
		ip, _ := netip.AddrFromSlice(address)
		want := []WindowsListener{{Protocol: l.protocol, Address: ip, Port: 8080, PID: 100}, {Protocol: l.protocol, Address: ip, Port: 8081, PID: 101}}
		got, err := l.parse(append(table, 0, 0, 0)) // buffers are larger than the table
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%+v: %+v %v", l, got, err)
		}
		for _, bad := range [][]byte{nil, table[:3], table[:len(table)-1]} {
			if _, err := l.parse(bad); err == nil {
				t.Fatalf("%+v accepted %d bytes", l, len(bad))
			}
		}
	}
}
