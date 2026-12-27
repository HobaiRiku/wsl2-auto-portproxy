// Package ports answers one question for both network modes: which ports can
// other devices use, and who may connect. In NAT mode wslpp forwards and the
// allowlist decides; in mirrored mode WSL receives connections itself and the
// Hyper-V firewall decides, except for port mappings, which work as in NAT mode.
// Nothing here changes anything.
package ports

import (
	"cmp"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/controller"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/hvfirewall"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/reachability"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
)

const (
	NAT      = "nat"
	Mirrored = "mirrored"
)

// Report is the port list. Mode is empty while it is not known, for example
// because WSL is not running; the port lists are then empty too.
type Report struct {
	Mode           string   `json:"mode"`
	Ports          []Port   `json:"ports"`
	Firewall       Firewall `json:"firewall"`
	Rules          []Rule   `json:"rules"`
	PortsError     string   `json:"portsError,omitempty"`
	ListenersError string   `json:"windowsListenersError,omitempty"`
	AddressesError string   `json:"windowsAddressesError,omitempty"`
}

// Port is one port as other devices see it. State is the planner's decision in
// NAT mode and for mappings, and otherwise the verdict in mirrored mode. Access is who may connect:
// everyone, limited (Sources), local, none or unknown. In mirrored mode it only
// states what the rules say, not that a connection was tried.
type Port struct {
	Protocol  string                 `json:"protocol"`
	Port      int64                  `json:"port"`
	WSLPort   int64                  `json:"wslPort"`
	Handler   string                 `json:"handler"` // wslpp, wsl, or empty when nothing handles it
	Addresses []reachability.Address `json:"addresses"`
	State     string                 `json:"state"`
	Access    string                 `json:"access"`
	Sources   []string               `json:"sources"`
	Reasons   []string               `json:"reasons"`
	Owners    []reachability.Owner   `json:"owners"`
	Firewall  *hvfirewall.Access     `json:"firewall,omitempty"`
	// Mapped is a port mapping in mirrored mode. The config decides about it,
	// not the Hyper-V firewall. Its reason direct-open means that the WSL port
	// can also be reached without wslpp, past the allowlist; direct-unknown
	// means that this could not be determined.
	Mapped bool `json:"mapped"`
	// Rule reports that wslpp added a firewall rule for the port.
	Rule bool `json:"rule"`
	// UnusedAllowlist is an allowlist entry that has no effect in mirrored mode.
	UnusedAllowlist *[]string `json:"unusedAllowlist,omitempty"`
	Commands        Commands  `json:"commands"`
}

// Commands are texts to copy. They are empty when they would not help.
type Commands struct {
	Allow      string `json:"allow,omitempty"`
	Revoke     string `json:"revoke,omitempty"`
	PowerShell string `json:"powershell,omitempty"`
}

// Firewall describes the last read. State is ok, reading, unreadable or
// unsupported.
type Firewall struct {
	State       string     `json:"state"`
	Error       string     `json:"error,omitempty"`
	CheckedAt   *time.Time `json:"checkedAt,omitempty"`
	LocalPolicy bool       `json:"localRulesIgnored"`
	// ProgramRule is present, missing or unknown. It is the Windows Firewall
	// rule install adds for this program, which all ports that it forwards rely on.
	ProgramRule  string `json:"programRule"`
	CheckCommand string `json:"checkCommand"`
}

// Rule is a Hyper-V firewall rule added by wslpp.
type Rule struct {
	Name      string   `json:"name"`
	Protocol  string   `json:"protocol"`
	Port      int64    `json:"port"`
	Sources   []string `json:"sources"` // empty means every source
	Enabled   bool     `json:"enabled"`
	Listening bool     `json:"listening"` // only meaningful in mirrored mode
	Revoke    string   `json:"revoke"`
}

