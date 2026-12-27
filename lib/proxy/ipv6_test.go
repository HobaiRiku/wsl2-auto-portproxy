package proxy

import (
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func requireIPv6(t *testing.T) {
	t.Helper()
	if err := CheckIPv6(); err != nil {
		t.Skip("no IPv6:", err)
	}
}

// ownIPv6 returns this PC's IPv6 addresses that a plain socket can reach from
// source (nil: the address itself). VPN tunnel addresses often cannot be.
func ownIPv6(t *testing.T, source net.IP) (out []net.IP) {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() != nil || n.IP.IsLinkLocalUnicast() || len(out) == 4 {
			continue
		}
		ln, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: n.IP})
		if err != nil {
			continue
		}
		from := source
		if from == nil {
			from = n.IP
		}
		c, err := (&net.Dialer{Timeout: 200 * time.Millisecond, LocalAddr: &net.TCPAddr{IP: from}}).Dial("tcp6", ln.Addr().String())
		ln.Close()
		if err != nil {
			continue
		}
		c.Close()
		out = append(out, n.IP)
	}
	return out
}
func echoTCP(t *testing.T) int64 {
	t.Helper()
	backend, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { backend.Close() })
	go func() {
		for {
			c, err := backend.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	return int64(backend.Addr().(*net.TCPAddr).Port)
}
func echoUDP(t *testing.T) int64 {
	t.Helper()
	backend := udpBackend(t)
	go func() {
		buf := make([]byte, 2048)
		for {
			n, peer, err := backend.ReadFromUDP(buf)
			if err != nil {
				return
			}
			backend.WriteToUDP(buf[:n], peer)
		}
	}()
	return int64(backend.LocalAddr().(*net.UDPAddr).Port)
}
func start(t *testing.T, p *Proxy) *Proxy {
	t.Helper()
	p.WslIp = "127.0.0.1"
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Stop() })
	return p
}
func port(a net.Addr) int {
	if tcp, ok := a.(*net.TCPAddr); ok {
		return tcp.Port
	}
	return a.(*net.UDPAddr).Port
}
func echo(t *testing.T, conn net.Conn) {
	t.Helper()
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("%s: got %q, %v", conn.RemoteAddr(), buf, err)
	}
}

func TestBothFamiliesShareAPort(t *testing.T) {
	requireIPv6(t)
	for protocol, backend := range map[string]int64{"tcp": echoTCP(t), "udp": echoUDP(t)} {
		v4 := start(t, &Proxy{Type: protocol, Port: backend, ListenHost: "0.0.0.0"})
		shared := port(v4.Addr())
		// Succeeds only because [::] is IPv6-only.
		start(t, &Proxy{Type: protocol, Port: backend, ProxyPort: int64(shared), ListenHost: "::"})
		for _, host := range []string{"127.0.0.1", "::1"} {
			conn, err := net.Dial(protocol, (&net.TCPAddr{IP: net.ParseIP(host), Port: shared}).String())
			if err != nil {
				t.Fatal(protocol, host, err)
			}
			echo(t, conn)
		}
	}
}
func TestIPv6WildcardDoesNotAcceptIPv4(t *testing.T) {
	requireIPv6(t)
	p := start(t, &Proxy{Type: "tcp", Port: echoTCP(t), ListenHost: "::"})
	if c, err := net.DialTimeout("tcp4", (&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port(p.Addr())}).String(), time.Second); err == nil {
		c.Close()
		t.Fatal("[::] accepted an IPv4 client")
	}
}

// Replies must come from the address the client used, even when the OS would
// pick another of this PC's addresses. A connected client drops anything else.
func TestUDPReplySource(t *testing.T) {
	requireIPv6(t)
	p := start(t, &Proxy{Type: "udp", Port: echoUDP(t), ListenHost: "::"})
	// From loopback, so the OS default reply source is ::1.
	addrs := ownIPv6(t, net.IPv6loopback)
	t.Logf("local addresses: %v", addrs)
	for _, ip := range addrs {
		conn, err := net.DialUDP("udp6", &net.UDPAddr{IP: net.IPv6loopback}, &net.UDPAddr{IP: ip, Port: port(p.Addr())})
		if err != nil {
			t.Fatal(err)
		}
		echo(t, conn)
	}
}

