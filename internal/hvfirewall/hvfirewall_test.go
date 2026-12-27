package hvfirewall

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func inboundRule(name string, change func(*Rule)) Rule {
	r := Rule{Name: name, DisplayName: name, Direction: "Inbound", Action: "Allow", Enabled: "True", Creator: WSLCreator, Protocol: "TCP", Profiles: "Any", Priority: "2",
		LocalPorts: []string{"8080"}, RemotePorts: []string{"Any"}, LocalAddresses: []string{"Any"}, RemoteAddresses: []string{"Any"}}
	if change != nil {
		change(&r)
	}
	return r
}
func policy(inbound string, rules ...Rule) Policy {
	p := Policy{Rules: rules}
	for _, profile := range profileNames {
		p.Profiles = append(p.Profiles, Setting{Creator: WSLCreator, Profile: profile, Enabled: "True", Inbound: inbound, LocalRules: "True"})
	}
	return p
}

func TestEvaluate(t *testing.T) {
	anyVM := func(r *Rule) { r.Creator = "Any" }
	from := func(sources ...string) func(*Rule) { return func(r *Rule) { r.RemoteAddresses = sources } }
	block := func(r *Rule) { r.Action, r.Priority = "Block", "1" }
	for _, test := range []struct {
		name    string
		policy  Policy
		v4, v6  bool
		verdict string
		reasons []string
		sources []string
	}{
		{name: "no rule", policy: policy("Block"), verdict: Blocked},
		{name: "default allow", policy: policy("Allow"), verdict: Allowed, reasons: []string{"default-allow"}},
		{name: "own rule", policy: policy("Block", inboundRule("a", nil)), verdict: Allowed},
		{name: "rule for every VM", policy: policy("Block", inboundRule("a", anyVM)), verdict: Allowed, reasons: []string{"any-rules"}},
		{name: "rule for every VM beside a WSL rule", policy: policy("Block", inboundRule("a", anyVM), inboundRule("b", nil)), verdict: Allowed},
		{name: "another VM", policy: policy("Block", inboundRule("a", func(r *Rule) { r.Creator = "{11111111-1111-1111-1111-111111111111}" })), verdict: Blocked},
		{name: "outbound", policy: policy("Block", inboundRule("a", func(r *Rule) { r.Direction = "Outbound" })), verdict: Blocked},
		{name: "disabled", policy: policy("Block", inboundRule("a", func(r *Rule) { r.Enabled = "False" })), verdict: Blocked},
		{name: "UDP rule", policy: policy("Block", inboundRule("a", func(r *Rule) { r.Protocol = "UDP" })), verdict: Blocked},
		{name: "protocol number", policy: policy("Block", inboundRule("a", func(r *Rule) { r.Protocol = "6" })), verdict: Allowed},
		{name: "ICMP", policy: policy("Block", inboundRule("a", func(r *Rule) { r.Protocol = "ICMPv6" })), verdict: Blocked},
		{name: "port range", policy: policy("Block", inboundRule("a", func(r *Rule) { r.LocalPorts = []string{"80", "8000-9000"} })), verdict: Allowed},
		{name: "other port", policy: policy("Block", inboundRule("a", func(r *Rule) { r.LocalPorts = []string{"808", "8081-9000"} })), verdict: Blocked},
		{name: "numeric enumerations", policy: policy("4", inboundRule("a", func(r *Rule) { r.Direction, r.Action, r.Enabled, r.Profiles = "1", "2", "1", "0" })), verdict: Allowed},
		{name: "subnet", policy: policy("Block", inboundRule("a", from("192.168.1.0/24"))), verdict: Partial, sources: []string{"192.168.1.0/24"}},
		{name: "subnet and everyone", policy: policy("Block", inboundRule("a", from("LocalSubnet")), inboundRule("b", nil)), verdict: Allowed},
		{name: "only IPv6 sources for an IPv4 service", policy: policy("Block", inboundRule("a", from("fe80::/64", "LocalSubnet6"))), v4: true, verdict: Blocked},
		{name: "all IPv4 for a dual-stack service", policy: policy("Block", inboundRule("a", from("0.0.0.0/0"))), verdict: Partial, sources: []string{"0.0.0.0/0"}},
		{name: "all IPv4 for an IPv4 service", policy: policy("Block", inboundRule("a", from("0.0.0.0/0"))), v4: true, verdict: Allowed},
		{name: "one profile", policy: policy("Block", inboundRule("a", func(r *Rule) { r.Profiles = "Private, Domain" })), verdict: Partial},
		{name: "local address", policy: policy("Block", inboundRule("a", func(r *Rule) { r.LocalAddresses = []string{"192.168.1.2"} })), verdict: Partial},
		{name: "wide and narrow by profile", policy: policy("Block", inboundRule("a", func(r *Rule) { r.Profiles = "Private" }), inboundRule("b", from("LocalSubnet"))), verdict: Partial, reasons: []string{"profiles-differ"}, sources: []string{"LocalSubnet"}},
		{name: "block wins", policy: policy("Allow", inboundRule("a", nil), inboundRule("b", block)), verdict: Blocked},
		{name: "allow with a better priority", policy: policy("Block", inboundRule("a", func(r *Rule) { r.Priority = "1" }), inboundRule("b", func(r *Rule) { r.Action, r.Priority = "Block", "5" })), verdict: Allowed},
		{name: "missing priority", policy: policy("Allow", inboundRule("a", func(r *Rule) { r.Priority = "" }), inboundRule("b", func(r *Rule) { r.Action, r.Priority = "Block", "" })), verdict: Blocked},
		{name: "blocked source", policy: policy("Allow", inboundRule("b", func(r *Rule) { block(r); r.RemoteAddresses = []string{"10.0.0.5"} })), verdict: Partial, reasons: []string{"default-allow"}},
		{name: "keyword port", policy: policy("Block", inboundRule("a", func(r *Rule) { r.LocalPorts = []string{"RPC"} })), verdict: Unknown, reasons: []string{"rule-unclear"}},
		{name: "keyword port, allowed anyway", policy: policy("Block", inboundRule("a", func(r *Rule) { r.LocalPorts = []string{"RPC"} }), inboundRule("b", nil)), verdict: Allowed},
		{name: "unclear block rule", policy: policy("Allow", inboundRule("a", func(r *Rule) { block(r); r.LocalPorts = []string{"RPC"} })), verdict: Unknown, reasons: []string{"rule-unclear"}},
		{name: "unknown action", policy: policy("Allow", inboundRule("a", func(r *Rule) { r.Action = "Maybe" })), verdict: Unknown, reasons: []string{"rule-unclear"}},
		{name: "remote ports", policy: policy("Block", inboundRule("a", func(r *Rule) { r.RemotePorts = []string{"53"} })), verdict: Unknown, reasons: []string{"rule-unclear"}},
		{name: "missing sources", policy: policy("Block", inboundRule("a", from())), verdict: Unknown, reasons: []string{"rule-unclear"}},
		{name: "no settings", policy: Policy{Rules: []Rule{inboundRule("a", nil)}}, verdict: Unknown, reasons: []string{"settings-unclear"}},
		{name: "unknown default", policy: policy("Perhaps"), verdict: Unknown, reasons: []string{"settings-unclear"}},
		{name: "firewall off", policy: Policy{Settings: []Setting{{Creator: WSLCreator, Enabled: "False"}}}, verdict: Allowed, reasons: []string{"firewall-off"}},
	} {
		v4, v6 := test.v4, test.v6
		if !v4 && !v6 {
			v4, v6 = true, true
		}
		got := Evaluate(test.policy, "tcp", 8080, v4, v6)
		if got.Verdict != test.verdict || !slices.Equal(got.Reasons, append([]string{}, test.reasons...)) || !slices.Equal(got.Sources, append([]string{}, test.sources...)) {
			t.Errorf("%s: got %+v, want %s %v %v", test.name, got, test.verdict, test.reasons, test.sources)
		}
	}
}

