package service

import (
	"net"
	"net/netip"
	"os"
	"slices"
	"testing"
)

func TestReadHostFindsOwnListeners(t *testing.T) {
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	host := ReadHost()
	if host.ListenersError != "" || host.AddressesError != "" {
		t.Fatalf("%q %q", host.ListenersError, host.AddressesError)
	}
	for protocol, address := range map[string]net.Addr{"tcp": tcp.Addr(), "udp": udp.LocalAddr()} {
		want := netip.MustParseAddrPort(address.String())
		if !slices.ContainsFunc(host.Listeners, func(l WindowsListener) bool {
			return l.Protocol == protocol && l.Address == want.Addr() && l.Port == int64(want.Port()) && l.PID == uint32(os.Getpid()) && l.Process != ""
		}) {
			t.Errorf("%s %s not found", protocol, want)
		}
		if pids, err := Holders(protocol, int64(want.Port())); err != nil || !slices.Contains(pids, uint32(os.Getpid())) {
			t.Errorf("%s %s held by %v (%v)", protocol, want, pids, err)
		}
	}
}
