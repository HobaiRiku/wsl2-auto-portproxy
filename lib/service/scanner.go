package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Runner interface {
	Output(context.Context, ...string) ([]byte, error)
}

// CommandRunner runs wsl.exe, for no longer than Timeout when that is set.
type CommandRunner struct{ Timeout time.Duration }

const (
	commandTimeout = 5 * time.Second
	// WSL can take half a minute to let a command into a distribution that
	// has just started. Stopping the command early gains nothing then.
	patientTimeout = 45 * time.Second
	// Listing needs no distribution, but may have to wait for the WSL service.
	patientListTimeout = 15 * time.Second
)

func (r CommandRunner) Output(ctx context.Context, args ...string) ([]byte, error) {
	if r.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.Timeout)
		defer cancel()
	}
	stdout, stderr, err := Command(ctx, args...)
	if errors.Is(err, errStandardRights) || ctx.Err() != nil {
		return nil, err
	}
	if err != nil {
		command := strings.ReplaceAll(strings.Join(args, " "), probeScript, "<probe>")
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = strings.TrimSpace(stdout)
		}
		if detail != "" {
			return nil, fmt.Errorf("wsl %s: %w: %s", command, err, detail)
		}
		return nil, fmt.Errorf("wsl %s: %w", command, err)
	}
	return []byte(stdout), nil
}

// Command runs wsl.exe and returns what it printed, as text. Every WSL command
// of wslpp goes through here, because this refuses to start one while wslpp has
// administrator rights. The context is the only limit on how long it takes.
func Command(ctx context.Context, args ...string) (stdout, stderr string, err error) {
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(name, "WSL_UTF8")
	})
	out, errOut, err := runWSL(ctx, args, append(env, "WSL_UTF8=1"))
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return decodeWslOutput(out), decodeWslOutput(errOut), err
}

// errStandardRights means wsl.exe was not started because it would not have
// run with standard user rights.
var errStandardRights = errors.New("no WSL command was run: WSL commands run only with standard user rights")

// pipeDelay bounds the wait for output once a command has ended.
const pipeDelay = time.Second

// output is cmd.Output with the whole of stderr.
func output(cmd *exec.Cmd, env []string) (stdout, stderr []byte, err error) {
	var out, errOut bytes.Buffer
	cmd.Env, cmd.WaitDelay = env, pipeDelay
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return out.Bytes(), errOut.Bytes(), err
}

type Snapshot struct {
	State       string     `json:"state"`
	Distro      string     `json:"distro"`
	IP          string     `json:"ip"`
	NetworkMode string     `json:"networkMode"`
	LastScan    *time.Time `json:"lastScan,omitempty"`
	Error       string     `json:"error,omitempty"`
	ErrorCode   string     `json:"errorCode,omitempty"`
	Hint        string     `json:"hint,omitempty"`
	Ports       []Port     `json:"-"`
	// ModeInferred is set when wslinfo is missing and NAT is only assumed.
	ModeInferred bool `json:"-"`
	// StartedAt is when the WSL virtual machine booted; nil when unreadable.
	StartedAt *time.Time `json:"-"`
	// OthersRunning tells a stopped target apart from a stopped WSL: the
	// virtual machine keeps its network mode while any distribution runs.
	OthersRunning bool `json:"-"`
	// Mirrored mode only: every listener with its address, and the Windows side.
	Listeners      []Listener `json:"-"`
	ListenersError string     `json:"-"`
	Host           Host       `json:"-"`
	// VM changes when WSL restarts. It is empty when that cannot be told.
	VM string `json:"-"`
}

// Distro is one row of `wsl --list --verbose`.
type Distro struct {
	Name    string `json:"name"`
	Default bool   `json:"default"`
	Version string `json:"version"`
}

type Scanner struct {
	Runner Runner
	// Host reads the Windows side in mirrored mode; nil means ReadHost.
	Host func() Host

	patient bool
}

