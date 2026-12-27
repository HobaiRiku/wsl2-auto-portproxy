package hvfirewall

import (
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Verdicts of Evaluate. Allowed means that the rules allow it, never that a
// device was able to connect.
const (
	Blocked = "blocked"
	Partial = "partial"
	Allowed = "allowed"
	Unknown = "unknown"
)

// Access is what the firewall does with one port.
//
// Reasons: rule-unclear (a rule that could matter cannot be interpreted),
// builtin-unclear (a hardcoded Windows rule that could matter has no readable
// scope), settings-unclear (no readable default, or
// Windows' own default rule contradicts it), policy (rules added on this
// PC are ignored), any-rules (only rules for every VM creator allow it; seen to
// open a WSL port on one machine, Windows 11 26100 with WSL 2.4.11),
// default-allow, firewall-off, profiles-differ (some network profiles allow
// every source and others only the listed ones).
type Access struct {
	Verdict  string   `json:"verdict"`
	Reasons  []string `json:"reasons"`
	Sources  []string `json:"sources"`          // for partial: who may connect; empty means everyone except Except
	Except   []string `json:"except,omitempty"` // sources a rule blocks
	Local    []string `json:"localAddresses,omitempty"`
	Profiles []string `json:"profiles,omitempty"` // for partial: the only network profiles where it is allowed
	Rules    []string `json:"rules"`              // display names of the rules that allow it
}

var profileNames = []string{"Domain", "Private", "Public"}

type match struct {
	rule     Rule
	priority int
	clear    bool // every condition could be interpreted
	builtin  bool // a hardcoded rule whose real scope cannot be read
	fallback bool // the default action, which Windows also lists as a rule
	remote   []string
	local    []string
}

type outcome struct {
	open, limited, unclear bool
	grants, blocks         []match
	reasons                []string
}

// Evaluate judges a port for the address families WSL listens on.
func Evaluate(p Policy, protocol string, port int, ipv4, ipv6 bool) Access {
	matches := []match{}
	for _, r := range p.Rules {
		if m, ok := matchRule(r, protocol, port, ipv4, ipv6); ok {
			matches = append(matches, m)
		}
	}
	slices.SortStableFunc(matches, func(a, b match) int {
		if a.priority != b.priority {
			return a.priority - b.priority
		}
		return strings.Compare(b.rule.kind(), a.rule.kind()) // block before allow
	})
	outcomes := make([]outcome, 0, len(profileNames))
	for _, profile := range profileNames {
		outcomes = append(outcomes, judge(p, profile, matches))
	}
	return combine(p, outcomes)
}

func (r Rule) kind() string { return actions[strings.ToLower(r.Action)] }

// matchRule keeps a rule that it cannot interpret, marked as not clear, unless
// a condition it can read already rules the port out.
func matchRule(r Rule, protocol string, port int, ipv4, ipv6 bool) (match, bool) {
	// Hardcoded constrained-interface rules do not apply to ordinary traffic,
	// yet nothing in their properties says so; ignore them completely.
	if r.builtinConstrained() {
		return match{}, false
	}
	if creator := strings.ToUpper(strings.TrimSpace(r.Creator)); creator != "ANY" && creator != WSLCreator && creator != "" {
		return match{}, false
	}
	direction, directionKnown := normal(directions, r.Direction)
	enabled, enabledKnown := normal(switches, r.Enabled)
	if directionKnown && direction != "in" || enabledKnown && enabled != "on" {
		return match{}, false
	}
	protocolMatch, protocolKnown := matchProtocol(r.Protocol, protocol)
	ports, portsKnown := matchPorts(r.LocalPorts, port)
	if protocolKnown && !protocolMatch || portsKnown && !ports {
		return match{}, false
	}
	external := slices.DeleteFunc(slices.Clone(r.RemoteAddresses), isLoopback)
	if len(external) == 0 && len(r.RemoteAddresses) > 0 {
		return match{}, false // only about this PC, not about other devices
	}
	remote, reachable := relevant(external, ipv4, ipv6)
	if !reachable {
		return match{}, false
	}
	local, _ := relevant(r.LocalAddresses, true, true)
	kind, kindKnown := normal(actions, r.Action)
	// Microsoft documents 1 and 2 as the defaults for block and allow, but not
	// what 0 means. On a real machine every rule added without a priority shows
	// 0, so it is inferred to mean "not set". Should 0 mean "first" instead, this
	// can only make a port look more blocked than it is.
	m := match{rule: r, remote: remote, local: local, priority: defaultPriority(kind)}
	priority, err := strconv.Atoi(r.Priority)
	if err == nil && priority > 0 {
		m.priority = priority
	}
	m.clear = r.Creator != "" && directionKnown && enabledKnown && kindKnown && kind != "" && protocolKnown && portsKnown &&
		len(r.RemoteAddresses) > 0 && isAny(r.RemotePorts) && profilesKnown(r.Profiles)
	if m.clear && r.builtinDefault() && len(remote) == 0 && len(local) == 0 && isAny(r.LocalPorts) && strings.EqualFold(r.Protocol, anyValue) {
		m.fallback = true
		return m, true
	}
	// Any other hardcoded rule may carry the same unreadable scope, so it must
	// not establish that a port is allowed; treat it as unclear.
	if r.hardcoded() {
		m.clear, m.builtin = false, true
	}
	return m, true
}

// defaultPriority is the documented one: a block rule wins over an allow rule.
func defaultPriority(kind string) int {
	if kind == "allow" {
		return 2
	}
	return 1
}

func matchProtocol(text, protocol string) (matched, known bool) {
	name := strings.ToLower(strings.TrimSpace(text))
	numbers := map[string]string{"6": "tcp", "17": "udp"}
	if number, ok := numbers[name]; ok {
		name = number
	}
	if name == "any" || name == protocol {
		return true, true
	}
	_, err := strconv.Atoi(name)
	return false, err == nil || name == "tcp" || name == "udp" || strings.HasPrefix(name, "icmp")
}

func matchPorts(entries []string, port int) (matched, known bool) {
	known = len(entries) > 0
	for _, entry := range entries {
		if strings.EqualFold(entry, anyValue) {
			return true, true
		}
		first, last, isRange := strings.Cut(entry, "-")
		if !isRange {
			last = first
		}
		low, lowErr := strconv.Atoi(strings.TrimSpace(first))
		high, highErr := strconv.Atoi(strings.TrimSpace(last))
		if lowErr != nil || highErr != nil {
			known = false // a keyword such as RPC
			continue
		}
		if low <= port && port <= high {
			return true, true
		}
	}
	return false, known
}

func isAny(entries []string) bool {
	return len(entries) == 0 || slices.ContainsFunc(entries, func(e string) bool { return strings.EqualFold(e, anyValue) })
}

// isLoopback reports whether a source covers nothing but loopback addresses. It
// may be an address, a subnet with a length or a mask, or a range.
func isLoopback(entry string) bool {
	entry = strings.TrimSpace(entry)
	if first, last, isRange := strings.Cut(entry, "-"); isRange {
		return isLoopback(first) && isLoopback(last)
	}
	if address, mask, found := strings.Cut(entry, "/"); found {
		if m, err := netip.ParseAddr(mask); err == nil && m.Is4() {
			ones, _ := net.IPMask(m.AsSlice()).Size()
			entry = address + "/" + strconv.Itoa(ones)
		}
	}
	prefix, _, err := parsePrefix(entry)
	return err == nil && prefix.Addr().IsLoopback()
}

// relevant returns the addresses that limit a rule, or nothing when it is not
// limited. A rule whose addresses all belong to a family WSL does not listen
// on is not relevant at all.
func relevant(entries []string, ipv4, ipv6 bool) (limits []string, ok bool) {
	if isAny(entries) {
		return nil, true
	}
	all4, all6 := !ipv4, !ipv6
	for _, entry := range entries {
		family := addressFamily(entry)
		if family == 4 && !ipv4 || family == 6 && !ipv6 {
			continue
		}
		all4 = all4 || entry == "0.0.0.0/0"
		all6 = all6 || entry == "::/0"
		limits = append(limits, entry)
	}
	if all4 && all6 && len(limits) > 0 {
		return nil, true
	}
	return limits, len(limits) > 0
}

// addressFamily is 0 for keywords that may stand for either family.
func addressFamily(entry string) int {
	first, _, _ := strings.Cut(entry, "-")
	first, _, _ = strings.Cut(first, "/")
	if addr, err := netip.ParseAddr(first); err == nil {
		if addr.Unmap().Is4() {
			return 4
		}
		return 6
	}
	if strings.HasSuffix(entry, "4") {
		return 4
	}
	if strings.HasSuffix(entry, "6") {
		return 6
	}
	return 0
}

func parseProfiles(text string) (names []string, known bool) {
	if flags, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
		if flags == 0 || flags&7 == 7 {
			return profileNames, true
		}
		for i, name := range profileNames { // Domain 1, Private 2, Public 4
			if flags&(1<<i) != 0 {
				names = append(names, name)
			}
		}
		return names, len(names) > 0
	}
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if strings.EqualFold(part, anyValue) {
			return profileNames, true
		}
		i := slices.IndexFunc(profileNames, func(name string) bool { return strings.EqualFold(name, part) })
		if i < 0 {
			return profileNames, false
		}
		names = append(names, profileNames[i])
	}
	return names, true
}
func profilesKnown(text string) bool { _, known := parseProfiles(text); return known }