// One client socket talking to two local addresses is two sessions.
func TestUDPSessionsPerLocalAddress(t *testing.T) {
	a, b := pktinfo{addr: netip.MustParseAddr("fd00::1")}, pktinfo{addr: netip.MustParseAddr("fd00::2")}
	if a.key() == b.key() || (pktinfo{}).key() != "" {
		t.Fatal("session keys do not separate local addresses")
	}
}
func TestControlMessageLayouts(t *testing.T) {
	for name, layout := range map[string]controlLayout{
		"windows64": {lenSize: 8, align: 8, kind: 19},
		"darwin":    {lenSize: 4, align: 4, kind: 46},
	} {
		global := pktinfo{addr: netip.MustParseAddr("2001:db8::7"), ifindex: 9}
		data := layout.build(global)
		want := map[string]int{"windows64": 40, "darwin": 32}[name] // WSA_CMSG_SPACE / CMSG_SPACE of 20 bytes
		if len(data) != want {
			t.Errorf("%s: %d bytes, want %d", name, len(data), want)
		}
		if got := layout.parse(data); got.addr != global.addr || got.ifindex != 0 {
			t.Errorf("%s: got %+v", name, got)
		}
		// Another message first, and a link-local address keeps its interface.
		other := layout
		other.kind = 1
		local := pktinfo{addr: netip.MustParseAddr("fe80::7"), ifindex: 9}
		if got := layout.parse(append(other.build(global), layout.build(local)...)); got != local {
			t.Errorf("%s: got %+v", name, got)
		}
		if layout.parse(layout.build(pktinfo{addr: netip.MustParseAddr("ff02::1")})).valid() {
			t.Errorf("%s: multicast destination used as reply source", name)
		}
		for n := range data {
			layout.parse(data[:n])
		}
		if layout.parse(make([]byte, 40)).valid() {
			t.Errorf("%s: parsed an empty buffer", name)
		}
	}
}
func TestAllowedIPv6(t *testing.T) {
	nets := func(list ...string) (out []*net.IPNet) {
		for _, s := range list {
			out = append(out, mustCIDR(t, s))
		}
		return out
	}
	for _, c := range []struct {
		rules []*net.IPNet
		ip    string
		want  bool
	}{
		{nets("192.168.1.0/24"), "2001:db8::1", false},
		{nets("0.0.0.0/0"), "2001:db8::1", false},
		{nets("::/0"), "2001:db8::1", true},
		{nets("::/0"), "192.168.1.5", false},
		{nets("::/0"), "::ffff:192.168.1.5", false},
		{nets("2001:db8:1::/48"), "2001:db8:1:2::3", true},
		{nets("2001:db8:1::/48"), "2001:db8:2::3", false},
		{nets("::ffff:192.168.1.0/120"), "192.168.1.5", true},
		{nets("::ffff:192.168.1.0/120"), "192.168.2.5", false},
		{nets("192.168.1.0/24"), "::ffff:192.168.1.5", true},
		{nets("192.168.1.0/24"), "::ffff:192.168.2.5", false},
		{nets("192.168.1.0/24"), "::192.168.1.5", false},
		{nets("fe80::/10"), "fe80::1", true},
		{nets("fe80::2/128"), "fe80::1", false},
		{nil, "::1", true},
		{nil, "::ffff:127.0.0.1", true},
		{nil, "fe80::1", false},
	} {
		for _, peer := range []net.Addr{&net.TCPAddr{IP: net.ParseIP(c.ip), Zone: "eth0"}, &net.UDPAddr{IP: net.ParseIP(c.ip), Zone: "eth0"}} {
			if got := allowedBy(c.rules, true, peer); got != c.want {
				t.Errorf("%v %s: got %v", c.rules, peer, got)
			}
		}
	}
	// Forged mapped sources never pass on an IPv6 socket.
	for _, ip := range []string{"::ffff:127.0.0.1", "::ffff:192.168.1.5"} {
		r := &run{ipv6: true, policy: nets("192.168.1.0/24"), restricted: true}
		if r.allowed(&net.UDPAddr{IP: net.ParseIP(ip)}) {
			t.Errorf("IPv6 socket accepted %s", ip)
		}
	}
}

