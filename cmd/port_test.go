package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/hvfirewall"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/ports"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/reachability"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
	"github.com/spf13/cobra"
)

// fakePC records every effect a port command would have.
type fakePC struct {
	report   ports.Report
	config   string
	saved    []string
	requests int
	elevated []string // arguments of a launched elevated process
	admin    bool
	policy   hvfirewall.Policy
	builtin  []hvfirewall.Rule // stay in effect whatever is saved
	inputs   []string          // JSON passed to the writing scripts
}

func (f *fakePC) run(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests++
		if r.Method == "PUT" {
			body, _ := io.ReadAll(r.Body)
			f.saved = append(f.saved, string(body))
			io.WriteString(w, "{}")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/ports") {
			json.NewEncoder(w).Encode(f.report)
			return
		}
		io.WriteString(w, `{"revision":"r1","config":`+f.config+`}`)
	}))
	defer server.Close()
	cmd := newPortCommand(portOperations{
		connect: func(*cobra.Command) (*client, error) {
			return &client{endpoint: server.URL, http: server.Client()}, nil
		},
		elevate:  func(args []string) (bool, error) { f.elevated = args; return !f.admin, nil },
		elevated: func() (bool, error) { return f.admin, nil },
		firewall: hvfirewall.Manager{Run: f.script},
	})
	out := &bytes.Buffer{}
	cmd.SetOut(out)
	cmd.SetErr(out)
	cmd.SetIn(strings.NewReader(input))
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return out.String(), err
}

func (f *fakePC) script(_ context.Context, script string, input []byte) ([]byte, error) {
	if input == nil {
		return json.Marshal(f.policy)
	}
	f.inputs = append(f.inputs, string(input))
	var change struct {
		Name    string
		Sources []string
		Names   []string
	}
	json.Unmarshal(input, &change)
	f.policy.Saved = slices.DeleteFunc(slices.Clone(f.policy.Saved), func(r hvfirewall.Rule) bool { return slices.Contains(change.Names, r.Name) || r.Name == change.Name })
	if change.Name != "" {
		f.policy.Saved = append(f.policy.Saved, hvRule(change.Name, change.Sources...))
	}
	f.policy.Rules = append(slices.Clone(f.builtin), f.policy.Saved...)
	return []byte("{}"), nil
}

func hvRule(name string, sources ...string) hvfirewall.Rule {
	return hvfirewall.Rule{Name: name, DisplayName: name, Direction: "Inbound", Action: "Allow", Enabled: "True", Creator: hvfirewall.WSLCreator, Protocol: "TCP", Profiles: "Any", Priority: "2", LocalPorts: []string{"8080"}, RemotePorts: []string{"Any"}, LocalAddresses: []string{"Any"}, RemoteAddresses: sources}
}
func policyWith(rules ...hvfirewall.Rule) hvfirewall.Policy {
	return hvfirewall.Policy{Rules: rules, Saved: rules, Settings: []hvfirewall.Setting{{Creator: hvfirewall.WSLCreator, Enabled: "True", Inbound: "Block"}}}
}

func TestPortInputIsCheckedFirst(t *testing.T) {
	for _, args := range [][]string{
		{"allow", "8080"}, {"allow", "8080", "--protocol", "tcp"}, {"allow", "8080", "--from", "any"},
		{"allow", "8080;calc", "--protocol", "tcp", "--from", "any"},
		{"allow", "80", "81", "--protocol", "tcp", "--from", "any"},
		{"allow", "8000-9000", "--protocol", "tcp", "--from", "any"},
		{"allow", "8080", "--protocol", "any", "--from", "any"},
		{"allow", "8080", "--protocol", "tcp", "--from", "'; calc"},
		{"allow", "8080", "--protocol", "tcp", "--from", "0.0.0.0/0"},
		{"allow", "8080", "--protocol", "tcp", "--from", "any", "--from", "10.0.0.1"},
		{"revoke", "*", "--protocol", "tcp"}, {"revoke", "0", "--protocol", "tcp"}, {"revoke", "8080"}, {"clean", "8080"},
		{"elevated", "allow", "8080", "--protocol", "tcp", "--from", "$(calc)"}, {"elevated", "revoke", "*", "--protocol", "tcp"},
	} {
		f := &fakePC{report: ports.Report{Mode: ports.Mirrored}, config: "{}", admin: true}
		if _, err := f.run(t, "y\n", args...); err == nil || f.requests != 0 || f.elevated != nil || f.inputs != nil {
			t.Errorf("%q: error %v, %d requests, elevated %q, scripts %q", args, err, f.requests, f.elevated, f.inputs)
		}
	}
}

