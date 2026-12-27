package ports

import (
	"encoding/json"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/controller"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/hvfirewall"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/reachability"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

func parse(t *testing.T, text string) config.Config {
	t.Helper()
	c, err := config.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func rule(name string, port string, sources ...string) hvfirewall.Rule {
	return hvfirewall.Rule{Name: name, DisplayName: name, Direction: "Inbound", Action: "Allow", Enabled: "True", Creator: hvfirewall.WSLCreator, Protocol: "TCP", Profiles: "Any", Priority: "2", LocalPorts: []string{port}, RemoteAddresses: sources}
}
func view(rules ...hvfirewall.Rule) hvfirewall.View {
	unrelated := rule("unrelated", "1", "Any") // there is always some rule
	p := hvfirewall.Policy{Rules: append([]hvfirewall.Rule{unrelated}, rules...), Saved: rules, Settings: []hvfirewall.Setting{{Creator: hvfirewall.WSLCreator, Enabled: "True", Inbound: "Block"}}}
	return hvfirewall.NewView(p, nil, time.Unix(1, 0))
}
func mirrored(ports ...reachability.Port) controller.Status {
	return controller.Status{WSL: service.Snapshot{State: "running", NetworkMode: "mirrored"}, Mirrored: &reachability.Report{Ports: ports}}
}
func wslPort(port int64, verdict string) reachability.Port {
	return reachability.Port{Protocol: "tcp", Port: port, Verdict: verdict, Addresses: []reachability.Address{{Address: "0.0.0.0", Scope: "wildcard", Family: "ipv4"}}}
}

// The default settings and all 12 hardcoded rules of a real PC, with and without
// added rules.
func TestMirroredStatesWithBuiltinRules(t *testing.T) {
	data, err := os.ReadFile("../hvfirewall/testdata/windows-26100-builtin-rules.json")
	if err != nil {
		t.Fatal(err)
	}
	merged := rule("web", "8080", "Any")
	merged.Creator, merged.Source = "Any", "HostFirewallLocal"
	for _, test := range []struct {
		name, state, access string
		sources, reasons    []string
		added               []hvfirewall.Rule
	}{
		{name: "only built-in rules", state: "firewall-blocked", access: "none"},
		{name: "one source", state: "firewall-partial", access: "limited", sources: []string{"198.51.100.7"}, added: []hvfirewall.Rule{rule("wslpp-tcp-8080", "8080", "198.51.100.7")}},
		{name: "every source", state: "firewall-allowed", access: "everyone", added: []hvfirewall.Rule{rule("wslpp-tcp-8080", "8080", "Any")}},
		{name: "merged Windows rule", state: "firewall-allowed", access: "everyone", reasons: []string{"any-rules"}, added: []hvfirewall.Rule{merged}},
	} {
		var p hvfirewall.Policy
		if err := json.Unmarshal(data, &p); err != nil {
			t.Fatal(err)
		}
		for _, r := range test.added {
			r.Priority = "0"
			p.Rules, p.Saved = append(p.Rules, r), append(p.Saved, r)
		}
		got := Build(mirrored(wslPort(8080, "firewall-not-checked")), config.Config{}, hvfirewall.NewView(p, nil, time.Unix(1, 0)), "", "").Ports[0]
		if got.State != test.state || got.Access != test.access || !slices.Equal(got.Sources, test.sources) || len(got.Reasons) != 0 || !slices.Equal(got.Firewall.Reasons, test.reasons) {
			t.Errorf("%s: %+v, firewall %+v", test.name, got, got.Firewall)
		}
	}
}

func TestMirroredStates(t *testing.T) {
	rules := view(rule("wslpp-tcp-8080", "8080", "192.168.1.0/24"), rule("web", "80", "Any"), rule("wslpp-tcp-5004", "5004", "Any"), rule("conflict", "90", "Any"))
	status := mirrored(wslPort(8080, "firewall-not-checked"), wslPort(80, "firewall-not-checked"), wslPort(81, "firewall-not-checked"), wslPort(5004, "reserved"), wslPort(90, "conflict"), wslPort(91, "unknown"))
	got := Build(status, config.Config{}, rules, "", "192.168.1.0/24")
	for i, w := range []struct {
		state, access string
		allow, revoke bool
	}{
		{"firewall-partial", "limited", true, true},
		{"firewall-allowed", "everyone", true, false},
		{"firewall-blocked", "none", true, false},
		{"reserved", "none", false, true},
		{"conflict", "unknown", true, false},
		{"unknown", "unknown", true, false},
	} {
		p := got.Ports[i]
		if p.State != w.state || p.Access != w.access || (p.Commands.Allow != "") != w.allow || (p.Commands.Revoke != "") != w.revoke || p.Handler != "wsl" {
			t.Errorf("port %d: %+v", p.Port, p)
		}
	}
	if len(got.Rules) != 2 || got.Rules[0].Name != "wslpp-tcp-5004" || !got.Rules[1].Listening || got.Rules[1].Sources[0] != "192.168.1.0/24" {
		t.Errorf("rules: %+v", got.Rules)
	}
}

// Whatever stops the firewall from being read, a port must never look allowed.
func TestUnreadFirewallIsUnknown(t *testing.T) {
	for _, state := range []string{"unreadable", "reading", "unsupported"} {
		got := Build(mirrored(wslPort(8080, "firewall-not-checked")), config.Config{}, hvfirewall.View{State: state, Error: "denied"}, "", "")
		if p := got.Ports[0]; p.State != "unknown" || p.Access != "unknown" || p.Firewall != nil {
			t.Errorf("%s: %+v", state, p)
		}
		if got.Firewall.ProgramRule != "unknown" || got.Firewall.State != state {
			t.Errorf("%s: %+v", state, got.Firewall)
		}
	}
}

// A standard user may get an empty answer instead of an error.
func TestReadWithoutRulesIsUnknown(t *testing.T) {
	settings := []hvfirewall.Setting{{Creator: hvfirewall.WSLCreator, Enabled: "True", Inbound: "Block"}}
	for name, p := range map[string]hvfirewall.Policy{"nothing": {}, "only settings": {Settings: settings}} {
		got := Build(mirrored(wslPort(8080, "firewall-not-checked")), config.Config{}, hvfirewall.NewView(p, nil, time.Unix(1, 0)), `C:\wslpp.exe`, "192.168.1.0/24")
		if port := got.Ports[0]; port.State != "unknown" || port.Access != "unknown" || port.Commands.PowerShell != "" || port.Commands.Allow == "" {
			t.Errorf("%s: %+v", name, port)
		}
		if got.Firewall.State != "unreadable" || got.Firewall.Error == "" || got.Firewall.ProgramRule != "unknown" {
			t.Errorf("%s: %+v", name, got.Firewall)
		}
	}
}

// Without the firewall, a limited mapping must not look safe.
func TestLimitedMappingWithUnreadFirewall(t *testing.T) {
	status := mirrored(wslPort(22, "firewall-not-checked"))
	status.Mappings = []controller.Mapping{{Protocol: "tcp", Port: 666, WSLPort: 22, State: "forwarded", Owners: []reachability.Owner{}}}
	c := parse(t, `{"allowlist":{"tcp":{"666":["10.0.0.5"]}}}`)
	got := Build(status, c, hvfirewall.View{State: "unreadable", Error: "denied"}, "", "").Ports[1]
	if got.State != "forwarded" || got.Access != "limited" || !slices.Equal(got.Reasons, []string{"direct-unknown"}) {
		t.Errorf("%+v", got)
	}
}

func TestNoPortsWithoutMode(t *testing.T) {
	for _, wsl := range []service.Snapshot{{State: "stopped", NetworkMode: "mirrored"}, {State: "unknown", NetworkMode: "nat"}, {State: "running", NetworkMode: "bridged"}, {State: "running", NetworkMode: "unknown"}} {
		got := Build(controller.Status{WSL: wsl, Discovered: []controller.Discovered{{Protocol: "tcp", Port: 80, Decision: "forwarded", Local: []int64{80}}}}, config.Config{}, view(), "", "")
		if got.Mode != "" || len(got.Ports) != 0 {
			t.Errorf("%+v: %+v", wsl, got)
		}
	}
}

func TestUnusedAllowlistInMirroredMode(t *testing.T) {
	c := parse(t, `{"allowlist":{"tcp":{"8080":["10.1.0.0/16","10.0.0.5"],"81":[]}}}`)
	got := Build(mirrored(wslPort(8080, "firewall-not-checked"), wslPort(81, "firewall-not-checked"), wslPort(82, "firewall-not-checked")), c, view(), "", "192.168.1.0/24")
	p := got.Ports[0]
	if p.UnusedAllowlist == nil || !slices.Equal(*p.UnusedAllowlist, []string{"10.1.0.0/16", "10.0.0.5"}) || p.Commands.Allow != `.\wslpp.exe port allow 8080 --protocol tcp --from 10.1.0.0/16 --from 10.0.0.5` {
		t.Errorf("%+v", p)
	}
	if p := got.Ports[1]; p.UnusedAllowlist == nil || len(*p.UnusedAllowlist) != 0 {
		t.Errorf("%+v", p)
	}
	if p := got.Ports[2]; p.UnusedAllowlist != nil || !strings.HasSuffix(p.Commands.Allow, "--from 192.168.1.0/24") {
		t.Errorf("%+v", p)
	}
}

func TestCommandsRunFromPowerShell(t *testing.T) {
	status := mirrored(wslPort(8080, "firewall-not-checked"))
	for program, prefix := range map[string]string{
		`C:\ProgramData\wslpp\bin\wslpp.exe`: `& "$env:ProgramData\wslpp\bin\wslpp.exe" port `,
		`C:\x'; calc\wslpp.exe`:              `.\wslpp.exe port `,
		"":                                   `.\wslpp.exe port `,
	} {
		got := Build(status, config.Config{}, view(rule("wslpp-tcp-8080", "8080", "Any")), program, "")
		for _, command := range []string{got.Ports[0].Commands.Allow, got.Ports[0].Commands.Revoke, got.Rules[0].Revoke} {
			if !strings.HasPrefix(command, prefix) {
				t.Errorf("%s: %s", program, command)
			}
		}
	}
}

func TestForwardedPorts(t *testing.T) {
	status := controller.Status{WSL: service.Snapshot{State: "running", NetworkMode: "nat"}, Discovered: []controller.Discovered{
		{Protocol: "tcp", Port: 22, Decision: "forwarded", Local: []int64{666, 2222}},
		{Protocol: "tcp", Port: 80, Decision: "partial", Local: []int64{80}},
		{Protocol: "tcp", Port: 81, Decision: "forwarded", Local: []int64{81}},
		{Protocol: "tcp", Port: 445, Decision: "ignored"},
		{Protocol: "udp", Port: 53, Decision: "udp-disabled"},
	}}
	c := parse(t, `{"allowlist":{"tcp":{"666":["10.0.0.5"],"81":[],"22":["1.1.1.1"]}}}`)
	got := Build(status, c, view(rule("wslpp-tcp-8080", "8080", "Any")), "", "")
	access := map[int64]string{}
	for _, p := range got.Ports {
		access[p.Port] = p.Access
	}
	for port, want := range map[int64]string{666: "limited", 2222: "everyone", 80: "everyone", 81: "local", 445: "none", 53: "none"} {
		if access[port] != want {
			t.Errorf("port %d: %s, want %s", port, access[port], want)
		}
	}
	if len(got.Rules) != 1 || got.Rules[0].Listening || len(got.Rules[0].Sources) != 0 || got.Rules[0].Revoke != `.\wslpp.exe port clean` {
		t.Errorf("rules: %+v", got.Rules)
	}
	c = parse(t, `{"listenAddress":["127.0.0.1","::1"]}`)
	if p := Build(status, c, view(), "", "").Ports[0]; p.Access != "local" {
		t.Errorf("loopback listener: %+v", p)
	}
}

func TestProgramRule(t *testing.T) {
	const exe = `C:\ProgramData\wslpp\bin\wslpp.exe`
	for name, test := range map[string]struct {
		policy hvfirewall.Policy
		want   string
	}{
		"present":  {hvfirewall.Policy{Programs: []hvfirewall.Program{{Program: strings.ToLower(exe), Enabled: "True", Action: "Allow"}}}, "present"},
		"other":    {hvfirewall.Policy{Programs: []hvfirewall.Program{{Program: `C:\other.exe`, Enabled: "True", Action: "Allow"}}}, "missing"},
		"disabled": {hvfirewall.Policy{Programs: []hvfirewall.Program{{Program: exe, Enabled: "False", Action: "Allow"}}}, "missing"},
		"error":    {hvfirewall.Policy{ProgramError: "denied"}, "unknown"},
	} {
		test.policy.Rules = []hvfirewall.Rule{rule("web", "80", "Any")}
		if got := Build(controller.Status{}, config.Config{}, hvfirewall.NewView(test.policy, nil, time.Unix(1, 0)), exe, "").Firewall.ProgramRule; got != test.want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestAllowConfig(t *testing.T) {
	for _, test := range []struct {
		name, before, protocol string
		port                   int64
		sources                []string
		after                  string
		changes, warnings      int
		fails                  bool
	}{
		{name: "limit", before: `{}`, protocol: "tcp", port: 8080, sources: []string{"192.168.1.0/24", "fd00::1"}, after: `{"allowlist":{"tcp":{"8080":["192.168.1.0/24","fd00::1"]}}}`, changes: 1},
		{name: "same again", before: `{"allowlist":{"tcp":{"8080":["10.0.0.5"]}}}`, protocol: "tcp", port: 8080, sources: []string{"10.0.0.5"}, after: `{"allowlist":{"tcp":{"8080":["10.0.0.5"]}}}`},
		{name: "everyone", before: `{"allowlist":{"tcp":{"8080":["10.0.0.5"],"81":[]}}}`, protocol: "tcp", port: 8080, after: `{"allowlist":{"tcp":{"81":[]}}}`, changes: 1},
		{name: "everyone already", before: `{}`, protocol: "tcp", port: 8080, after: `{}`},
		{name: "only mappings", before: `{"onlyPredefined":true}`, protocol: "tcp", port: 8080, after: `{"onlyPredefined":true,"predefined":{"tcp":["8080:8080"]}}`, changes: 1},
		{name: "mapped port", before: `{"onlyPredefined":true,"predefined":{"tcp":["666:22"]}}`, protocol: "tcp", port: 666, sources: []string{"10.0.0.5"}, after: `{"onlyPredefined":true,"predefined":{"tcp":["666:22"]},"allowlist":{"tcp":{"666":["10.0.0.5"]}}}`, changes: 1},
		{name: "number used only as a target", before: `{"predefined":{"tcp":["666:22"]}}`, protocol: "tcp", port: 22, after: `{"predefined":{"tcp":["666:22","22:22"]}}`, changes: 1},
		{name: "ignored", before: `{"ignore":{"tcp":[22,80]},"predefined":{"tcp":["666:22","667:22"]}}`, protocol: "tcp", port: 666, after: `{"ignore":{"tcp":[80]},"predefined":{"tcp":["666:22","667:22"]}}`, changes: 1, warnings: 1},
		{name: "UDP off", before: `{}`, protocol: "udp", port: 53, fails: true},
		{name: "UDP", before: `{"udpEnabled":true,"allowlist":{"tcp":{"53":[]}}}`, protocol: "udp", port: 53, sources: []string{"10.0.0.5"}, after: `{"udpEnabled":true,"allowlist":{"tcp":{"53":[]},"udp":{"53":["10.0.0.5"]}}}`, changes: 1},
	} {
		before := parse(t, test.before)
		got, err := AllowConfig(before, test.protocol, test.port, test.sources)
		if (err != nil) != test.fails {
			t.Errorf("%s: %v", test.name, err)
		}
		if err != nil {
			continue
		}
		if len(got.Changes) != test.changes || len(got.Warnings) != test.warnings || text(got.Config) != text(parse(t, test.after)) {
			t.Errorf("%s: %v %v\n%s", test.name, got.Changes, got.Warnings, text(got.Config))
		}
		if text(before) != text(parse(t, test.before)) {
			t.Errorf("%s: the original config was modified", test.name)
		}
		if _, err := config.Parse([]byte(text(got.Config))); err != nil {
			t.Errorf("%s: %v", test.name, err)
		}
	}
}

func text(c config.Config) string {
	for _, list := range []*[]int64{&c.Ignore.Tcp, &c.Ignore.Udp} {
		*list = append([]int64{}, *list...)
	}
	for _, list := range []*[]config.PortProxy{&c.Predefined.Tcp, &c.Predefined.Udp} {
		*list = append([]config.PortProxy{}, *list...)
	}
	data, _ := json.Marshal(c)
	return string(data)
}

func TestRevokeConfig(t *testing.T) {
	for before, changes := range map[string]int{`{}`: 1, `{"allowlist":{"tcp":{"80":["10.0.0.5"]}}}`: 1, `{"allowlist":{"tcp":{"80":[]}}}`: 0} {
		got, err := RevokeConfig(parse(t, before), "tcp", 80)
		if err != nil || len(got.Changes) != changes || text(got.Config) != text(parse(t, `{"allowlist":{"tcp":{"80":[]}}}`)) {
			t.Errorf("%s: %+v %v", before, got, err)
		}
	}
}

func TestPrivateSubnet(t *testing.T) {
	for cidr, want := range map[string]string{"192.168.1.7/24": "192.168.1.0/24", "10.2.3.4/8": "10.0.0.0/8", "203.0.113.5/24": "", "10.0.0.1/32": "", "fd00::1/64": ""} {
		ip, n, _ := net.ParseCIDR(cidr)
		n.IP = ip
		if got := privateSubnet(n); got != want {
			t.Errorf("%s: %q", cidr, got)
		}
	}
}

func TestMappingsInMirroredMode(t *testing.T) {
	c := parse(t, `{"allowlist":{"tcp":{"666":["10.0.0.5"],"667":[],"8080":["10.0.0.6"]}}}`)
	status := mirrored(wslPort(22, "firewall-not-checked"), wslPort(80, "firewall-not-checked"), wslPort(8080, "firewall-not-checked"))
	m := func(port, wsl int64, state string) controller.Mapping {
		return controller.Mapping{Protocol: "tcp", Port: port, WSLPort: wsl, State: state, Owners: []reachability.Owner{}}
	}
	status.Mappings = []controller.Mapping{m(80, 80, "same-number"), m(666, 22, "forwarded"), m(667, 22, "partial"), m(668, 22, "forwarded"), m(669, 23, "not-listening"), m(670, 5004, "reserved"), m(8080, 22, "blocked")}
	report := Build(status, c, view(rule("wslpp-tcp-22", "22", "192.168.1.0/24"), rule("wslpp-tcp-666", "666", "Any")), "", "192.168.1.0/24")
	got := []string{}
	for _, p := range report.Ports {
		got = append(got, strings.Join([]string{p.label(), p.Handler, p.State, p.Access, strings.Join(p.Sources, ","), strings.Join(p.Reasons, ",")}, "|"))
		if p.Mapped && (p.Firewall != nil || p.Commands.PowerShell != "") {
			t.Errorf("firewall commands for a mapping: %+v", p)
		}
		if p.Changeable() != (p.Commands.Allow != "" && p.Mapped) {
			t.Errorf("%s: %+v", p.label(), p.Commands)
		}
	}
	want := []string{
		"TCP 22|wsl|firewall-partial|limited|192.168.1.0/24|",
		"TCP 80|wsl|firewall-blocked|none||same-number",
		"TCP 666 (WSL port 22)|wslpp|forwarded|limited|10.0.0.5|direct-open",
		"TCP 667 (WSL port 22)|wslpp|partial|local||direct-open",
		"TCP 668 (WSL port 22)|wslpp|forwarded|everyone||",
		"TCP 669 (WSL port 23)||not-listening|none||",
		"TCP 670 (WSL port 5004)||reserved|none||",
		"TCP 8080|wsl|firewall-blocked|none||",
		"TCP 8080 (WSL port 22)||blocked|none||",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	for _, p := range report.Ports {
		if p.UnusedAllowlist != nil {
			t.Errorf("%s: the allowlist belongs to the mapping", p.label())
		}
	}
	for _, r := range report.Rules {
		if r.Listening != (r.Port == 22) {
			t.Errorf("%+v", r)
		}
	}
}