// Over real sockets: an IPv4-only rule on the port also shuts out IPv6.
func TestIPv4RuleBlocksIPv6Client(t *testing.T) {
	requireIPv6(t)
	var own net.IP
	for _, ip := range ownIPv6(t, nil) {
		if !ip.IsLoopback() {
			own = ip
		}
	}
	if own == nil {
		t.Skip("no usable IPv6 address besides loopback")
	}
	p := &Proxy{Type: "tcp", Port: echoTCP(t), ListenHost: "::"}
	p.SetPolicy([]*net.IPNet{mustCIDR(t, "0.0.0.0/0")}, true)
	start(t, p)
	target := &net.TCPAddr{IP: own, Port: port(p.Addr())}
	conn, err := net.DialTCP("tcp6", &net.TCPAddr{IP: own}, target)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	expectClosed(t, conn)
	p.SetPolicy([]*net.IPNet{{IP: own, Mask: net.CIDRMask(128, 128)}}, true)
	conn, err = net.DialTCP("tcp6", &net.TCPAddr{IP: own}, target)
	if err != nil {
		t.Fatal(err)
	}
	echo(t, conn)
}
func TestListenErrorsNameTheCause(t *testing.T) {
	wrap := func(err error) error { return &net.OpError{Op: "listen", Err: os.NewSyscallError("bind", err)} }
	for _, c := range []struct {
		host string
		err  error
		want string
	}{
		{"::", errNoFamily, "IPv6 is not available"},
		{"::", errNoAddress, "IPv6 is not available"},
		{"fd00::1", errNoAddress, "fd00::1 is not an address of this PC"},
		{"192.0.2.1", errNoAddress, "192.0.2.1 is not an address of this PC"},
	} {
		err := listenError(net.ParseIP(c.host), wrap(c.err))
		if !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: %v", c.host, err)
		}
	}
	conflict := wrap(syscall.EADDRINUSE)
	if listenError(net.IPv6unspecified, conflict) != conflict {
		t.Error("port conflict was relabelled")
	}
}

// Several exchanges on one [::] session: a reply must not end the session.
func TestIPv6UDPSessionSurvivesReplies(t *testing.T) {
	requireIPv6(t)
	backend := udpBackend(t)
	backend.SetDeadline(time.Now().Add(3 * time.Second))
	p := start(t, &Proxy{Type: "udp", Port: int64(port(backend.LocalAddr())), ListenHost: "::"})
	conn, err := net.DialUDP("udp6", nil, &net.UDPAddr{IP: net.IPv6loopback, Port: port(p.Addr())})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 32)
	var first string
	for range 3 {
		if _, err := conn.Write([]byte("ask")); err != nil {
			t.Fatal(err)
		}
		_, upstream, err := backend.ReadFromUDP(buf)
		if err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = upstream.String()
		}
		if upstream.String() != first {
			t.Error("upstream source port changed")
		}
		for _, reply := range []string{"one", "two"} {
			backend.WriteToUDP([]byte(reply), upstream)
			if n, err := conn.Read(buf); err != nil || string(buf[:n]) != reply {
				t.Fatalf("got %q, %v, want %q; stats %+v", buf[:n], err, reply, p.Stats())
			}
		}
	}
	if s := p.Stats(); s.Dropped != 0 || s.Error != "" || s.ActiveConnections != 1 {
		t.Errorf("stats %+v", s)
	}
}