// judge walks the matching rules in order for one network profile, up to the
// first that decides for every source, and then falls back to the default.
func judge(p Policy, profile string, matches []match) outcome {
	var out outcome
	enabled, inbound, known := defaults(p, profile)
	if !known {
		out.unclear, out.reasons = true, []string{"settings-unclear"}
		return out
	}
	if !enabled {
		out.open, out.reasons = true, []string{"firewall-off"}
		return out
	}
	var builtinAllow, otherAllow, builtinBlock, otherBlock bool
	decided := false
	for _, m := range matches {
		if profiles, _ := parseProfiles(m.rule.Profiles); !slices.Contains(profiles, profile) {
			continue
		}
		if m.fallback {
			if !decided && m.rule.kind() != inbound {
				out.unclear, out.reasons = true, []string{"settings-unclear"}
				return out
			}
			break // the default applies here, before any later rule
		}
		allow, everyone := m.rule.allows(), len(m.remote) == 0 && len(m.local) == 0
		if decided {
			// Only looks for a WSL rule that says the same as one for every VM.
			if out.open && allow && m.clear && everyone {
				out.grants = append(out.grants, m)
			}
			continue
		}
		if !m.clear {
			if m.rule.kind() != "block" {
				builtinAllow, otherAllow = builtinAllow || m.builtin, otherAllow || !m.builtin
			}
			if !allow {
				builtinBlock, otherBlock = builtinBlock || m.builtin, otherBlock || !m.builtin
			}
			continue
		}
		if allow {
			out.grants = append(out.grants, m)
		} else {
			out.blocks = append(out.blocks, m)
		}
		if everyone {
			out.open, decided = allow, true
		}
	}
	if !decided && inbound == "allow" {
		out.open, out.reasons = true, []string{"default-allow"}
	}
	out.limited = !out.open && len(out.grants) > 0
	unclearAllow, unclearBlock := builtinAllow || otherAllow, builtinBlock || otherBlock
	out.unclear = out.open && unclearBlock || !out.open && (unclearAllow || out.limited && unclearBlock)
	if out.unclear {
		allowDrives := !out.open && unclearAllow
		blockDrives := (out.open || out.limited) && unclearBlock
		other := allowDrives && otherAllow || blockDrives && otherBlock
		builtin := allowDrives && builtinAllow || blockDrives && builtinBlock
		out.reasons = nil
		if other || !builtin {
			out.reasons = append(out.reasons, "rule-unclear")
		}
		if builtin {
			out.reasons = append(out.reasons, "builtin-unclear")
		}
	}
	return out
}

