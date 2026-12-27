package reachability

import (
	"net/netip"
	"os"
	"reflect"
	"testing"

	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

const lan = "192.168.1.5"

func listener(protocol, address string, port int64) service.Listener {
	return service.Listener{Protocol: protocol, Address: address, Port: port}
}
func windowsListener(protocol string, port int64, pid uint32, process string) service.WindowsListener {
	return service.WindowsListener{Protocol: protocol, Address: netip.MustParseAddr("0.0.0.0"), Port: port, PID: pid, Process: process}
}

func TestVerdicts(t *testing.T) {
	host := service.Host{Addresses: []netip.Addr{netip.MustParseAddr(lan), netip.MustParseAddr("fe80::5")}}
	taken := func(owners ...service.WindowsListener) service.Host {
		h := host
		h.Listeners = owners
		return h
	}
	any80 := []service.Listener{listener("tcp", "0.0.0.0", 80)}
	for _, tc := range []struct {
		name      string
		listeners []service.Listener
		host      service.Host
		verdict   string
		reasons   []string
	}{
		{"wildcard", any80, host, "firewall-not-checked", []string{}},
		{"reserved TCP", []service.Listener{listener("tcp", "0.0.0.0", 5004)}, host, "reserved", []string{"reserved"}},
		{"reserved UDP", []service.Listener{listener("udp", "0.0.0.0", 68)}, host, "reserved", []string{"reserved"}},
		{"reserved is per protocol", []service.Listener{listener("udp", "0.0.0.0", 5004)}, host, "firewall-not-checked", []string{}},
		{"reserved and loopback", []service.Listener{listener("tcp", "127.0.0.1", 135)}, host, "reserved", []string{"reserved", "loopback-only"}},
		{"loopback", []service.Listener{listener("tcp", "127.0.0.1", 80), listener("tcp", "::1", 80), listener("tcp", "::ffff:127.0.0.1", 80)}, host, "loopback-only", []string{"loopback-only"}},
		{"loopback interface", []service.Listener{{Protocol: "tcp", Address: "*", Zone: "lo", Port: 80}}, host, "loopback-only", []string{"loopback-only"}},
		{"internal", []service.Listener{listener("udp", "10.255.255.254", 53), listener("udp", "127.0.0.53", 53)}, host, "internal-only", []string{"internal-only"}},
		{"Windows address", []service.Listener{listener("tcp", lan, 80), listener("tcp", "127.0.0.1", 80)}, host, "firewall-not-checked", []string{"limited-address"}},
		{"link-local with zone", []service.Listener{{Protocol: "tcp", Address: "fe80::5", Zone: "eth0", Port: 80}}, host, "firewall-not-checked", []string{"limited-address", "ipv6-only"}},
		{"IPv6 only", []service.Listener{{Protocol: "tcp", Address: "::", Port: 80, V6Only: "1"}}, host, "firewall-not-checked", []string{"ipv6-only"}},
		{"IPv6 family unknown", []service.Listener{listener("tcp", "::", 80)}, host, "firewall-not-checked", []string{}},
		{"one interface", []service.Listener{{Protocol: "tcp", Address: "0.0.0.0", Zone: "eth0", Port: 80}}, host, "unknown", []string{"interface-bound"}},
		{"conflict", any80, taken(windowsListener("tcp", 80, 900, "node.exe")), "conflict", []string{"conflict"}},
		{"conflict on loopback", []service.Listener{listener("tcp", "127.0.0.1", 80)}, taken(windowsListener("tcp", 80, 900, "node.exe")), "loopback-only", []string{"loopback-only", "conflict"}},
		{"other protocol or port", any80, taken(windowsListener("udp", 80, 900, "node.exe"), windowsListener("tcp", 81, 900, "node.exe")), "firewall-not-checked", []string{}},
		{"kernel", any80, taken(windowsListener("tcp", 80, 4, "System")), "unknown", []string{"owner-unknown"}},
		{"WSL process", any80, taken(windowsListener("tcp", 80, 900, "WSLService.exe")), "unknown", []string{"owner-unknown"}},
		{"shared service host", any80, taken(windowsListener("tcp", 80, 900, "svchost.exe")), "unknown", []string{"owner-unknown"}},
		{"nameless process", any80, taken(windowsListener("tcp", 80, 900, "")), "unknown", []string{"owner-unknown"}},
		{"wslpp itself", any80, taken(windowsListener("tcp", 80, uint32(os.Getpid()), "wslpp.exe")), "unknown", []string{"owner-unknown"}},
		{"unclear and certain owner", any80, taken(windowsListener("tcp", 80, 4, "System"), windowsListener("tcp", 80, 900, "node.exe")), "conflict", []string{"conflict"}},
		{"Windows ports unreadable", any80, service.Host{ListenersError: "denied"}, "unknown", []string{"listeners-unreadable"}},
		{"Windows addresses unreadable", []service.Listener{listener("tcp", lan, 80)}, service.Host{AddressesError: "denied"}, "unknown", []string{"addresses-unreadable"}},
		{"wildcard needs no addresses", any80, service.Host{AddressesError: "denied"}, "firewall-not-checked", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Check(service.Snapshot{Listeners: tc.listeners, Host: tc.host}, nil)
			if len(got.Ports) != 1 || got.Ports[0].Verdict != tc.verdict || !reflect.DeepEqual(got.Ports[0].Reasons, tc.reasons) {
				t.Fatalf("%+v", got.Ports)
			}
		})
	}
}