func TestPortNeedsKnownMode(t *testing.T) {
	for _, args := range [][]string{{"allow", "8080", "--protocol", "tcp", "--from", "any", "--yes"}, {"revoke", "8080", "--protocol", "tcp", "--yes"}, {"list"}} {
		f := &fakePC{config: "{}", admin: true}
		if _, err := f.run(t, "", args...); err != errMode || f.saved != nil || f.elevated != nil || f.inputs != nil {
			t.Errorf("%q: %v %+v", args, err, f)
		}
	}
}

func TestPortInNATMode(t *testing.T) {
	nat := ports.Report{Mode: ports.NAT}
	f := &fakePC{report: nat, config: `{"onlyPredefined":true}`}
	out, err := f.run(t, "y\n", "allow", "8080", "--protocol", "tcp", "--from", "192.168.1.9/24")
	if err != nil || len(f.saved) != 1 || !strings.Contains(f.saved[0], `"revision":"r1"`) || !strings.Contains(f.saved[0], `"8080":["192.168.1.0/24"]`) || !strings.Contains(f.saved[0], `"8080:8080"`) || f.elevated != nil {
		t.Errorf("allow: %v %q\n%s", err, f.saved, out)
	}
	f = &fakePC{report: nat, config: `{}`}
	if _, err := f.run(t, "", "revoke", "8080", "--protocol", "tcp", "--yes"); err != nil || len(f.saved) != 1 || !strings.Contains(f.saved[0], `"8080":[]`) || f.elevated != nil {
		t.Errorf("revoke: %v %q", err, f.saved)
	}
	for _, answer := range []string{"", "\n", "n\n", "yes please\n"} {
		f = &fakePC{report: nat, config: `{}`}
		if _, err := f.run(t, answer, "revoke", "8080", "--protocol", "tcp"); err == nil || f.saved != nil {
			t.Errorf("answer %q: %v %q", answer, err, f.saved)
		}
	}
}

func TestPortInMirroredMode(t *testing.T) {
	report := ports.Report{Mode: ports.Mirrored, Firewall: ports.Firewall{State: "ok"}}
	f := &fakePC{report: report, config: "{}"}
	out, err := f.run(t, "", "allow", "8080", "--protocol", "tcp", "--from", "192.168.1.9/24", "--from", "fd00::1")
	want := []string{"port", "elevated", "allow", "8080", "--protocol", "tcp", "--from", "192.168.1.0/24", "--from", "fd00::1"}
	if err != nil || !slices.Equal(f.elevated, want) || f.saved != nil || f.inputs != nil || !strings.Contains(out, "nothing listens") || !strings.Contains(out, "wslpp-tcp-8080") {
		t.Errorf("%v %q\n%s", err, f.elevated, out)
	}
	f = &fakePC{report: report, config: "{}"}
	if _, err := f.run(t, "", "revoke", "53", "--protocol", "udp"); err != nil || !slices.Equal(f.elevated, []string{"port", "elevated", "revoke", "53", "--protocol", "udp"}) {
		t.Errorf("%v %q", err, f.elevated)
	}
	for name, refused := range map[string]ports.Report{
		"reserved":    {Mode: ports.Mirrored, Ports: []ports.Port{{Protocol: "tcp", Port: 5004, State: "reserved"}}},
		"unsupported": {Mode: ports.Mirrored, Firewall: ports.Firewall{State: "unsupported"}},
		"policy":      {Mode: ports.Mirrored, Firewall: ports.Firewall{State: "ok", LocalPolicy: true}},
	} {
		f = &fakePC{report: refused, config: "{}"}
		if _, err := f.run(t, "", "allow", "5004", "--protocol", "tcp", "--from", "any"); err == nil || f.elevated != nil {
			t.Errorf("%s: %v %q", name, err, f.elevated)
		}
	}
}