func TestEvaluatePolicy(t *testing.T) {
	p := policy("Block")
	for i := range p.Profiles {
		p.Profiles[i].LocalRules = "False"
	}
	if got := Evaluate(p, "tcp", 8080, true, true); got.Verdict != Blocked || !slices.Contains(got.Reasons, "policy") {
		t.Errorf("blocked by policy: %+v", got)
	}
	p.Rules = []Rule{inboundRule("a", nil)}
	if got := Evaluate(p, "tcp", 8080, true, true); got.Verdict != Unknown {
		t.Errorf("a rule that policy may ignore must not count as allowed: %+v", got)
	}
}

// builtinPolicy is what the read script returned on a real machine without any
// added rule: the default settings for WSL and all 12 hardcoded rules (Windows
// 11 26100, WSL 2.4.11). A device on the same subnet cannot connect there.
func builtinPolicy(t *testing.T, added ...Rule) Policy {
	t.Helper()
	data, err := os.ReadFile("testdata/windows-26100-builtin-rules.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := decode(data)
	if err != nil || len(p.Rules) != 12 || len(p.Profiles) != 3 {
		t.Fatalf("%d rules, %d profiles, %v", len(p.Rules), len(p.Profiles), err)
	}
	p.Rules = append(p.Rules, added...)
	return p
}

// addedRule looks like a rule added without a priority, which shows 0.
func addedRule(change func(*Rule)) Rule {
	return inboundRule("wslpp-tcp-8080", func(r *Rule) {
		r.Source, r.Priority = "Local", "0"
		if change != nil {
			change(r)
		}
	})
}

func checkAccess(t *testing.T, name string, got Access, verdict string, reasons, sources []string) {
	t.Helper()
	if got.Verdict != verdict || !slices.Equal(got.Reasons, append([]string{}, reasons...)) || !slices.Equal(got.Sources, append([]string{}, sources...)) {
		t.Errorf("%s: got %+v, want %s %v %v", name, got, verdict, reasons, sources)
	}
}

func TestEvaluateBuiltinRules(t *testing.T) {
	from := func(sources ...string) func(*Rule) { return func(r *Rule) { r.RemoteAddresses = sources } }
	merged := func(r *Rule) { r.Name, r.Creator, r.Source = "web", "Any", "HostFirewallLocal" }
	block := func(priority string) Rule {
		return addedRule(func(r *Rule) { r.Name, r.Action, r.Priority = "block", "Block", priority })
	}
	unknown := addedRule(func(r *Rule) { r.Name, r.Creator, r.Source = "MPSSVC_SOMETHING_NEW", "Any", "Hardcoded" })
	for _, test := range []struct {
		name    string
		added   []Rule
		verdict string
		reasons []string
		sources []string
	}{
		{name: "only built-in rules", verdict: Blocked},
		{name: "one source", added: []Rule{addedRule(from("198.51.100.7"))}, verdict: Partial, sources: []string{"198.51.100.7"}},
		{name: "every source", added: []Rule{addedRule(nil)}, verdict: Allowed},
		{name: "merged Windows rule", added: []Rule{addedRule(merged)}, verdict: Allowed, reasons: []string{"any-rules"}},
		{name: "merged Windows rule beside one source", added: []Rule{addedRule(from("198.51.100.7")), addedRule(merged)}, verdict: Allowed},
		{name: "unset block before unset allow", added: []Rule{addedRule(nil), block("0")}, verdict: Blocked},
		{name: "documented block before unset allow", added: []Rule{addedRule(nil), block("1")}, verdict: Blocked},
		{name: "same priority, block first", added: []Rule{addedRule(nil), block("2")}, verdict: Blocked},
		{name: "rule after the default", added: []Rule{addedRule(func(r *Rule) { r.Priority = "65400" })}, verdict: Blocked},
		{name: "unknown built-in rule", added: []Rule{unknown}, verdict: Unknown, reasons: []string{"builtin-unclear"}},
	} {
		for _, protocol := range []string{"tcp", "udp"} {
			p := builtinPolicy(t, test.added...)
			for i := range p.Rules[12:] {
				p.Rules[12+i].Protocol = strings.ToUpper(protocol)
			}
			got := Evaluate(p, protocol, 8080, true, true)
			checkAccess(t, test.name+" "+protocol, got, test.verdict, test.reasons, test.sources)
			if slices.ContainsFunc(got.Rules, func(name string) bool { return strings.HasPrefix(name, "MPSSVC") }) {
				t.Errorf("%s: built-in rule shown: %+v", test.name, got)
			}
		}
	}
}

func TestEvaluateDefaultRule(t *testing.T) {
	inbound := func(p Policy, action string) Policy {
		for i := range p.Profiles {
			p.Profiles[i].Inbound = action
		}
		return p
	}
	change := func(p Policy, edit func(*Rule)) Policy {
		for i := range p.Rules {
			if p.Rules[i].builtinDefault() {
				edit(&p.Rules[i])
			}
		}
		return p
	}
	allow := func(r *Rule) { r.Action = "Allow" }
	one := addedRule(func(r *Rule) { r.RemoteAddresses = []string{"198.51.100.7"} })
	eval := func(p Policy) Access { return Evaluate(p, "tcp", 8080, true, true) }
	checkAccess(t, "agrees on allow", eval(change(inbound(builtinPolicy(t), "Allow"), allow)), Allowed, []string{"default-allow"}, nil)
	checkAccess(t, "contradicts allow", eval(inbound(builtinPolicy(t), "Allow")), Unknown, []string{"settings-unclear"}, nil)
	checkAccess(t, "contradicts block", eval(change(builtinPolicy(t), allow)), Unknown, []string{"settings-unclear"}, nil)
	checkAccess(t, "contradicts beside one source", eval(change(builtinPolicy(t, one), allow)), Unknown, []string{"settings-unclear"}, nil)
	checkAccess(t, "contradicts, decided earlier", eval(change(builtinPolicy(t, addedRule(nil)), allow)), Allowed, nil, nil)
	checkAccess(t, "unexpected shape", eval(change(builtinPolicy(t, one), func(r *Rule) { r.LocalPorts = []string{"8080"} })), Unknown, []string{"builtin-unclear"}, nil)
	// The name alone does not make it Windows' own rule.
	checkAccess(t, "from another source", eval(change(builtinPolicy(t), func(r *Rule) { r.Source, r.Action = "Local", "Allow" })), Allowed, nil, nil)
}

func TestEvaluateLoopbackSources(t *testing.T) {
	for entry, want := range map[string]bool{
		"127.0.0.0-127.255.255.255": true, "::1": true, "127.0.0.1": true, "127.0.0.0/8": true, "127.0.0.0/255.0.0.0": true, "::1/128": true, "::ffff:127.0.0.1": true,
		"126.0.0.0-127.0.0.1": false, "127.0.0.1-128.0.0.1": false, "127.0.0.0/7": false, "127.0.0.1/0": false, "127.0.0.0/254.0.0.0": false, "::1/64": false, "::/0": false, "Any": false, "LocalSubnet": false, "10.0.0.1": false, "": false,
	} {
		if isLoopback(entry) != want {
			t.Errorf("isLoopback(%q) = %v", entry, !want)
		}
	}
	from := func(sources ...string) Rule { return addedRule(func(r *Rule) { r.RemoteAddresses = sources }) }
	block := from("127.0.0.0/8", "10.0.0.5")
	block.Action = "Block"
	eval := func(inbound string, r Rule) Access { return Evaluate(policy(inbound, r), "tcp", 8080, true, true) }
	checkAccess(t, "only loopback", eval("Block", from("127.0.0.1", "::1")), Blocked, nil, nil)
	checkAccess(t, "mixed", eval("Block", from("127.0.0.1", "10.0.0.5", "::1")), Partial, nil, []string{"10.0.0.5"})
	checkAccess(t, "loopback and any", eval("Block", from("127.0.0.1", "Any")), Allowed, nil, nil)
	got := eval("Allow", block)
	checkAccess(t, "blocks one source", got, Partial, []string{"default-allow"}, nil)
	if !slices.Equal(got.Except, []string{"10.0.0.5"}) {
		t.Errorf("except = %v", got.Except)
	}
}

func TestEvaluateConstrainedNameFromAnotherSource(t *testing.T) {
	r := addedRule(func(r *Rule) { r.Name = "MPSSVC_CONSTRAINED_INTERFACE_RULE_INBOUND_ALLOW" })
	if got := Evaluate(builtinPolicy(t, r), "tcp", 8080, true, true); got.Verdict != Allowed {
		t.Errorf("a rule that is not hardcoded must still count: %+v", got)
	}
}

func TestOwnership(t *testing.T) {
	for name, owned := range map[string]bool{
		"wslpp-tcp-8080": true, "wslpp-udp-1": true, "wslpp-tcp-65535": true,
		"wslpp-tcp-65536": false, "wslpp-tcp-0": false, "wslpp-tcp-08080": false, "wslpp-tcp-": false,
		"wslpp-tcp-8080-extra": false, "my-wslpp-tcp-8080": false, "wslpp-tcp-8080\n": false, "WSLPP-tcp-8080": false,
		"wslpp-icmp-1": false, "wslpp-tcp-*": false, "wslpp-tcp-８０": false, "wslpp": false, "": false,
	} {
		if got := inboundRule(name, nil).Owned(); got != owned {
			t.Errorf("%q: owned = %v", name, got)
		}
	}
	for name, change := range map[string]func(*Rule){
		"every VM": func(r *Rule) { r.Creator = "Any" },
		"other VM": func(r *Rule) { r.Creator = "{11111111-1111-1111-1111-111111111111}" },
		"outbound": func(r *Rule) { r.Direction = "Outbound" },
		"unknown":  func(r *Rule) { r.Direction = "" },
	} {
		if inboundRule("wslpp-tcp-8080", change).Owned() {
			t.Errorf("%s: must not be owned", name)
		}
	}
}

func TestParseArguments(t *testing.T) {
	for _, text := range []string{"", "0", "-1", "+80", "080", "65536", "80-90", "80,81", "Any", " 80", "80;calc", "0x50", "８０", "1e3"} {
		if port, err := ParsePort(text); err == nil {
			t.Errorf("port %q accepted as %d", text, port)
		}
	}
	for _, text := range []string{"", "TCP", "any", "6", "tcp;", "tcp udp"} {
		if _, err := ParseProtocol(text); err == nil {
			t.Errorf("protocol %q accepted", text)
		}
	}
	for _, text := range []string{
		"", "Any", "*", "LocalSubnet", "10.0.0.1-10.0.0.9", "10.0.0.0/255.0.0.0", "10.0.0.0/33", "10.0.0.1'", "10.0.0.1; calc", "$(calc)", "`calc`",
		"10.0.0.1\n", " 10.0.0.1", "010.0.0.1", "0.0.0.0/0", "::/0", "0.0.0.0", "::", "127.0.0.1", "::1", "224.0.0.1", "fe80::1%eth0", "fe80::1%'; calc", "fe80::/64%1", "::ffff:10.0.0.0/8",
	} {
		if got, err := ParseSources([]string{text}); err == nil {
			t.Errorf("source %q accepted as %q", text, got)
		}
	}
	got, err := ParseSources([]string{"192.168.1.77/24", "192.168.1.0/24", "10.0.0.5/32", "::ffff:10.0.0.6", "::ffff:10.1.2.3/112", "FD00::1/8", "fe80::1"})
	if want := []string{"192.168.1.0/24", "10.0.0.5", "10.0.0.6", "10.1.0.0/16", "fd00::/8", "fe80::1"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("sources = %q, %v", got, err)
	}
	if got, err := ParseSources([]string{"any"}); err != nil || got == nil || len(got) != 0 {
		t.Errorf("any = %v, %v", got, err)
	}
	for _, values := range [][]string{nil, {"any", "10.0.0.1"}, slices.Repeat([]string{"10.0.0.1"}, maxSources+1)} {
		if _, err := ParseSources(values); err == nil {
			t.Errorf("%d sources accepted", len(values))
		}
	}
}

func TestCommandsContainOnlyCheckedValues(t *testing.T) {
	bad := []string{"'; Remove-Item C:\\ '"}
	for _, command := range []string{AllowCommand("tcp", 80, bad), AllowCommand("x; calc", 80, nil), RevokeCommand("x; calc", 80), PowerShellCommand("tcp", 80, bad)} {
		if strings.ContainsAny(command, ";'") || strings.Contains(command, "calc") {
			t.Errorf("unsafe command %q", command)
		}
	}
	if got := AllowCommand("udp", 53, []string{"10.0.0.0/8", "fd00::/8"}); got != "wslpp port allow 53 --protocol udp --from 10.0.0.0/8 --from fd00::/8" {
		t.Error(got)
	}
	if got := PowerShellCommand("tcp", 80, []string{"10.0.0.0/8", "10.1.1.1"}); !strings.Contains(got, "-LocalPorts 80 -RemoteAddresses '10.0.0.0/8', '10.1.1.1'") {
		t.Error(got)
	}
}

// recorder stands in for PowerShell and records what would be run.
type recorder struct {
	policy Policy
	calls  []string
	inputs []string
	err    error
}

func (r *recorder) run(_ context.Context, script string, input []byte) ([]byte, error) {
	names := map[string]string{readScript: "read", createScript: "create", updateScript: "update", removeScript: "remove"}
	r.calls = append(r.calls, names[script])
	r.inputs = append(r.inputs, string(input))
	if r.err != nil {
		return nil, r.err
	}
	if script == readScript {
		return json.Marshal(r.policy)
	}
	return []byte("{}"), nil
}

func TestAllow(t *testing.T) {
	changed := func(change func(*Rule)) Policy {
		return Policy{Saved: []Rule{inboundRule("wslpp-tcp-8080", change)}}
	}
	for _, test := range []struct {
		name   string
		policy Policy
		calls  []string
		fails  bool
	}{
		{"new", Policy{}, []string{"create"}, false},
		{"similar names", Policy{Saved: []Rule{inboundRule("wslpp-tcp-80800", nil), inboundRule("wslpp-udp-8080", nil)}}, []string{"create"}, false},
		{"existing", changed(nil), []string{"update"}, false},
		{"not ours", changed(func(r *Rule) { r.Creator = "Any" }), nil, true},
		{"not ours by case", Policy{Saved: []Rule{inboundRule("WSLPP-TCP-8080", nil)}}, nil, true},
		{"disabled", changed(func(r *Rule) { r.Enabled = "False" }), nil, true},
		{"now blocks", changed(func(r *Rule) { r.Action = "Block" }), nil, true},
		{"more ports", changed(func(r *Rule) { r.LocalPorts = []string{"8080", "22"} }), nil, true},
		{"one profile", changed(func(r *Rule) { r.Profiles = "Private" }), nil, true},
	} {
		r := &recorder{}
		err := Manager{Run: r.run}.Allow(context.Background(), test.policy, "tcp", 8080, []string{"10.0.0.0/8"})
		if (err != nil) != test.fails || !slices.Equal(r.calls, test.calls) {
			t.Errorf("%s: calls %v, error %v", test.name, r.calls, err)
		}
	}
	r := &recorder{}
	if err := (Manager{Run: r.run}).Allow(context.Background(), Policy{}, "udp", 53, []string{}); err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"wslpp-udp-53","protocol":"UDP","port":53,"sources":["Any"]}`; r.inputs[0] != want {
		t.Errorf("input = %s", r.inputs[0])
	}
}

func TestRemoveOnlyOwnRules(t *testing.T) {
	p := Policy{Saved: []Rule{
		inboundRule("wslpp-tcp-8080", nil), inboundRule("wslpp-udp-53", nil), inboundRule("wslpp-tcp-80-mine", nil),
		inboundRule("wslpp-tcp-22", func(r *Rule) { r.Creator = "Any" }), inboundRule("WSL-8080", nil),
	}}
	r := &recorder{policy: p}
	names, _, err := Manager{Run: r.run}.Clean(context.Background())
	if err != nil || !slices.Equal(names, []string{"wslpp-tcp-8080", "wslpp-udp-53"}) || !slices.Equal(r.calls, []string{"read", "remove"}) || r.inputs[1] != `{"names":["wslpp-tcp-8080","wslpp-udp-53"]}` {
		t.Errorf("clean: %v %v %v %v", names, err, r.calls, r.inputs)
	}
	for _, names := range [][]string{{"wslpp-tcp-22"}, {"WSL-8080"}, {"wslpp-tcp-9999"}, {"wslpp-tcp-8080", "WSL-8080"}, {"*"}, {""}} {
		r := &recorder{}
		if err := (Manager{Run: r.run}).Remove(context.Background(), p, names); err == nil || len(r.calls) != 0 {
			t.Errorf("remove %q: calls %v, error %v", names, r.calls, err)
		}
	}
}

// The caller's deadline is gone when the removal used it up, and a removal can
// report failure although nothing remains.
func TestCleanReadsAgainAfterFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reads := 0
	run := func(ctx context.Context, script string, _ []byte) ([]byte, error) {
		if script == removeScript {
			cancel()
			return nil, ctx.Err()
		}
		reads++
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return json.Marshal(Policy{Saved: []Rule{inboundRule("wslpp-tcp-8080", nil)}[:2-reads]})
	}
	removed, remaining, err := Manager{Run: run}.Clean(ctx)
	if err != nil || reads != 2 || len(remaining) != 0 || !slices.Equal(removed, []string{"wslpp-tcp-8080"}) {
		t.Errorf("%v %v %v after %d reads", removed, remaining, err, reads)
	}
}

func TestNothingToRemove(t *testing.T) {
	r := &recorder{policy: Policy{Saved: []Rule{inboundRule("WSL-8080", nil)}}}
	if names, _, err := (Manager{Run: r.run}).Clean(context.Background()); err != nil || len(names) != 0 || !slices.Equal(r.calls, []string{"read"}) {
		t.Errorf("clean: %v %v %v", names, err, r.calls)
	}
	for _, names := range [][]string{nil, {}} {
		if err := (Manager{Run: r.run}).Remove(context.Background(), r.policy, names); err != nil || len(r.calls) != 1 {
			t.Errorf("remove without names ran %v, %v", r.calls, err)
		}
	}
	unsupported := func(context.Context, string, []byte) ([]byte, error) { return []byte(`{"unsupported":true}`), nil }
	if names, _, err := (Manager{Run: unsupported}).Clean(context.Background()); err != nil || names != nil {
		t.Errorf("unsupported: %v %v", names, err)
	}
	r = &recorder{err: errors.New("access denied")}
	if _, _, err := (Manager{Run: r.run}).Clean(context.Background()); err == nil || !slices.Equal(r.calls, []string{"read"}) {
		t.Errorf("unreadable: %v %v", r.calls, err)
	}
}

// The scripts must stay fixed text: nothing may build code from input, and a
// removal must always name its rule.
func TestScripts(t *testing.T) {
	for name, script := range map[string]string{"read": readScript, "create": createScript, "update": updateScript, "remove": removeScript} {
		for _, word := range []string{"Invoke-Expression", "iex ", "ScriptBlock", "DefaultInboundAction Allow", "Set-NetFirewallHyperVVMSetting", "\""} {
			if strings.Contains(script, word) {
				t.Errorf("%s contains %q", name, word)
			}
		}
		writes := map[string]bool{"New-NetFirewallHyperVRule -Name": name == "create", "Set-NetFirewallHyperVRule": name == "update", "Remove-NetFirewallHyperVRule": name == "remove"}
		for command, wanted := range writes {
			if strings.Contains(script, command) != wanted {
				t.Errorf("%s: %s present = %v", name, command, !wanted)
			}
		}
	}
	if n := strings.Count(removeScript, "Remove-NetFirewallHyperVRule"); n != 1 || !strings.Contains(removeScript, "Remove-NetFirewallHyperVRule -Name ([string]$rule.Name)") {
		t.Error("the removal does not name its rule")
	}
}

func TestDecode(t *testing.T) {
	if _, err := decode([]byte(`{"unsupported":true}`)); !errors.Is(err, ErrUnsupported) {
		t.Error(err)
	}
	for _, text := range []string{"", "Get-NetFirewallHyperVRule : Access denied", `{"error":"denied"}`, `{"rules":{"value":[],"Count":0}}`} {
		if _, err := decode([]byte(text)); err == nil {
			t.Errorf("%q accepted", text)
		}
	}
}

func TestReader(t *testing.T) {
	now := time.Unix(1000, 0)
	release := make(chan struct{})
	started := make(chan struct{}, 10)
	r := &Reader{now: func() time.Time { return now }, wait: 20 * time.Millisecond, Run: func(context.Context, string, []byte) ([]byte, error) {
		started <- struct{}{}
		<-release
		return []byte(`{"rules":[{"name":"web"}]}`), nil
	}}
	ctx := context.Background()
	if v := r.View(ctx, false); v.State != "reading" {
		t.Fatalf("while reading: %+v", v)
	}
	if v := r.View(ctx, true); v.State != "reading" || len(started) != 1 {
		t.Fatalf("a second read was started: %+v", v)
	}
	close(release)
	r.wait = 5 * time.Second
	if v := r.View(ctx, false); v.State != "ok" || v.Policy == nil {
		t.Fatalf("after reading: %+v", v)
	}
	for _, step := range []struct {
		after   time.Duration
		refresh bool
		reads   int
	}{{time.Second, true, 1}, {30 * time.Second, false, 1}, {30 * time.Second, true, 2}, {59 * time.Second, false, 2}, {2 * time.Second, false, 3}} {
		now = now.Add(step.after)
		r.View(ctx, step.refresh)
		if len(started) != step.reads {
			t.Errorf("after %v (refresh %v): %d reads, want %d", step.after, step.refresh, len(started), step.reads)
		}
	}
	failing := &Reader{Run: func(context.Context, string, []byte) ([]byte, error) { return nil, errors.New("access denied") }}
	if v := failing.View(ctx, false); v.State != "unreadable" || v.Error == "" || v.Policy != nil {
		t.Errorf("failed read: %+v", v)
	}
}

func TestEnvironment(t *testing.T) {
	got := environment([]string{"COR_PROFILER={1}", "COR_ENABLE_PROFILING=1", "DOTNET_STARTUP_HOOKS=x", "PSModulePath=C:\\Users\\x", "SystemRoot=C:\\fake", "Path=C:\\Users\\x", "Temp=C:\\T"}, `C:\Windows\system32`)
	want := []string{`SystemRoot=C:\Windows`, `windir=C:\Windows`, `SystemDrive=C:`, `PATH=C:\Windows\system32;C:\Windows`, `PATHEXT=.COM;.EXE`, `PSModulePath=C:\Windows\system32\WindowsPowerShell\v1.0\Modules`, `Temp=C:\T`}
	if !slices.Equal(got, want) {
		t.Errorf("environment = %q", got)
	}
}