func TestAddressDetails(t *testing.T) {
	host := service.Host{Addresses: []netip.Addr{netip.MustParseAddr(lan)}}
	for _, tc := range []struct {
		listener service.Listener
		want     Address
	}{
		{listener("tcp", "0.0.0.0", 1), Address{"0.0.0.0", "wildcard", "ipv4"}},
		{service.Listener{Address: "*", V6Only: "0"}, Address{"*", "wildcard", "dual"}},
		{service.Listener{Address: "::", V6Only: "1"}, Address{"::", "wildcard", "ipv6"}},
		{service.Listener{Address: "*"}, Address{"*", "wildcard", "unknown"}},
		{listener("tcp", lan, 1), Address{lan, "windows", "ipv4"}},
		{listener("tcp", "::ffff:"+lan, 1), Address{"::ffff:" + lan, "windows", "ipv4"}},
		{listener("tcp", "172.17.0.1", 1), Address{"172.17.0.1", "internal", "ipv4"}},
		{service.Listener{Address: "10.255.255.254", Zone: "lo"}, Address{"10.255.255.254%lo", "internal", "ipv4"}},
		{listener("tcp", "strange", 1), Address{"strange", "unknown", "unknown"}},
	} {
		if got := classify(tc.listener, host); got != tc.want {
			t.Errorf("%+v: got %+v", tc.listener, got)
		}
	}
}

func TestMappedPortHeldByWindows(t *testing.T) {
	s := service.Snapshot{
		Listeners: []service.Listener{listener("tcp", "0.0.0.0", 22)},
		Host:      service.Host{Listeners: []service.WindowsListener{windowsListener("tcp", 8080, 900, "node.exe"), windowsListener("tcp", 9000, 4, "System")}},
	}
	mapped := []Mapped{{"tcp", 8080}, {"tcp", 8080}, {"tcp", 9000}, {"tcp", 22}, {"tcp", 3000}}
	got := Check(s, mapped).Ports
	if len(got) != 3 || got[1].Port != 8080 || got[1].Verdict != "not-listening" || got[1].Reasons[0] != "conflict" || got[2].Reasons[0] != "owner-unknown" {
		t.Fatalf("%+v", got)
	}
	// Without the WSL list, "not listening" would be a guess.
	s.ListenersError = "no ss"
	if got := Check(s, mapped); len(got.Ports) != 0 || got.PortsError != "no ss" {
		t.Fatalf("%+v", got)
	}
}