// Patient returns a scanner that waits longer, for WSL that has just started.
// It suits a command the user is waiting for, not a frequent check.
func (s Scanner) Patient() Scanner {
	s.patient = true
	return s
}

// timeouts returns how long listing and entering a distribution may take.
func (s Scanner) timeouts() (list, enter time.Duration) {
	if s.patient {
		return patientListTimeout, patientTimeout
	}
	return commandTimeout, commandTimeout
}

func (s Scanner) list(ctx context.Context, args ...string) ([]byte, error) {
	timeout, _ := s.timeouts()
	return s.output(ctx, timeout, args...)
}

func (s Scanner) output(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if s.Runner == nil {
		return CommandRunner{}.Output(ctx, args...)
	}
	return s.Runner.Output(ctx, args...)
}

// Distros lists installed distributions without starting any of them.
func (s Scanner) Distros(ctx context.Context) ([]Distro, error) {
	out, err := s.list(ctx, "--list", "--verbose")
	if err != nil {
		return nil, err
	}
	return parseDistros(decodeWslOutput(out)), nil
}

// State resolves the target distribution (the configured one, or the WSL
// default when distro is empty) and whether it is running. It never executes
// a Linux command, so it cannot boot a stopped distribution.
func (s Scanner) State(ctx context.Context, distro string) (Snapshot, error) {
	state := Snapshot{State: "unknown", NetworkMode: "unknown"}
	distros, err := s.Distros(ctx)
	if err != nil {
		return state, err
	}
	var target *Distro
	for i := range distros {
		if (distro == "" && distros[i].Default) || (distro != "" && strings.EqualFold(distros[i].Name, distro)) {
			target = &distros[i]
			break
		}
	}
	if target == nil {
		if distro == "" {
			return state, errors.New("no default WSL distribution visible to this Windows account")
		}
		names := make([]string, len(distros))
		for i, d := range distros {
			names[i] = d.Name
		}
		return state, fmt.Errorf("WSL distribution %q not found (installed: %s)", distro, strings.Join(names, ", "))
	}
	state.Distro = target.Name
	if target.Version != "2" {
		return state, fmt.Errorf("distribution %q must use WSL2", state.Distro)
	}
	running, err := s.list(ctx, "--list", "--running", "--quiet")
	if err != nil {
		return state, err
	}
	state.State = "stopped"
	names := parseLines(decodeWslOutput(running))
	if containsFold(names, state.Distro) {
		state.State, state.VM = "running", virtualMachine()
	}
	// Match installed names: the output may be a localized "none running" text.
	for _, d := range distros {
		if d.Name != state.Distro && containsFold(names, d.Name) {
			state.OthersRunning = true
		}
	}
	return state, nil
}

var versionPattern = regexp.MustCompile(`\d+(\.\d+){2,}`)

// Version reads the WSL version without starting WSL. The output is
// localized, so only the number on the first line is used.
func (s Scanner) Version(ctx context.Context) (string, error) {
	out, err := s.list(ctx, "--version")
	if err != nil {
		return "", err
	}
	lines := parseLines(decodeWslOutput(out))
	if len(lines) == 0 {
		return "", errors.New("wsl --version printed nothing")
	}
	version := versionPattern.FindString(lines[0])
	if version == "" {
		return "", fmt.Errorf("unexpected wsl --version output: %q", lines[0])
	}
	return version, nil
}

// probeScript gathers everything from inside the distribution in a single
// wsl.exe call. wslinfo lives in /usr/bin on current WSL (a link to /init);
// releases without it predate mirrored networking, so they are NAT. Only its
// last word is the mode, in case WSL prints a warning first. Mirrored mode has
// no eth0 target, and a failing ss there must not hide the mode itself.
const probeScript = `w=$(wslinfo --networking-mode 2>/dev/null || /usr/lib/wsl/wslinfo --networking-mode 2>/dev/null); m=; for l in $w; do m=$l; done; [ -n "$m" ] || echo @@inferred; m=${m:-nat}; echo "@@mode $m"; echo "@@uptime $(cat /proc/uptime 2>/dev/null)"; if [ "$m" = mirrored ]; then echo @@ports; ss -H -l -n -t -u -e 2>&1 || echo @@ports-failed; exit 0; fi; [ "$m" = nat ] || exit 0; echo @@ip; ip -j -4 address show dev eth0 2>&1 || echo "@@error ip"; echo @@ports; ss -H -l -n -t -u 2>&1 || echo "@@error ss"`

