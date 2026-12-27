package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/registry"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

func mirroredSnapshot(listeners ...service.Listener) service.Snapshot {
	return service.Snapshot{State: "running", NetworkMode: "mirrored", Listeners: listeners}
}
func tcp(address string, port int64) service.Listener {
	return service.Listener{Protocol: "tcp", Address: address, Port: port}
}
func windowsProgram(port int64, process string) service.Host {
	return service.Host{Listeners: []service.WindowsListener{{Protocol: "tcp", Address: netip.MustParseAddr("127.0.0.1"), Port: port, PID: 900, Process: process}}}
}

func TestPlanMirrored(t *testing.T) {
	any22 := mirroredSnapshot(tcp("0.0.0.0", 22))
	udp53 := service.Listener{Protocol: "udp", Address: "0.0.0.0", Port: 53}
	with := func(s service.Snapshot, change func(*service.Snapshot)) service.Snapshot { change(&s); return s }
	for _, tc := range []struct {
		name, config string
		snapshot     service.Snapshot
		ignored      []int64
		choice       mirroredChoice
		states       string // port=state, in order
	}{
		{"mapping", `{"predefined":{"tcp":["666:22"]}}`, any22, nil, ownerChoice, "666=forwarded"},
		{"found ports are never proxied", `{}`, any22, nil, ownerChoice, ""},
		{"same number", `{"predefined":{"tcp":["22:22"]}}`, any22, nil, ownerChoice, "22=same-number"},
		{"same number beside a mapping", `{"predefined":{"tcp":["22:22","666:22"]}}`, any22, nil, ownerChoice, "22=same-number 666=forwarded"},
		{"chain", `{"predefined":{"tcp":["666:22","22:80"]}}`, mirroredSnapshot(tcp("0.0.0.0", 22), tcp("0.0.0.0", 80)), nil, ownerChoice, "22=forwarded 666=chained"},
		{"circle", `{"predefined":{"tcp":["81:80","80:81"]}}`, mirroredSnapshot(tcp("0.0.0.0", 80), tcp("0.0.0.0", 81)), nil, ownerChoice, "80=chained 81=chained"},
		{"other protocol is no chain", `{"predefined":{"tcp":["666:22"],"udp":["22:80"]}}`, any22, nil, ownerChoice, "666=forwarded 22=udp-disabled"},
		{"UDP", `{"udpEnabled":true,"predefined":{"udp":["5353:53"]}}`, mirroredSnapshot(udp53), nil, ownerChoice, "5353=forwarded"},
		{"only TCP listens", `{"udpEnabled":true,"predefined":{"udp":["666:22"]}}`, any22, nil, ownerChoice, "666=not-listening"},
		{"reserved for UDP", `{"udpEnabled":true,"predefined":{"udp":["6000:68","6001:5004"]}}`, any22, nil, ownerChoice, "6000=reserved 6001=not-listening"},
		{"a TCP program does not hold a UDP port", `{"udpEnabled":true,"predefined":{"udp":["5353:53"]}}`, with(mirroredSnapshot(udp53), func(s *service.Snapshot) { s.Host = windowsProgram(53, "node.exe") }), nil, ownerChoice, "5353=forwarded"},
		{"a UDP program does", `{"udpEnabled":true,"predefined":{"udp":["5353:53"]}}`, with(mirroredSnapshot(udp53), func(s *service.Snapshot) {
			s.Host = windowsProgram(53, "node.exe")
			s.Host.Listeners[0].Protocol = "udp"
		}), nil, ownerChoice, "5353=conflict"},
		{"management port", `{"predefined":{"tcp":["666:47831"]}}`, mirroredSnapshot(tcp("0.0.0.0", 47831)), nil, ownerChoice, "666=management"},
		{"reserved port", `{"predefined":{"tcp":["6000:5004"]}}`, mirroredSnapshot(tcp("0.0.0.0", 5004)), nil, ownerChoice, "6000=reserved"},
		{"ignored", `{"predefined":{"tcp":["666:22"]},"ignore":{"tcp":[22]}}`, any22, nil, ownerChoice, "666=ignored"},
		{"in ignoredPorts", `{"predefined":{"tcp":["666:22"]}}`, any22, []int64{80, 22}, ownerChoice, "666=ignored-port"},
		{"switched off", `{"predefined":{"tcp":["666:22","80:80"]}}`, any22, nil, mirroredChoice{}, "80=same-number 666=off"},
		{"not listening", `{"predefined":{"tcp":["666:22"]}}`, mirroredSnapshot(tcp("0.0.0.0", 23)), nil, ownerChoice, "666=not-listening"},
		{"loopback", `{"predefined":{"tcp":["666:22"]}}`, mirroredSnapshot(tcp("127.0.0.1", 22)), nil, ownerChoice, "666=loopback-only"},
		{"loopback allowed", `{"predefined":{"tcp":["666:22"]}}`, mirroredSnapshot(tcp("127.0.0.1", 22)), nil, mirroredChoice{true, true}, "666=forwarded"},
		{"IPv6 loopback stays closed", `{"predefined":{"tcp":["666:22"]}}`, mirroredSnapshot(tcp("::1", 22)), nil, mirroredChoice{true, true}, "666=no-ipv4"},
		{"a second service on loopback", `{"predefined":{"tcp":["666:22"]}}`, mirroredSnapshot(tcp("0.0.0.0", 22), tcp("127.0.0.1", 22)), nil, ownerChoice, "666=loopback-only"},
		{"dual stack", `{"predefined":{"tcp":["666:22"]}}`, mirroredSnapshot(service.Listener{Protocol: "tcp", Address: "*", Port: 22, V6Only: "0"}), nil, ownerChoice, "666=forwarded"},
		{"IPv6 only", `{"predefined":{"tcp":["666:22"]}}`, mirroredSnapshot(service.Listener{Protocol: "tcp", Address: "::", Port: 22, V6Only: "1"}), nil, ownerChoice, "666=no-ipv4"},
		{"family unknown", `{"predefined":{"tcp":["666:22"]}}`, mirroredSnapshot(tcp("*", 22)), nil, ownerChoice, "666=no-ipv4"},
		{"one address", `{"predefined":{"tcp":["666:22"]}}`, mirroredSnapshot(tcp("172.17.0.1", 22)), nil, ownerChoice, "666=no-ipv4"},
		{"one interface", `{"predefined":{"tcp":["666:22"]}}`, mirroredSnapshot(service.Listener{Protocol: "tcp", Address: "0.0.0.0", Zone: "eth0", Port: 22}), nil, ownerChoice, "666=no-ipv4"},
		{"Windows program", `{"predefined":{"tcp":["666:22"]}}`, with(any22, func(s *service.Snapshot) { s.Host = windowsProgram(22, "node.exe") }), nil, ownerChoice, "666=conflict"},
		{"unclear holder counts too", `{"predefined":{"tcp":["666:22"]}}`, with(any22, func(s *service.Snapshot) { s.Host = windowsProgram(22, "svchost.exe") }), nil, ownerChoice, "666=conflict"},
		{"Windows ports unreadable", `{"predefined":{"tcp":["666:22"]}}`, with(any22, func(s *service.Snapshot) { s.Host.ListenersError = "denied" }), nil, ownerChoice, "666=owners-unreadable"},
		{"WSL ports unreadable", `{"predefined":{"tcp":["666:22"]}}`, with(any22, func(s *service.Snapshot) { s.ListenersError = "no ss" }), nil, ownerChoice, "666=ports-unreadable"},
	} {
		c, err := config.Parse([]byte(tc.config))
		if err != nil {
			t.Fatal(tc.name, err)
		}
		routes, mappings := planMirrored(c, tc.snapshot, tc.ignored, 47831, tc.choice)
		states, open := []string{}, 0
		for _, m := range mappings {
			states = append(states, fmt.Sprintf("%d=%s", m.Port, m.State))
			if m.State == "forwarded" {
				open++
			}
		}
		if got := strings.Join(states, " "); got != tc.states || len(routes) != open {
			t.Errorf("%s: %q, %d routes, want %q", tc.name, got, len(routes), tc.states)
		}
		for _, r := range routes {
			if r.IP != "127.0.0.1" || !r.Mirrored || r.Target != fmt.Sprintf("127.0.0.1:%d", r.Remote) || r.Local == r.Remote {
				t.Errorf("%s: %+v", tc.name, r)
			}
		}
	}
}

