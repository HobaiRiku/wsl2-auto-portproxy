// Package reachability explains, in mirrored mode, what may keep other devices
// from a WSL port. Firewalls are not read, so no result means "reachable".
package reachability

import (
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

// Report is the mirrored port list. A non-empty error means that input could
// not be read; affected ports are then reported as unknown.
type Report struct {
	Ports          []Port `json:"ports"`
	PortsError     string `json:"portsError,omitempty"`
	ListenersError string `json:"windowsListenersError,omitempty"`
	AddressesError string `json:"windowsAddressesError,omitempty"`
}

// Port has one verdict and everything that was found. Verdicts, by priority:
// reserved, loopback-only, internal-only, conflict, unknown, and
// firewall-not-checked when no problem was found. not-listening is a mapped
// port that a Windows program holds while nothing listens in WSL.
//
// Reasons are the same codes plus owner-unknown, listeners-unreadable,
// addresses-unreadable, interface-bound, limited-address and ipv6-only.
type Port struct {
	Protocol  string    `json:"protocol"`
	Port      int64     `json:"port"`
	Addresses []Address `json:"addresses"`
	Verdict   string    `json:"verdict"`
	Reasons   []string  `json:"reasons"`
	Owners    []Owner   `json:"owners"`
}

// Address is one WSL listen address.
type Address struct {
	Address string `json:"address"`
	Scope   string `json:"scope"`  // wildcard, loopback, windows, internal, interface, unknown
	Family  string `json:"family"` // ipv4, ipv6, dual, unknown
}

// Owner is a process holding the same port on Windows. Confirmed is false when
// it may only stand in for WSL's own listener.
type Owner struct {
	PID       uint32   `json:"pid"`
	Process   string   `json:"process,omitempty"`
	Addresses []string `json:"addresses"`
	Confirmed bool     `json:"confirmed"`
}

// Mapped is the WSL side of a configured port mapping.
type Mapped struct {
	Protocol string
	Port     int64
}

// reserved ports are never delivered to Linux, per Microsoft's WSL
// troubleshooting page.
var reserved = map[string][]int64{
	"tcp": {135, 1900, 2869, 3702, 5004, 5357, 5358},
	"udp": {68},
}

// systemHosts may hold a port on behalf of WSL. Whether and how WSL's own
// listeners show up in the Windows tables is not documented, so ports owned by
// these are never called a conflict.
var systemHosts = []string{
	"system", "system idle process", "registry", "services.exe", "svchost.exe",
	"wsl.exe", "wslhost.exe", "wslrelay.exe", "wslservice.exe", "msrdc.exe",
	"vmmem", "vmmemwsl", "vmcompute.exe", "vmwp.exe",
}

// Check judges every listener of a mirrored-mode scan.
func Check(s service.Snapshot, mapped []Mapped) Report {
	report := Report{Ports: []Port{}, PortsError: s.ListenersError, ListenersError: s.Host.ListenersError, AddressesError: s.Host.AddressesError}
	if s.ListenersError != "" {
		return report
	}
	type key struct {
		protocol string
		port     int64
	}
	ports := map[key][]Address{}
	for _, l := range s.Listeners {
		k := key{l.Protocol, l.Port}
		a := classify(l, s.Host)
		if !slices.Contains(ports[k], a) {
			ports[k] = append(ports[k], a)
		}
	}
	for k, addresses := range ports {
		report.Ports = append(report.Ports, judge(k.protocol, k.port, addresses, s.Host))
	}
	for _, m := range mapped {
		k := key{m.Protocol, m.Port}
		owners := ownersOf(m.Protocol, m.Port, s.Host.Listeners)
		if _, listening := ports[k]; listening || len(owners) == 0 {
			continue
		}
		ports[k] = nil // several mappings may share one target
		report.Ports = append(report.Ports, Port{Protocol: m.Protocol, Port: m.Port, Addresses: []Address{}, Verdict: "not-listening", Reasons: ownerReasons(owners), Owners: owners})
	}
	slices.SortFunc(report.Ports, func(a, b Port) int {
		if a.Protocol != b.Protocol {
			return strings.Compare(a.Protocol, b.Protocol)
		}
		return int(a.Port - b.Port)
	})
	return report
}

func classify(l service.Listener, host service.Host) Address {
	out := Address{Address: l.Address, Scope: "unknown", Family: "unknown"}
	if l.Zone != "" {
		out.Address += "%" + l.Zone
	}
	ip, err := netip.ParseAddr(l.Address)
	if err != nil && l.Address != "*" {
		return out
	}
	ip = ip.Unmap()
	out.Family = family(l, ip)
	if l.Address == "*" || ip.IsUnspecified() {
		out.Scope = wildcardScope(l.Zone)
		return out
	}
	if ip.IsLoopback() {
		out.Scope = "loopback"
		return out
	}
	if slices.Contains(host.Addresses, ip) {
		out.Scope = "windows"
		return out
	}
	if host.AddressesError == "" {
		out.Scope = "internal"
	}
	return out
}

func wildcardScope(zone string) string {
	if zone == "" {
		return "wildcard"
	}
	if zone == "lo" {
		return "loopback"
	}
	return "interface"
}

// family needs `ss -e` for IPv6 wildcards; without v6only it stays unknown
// rather than guessing whether IPv4 is accepted too.
func family(l service.Listener, ip netip.Addr) string {
	if ip.Is4() {
		return "ipv4"
	}
	if ip.IsValid() && !ip.IsUnspecified() {
		return "ipv6"
	}
	if f, ok := map[string]string{"0": "dual", "1": "ipv6"}[l.V6Only]; ok {
		return f
	}
	return "unknown"
}

func judge(protocol string, port int64, addresses []Address, host service.Host) Port {
	has := func(scopes ...string) bool {
		return slices.ContainsFunc(addresses, func(a Address) bool { return slices.Contains(scopes, a.Scope) })
	}
	external := has("wildcard", "windows", "interface", "unknown")
	owners := ownersOf(protocol, port, host.Listeners)
	reasons := []string{}
	for _, rule := range []struct {
		code    string
		applies bool
	}{
		{"reserved", slices.Contains(reserved[protocol], port)},
		{"loopback-only", !external && !has("internal")},
		{"internal-only", !external && has("internal")},
	} {
		if rule.applies {
			reasons = append(reasons, rule.code)
		}
	}
	reasons = append(reasons, ownerReasons(owners)...)
	// Notes that do not decide anything on their own, or leave it open.
	for _, rule := range []struct {
		code    string
		applies bool
	}{
		{"listeners-unreadable", host.ListenersError != ""},
		{"addresses-unreadable", has("unknown") && !has("wildcard", "windows")},
		{"interface-bound", has("interface") && !has("wildcard", "windows")},
		{"limited-address", has("windows") && !has("wildcard")},
		{"ipv6-only", external && !slices.ContainsFunc(addresses, func(a Address) bool { return a.Family != "ipv6" && a.Scope != "loopback" && a.Scope != "internal" })},
	} {
		if rule.applies {
			reasons = append(reasons, rule.code)
		}
	}
	return Port{Protocol: protocol, Port: port, Addresses: addresses, Verdict: verdict(reasons), Reasons: reasons, Owners: owners}
}

func verdict(reasons []string) string {
	for _, code := range []string{"reserved", "loopback-only", "internal-only", "conflict"} {
		if slices.Contains(reasons, code) {
			return code
		}
	}
	for _, code := range []string{"owner-unknown", "listeners-unreadable", "addresses-unreadable", "interface-bound"} {
		if slices.Contains(reasons, code) {
			return "unknown"
		}
	}
	return "firewall-not-checked"
}

func ownerReasons(owners []Owner) []string {
	if len(owners) == 0 {
		return []string{}
	}
	if slices.ContainsFunc(owners, func(o Owner) bool { return o.Confirmed }) {
		return []string{"conflict"}
	}
	return []string{"owner-unknown"}
}

func ownersOf(protocol string, port int64, listeners []service.WindowsListener) []Owner {
	owners := []Owner{}
	for _, l := range listeners {
		if l.Protocol != protocol || l.Port != port {
			continue
		}
		address := l.Address.String()
		i := slices.IndexFunc(owners, func(o Owner) bool { return o.PID == l.PID })
		if i < 0 {
			owners = append(owners, Owner{PID: l.PID, Process: l.Process, Confirmed: confirmed(l)})
			i = len(owners) - 1
		}
		if !slices.Contains(owners[i].Addresses, address) {
			owners[i].Addresses = append(owners[i].Addresses, address)
		}
	}
	return owners
}

// confirmed reports whether the listener certainly belongs to a Windows
// program. PIDs 0 and 4 are the kernel. wslpp itself is left out because its
// port would only be listed here if WSL showed Windows listeners as its own.
func confirmed(l service.WindowsListener) bool {
	if l.PID == 0 || l.PID == 4 || l.PID == uint32(os.Getpid()) || l.Process == "" {
		return false
	}
	return !slices.Contains(systemHosts, strings.ToLower(l.Process))
}

// String is the port in protocol/number form.
func (p Port) String() string { return p.Protocol + "/" + strconv.FormatInt(p.Port, 10) }
