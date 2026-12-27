// Package hvfirewall reads the Hyper-V firewall, judges whether it lets other
// devices reach a WSL port in mirrored mode, and manages the rules wslpp adds
// for single ports. The judging and all checks on what may be changed are
// independent of Windows; only running the fixed PowerShell scripts is not.
package hvfirewall

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// WSLCreator identifies WSL among the Hyper-V firewall's virtual machines.
const WSLCreator = "{40E0AC32-46A5-438A-A0B2-2B479E8F2E90}"

const anyValue = "Any"

// ErrUnsupported means this system has no Hyper-V firewall commands.
var ErrUnsupported = errors.New("this version of Windows has no Hyper-V firewall commands")

// Rule is one Hyper-V firewall rule, with the text PowerShell shows.
type Rule struct {
	Name            string   `json:"name"`
	DisplayName     string   `json:"display"`
	Direction       string   `json:"direction"`
	Action          string   `json:"action"`
	Enabled         string   `json:"enabled"`
	Creator         string   `json:"creator"`
	Protocol        string   `json:"protocol"`
	Profiles        string   `json:"profiles"`
	Priority        string   `json:"priority"`
	Source          string   `json:"source"` // PolicyStoreSourceType, e.g. Hardcoded
	LocalPorts      []string `json:"localPorts"`
	RemotePorts     []string `json:"remotePorts"`
	LocalAddresses  []string `json:"localAddresses"`
	RemoteAddresses []string `json:"remoteAddresses"`
}

// constrainedPrefix names the hardcoded rules Windows adds for the "constrained
// interface" feature. They carry no property that says they apply only to those
// interfaces, so wslpp must not read them as ordinary rules. See hardcoded.
const constrainedPrefix = "MPSSVC_CONSTRAINED_INTERFACE_RULE_"

// hardcoded reports whether Windows built the rule in, rather than it being
// added locally or by policy. PolicyStoreSourceType is "Hardcoded" (enum value
// 5). Microsoft does not document that these rules carry hidden applicability
// conditions; this is inferred from a real machine (Windows 11 26100, WSL
// 2.4.11), where the MPSSVC constrained-interface rules claim to allow
// LocalSubnet yet a device on that subnet cannot connect.
func (r Rule) hardcoded() bool {
	source := strings.TrimSpace(r.Source)
	return strings.EqualFold(source, "Hardcoded") || source == "5"
}

// builtinConstrained reports whether the rule is one of the hardcoded
// constrained-interface rules, which must be ignored entirely: only the name
// and source together identify them, so a similarly named rule from another
// source is not excluded.
func (r Rule) builtinConstrained() bool {
	return r.hardcoded() && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(r.Name)), constrainedPrefix)
}

// defaultPrefix names the hardcoded rules, one for each network profile, that
// show the default inbound action as a rule of the lowest precedence.
const defaultPrefix = "MPSSVC_DEFAULT_RULE_INBOUND_"

func (r Rule) builtinDefault() bool {
	return r.hardcoded() && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(r.Name)), defaultPrefix)
}

// Setting is the default for one VM creator. Profile is empty for the setting
// that is not specific to a network profile.
type Setting struct {
	Creator    string `json:"name"`
	Profile    string `json:"profile"`
	Enabled    string `json:"enabled"`
	Inbound    string `json:"inbound"`
	LocalRules string `json:"localRules"`
}

// Program is a Windows Firewall rule that carries the name install uses.
type Program struct {
	Program string `json:"program"`
	Enabled string `json:"enabled"`
	Action  string `json:"action"`
}

// Policy is everything one read returns. Rules are those in effect, which
// include Windows Firewall rules merged for every VM creator; Saved are the
// rules stored on this PC, the only ones wslpp may change.
type Policy struct {
	Settings     []Setting `json:"settings"`
	Profiles     []Setting `json:"profiles"`
	Rules        []Rule    `json:"rules"`
	Saved        []Rule    `json:"saved"`
	Programs     []Program `json:"programs"`
	ProgramError string    `json:"programError"`
}

// PowerShell prints these properties as names, but serializes them as numbers.
var (
	directions = map[string]string{"inbound": "in", "1": "in", "outbound": "out", "2": "out"}
	actions    = map[string]string{"allow": "allow", "2": "allow", "block": "block", "4": "block", "notconfigured": "", "0": ""}
	switches   = map[string]string{"true": "on", "1": "on", "false": "off", "2": "off", "notconfigured": "", "0": ""}
)