func freePort(t *testing.T) int64 {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return int64(l.Addr().(*net.TCPAddr).Port)
}

// The target is a real service, so that it shows which connections arrive.
func TestMirroredMappingLifecycle(t *testing.T) {
	backend, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	go func() {
		for {
			conn, err := backend.Accept()
			if err != nil {
				return
			}
			go io.Copy(conn, conn)
		}
	}()
	target, local := int64(backend.Addr().(*net.TCPAddr).Port), freePort(t)
	r := registry.New(filepath.Join(t.TempDir(), "config.json"))
	doc, _, _ := r.Snapshot()
	if _, err := r.Replace(doc.Revision, []byte(fmt.Sprintf(`{"listenAddress":"127.0.0.1","predefined":{"tcp":["%d:%d"]}}`, local, target))); err != nil {
		t.Fatal(err)
	}
	c := New(r, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	defer c.Stop()
	var holders atomic.Value
	holders.Store([]uint32(nil))
	c.holders = func(string, int64) ([]uint32, error) {
		pids := holders.Load().([]uint32)
		if len(pids) == 1 && pids[0] == 0 {
			return nil, errors.New("denied")
		}
		return pids, nil
	}
	echo := func(conn net.Conn) bool {
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err := conn.Write([]byte("x")); err != nil {
			return false
		}
		n, err := conn.Read(make([]byte, 1))
		return n == 1 && err == nil
	}
	dial := func() net.Conn {
		conn, err := net.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", local))
		if err != nil {
			return nil
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	works := func() bool { conn := dial(); return conn != nil && echo(conn) }
	up := mirroredSnapshot(tcp("0.0.0.0", target))
	now := time.Now()
	step := func(s service.Snapshot, err error) Status {
		now = now.Add(2 * time.Second)
		c.Reconcile(context.Background(), s, err, now)
		return c.Status()
	}

	if s := step(up, nil); len(s.Mappings) != 1 || s.Mappings[0].State != "forwarded" || len(s.Proxies) != 1 || !works() {
		t.Fatalf("open: %+v", s)
	}
	// A Windows program takes the port between two scans.
	holders.Store([]uint32{900})
	if works() {
		t.Error("connected to a Windows program")
	}
	holders.Store([]uint32{0})
	if works() {
		t.Error("connected without knowing who uses the port")
	}
	if s := step(up, nil); !strings.Contains(s.Proxies[0].Error, "could not be read") {
		t.Errorf("reason: %+v", s.Proxies)
	}
	holders.Store([]uint32(nil))
	open := dial()
	if open == nil || !echo(open) {
		t.Fatal("does not recover")
	}
	// Without a scan, existing connections go on and new ones are refused.
	step(service.Snapshot{}, errors.New("scan failed"))
	if !echo(open) || works() {
		t.Error("failed scan: the old connection ended, or a new one was accepted")
	}
	if s := step(up, nil); len(s.Proxies) != 1 || !works() || !echo(open) {
		t.Errorf("after the failed scan: %+v", s)
	}
	step(service.Snapshot{}, errors.New("scan failed"))
	now = now.Add(20 * time.Second)
	if s := step(service.Snapshot{}, errors.New("scan failed")); len(s.Proxies) != 0 || dial() != nil {
		t.Errorf("long without a scan: %+v", s)
	}
	taken := up
	taken.Host = windowsProgram(target, "node.exe")
	for name, s := range map[string]service.Snapshot{"taken": taken, "gone": mirroredSnapshot(), "stopped": {State: "stopped"}, "other mode": {State: "running", NetworkMode: "none"}} {
		if s := step(up, nil); len(s.Proxies) != 1 || !works() {
			t.Fatalf("before %s: %+v", name, s)
		}
		if s := step(s, nil); len(s.Proxies) != 0 || dial() != nil {
			t.Errorf("%s: %+v", name, s)
		}
	}
	// NAT has its own target and no check.
	step(up, nil)
	holders.Store([]uint32{900})
	nat := service.Snapshot{State: "running", NetworkMode: "nat", IP: "127.0.0.1", Ports: []service.Port{{Type: "tcp", Port: target}}}
	if s := step(nat, nil); len(s.Mappings) != 0 || s.Mirrored != nil || !works() {
		t.Errorf("NAT: %+v", s)
	}
	if s := step(up, nil); len(s.Mappings) != 1 || works() {
		t.Errorf("back in mirrored mode without the check: %+v", s)
	}
}

// The three rules for failed scans must not get in each other's way: a mapping
// pauses at once, ends after 15 seconds, and only then are attempts to enter
// the distribution spaced out.
func TestMirroredMappingAndSpacedOutScans(t *testing.T) {
	backend, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	go func() {
		for {
			conn, err := backend.Accept()
			if err != nil {
				return
			}
			conn.Write([]byte("x"))
			conn.Close()
		}
	}()
	target, local := int64(backend.Addr().(*net.TCPAddr).Port), freePort(t)
	// A paused mapping accepts a connection but passes nothing on.
	mapping := func() string {
		conn, err := net.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", local))
		if err != nil {
			return "closed"
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		n, _ := conn.Read(make([]byte, 1))
		return map[int]string{0: "paused", 1: "open"}[n]
	}
	r := registry.New(filepath.Join(t.TempDir(), "config.json"))
	doc, _, _ := r.Snapshot()
	if _, err := r.Replace(doc.Revision, []byte(fmt.Sprintf(`{"listenAddress":"127.0.0.1","predefined":{"tcp":["%d:%d"]}}`, local, target))); err != nil {
		t.Fatal(err)
	}
	refused := &service.EntryError{Distro: "Ubuntu", Err: errors.New("refused")}
	up := mirroredSnapshot(tcp("0.0.0.0", target))
	up.Distro, up.VM = "Ubuntu", "1"
	scanner := &mirroredScanner{up: up}
	c := New(r, scanner, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	defer c.Stop()
	c.holders = func(string, int64) ([]uint32, error) { return nil, nil }
	now := time.Now()
	for _, step := range []struct {
		name  string
		after time.Duration
		err   error
		vm    string
		scan  string // which kind of scan runs
		state string // of the mapping: open, paused or closed
	}{
		{"start", 0, nil, "1", "patient", "open"},
		{"works", 2 * time.Second, nil, "1", "normal", "open"},
		{"first failure", 2 * time.Second, refused, "1", "normal", "paused"},
		{"recovers in time", 7 * time.Second, nil, "1", "normal", "open"},
		{"fails again", 7 * time.Second, refused, "1", "normal", "paused"},
		// No spacing yet: the mapping may still come back within 15 seconds.
		{"tries again soon", 7 * time.Second, refused, "1", "normal", "paused"},
		{"too long", 2 * time.Second, refused, "1", "normal", "closed"},
		{"now patient", 2 * time.Second, refused, "1", "patient", "closed"},
		{"spaced out", 14 * time.Second, refused, "1", "state", "closed"},
		// WSL answers again, but wslpp only finds out with the next attempt.
		{"still waiting", 0, nil, "1", "state", "closed"},
		{"next attempt", time.Second, nil, "1", "patient", "open"},
		{"normal again", 2 * time.Second, nil, "1", "normal", "open"},
		{"fails", 16 * time.Second, refused, "1", "normal", "closed"},
		{"patient", 2 * time.Second, refused, "1", "patient", "closed"},
		{"WSL restarted", 2 * time.Second, nil, "2", "patient", "open"},
	} {
		now = now.Add(step.after)
		scanner.kind, scanner.err, scanner.up.VM = "", step.err, step.vm
		snapshot, err := c.scan(context.Background(), "", func() time.Time { return now })
		c.Reconcile(context.Background(), snapshot, err, now)
		state := mapping()
		if scanner.kind != step.scan || state != step.state {
			t.Fatalf("%s: %s scan, mapping %s; want %s, %s", step.name, scanner.kind, state, step.scan, step.state)
		}
		status := c.Status()
		if step.state != "open" && (status.Mirrored != nil || status.WSL.State != "unknown" || status.WSL.Error == "") {
			t.Fatalf("%s: old results shown as current: %+v", step.name, status)
		}
	}
}

// mirroredScanner notes the last kind of scan. Listing always works.
type mirroredScanner struct {
	up   service.Snapshot
	err  error
	kind string
}

func (s *mirroredScanner) listed() service.Snapshot {
	return service.Snapshot{State: "running", Distro: s.up.Distro, VM: s.up.VM, NetworkMode: "unknown"}
}
func (s *mirroredScanner) enter(kind string) (service.Snapshot, error) {
	s.kind = kind
	if s.err != nil {
		return s.listed(), s.err
	}
	return s.up, nil
}
func (s *mirroredScanner) State(context.Context, string) (service.Snapshot, error) {
	s.kind = "state"
	return s.listed(), nil
}
func (s *mirroredScanner) Scan(context.Context, string) (service.Snapshot, error) {
	return s.enter("normal")
}
func (s *mirroredScanner) ScanPatient(context.Context, string) (service.Snapshot, error) {
	return s.enter("patient")
}

func TestMirroredMappingToATakenWindowsPort(t *testing.T) {
	taken, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := taken.Addr().(*net.TCPAddr).Port
	r := registry.New(filepath.Join(t.TempDir(), "config.json"))
	doc, _, _ := r.Snapshot()
	if _, err := r.Replace(doc.Revision, []byte(fmt.Sprintf(`{"listenAddress":"127.0.0.1","predefined":{"tcp":["%d:22"]}}`, port))); err != nil {
		t.Fatal(err)
	}
	c := New(r, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	defer c.Stop()
	c.IgnoredPorts = func() []int64 { return []int64{80} }
	now := time.Now()
	c.Reconcile(context.Background(), mirroredSnapshot(tcp("0.0.0.0", 22)), nil, now)
	if s := c.Status(); s.Mappings[0].State != "blocked" || s.Mirrored == nil || s.Mirrored.Ports[0].Verdict != "firewall-not-checked" {
		t.Errorf("%+v", s)
	}
	taken.Close()
	c.Reconcile(context.Background(), mirroredSnapshot(tcp("0.0.0.0", 22)), nil, now.Add(2*time.Second))
	if s := c.Status(); s.Mappings[0].State != "forwarded" {
		t.Errorf("not retried: %+v", s)
	}
	c.IgnoredPorts = func() []int64 { return []int64{22} }
	c.Reconcile(context.Background(), mirroredSnapshot(tcp("0.0.0.0", 22)), nil, now.Add(4*time.Second))
	if s := c.Status(); s.Mappings[0].State != "ignored-port" || len(s.Proxies) != 0 {
		t.Errorf("ignoredPorts: %+v", s)
	}
}

func TestMirroredUDPMapping(t *testing.T) {
	backend, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	go func() {
		buf := make([]byte, 65536)
		for {
			n, peer, err := backend.ReadFromUDP(buf)
			if err != nil {
				return
			}
			backend.WriteToUDP(buf[:n], peer)
		}
	}()
	target, local := int64(backend.LocalAddr().(*net.UDPAddr).Port), freePort(t)
	r := registry.New(filepath.Join(t.TempDir(), "config.json"))
	doc, _, _ := r.Snapshot()
	if _, err := r.Replace(doc.Revision, []byte(fmt.Sprintf(`{"listenAddress":"127.0.0.1","udpEnabled":true,"predefined":{"udp":["%d:%d"]}}`, local, target))); err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	c := New(r, nil, slog.New(slog.NewTextHandler(log, nil)), 0)
	defer c.Stop()
	var asked atomic.Value
	c.holders = func(protocol string, port int64) ([]uint32, error) {
		asked.Store(fmt.Sprintf("%s/%d", protocol, port))
		return nil, nil
	}
	up := mirroredSnapshot(service.Listener{Protocol: "udp", Address: "0.0.0.0", Port: target})
	c.Reconcile(context.Background(), up, nil, time.Now())
	client, err := net.Dial("udp4", fmt.Sprintf("127.0.0.1:%d", local))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	// Too large ones first: they must neither arrive nor stop what follows.
	for _, size := range []int{MaxDatagram + 1, MaxDatagram + 1, MaxDatagram} {
		if _, err := client.Write(make([]byte, size)); err != nil {
			t.Fatal(err)
		}
	}
	client.SetReadDeadline(time.Now().Add(3 * time.Second))
	if n, err := client.Read(make([]byte, 65536)); n != MaxDatagram || err != nil {
		t.Errorf("%d bytes, %v", n, err)
	}
	if want := fmt.Sprintf("udp/%d", target); asked.Load() != want {
		t.Errorf("checked %v, want %s", asked.Load(), want)
	}
	for range 3 {
		c.Reconcile(context.Background(), up, nil, time.Now())
	}
	if s := c.Status(); s.Proxies[0].Oversize != 2 || s.Proxies[0].Dropped != 2 {
		t.Errorf("%+v", s.Proxies)
	}
	if n := strings.Count(log.String(), "too large"); n != 1 {
		t.Errorf("logged %d times", n)
	}
}