var networkModes = []string{"nat", "mirrored", "none", "bridged", "virtioproxy", "consomme"}

// KnownNetworkMode reports whether WSL recognizes mode, in any letter case.
func KnownNetworkMode(mode string) bool { return containsFold(networkModes, mode) }

// ScanPatient is Scan by a Patient scanner.
func (s Scanner) ScanPatient(ctx context.Context, distro string) (Snapshot, error) {
	return s.Patient().Scan(ctx, distro)
}

func (s Scanner) Scan(ctx context.Context, distro string) (Snapshot, error) {
	state, err := s.State(ctx, distro)
	if err != nil {
		return state, err
	}
	if state.State != "running" {
		now := time.Now()
		state.LastScan = &now
		return state, nil
	}
	// WSL has no atomic 'execute only if running'; a distribution stopping
	// between State and this call is the remaining, documented race.
	_, probeTimeout := s.timeouts()
	out, err := s.output(ctx, probeTimeout, "--distribution", state.Distro, "--exec", "sh", "-c", probeScript)
	if ctx.Err() != nil || errors.Is(err, errStandardRights) {
		return state, err
	}
	if err != nil {
		return state, entryError(state.Distro, err, probeTimeout)
	}
	sections, err := parseProbe(decodeWslOutput(out))
	if err != nil {
		return state, err
	}
	if mode := strings.ToLower(strings.TrimSpace(sections["mode"])); KnownNetworkMode(mode) {
		state.NetworkMode = mode
	}
	_, state.ModeInferred = sections["inferred"]
	state.StartedAt = bootTime(sections["uptime"], time.Now())
	if state.NetworkMode == "mirrored" {
		state.Listeners, err = mirroredListeners(sections)
		if err != nil {
			state.ListenersError = err.Error()
		}
		readHost := s.Host
		if readHost == nil {
			readHost = ReadHost
		}
		state.Host = readHost()
	}
	if state.NetworkMode != "nat" {
		now := time.Now()
		state.LastScan = &now
		return state, nil
	}
	state.IP, err = parseAddress([]byte(sections["ip"]))
	if err != nil {
		return state, err
	}
	state.Ports, err = ParseLinuxPorts(sections["ports"], state.IP)
	if err != nil {
		return state, err
	}
	now := time.Now()
	state.LastScan = &now
	return state, nil
}

// bootTime derives the WSL start time from /proc/uptime, nil if unreadable.
func bootTime(uptime string, now time.Time) *time.Time {
	fields := strings.Fields(uptime)
	if len(fields) == 0 {
		return nil
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || !(seconds >= 0 && seconds < 1e9) {
		return nil
	}
	at := now.Add(-time.Duration(seconds * float64(time.Second)))
	return &at
}

func mirroredListeners(sections map[string]string) ([]Listener, error) {
	out, ok := sections["ports"]
	if !ok {
		return nil, errors.New("the WSL probe returned no port list")
	}
	if _, failed := sections["ports-failed"]; failed {
		return nil, fmt.Errorf("WSL ss command failed: %s", strings.TrimSpace(out))
	}
	return ParseListeners(out)
}

// parseProbe splits probeScript output into its "@@name" sections.
func parseProbe(out string) (map[string]string, error) {
	sections := map[string]string{}
	current := ""
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "@@") {
			name, value, _ := strings.Cut(strings.TrimPrefix(line, "@@"), " ")
			if name == "error" {
				return nil, fmt.Errorf("WSL %s command failed: %s", value, strings.TrimSpace(sections[current]))
			}
			current = name
			sections[name] = strings.TrimSpace(value)
			continue
		}
		if current != "" {
			sections[current] += line + "\n"
		}
	}
	if _, ok := sections["mode"]; !ok {
		return nil, fmt.Errorf("unexpected WSL probe output: %q", strings.TrimSpace(out))
	}
	return sections, nil
}
func parseAddress(data []byte) (string, error) {
	var devices []struct {
		Addresses []struct {
			Family string `json:"family"`
			Local  string `json:"local"`
			Scope  string `json:"scope"`
		} `json:"addr_info"`
	}
	if err := json.Unmarshal(data, &devices); err != nil {
		return "", fmt.Errorf("cannot parse WSL eth0 address: %w", err)
	}
	for _, device := range devices {
		for _, a := range device.Addresses {
			ip := net.ParseIP(a.Local)
			if a.Family == "inet" && a.Scope == "global" && ip != nil && ip.To4() != nil {
				return ip.String(), nil
			}
		}
	}
	return "", errors.New("no global IPv4 address on WSL eth0")
}