// Build combines the last scan, the config and the last firewall read. subnet
// is the suggested source for a new rule and may be empty.
func Build(status controller.Status, c config.Config, view hvfirewall.View, program, subnet string) Report {
	out := Report{Ports: []Port{}, Rules: []Rule{}, Firewall: firewall(view, program)}
	running := status.WSL.State == "running"
	if running && status.WSL.NetworkMode == NAT {
		out.Mode = NAT
		out.Ports = forwarded(status, c, subnet)
	}
	if running && status.WSL.NetworkMode == Mirrored {
		out.Mode = Mirrored
		if m := status.Mirrored; m != nil {
			out.PortsError, out.ListenersError, out.AddressesError = m.PortsError, m.ListenersError, m.AddressesError
			for _, p := range m.Ports {
				out.Ports = append(out.Ports, direct(p, c, view, subnet))
			}
			out.Ports = withMappings(out.Ports, status.Mappings, c, subnet)
		}
	}
	if view.Policy != nil {
		out.Rules = own(*view.Policy, out)
	}
	for i := range out.Ports {
		c := &out.Ports[i].Commands
		c.Allow, c.Revoke = runnable(c.Allow, program), runnable(c.Revoke, program)
	}
	for i := range out.Rules {
		out.Rules[i].Revoke = runnable(out.Rules[i].Revoke, program)
	}
	return out
}

// Command is runnable for commands outside the port list.
func Command(command, program string) string { return runnable(command, program) }

// runnable makes a wslpp command work when pasted into PowerShell, where the
// installed program is not on the PATH. The path itself is fixed text: the real
// one may contain characters with a meaning to PowerShell.
func runnable(command, program string) string {
	rest, found := strings.CutPrefix(command, "wslpp ")
	if !found {
		return command
	}
	if strings.HasSuffix(strings.ToLower(program), `\programdata\wslpp\bin\wslpp.exe`) {
		return `& "$env:ProgramData\wslpp\bin\wslpp.exe" ` + rest
	}
	return `.\wslpp.exe ` + rest
}

func firewall(view hvfirewall.View, program string) Firewall {
	out := Firewall{State: view.State, Error: view.Error, ProgramRule: "unknown", CheckCommand: hvfirewall.CheckCommand}
	if !view.CheckedAt.IsZero() {
		at := view.CheckedAt
		out.CheckedAt = &at
	}
	if view.Policy == nil {
		return out
	}
	out.LocalPolicy = view.Policy.LocalRulesIgnored()
	if view.Policy.ProgramError != "" || program == "" {
		return out
	}
	out.ProgramRule = "missing"
	if slices.ContainsFunc(view.Policy.Programs, func(p hvfirewall.Program) bool {
		return strings.EqualFold(p.Program, program) && strings.EqualFold(p.Enabled, "True") && strings.EqualFold(p.Action, "Allow")
	}) {
		out.ProgramRule = "present"
	}
	return out
}

func allowlist(c config.Config, protocol string, port int64) (sources []string, limited bool) {
	rules := c.Allowlist.Tcp
	if protocol == "udp" {
		rules = c.Allowlist.Udp
	}
	nets, limited := rules[port]
	sources = []string{}
	for _, n := range nets {
		sources = append(sources, SourceText(n))
	}
	return sources, limited
}

// SourceText writes a single address without its full-length mask.
func SourceText(n *net.IPNet) string {
	if ones, bits := n.Mask.Size(); ones == bits {
		return n.IP.String()
	}
	return n.String()
}

func forwarded(status controller.Status, c config.Config, subnet string) []Port {
	out := []Port{}
	for _, d := range status.Discovered {
		locals := d.Local
		if len(locals) == 0 {
			locals = []int64{d.Port}
		}
		for _, local := range locals {
			p := Port{Protocol: d.Protocol, Port: local, WSLPort: d.Port, Addresses: []reachability.Address{}, State: d.Decision, Access: "none", Sources: []string{}, Reasons: []string{}, Owners: []reachability.Owner{}}
			p.proxied(c, subnet, d.Decision != "udp-disabled") // the command does not turn UDP on
			out = append(out, p)
		}
	}
	sortPorts(out)
	return out
}

func sortPorts(list []Port) {
	slices.SortStableFunc(list, func(a, b Port) int {
		return cmp.Or(strings.Compare(a.Protocol, b.Protocol), cmp.Compare(a.Port, b.Port))
	})
}