func TestElevatedPortCommands(t *testing.T) {
	f := &fakePC{admin: false}
	if _, err := f.run(t, "y\n", "elevated", "clean"); err == nil || f.inputs != nil {
		t.Errorf("ran without administrator rights: %v", err)
	}
	f = &fakePC{admin: true, policy: policyWith()}
	out, err := f.run(t, "y\n", "elevated", "allow", "8080", "--protocol", "tcp", "--from", "any")
	if err != nil || f.requests != 0 || len(f.inputs) != 1 || !strings.Contains(f.inputs[0], `"sources":["Any"]`) || !strings.Contains(out, "WARNING") || !strings.Contains(out, "public networks") {
		t.Errorf("allow: %v, %d requests, %q\n%s", err, f.requests, f.inputs, out)
	}
	f = &fakePC{admin: true, policy: policyWith()}
	if _, err := f.run(t, "", "elevated", "allow", "8080", "--protocol", "tcp", "--from", "any"); err == nil || f.inputs != nil {
		t.Errorf("changed without confirmation: %v %q", err, f.inputs)
	}
	manual := hvRule("my rule\x1b[2J", "Any")
	f = &fakePC{admin: true, policy: policyWith(hvRule("wslpp-tcp-8080", "10.0.0.5"), manual)}
	out, err = f.run(t, "y\n", "elevated", "revoke", "8080", "--protocol", "tcp")
	if err != nil || !slices.Equal(f.inputs, []string{`{"names":["wslpp-tcp-8080"]}`}) || !strings.Contains(out, "because of: my rule[2J") {
		t.Errorf("revoke: %v %q\n%q", err, f.inputs, out)
	}
	f = &fakePC{admin: true, policy: policyWith(manual)}
	out, err = f.run(t, "y\n", "elevated", "revoke", "8080", "--protocol", "tcp")
	if err != nil || f.inputs != nil || !strings.Contains(out, "nothing was removed") {
		t.Errorf("revoke without a rule: %v %q\n%s", err, f.inputs, out)
	}
	f = &fakePC{admin: true, policy: policyWith(hvRule("wslpp-tcp-8080", "Any"), hvRule("wslpp-tcp-80800x", "Any"), manual)}
	if out, err = f.run(t, "y\n", "clean"); err != nil || !slices.Equal(f.inputs, []string{`{"names":["wslpp-tcp-8080"]}`}) || f.requests != 0 {
		t.Errorf("clean: %v %q\n%s", err, f.inputs, out)
	}
	f = &fakePC{admin: true, policy: policyWith(manual)}
	if _, err = f.run(t, "y\n", "clean"); err != nil || f.inputs != nil {
		t.Errorf("clean without rules: %v %q", err, f.inputs)
	}
}