// Listener is one ss row. Address is as printed, without brackets or zone.
type Listener struct {
	Protocol string
	Address  string
	Zone     string // the interface after "%", if any
	Port     int64
	V6Only   string // "0", "1", or "" when ss does not say
}

// ParseListeners reads `ss -H -l -n -t -u`, with or without -e.
func ParseListeners(out string) ([]Listener, error) {
	var listeners []Listener
	for _, line := range parseLines(out) {
		f := strings.Fields(line)
		if len(f) < 5 {
			return nil, fmt.Errorf("invalid ss output: %q", line)
		}
		protocol := f[0]
		if protocol != "tcp" && protocol != "udp" {
			return nil, fmt.Errorf("unknown ss protocol %q", protocol)
		}
		endpoint := f[4]
		colon := strings.LastIndex(endpoint, ":")
		if colon < 0 {
			return nil, fmt.Errorf("invalid ss endpoint %q", endpoint)
		}
		port, err := strconv.ParseInt(endpoint[colon+1:], 10, 64)
		if err != nil || port <= 0 || port > 65535 {
			return nil, fmt.Errorf("invalid ss port %q", endpoint)
		}
		// Both [fe80::1]%eth0 and [fe80::1%eth0] occur.
		host, zone, _ := strings.Cut(endpoint[:colon], "%")
		l := Listener{Protocol: protocol, Address: strings.Trim(host, "[]"), Zone: strings.Trim(zone, "[]"), Port: port}
		for _, field := range f[5:] {
			if value, ok := strings.CutPrefix(field, "v6only:"); ok {
				l.V6Only = value
			}
		}
		listeners = append(listeners, l)
	}
	return listeners, nil
}

// ParseLinuxPorts returns listeners reachable through the WSL NAT address:
// wildcard binds plus binds on any of the given addresses.
func ParseLinuxPorts(out string, addresses ...string) ([]Port, error) {
	listeners, err := ParseListeners(out)
	if err != nil {
		return nil, err
	}
	ports := make([]Port, 0)
	seen := map[string]bool{}
	for _, l := range listeners {
		// Sockets bound to one interface are not forwarded.
		if l.Zone != "" {
			continue
		}
		if l.Address != "*" && l.Address != "0.0.0.0" && l.Address != "::" && !containsFold(addresses, l.Address) {
			continue
		}
		key := l.Protocol + ":" + strconv.FormatInt(l.Port, 10)
		if seen[key] {
			continue
		}
		seen[key] = true
		ports = append(ports, Port{Type: l.Protocol, Port: l.Port, ProxyPort: l.Port})
	}
	sort.Slice(ports, func(i, j int) bool {
		if ports[i].Type != ports[j].Type {
			return ports[i].Type < ports[j].Type
		}
		return ports[i].Port < ports[j].Port
	})
	return ports, nil
}