// proxied fills in who may use a port that wslpp handles.
func (p *Port) proxied(c config.Config, subnet string, allow bool) {
	sources, limited := allowlist(c, p.Protocol, p.Port)
	if p.State == "forwarded" || p.State == "partial" {
		p.Handler, p.Access = "wslpp", "everyone"
		if limited {
			p.Access, p.Sources = "limited", sources
		}
		if listensOnLoopbackOnly(c) || limited && len(sources) == 0 {
			p.Access = "local"
		}
	}
	if allow {
		p.Commands.Allow = hvfirewall.AllowCommand(p.Protocol, int(p.Port), suggestion(sources, subnet))
	}
	if p.Access == "everyone" || p.Access == "limited" {
		p.Commands.Revoke = hvfirewall.RevokeCommand(p.Protocol, int(p.Port))
	}
}

func listensOnLoopbackOnly(c config.Config) bool {
	return !slices.ContainsFunc(c.ListenAddress.Hosts(), func(host string) bool {
		addr, err := netip.ParseAddr(host)
		return err != nil || !addr.IsLoopback()
	})
}

// allowable are the states of a mapping in which its allowlist matters, now or
// once the reason has gone.
var allowable = []string{"forwarded", "partial", "blocked", "ignored", "not-listening", "loopback-only", "no-ipv4", "conflict", "ports-unreadable", "owners-unreadable"}

// Changeable reports whether the config can open or limit this mapping.
func (p Port) Changeable() bool { return p.Mapped && slices.Contains(allowable, p.State) }

// withMappings adds a row per port mapping. A mapping to the same number needs
// none: the port is there already, handled by WSL.
func withMappings(list []Port, mappings []controller.Mapping, c config.Config, subnet string) []Port {
	if len(mappings) == 0 {
		return list
	}
	find := func(protocol string, port int64) *Port {
		i := slices.IndexFunc(list, func(p Port) bool { return !p.Mapped && p.Protocol == protocol && p.Port == port })
		if i < 0 {
			return nil
		}
		return &list[i]
	}
	rows := []Port{}
	for _, m := range mappings {
		target := find(m.Protocol, m.WSLPort)
		if m.State == "same-number" {
			if target != nil {
				target.Reasons = append(target.Reasons, "same-number")
			}
			continue
		}
		// The allowlist entry belongs to the mapping, not to a WSL port that
		// happens to have the number.
		if p := find(m.Protocol, m.Port); p != nil {
			p.UnusedAllowlist = nil
		}
		p := Port{Protocol: m.Protocol, Port: m.Port, WSLPort: m.WSLPort, Mapped: true, State: m.State, Access: "none", Addresses: []reachability.Address{}, Sources: []string{}, Reasons: []string{}, Owners: m.Owners}
		p.proxied(c, subnet, slices.Contains(allowable, m.State))
		_, limited := allowlist(c, m.Protocol, m.Port)
		if limited && p.Handler == "wslpp" && target != nil {
			p.Reasons = append(p.Reasons, directReasons[target.Access]...)
		}
		rows = append(rows, p)
	}
	list = append(list, rows...)
	sortPorts(list)
	return list
}

// directReasons tells whether the WSL port of a limited mapping can be reached
// past the allowlist, by who may connect to it directly.
var directReasons = map[string][]string{"everyone": {"direct-open"}, "limited": {"direct-open"}, "unknown": {"direct-unknown"}}

func suggestion(sources []string, subnet string) []string {
	if len(sources) > 0 {
		return sources
	}
	if subnet == "" {
		return nil
	}
	return []string{subnet}
}

// firewallStates are the verdicts of a port that has no other known problem.
var firewallStates = map[string]string{
	hvfirewall.Blocked: "firewall-blocked",
	hvfirewall.Partial: "firewall-partial",
	hvfirewall.Allowed: "firewall-allowed",
	hvfirewall.Unknown: "unknown",
}
var firewallAccess = map[string]string{
	hvfirewall.Blocked: "none",
	hvfirewall.Partial: "limited",
	hvfirewall.Allowed: "everyone",
	hvfirewall.Unknown: "unknown",
}

// unreachable verdicts hold whatever the firewall says, so allowing the port
// would not help.
var unreachable = []string{"reserved", "loopback-only", "internal-only"}