// defaults prefers the setting of the profile, and uses the general one for
// what the profile leaves unconfigured.
func defaults(p Policy, profile string) (enabled bool, inbound string, known bool) {
	state := ""
	apply := func(settings []Setting, matches func(Setting) bool) {
		for _, s := range settings {
			if !strings.EqualFold(s.Creator, WSLCreator) || !matches(s) {
				continue
			}
			if state == "" {
				state = switches[strings.ToLower(s.Enabled)]
			}
			if inbound == "" {
				inbound = actions[strings.ToLower(s.Inbound)]
			}
		}
	}
	apply(p.Profiles, func(s Setting) bool { return strings.EqualFold(s.Profile, profile) })
	apply(p.Settings, func(Setting) bool { return true })
	return state == "on", inbound, state == "off" || state == "on" && inbound != ""
}

func combine(p Policy, outcomes []outcome) Access {
	out := Access{Reasons: []string{}, Sources: []string{}, Rules: []string{}}
	add := func(list *[]string, values ...string) {
		for _, v := range values {
			if !slices.Contains(*list, v) {
				*list = append(*list, v)
			}
		}
	}
	admitted, everywhere, unclear := []string{}, true, false
	usesRules, onlyAny, open := false, true, 0
	for i, o := range outcomes {
		add(&out.Reasons, o.reasons...)
		unclear = unclear || o.unclear
		if !o.open && !o.limited {
			everywhere = false
			continue
		}
		admitted = append(admitted, profileNames[i])
		if o.open {
			open++
		}
		for _, m := range o.grants {
			usesRules = true
			onlyAny = onlyAny && !strings.EqualFold(m.rule.Creator, WSLCreator)
			add(&out.Rules, ruleLabel(m.rule))
			add(&out.Sources, m.remote...)
			add(&out.Local, m.local...)
		}
		if o.open && (len(o.reasons) > 0) {
			onlyAny = false // the default allows it without any rule
		}
		for _, m := range o.blocks {
			if len(m.remote) > 0 || len(m.local) > 0 {
				add(&out.Except, append(slices.Clone(m.remote), m.local...)...)
			}
		}
	}
	if unclear {
		return Access{Verdict: Unknown, Reasons: out.Reasons, Sources: []string{}, Rules: out.Rules}
	}
	if len(admitted) == 0 {
		out.Verdict, out.Except = Blocked, nil
		if p.LocalRulesIgnored() {
			add(&out.Reasons, "policy")
		}
		return out
	}
	if usesRules && p.LocalRulesIgnored() {
		// The rule may be one that policy makes Windows ignore.
		return Access{Verdict: Unknown, Reasons: []string{"policy"}, Sources: []string{}, Rules: out.Rules}
	}
	if usesRules && onlyAny {
		add(&out.Reasons, "any-rules")
	}
	unlimited := open == len(admitted)
	if unlimited {
		out.Sources, out.Local = []string{}, nil
	}
	if !unlimited && open > 0 {
		add(&out.Reasons, "profiles-differ")
	}
	if !everywhere {
		out.Profiles = admitted
	}
	out.Verdict = Allowed
	if !everywhere || !unlimited || len(out.Except) > 0 {
		out.Verdict = Partial
	}
	return out
}

func ruleLabel(r Rule) string {
	if r.DisplayName != "" {
		return r.DisplayName
	}
	return r.Name
}