func TestPrintPorts(t *testing.T) {
	out := &bytes.Buffer{}
	err := printPorts(out, ports.Report{Mode: ports.Mirrored, Firewall: ports.Firewall{State: "unreadable", Error: "denied"}, Ports: []ports.Port{
		{Protocol: "tcp", Port: 80, WSLPort: 80, Handler: "wsl", State: "firewall-partial", Access: "limited", Sources: []string{"LocalSubnet"}, Firewall: &hvfirewall.Access{Profiles: []string{"Private"}}},
		{Protocol: "tcp", Port: 81, WSLPort: 81, Handler: "wsl", State: "unknown", Access: "unknown"},
	}, Rules: []ports.Rule{{Name: "wslpp-tcp-9"}}})
	for _, want := range []string{"LocalSubnet; on network profile Private", "unknown", "not tested", "could not be read: denied", "wslpp-tcp-9 from any (nothing listens"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if err != nil {
		t.Error(err)
	}
}

// builtinPolicy is a real PC without any added rule; see the test of the same
// name in internal/hvfirewall.
func builtinPolicy(t *testing.T, added ...hvfirewall.Rule) hvfirewall.Policy {
	t.Helper()
	data, err := os.ReadFile("../internal/hvfirewall/testdata/windows-26100-builtin-rules.json")
	if err != nil {
		t.Fatal(err)
	}
	var p hvfirewall.Policy
	if err := json.Unmarshal(data, &p); err != nil || len(p.Rules) != 12 {
		t.Fatalf("%d rules, %v", len(p.Rules), err)
	}
	p.Rules, p.Saved = append(p.Rules, added...), added
	return p
}

// What the user finally reads in port list and doctor, on a real PC's rules.
func TestBuiltinRulesOutput(t *testing.T) {
	own := func(sources ...string) hvfirewall.Rule {
		r := hvRule("wslpp-tcp-8080", sources...)
		r.DisplayName, r.Source, r.Priority = "wslpp: WSL TCP 8080", "Local", "0"
		return r
	}
	merged := own("Any")
	merged.Name, merged.DisplayName, merged.Creator, merged.Source = "web", "web", "Any", "HostFirewallLocal"
	state := service.Snapshot{State: "running", NetworkMode: "mirrored"}
	found := &reachability.Report{Ports: []reachability.Port{{Protocol: "tcp", Port: 8080, Verdict: "firewall-not-checked", Addresses: []reachability.Address{{Address: "0.0.0.0", Scope: "wildcard", Family: "ipv4"}}}}}
	const head = `Network mode: mirrored

PROTOCOL  PORT  WSL PORT  HANDLED BY  WHO MAY CONNECT  STATE
`
	const tail = `
WHO MAY CONNECT is what the firewall rules say. It was not tested from another device.
`
	const added = "Hyper-V firewall rules added by wslpp:\n  wslpp-tcp-8080 from "
	for _, test := range []struct {
		name     string
		added    []hvfirewall.Rule
		list     string
		firewall string
	}{
		{"only built-in rules", nil,
			head + "TCP       8080  8080      wsl         nobody           firewall-blocked\n" + tail,
			`{"verdict":"blocked","reasons":[],"sources":[],"rules":[]}`},
		{"one source", []hvfirewall.Rule{own("198.51.100.7")},
			head + "TCP       8080  8080      wsl         198.51.100.7     firewall-partial\n" + tail + added + "198.51.100.7\n",
			`{"verdict":"partial","reasons":[],"sources":["198.51.100.7"],"rules":["wslpp: WSL TCP 8080"]}`},
		{"every source", []hvfirewall.Rule{own("Any")},
			head + "TCP       8080  8080      wsl         everyone         firewall-allowed\n" + tail + added + "any\n",
			`{"verdict":"allowed","reasons":[],"sources":[],"rules":["wslpp: WSL TCP 8080"]}`},
		{"merged Windows rule", []hvfirewall.Rule{merged},
			head + "TCP       8080  8080      wsl         everyone         firewall-allowed\n" + tail,
			`{"verdict":"allowed","reasons":["any-rules"],"sources":[],"rules":["web"]}`},
	} {
		access := portAccess(state, found, builtinPolicy(t, test.added...), nil)
		out := &bytes.Buffer{}
		if err := printPorts(out, *access); err != nil || out.String() != test.list {
			t.Errorf("%s: port list printed (%v)\n%s\nwant\n%s", test.name, err, out, test.list)
		}
		body, err := json.Marshal(doctorReport{WSL: state, Mirrored: found, Access: access})
		if err != nil {
			t.Fatal(err)
		}
		out.Reset()
		if err := printJSON(out, body); err != nil {
			t.Fatal(err)
		}
		compact := &bytes.Buffer{}
		json.Compact(compact, out.Bytes())
		if !strings.Contains(compact.String(), `"firewall":`+test.firewall) || strings.Contains(compact.String(), "MPSSVC") || strings.Contains(compact.String(), "LocalSubnet") {
			t.Errorf("%s: doctor printed\n%s\nwant %s", test.name, out, test.firewall)
		}
	}
}

func TestRevokeWithBuiltinRules(t *testing.T) {
	builtin := builtinPolicy(t).Rules
	f := &fakePC{admin: true, builtin: builtin, policy: builtinPolicy(t)}
	out, err := f.run(t, "y\n", "elevated", "allow", "8080", "--protocol", "tcp", "--from", "198.51.100.7")
	if err != nil || !strings.Contains(out, "The rule is in place.") || strings.Contains(out, "still blocks") {
		t.Errorf("allow: %v\n%s", err, out)
	}
	out, err = f.run(t, "y\n", "elevated", "revoke", "8080", "--protocol", "tcp")
	if err != nil || len(f.policy.Rules) != len(builtin) || !strings.HasSuffix(out, "Removed.\n") {
		t.Errorf("revoke: %v\n%s", err, out)
	}
	out, err = f.run(t, "y\n", "elevated", "revoke", "8080", "--protocol", "tcp")
	if err != nil || !strings.HasSuffix(out, "nothing was removed.\n") {
		t.Errorf("revoke again: %v\n%s", err, out)
	}
}

func TestPortMappingInMirroredMode(t *testing.T) {
	direct := func(port int64) ports.Port {
		return ports.Port{Protocol: "tcp", Port: port, WSLPort: port, Handler: "wsl", State: "firewall-blocked", Access: "none"}
	}
	mapped := func(state, handler string) ports.Port {
		return ports.Port{Protocol: "tcp", Port: 666, WSLPort: 22, Mapped: true, Handler: handler, State: state}
	}
	const cfg = `{"predefined":{"tcp":["666:22"]}}`
	allow := []string{"allow", "666", "--protocol", "tcp", "--from", "10.0.0.5", "--yes"}
	revoke := []string{"revoke", "666", "--protocol", "tcp", "--yes"}
	for _, tc := range []struct {
		name     string
		args     []string
		ports    []ports.Port
		saved    string // part of the saved config, empty when nothing is saved
		elevated bool
		output   string
		fails    string
	}{
		{"allow", allow, []ports.Port{mapped("forwarded", "wslpp"), direct(22)}, `"666":["10.0.0.5/32"]`, false, "wslpp forwards TCP 666 to WSL port 22.", ""},
		{"revoke", revoke, []ports.Port{mapped("forwarded", "wslpp")}, `"666":[]`, false, "only this PC", ""},
		{"nothing listens", allow, []ports.Port{mapped("not-listening", "")}, `"666":["10.0.0.5/32"]`, false, "opens as soon as something does", ""},
		{"reserved", allow, []ports.Port{mapped("reserved", "")}, "", false, "", "not even through a mapping"},
		{"chained", allow, []ports.Port{mapped("chained", "")}, "", false, "", "connect to itself"},
		{"the WSL port itself", []string{"allow", "22", "--protocol", "tcp", "--from", "10.0.0.5", "--yes"}, []ports.Port{mapped("forwarded", "wslpp"), direct(22)}, "", true, "", ""},
		{"a WSL service has the number", allow, []ports.Port{mapped("blocked", ""), direct(666)}, "", true, "", ""},
	} {
		f := &fakePC{report: ports.Report{Mode: ports.Mirrored, Ports: tc.ports}, config: cfg}
		out, err := f.run(t, "", tc.args...)
		if (err == nil) != (tc.fails == "") || err != nil && !strings.Contains(err.Error(), tc.fails) {
			t.Errorf("%s: %v", tc.name, err)
		}
		if (len(f.saved) == 1) != (tc.saved != "") || tc.saved != "" && !strings.Contains(f.saved[0], tc.saved) || (f.elevated != nil) != tc.elevated || !strings.Contains(out, tc.output) {
			t.Errorf("%s: saved %q, elevated %q\n%s", tc.name, f.saved, f.elevated, out)
		}
	}
	// A rule from before the mapping existed goes too.
	f := &fakePC{report: ports.Report{Mode: ports.Mirrored, Ports: []ports.Port{mapped("forwarded", "wslpp")}, Rules: []ports.Rule{{Protocol: "tcp", Port: 666}}}, config: cfg}
	if _, err := f.run(t, "", revoke...); err != nil || len(f.saved) != 1 || !slices.Contains(f.elevated, "revoke") {
		t.Errorf("%v %q %q", err, f.saved, f.elevated)
	}
	u := ports.Port{Protocol: "udp", Port: 5353, WSLPort: 53, Mapped: true, Handler: "wslpp", State: "forwarded"}
	f = &fakePC{report: ports.Report{Mode: ports.Mirrored, Ports: []ports.Port{u}}, config: `{"udpEnabled":true,"predefined":{"udp":["5353:53"]}}`}
	udpAllow := []string{"allow", "5353", "--protocol", "udp", "--from", "10.0.0.5", "--yes"}
	if out, err := f.run(t, "", udpAllow...); err != nil || len(f.saved) != 1 || !strings.Contains(out, "larger than 1472 bytes are lost") {
		t.Errorf("UDP: %v %q\n%s", err, f.saved, out)
	}
	u.Handler, u.State = "", "udp-disabled"
	f = &fakePC{report: ports.Report{Mode: ports.Mirrored, Ports: []ports.Port{u}}, config: `{"predefined":{"udp":["5353:53"]}}`}
	if _, err := f.run(t, "", udpAllow...); err == nil || !strings.Contains(err.Error(), "udpEnabled") || len(f.saved) != 0 {
		t.Errorf("UDP off: %v %q", err, f.saved)
	}
	for state := range mappingRefusals {
		if mapped(state, "").Changeable() {
			t.Errorf("%s is refused and changeable", state)
		}
	}
}

func TestMappingFooter(t *testing.T) {
	out := &bytes.Buffer{}
	report := ports.Report{Mode: ports.Mirrored, Ports: []ports.Port{{Protocol: "tcp", Port: 666, WSLPort: 22, Mapped: true, Handler: "wslpp", State: "forwarded", Access: "limited", Sources: []string{"10.0.0.5"}, Reasons: []string{"direct-open"}}}}
	if err := printPorts(out, report); err != nil || !strings.Contains(out.String(), "as 127.0.0.1") || !strings.Contains(out.String(), "WARNING: the allowlist of TCP 666 can be bypassed") || strings.Contains(out.String(), "1472") {
		t.Errorf("%v\n%s", err, out)
	}
	out.Reset()
	report.Ports[0].Reasons = []string{"direct-unknown"}
	report.Firewall = ports.Firewall{State: "unreadable", Error: "denied"}
	if err := printPorts(out, report); err != nil || !strings.Contains(out.String(), "it is not known whether the firewall also lets other devices connect to WSL port 22") || !strings.Contains(out.String(), "Whether wslpp has added rules is not known") || strings.Contains(out.String(), "WARNING") {
		t.Errorf("unread firewall: %v\n%s", err, out)
	}
	out.Reset()
	report.Ports = []ports.Port{{Protocol: "udp", Port: 5353, WSLPort: 53, Mapped: true, State: "not-listening"}}
	if err := printPorts(out, report); err != nil || !strings.Contains(out.String(), "larger than 1472 bytes are lost") {
		t.Errorf("UDP: %v\n%s", err, out)
	}
}