func normal(values map[string]string, text string) (string, bool) {
	value, known := values[strings.ToLower(strings.TrimSpace(text))]
	return value, known
}

func (r Rule) inbound() bool { return directions[strings.ToLower(r.Direction)] == "in" }
func (r Rule) allows() bool  { return actions[strings.ToLower(r.Action)] == "allow" }
func (r Rule) enabled() bool { return switches[strings.ToLower(r.Enabled)] == "on" }

var ownName = regexp.MustCompile(`^wslpp-(tcp|udp)-([1-9][0-9]{0,4})$`)

// Owned reports whether wslpp added the rule. All three conditions must hold,
// so a similarly named rule made by someone else is never touched.
func (r Rule) Owned() bool {
	_, _, ok := ParseName(r.Name)
	return ok && strings.EqualFold(r.Creator, WSLCreator) && r.inbound()
}

// RuleName is the fixed name of wslpp's rule for one port.
func RuleName(protocol string, port int) string { return fmt.Sprintf("wslpp-%s-%d", protocol, port) }

// ParseName returns the port a rule name stands for.
func ParseName(name string) (protocol string, port int, ok bool) {
	m := ownName.FindStringSubmatch(name)
	if m == nil {
		return "", 0, false
	}
	port, err := ParsePort(m[2])
	return m[1], port, err == nil
}

// Own returns the rules wslpp added, by name.
func (p Policy) Own() []Rule {
	out := []Rule{}
	for _, r := range p.Saved {
		if r.Owned() {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Rule) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// LocalRulesIgnored reports whether policy makes Windows ignore rules added on
// this PC, in which case adding one cannot help.
func (p Policy) LocalRulesIgnored() bool {
	return slices.ContainsFunc(p.Profiles, func(s Setting) bool {
		return strings.EqualFold(s.Creator, WSLCreator) && switches[strings.ToLower(s.LocalRules)] == "off"
	})
}

func ParseProtocol(text string) (string, error) {
	if text == "tcp" || text == "udp" {
		return text, nil
	}
	return "", fmt.Errorf("invalid protocol %q: use tcp or udp", text)
}

func ParsePort(text string) (int, error) {
	port, err := strconv.ParseUint(text, 10, 16)
	// Reject other spellings of the same number, such as 0080.
	if err != nil || port == 0 || strconv.FormatUint(port, 10) != text {
		return 0, fmt.Errorf("invalid port %q: use one number from 1 to 65535", text)
	}
	return int(port), nil
}

// maxSources keeps the elevated command line within what Windows accepts.
const maxSources = 64

// ParseSources checks --from values and rewrites them in one fixed form. An
// empty result means every source, which has to be asked for as "any".
func ParseSources(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, errors.New("--from is required: give an IP address or subnet, or any for every source")
	}
	if slices.Contains(values, "any") {
		if len(values) > 1 {
			return nil, errors.New("--from any cannot be combined with other sources")
		}
		return []string{}, nil
	}
	if len(values) > maxSources {
		return nil, fmt.Errorf("too many sources: at most %d", maxSources)
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		source, err := parseSource(value)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, source) {
			out = append(out, source)
		}
	}
	return out, nil
}

func parseSource(text string) (string, error) {
	invalid := fmt.Errorf("invalid source %q: use an IP address or a subnet such as 192.168.1.0/24", text)
	prefix, single, err := parsePrefix(text)
	if err != nil {
		return "", invalid
	}
	addr := prefix.Addr()
	if addr.Zone() != "" {
		return "", fmt.Errorf("invalid source %q: write it without the %%zone", text)
	}
	if prefix.Bits() == 0 {
		return "", fmt.Errorf("source %q covers every address: use --from any if that is what you want", text)
	}
	if addr.IsUnspecified() && single || addr.IsMulticast() {
		return "", invalid
	}
	if addr.IsLoopback() {
		return "", fmt.Errorf("source %q is this PC, which is not affected by this setting", text)
	}
	if prefix.IsSingleIP() {
		return addr.String(), nil
	}
	return prefix.String(), nil
}

// parsePrefix treats IPv4-mapped IPv6 as IPv4, as the allowlist does.
func parsePrefix(text string) (prefix netip.Prefix, single bool, err error) {
	if !strings.Contains(text, "/") {
		addr, err := netip.ParseAddr(text)
		if err != nil {
			return netip.Prefix{}, false, err
		}
		if addr.Zone() != "" { // PrefixFrom would drop it
			return netip.Prefix{}, false, errors.New("zone")
		}
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), true, nil
	}
	prefix, err = netip.ParsePrefix(text)
	if err != nil {
		return netip.Prefix{}, false, err
	}
	if prefix.Addr().Is4In6() {
		if prefix.Bits() < 96 {
			return netip.Prefix{}, false, errors.New("mapped prefix is too short")
		}
		prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
	}
	return prefix.Masked(), false, nil
}