func direct(m reachability.Port, c config.Config, view hvfirewall.View, subnet string) Port {
	p := Port{Protocol: m.Protocol, Port: m.Port, WSLPort: m.Port, Handler: "wsl", Addresses: m.Addresses, State: m.Verdict, Access: "unknown", Sources: []string{}, Reasons: slices.Clone(m.Reasons), Owners: m.Owners}
	if p.Reasons == nil {
		p.Reasons = []string{}
	}
	sources, limited := allowlist(c, m.Protocol, m.Port)
	if limited {
		p.UnusedAllowlist = &sources
	}
	if view.Policy != nil {
		rule, err := view.Policy.Find(m.Protocol, int(m.Port))
		p.Rule = err == nil && rule != nil
	}
	if slices.Contains(unreachable, m.Verdict) {
		p.Access = "none"
		p.Commands = commands(p, sources, subnet, false)
		return p
	}
	if view.Policy != nil {
		ipv4, ipv6 := families(m.Addresses)
		access := hvfirewall.Evaluate(*view.Policy, m.Protocol, int(m.Port), ipv4, ipv6)
		p.Firewall = &access
	}
	if m.Verdict == "firewall-not-checked" {
		p.State = "unknown"
		if p.Firewall != nil {
			p.State, p.Access = firewallStates[p.Firewall.Verdict], firewallAccess[p.Firewall.Verdict]
			p.Sources = append(p.Sources, p.Firewall.Sources...)
		}
	}
	ignored := view.Policy != nil && view.Policy.LocalRulesIgnored()
	p.Commands = commands(p, sources, subnet, view.State != "unsupported" && !ignored)
	if view.Policy == nil {
		p.Commands.PowerShell = "" // wslpp's rule may exist already
	}
	return p
}

func commands(p Port, sources []string, subnet string, allow bool) Commands {
	var out Commands
	if allow {
		from := suggestion(sources, subnet)
		out.Allow = hvfirewall.AllowCommand(p.Protocol, int(p.Port), from)
		out.PowerShell = hvfirewall.PowerShellCommand(p.Protocol, int(p.Port), from)
	}
	if p.Rule {
		out.Revoke = hvfirewall.RevokeCommand(p.Protocol, int(p.Port))
		out.PowerShell = "" // it would create a second rule
	}
	return out
}

// families counts an address of unknown family as both.
func families(addresses []reachability.Address) (ipv4, ipv6 bool) {
	for _, a := range addresses {
		if a.Scope == "loopback" || a.Scope == "internal" {
			continue
		}
		ipv4 = ipv4 || a.Family != "ipv6"
		ipv6 = ipv6 || a.Family != "ipv4"
	}
	return ipv4, ipv6
}

func own(p hvfirewall.Policy, report Report) []Rule {
	out := []Rule{}
	for _, r := range p.Own() {
		protocol, port, _ := hvfirewall.ParseName(r.Name)
		sources := slices.Clone(r.RemoteAddresses)
		if len(sources) == 1 && strings.EqualFold(sources[0], "Any") {
			sources = []string{}
		}
		// Outside mirrored mode, port revoke means the allowlist.
		revoke := "wslpp port clean"
		if report.Mode == Mirrored {
			revoke = hvfirewall.RevokeCommand(protocol, port)
		}
		out = append(out, Rule{
			Name: r.Name, Protocol: protocol, Port: int64(port), Sources: sources,
			Enabled: strings.EqualFold(r.Enabled, "True"),
			Listening: slices.ContainsFunc(report.Ports, func(l Port) bool {
				return l.Protocol == protocol && l.Port == int64(port) && !l.Mapped
			}),
			Revoke: revoke,
		})
	}
	slices.SortFunc(out, func(a, b Rule) int {
		return cmp.Or(strings.Compare(a.Protocol, b.Protocol), cmp.Compare(a.Port, b.Port))
	})
	return out
}

// CurrentSubnet returns the private IPv4 subnet this PC uses for its default
// route, or nothing. Connecting a UDP socket sends no packet.
func CurrentSubnet() string {
	conn, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return ""
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addresses {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(local.IP) {
			return privateSubnet(n)
		}
	}
	return ""
}

func privateSubnet(n *net.IPNet) string {
	ones, bits := n.Mask.Size()
	if !n.IP.IsPrivate() || bits != 32 || ones < 8 || ones == bits {
		return ""
	}
	return netip.PrefixFrom(netip.AddrFrom4([4]byte(n.IP.To4())), ones).Masked().String()
}
