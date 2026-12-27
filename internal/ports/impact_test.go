package ports

import (
	"slices"
	"strings"
	"testing"

	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

func TestSwitchImpact(t *testing.T) {
	c := parse(t, `{"allowlist":{"tcp":{"9000":["192.168.1.0/24"]}},"predefined":{"tcp":["666:22"]},"ignore":{"tcp":[70]}}`)
	only := parse(t, `{"onlyPredefined":true,"predefined":{"tcp":["666:22"]}}`)
	ends := parse(t, `{"onlyPredefined":true,"predefined":{"tcp":["667:5004","81:8080","8080:81"]}}`)
	udp := parse(t, `{"onlyPredefined":true,"udpEnabled":true,"predefined":{"udp":["5353:53"]}}`)
	listeners := []service.Listener{{Protocol: "tcp", Address: "*", Port: 22}, {Protocol: "tcp", Address: "0.0.0.0", Port: 8080}, {Protocol: "tcp", Address: "::", Port: 8080}, {Protocol: "tcp", Address: "0.0.0.0", Port: 9000},
		{Protocol: "tcp", Address: "0.0.0.0", Port: 70}, {Protocol: "tcp", Address: "127.0.0.1", Port: 5432}, {Protocol: "tcp", Address: "0.0.0.0", Zone: "eth0", Port: 5433}, {Protocol: "udp", Address: "0.0.0.0", Port: 53}, {Protocol: "tcp", Address: "0.0.0.0", Port: 81}, {Protocol: "tcp", Address: "0.0.0.0", Port: 5004}}
	mirroredWSL := service.Snapshot{State: "running", NetworkMode: Mirrored, Listeners: listeners}
	natWSL := service.Snapshot{State: "running", NetworkMode: NAT, IP: "172.20.0.2", Ports: wildcardPorts(listeners)}
	current := &Report{Mode: Mirrored, Ports: []Port{{Protocol: "tcp", Port: 8080, WSLPort: 8080, Access: "none"}, {Protocol: "tcp", Port: 9000, WSLPort: 9000, Access: "everyone"}, {Protocol: "tcp", Port: 22, WSLPort: 22, Access: "none"}, {Protocol: "tcp", Port: 666, WSLPort: 22, Mapped: true, Access: "limited", Sources: []string{"10.0.0.5"}}, {Protocol: "tcp", Port: 81, WSLPort: 81, Access: "unknown"}}}
	for _, test := range []struct {
		name  string
		mode  string
		in    SwitchInput
		want  []string
		never []string
	}{
		{"to NAT", NAT, SwitchInput{WSL: mirroredWSL, Config: &c, Running: true, Current: current},
			[]string{"SO OPENS THEM", "  - TCP 666 (WSL port 22), to every device - now only 10.0.0.5", "  - TCP 8080, to every device - NEW: no device can connect now", "  - TCP 9000, to 192.168.1.0/24 - open now too", "  - TCP 81, to every device - who can connect now is not known", "Services that you start later"},
			[]string{"5432", "5433", "TCP 70", "UDP 53", "not running now"}},
		{"to NAT, only predefined", NAT, SwitchInput{WSL: mirroredWSL, Config: &only}, []string{"TCP 666 (WSL port 22), to every device", "onlyPredefined is set", "wslpp is not running now"}, []string{"TCP 8080", "NEW"}},
		{"to NAT, WSL stopped", NAT, SwitchInput{WSL: service.Snapshot{State: "stopped"}, Config: &c, Running: true}, []string{"cannot be listed", "Services that you start later"}, []string{"These ports open"}},
		{"to NAT, no config", NAT, SwitchInput{WSL: mirroredWSL}, []string{"config could not be read"}, []string{"These ports open"}},
		{"to mirrored", Mirrored, SwitchInput{WSL: natWSL, Config: &c}, []string{"forwards only port mappings", "Still forwarded by a port mapping", "  - TCP 666 (WSL port 22), open to every device\n", "No longer forwarded:", "  - TCP 9000, open to 192.168.1.0/24 now", "wslpp port allow"}, []string{"TCP 70", "1472"}},
		{"to mirrored, UDP", Mirrored, SwitchInput{WSL: natWSL, Config: &udp}, []string{"  - UDP 5353 (WSL port 53), open to every device\n", "larger than 1472 bytes"}, []string{"No longer forwarded"}},
		{"to mirrored, mappings that end", Mirrored, SwitchInput{WSL: natWSL, Config: &ends}, []string{"  - TCP 667 (WSL port 5004), open to every device now; Windows keeps", "  - TCP 81 (WSL port 8080), open to every device now; the WSL port is also"}, []string{"Still forwarded"}},
		{"to mirrored, stopped", Mirrored, SwitchInput{Config: &c}, []string{"are not known"}, []string{"No longer forwarded"}},
	} {
		got := strings.Join(SwitchImpact(test.mode, test.in), "\n")
		if slices.ContainsFunc(test.want, func(s string) bool { return !strings.Contains(got, s) }) || slices.ContainsFunc(test.never, func(s string) bool { return strings.Contains(got, s) }) {
			t.Errorf("%s:\n%s", test.name, got)
		}
	}
	if got := SwitchImpact("none", SwitchInput{}); got != nil {
		t.Errorf("other mode: %v", got)
	}
}