// Describe prints the rule in full, for confirmation before it is added.
func Describe(protocol string, port int, sources []string) []string {
	remote := strings.Join(sources, ", ")
	if len(sources) == 0 {
		remote = "Any (every IPv4 and IPv6 source, on every network including public ones)"
	}
	return []string{
		"Name:           " + RuleName(protocol, port),
		"Display name:   " + displayName(protocol, port),
		"Applies to:     WSL, all distributions",
		"Direction:      Inbound",
		"Action:         Allow",
		"Protocol:       " + strings.ToUpper(protocol),
		"Port:           " + strconv.Itoa(port),
		"Remote address: " + remote,
		"Profiles:       Any",
	}
}

func displayName(protocol string, port int) string {
	return fmt.Sprintf("wslpp: WSL %s %d", strings.ToUpper(protocol), port)
}

// AllowCommand and the commands below are shown for copying. They contain only
// a protocol name, an integer and addresses that parse as such; anything else
// becomes the placeholder.
func AllowCommand(protocol string, port int, sources []string) string {
	return fmt.Sprintf("wslpp port allow %d --protocol %s%s", port, safeProtocol(protocol), fromArgs(sources))
}
func RevokeCommand(protocol string, port int) string {
	return fmt.Sprintf("wslpp port revoke %d --protocol %s", port, safeProtocol(protocol))
}

// PowerShellCommand is what AllowCommand does, for an elevated PowerShell. It
// is empty without a definite list of sources.
func PowerShellCommand(protocol string, port int, sources []string) string {
	checked, err := ParseSources(sources)
	if err != nil || len(checked) == 0 {
		return ""
	}
	protocol = safeProtocol(protocol)
	return fmt.Sprintf("New-NetFirewallHyperVRule -Name '%s' -DisplayName '%s' -Direction Inbound -Action Allow -VMCreatorId '%s' -Protocol %s -LocalPorts %d -RemoteAddresses '%s'",
		RuleName(protocol, port), displayName(protocol, port), WSLCreator, strings.ToUpper(protocol), port, strings.Join(checked, "', '"))
}

// CheckCommand lists the rules that may apply to a port.
const CheckCommand = "Get-NetFirewallHyperVRule -PolicyStore ActiveStore | Where-Object { $_.Direction -eq 'Inbound' -and $_.Enabled -eq 'True' } | Format-Table Name, DisplayName, Action, Protocol, LocalPorts, RemoteAddresses, VMCreatorId"

// ListOwnCommand lists the rules wslpp added, by the same conditions as Owned.
const ListOwnCommand = "Get-NetFirewallHyperVRule -PolicyStore PersistentStore | Where-Object { $_.Name -cmatch '^wslpp-(tcp|udp)-[1-9][0-9]{0,4}$' -and $_.VMCreatorId -eq '" + WSLCreator + "' -and $_.Direction -eq 'Inbound' } | Format-Table Name, Protocol, LocalPorts, RemoteAddresses"

// RemoveCommand deletes one rule. The cmdlet deletes every rule on the system
// when it is run without a name, so the name must always be there.
func RemoveCommand(name string) string { return "Remove-NetFirewallHyperVRule -Name '" + name + "'" }

func safeProtocol(protocol string) string {
	if protocol == "udp" {
		return protocol
	}
	return "tcp"
}
func fromArgs(sources []string) string {
	checked, err := ParseSources(sources)
	if err != nil || len(checked) == 0 {
		return " --from <IP-or-subnet>"
	}
	return " --from " + strings.Join(checked, " --from ")
}

// decode reads a script's result. The scripts report their own failures as
// JSON, because stderr is localized and in an unpredictable encoding.
func decode(data []byte) (Policy, error) {
	var result struct {
		Policy
		Unsupported bool   `json:"unsupported"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return Policy{}, fmt.Errorf("unexpected firewall output: %w", err)
	}
	if result.Unsupported {
		return Policy{}, ErrUnsupported
	}
	if result.Error != "" {
		return Policy{}, errors.New(result.Error)
	}
	return result.Policy, nil
}
