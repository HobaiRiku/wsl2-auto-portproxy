// Package netmode compares the network mode WSL is using with the configured
// one and explains a difference. It only reads, and never starts WSL.
package netmode

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/wslconfig"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

const (
	minWindowsBuild = 22621
	minWSLVersion   = "2.0.9"
	// Boot times are derived and drift, so closer changes prove nothing.
	restartMargin = time.Minute
	fileTimeout   = 2 * time.Second
	maxFileSize   = 1 << 20
)

// Report is what `wslpp network status`, doctor and the web UI show. Codes are
// translated by the UI; every unreadable value carries an error instead.
type Report struct {
	WSLState      string     `json:"wslState"` // running, stopped, unknown
	Distro        string     `json:"distro"`
	OthersRunning bool       `json:"othersRunning"`
	Effective     string     `json:"effective"` // unknown when it cannot be read
	Inferred      bool       `json:"inferred"`  // wslinfo is missing, NAT is assumed
	ScanError     string     `json:"scanError,omitempty"`
	Configured    Configured `json:"configured"`
	StartedAt     *time.Time `json:"startedAt,omitempty"`
	Windows       Value      `json:"windows"`
	WSL           Value      `json:"wsl"`
	IPv6Disabled  string     `json:"ipv6Disabled"`     // yes, no, unknown
	Status        string     `json:"status"`           // match, mismatch, not-running, unknown
	Reason        string     `json:"reason,omitempty"` // why the modes differ
}

// Value is a version, or the reason it could not be read.
type Value struct {
	Value string `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

// Configured is the networkingMode setting in .wslconfig.
type Configured struct {
	State      string     `json:"state"` // set, unset, missing, ambiguous, unreadable
	Mode       string     `json:"mode,omitempty"`
	Path       string     `json:"path,omitempty"`
	ModifiedAt *time.Time `json:"modifiedAt,omitempty"`
	Issues     []Issue    `json:"issues"`
	Error      string     `json:"error,omitempty"`
	// IgnoredPorts are the ports WSL and Windows may both use.
	IgnoredPorts []int64 `json:"ignoredPorts,omitempty"`
	// SwitchUnfinished means wslpp network set was interrupted, or is running.
	SwitchUnfinished bool `json:"switchUnfinished,omitempty"`
	// changedByUs means that wslpp made the last change to the file.
	changedByUs bool
	hash        string // of the file
}

// Issue points at .wslconfig lines that may not do what they seem to.
type Issue struct {
	Code  string `json:"code"` // duplicate, misplaced, old-section, unrecognized, continuation
	Lines []int  `json:"lines"`
}

// Checker reads the Windows side of a report. The zero value of each function
// field uses the real system.
type Checker struct {
	WSLVersion func(context.Context) (string, error)
	Profile    func() (string, error)
	Windows    func() (string, error)
	IPv6       func() string

	versionMu sync.Mutex
	version   Value
	versionAt time.Time

	fileMu  sync.Mutex
	pending *fileRead
	timeout time.Duration
}
type fileRead struct {
	done   chan struct{}
	result Configured
}

// Check builds the report for the latest scan.
func (c *Checker) Check(s service.Snapshot) Report {
	r := Report{
		WSLState: s.State, Distro: s.Distro, OthersRunning: s.OthersRunning, ScanError: s.Error,
		Effective: "unknown", IPv6Disabled: "unknown",
		Configured: c.configured(), WSL: c.wslVersion(),
	}
	if s.State == "running" {
		r.Effective, r.Inferred, r.StartedAt = s.NetworkMode, s.ModeInferred, s.StartedAt
	}
	readWindows, readIPv6 := c.Windows, c.IPv6
	if readWindows == nil {
		readWindows = windowsVersion
	}
	if readIPv6 == nil {
		readIPv6 = ipv6Disabled
	}
	version, err := readWindows()
	r.Windows = value(version, err)
	r.IPv6Disabled = readIPv6()
	r.Status, r.Reason = compare(r)
	return r
}

func value(v string, err error) Value {
	if err != nil {
		return Value{Error: err.Error()}
	}
	return Value{Value: v}
}

// wslVersion caches the version: it only changes with `wsl --update`, and
// asking spawns a process.
func (c *Checker) wslVersion() Value {
	c.versionMu.Lock()
	defer c.versionMu.Unlock()
	keep := 10 * time.Minute
	if c.version.Error != "" {
		keep = time.Minute
	}
	if !c.versionAt.IsZero() && time.Since(c.versionAt) < keep {
		return c.version
	}
	read := c.WSLVersion
	if read == nil {
		read = service.Scanner{}.Version
	}
	c.version = value(read(context.Background()))
	c.versionAt = time.Now()
	return c.version
}

// configured reads .wslconfig with a time limit, because a profile on an
// unreachable share can block for long. A stuck read is reused, not repeated.
func (c *Checker) configured() Configured {
	c.fileMu.Lock()
	read := c.pending
	if read == nil {
		read = &fileRead{done: make(chan struct{})}
		c.pending = read
		go func() {
			read.result = c.readFile()
			read.result.applyRecord()
			c.fileMu.Lock()
			c.pending = nil
			c.fileMu.Unlock()
			close(read.done)
		}()
	}
	timeout := c.timeout
	c.fileMu.Unlock()
	if timeout == 0 {
		timeout = fileTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-read.done:
		return read.result
	case <-timer.C:
		return unreadable("", errors.New("reading .wslconfig timed out"))
	}
}

// IgnoredPorts reads the setting of that name, nil when it cannot be read.
func (c *Checker) IgnoredPorts() []int64 { return c.configured().IgnoredPorts }

func unreadable(path string, err error) Configured {
	return Configured{State: "unreadable", Path: path, Issues: []Issue{}, Error: err.Error()}
}

func (c *Checker) readFile() Configured {
	profile := c.Profile
	if profile == nil {
		profile = userProfile
	}
	dir, err := profile()
	if err != nil {
		return unreadable("", err)
	}
	path := filepath.Join(dir, ".wslconfig")
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return missing(dir, path, err)
	}
	if err != nil {
		return unreadable(path, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return unreadable(path, err)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil {
		return unreadable(path, err)
	}
	if len(data) > maxFileSize {
		return unreadable(path, errors.New(".wslconfig exceeds 1 MiB"))
	}
	entries, err := wslconfig.NetworkingModes(data)
	if err != nil {
		return unreadable(path, err)
	}
	out := interpret(entries)
	out.IgnoredPorts, _ = wslconfig.IgnoredPorts(data) // the text was decoded above
	out.Path = path
	modified := info.ModTime()
	out.ModifiedAt = &modified
	out.hash = fmt.Sprintf("%x", sha256.Sum256(data))
	return out
}

// missing tells an absent file from an unreachable one: Windows also reports
// an unavailable profile folder or a dangling link as "not found".
func missing(dir, path string, err error) Configured {
	if _, dirErr := os.Stat(dir); dirErr != nil {
		return unreadable(path, dirErr)
	}
	if _, linkErr := os.Lstat(path); linkErr == nil {
		return unreadable(path, err)
	}
	return Configured{State: "missing", Path: path, Issues: []Issue{}}
}

// interpret applies WSL's rules as far as they are known: the first of several
// settings wins, and [experimental] still works.
func interpret(entries []wslconfig.Entry) Configured {
	out := Configured{State: "unset", Issues: []Issue{}}
	var used, misplaced, continued []int
	first := wslconfig.Entry{}
	for _, e := range entries {
		if e.Continued {
			continued = append(continued, e.Line)
			continue
		}
		if !e.Effective() {
			misplaced = append(misplaced, e.Line)
			continue
		}
		if len(used) == 0 {
			first = e
		}
		used = append(used, e.Line)
	}
	add := func(applies bool, code string, lines []int) {
		if applies {
			out.Issues = append(out.Issues, Issue{Code: code, Lines: lines})
		}
	}
	if len(used) > 0 {
		out.State, out.Mode = "set", first.Value
	}
	if len(continued) > 0 {
		out.State, out.Mode = "ambiguous", ""
	}
	add(len(continued) > 0, "continuation", continued)
	add(len(used) > 1, "duplicate", used)
	add(len(used) > 0 && !service.KnownNetworkMode(first.Value), "unrecognized", []int{first.Line})
	add(len(misplaced) > 0, "misplaced", misplaced)
	add(len(used) > 0 && first.Section == "experimental", "old-section", []int{first.Line})
	return out
}

// compare decides whether the modes agree, and otherwise returns the first
// reason that applies. All reasons are guesses to be worded as such.
func compare(r Report) (status, reason string) {
	if r.WSLState == "stopped" {
		return "not-running", ""
	}
	if r.Effective == "unknown" || r.Configured.State == "unreadable" || r.Configured.State == "ambiguous" {
		return "unknown", ""
	}
	// NAT is the default, though a policy can change it.
	want := "nat"
	if r.Configured.State == "set" {
		want = r.Configured.Mode
	}
	if strings.EqualFold(want, r.Effective) {
		return "match", ""
	}
	mirrored := strings.EqualFold(want, "mirrored")
	for _, rule := range []struct {
		code    string
		applies bool
	}{
		{"restart-needed", restartNeeded(r)},
		{"config-issue", len(r.Configured.Issues) > 0},
		{"windows-version", mirrored && olderBuild(r.Windows.Value)},
		{"wsl-version", mirrored && olderVersion(r.WSL.Value, minWSLVersion)},
		{"ipv6-disabled", mirrored && r.IPv6Disabled == "yes"},
		{"network-failed", r.Effective == "none"},
	} {
		if rule.applies {
			return "mismatch", rule.code
		}
	}
	return "mismatch", "other"
}

func restartNeeded(r Report) bool {
	if r.StartedAt == nil || r.Configured.ModifiedAt == nil {
		return false
	}
	margin := restartMargin
	if r.Configured.changedByUs {
		// The change is certain and recent, so even seconds count.
		margin = time.Nanosecond
	}
	return r.Configured.ModifiedAt.Sub(*r.StartedAt) >= margin
}

// olderBuild reports a known Windows version below the mirrored minimum.
func olderBuild(version string) bool {
	return version != "" && olderVersion(version, "10.0."+strconv.Itoa(minWindowsBuild))
}

// olderVersion compares dotted numbers; an unknown version is not older.
func olderVersion(version, minimum string) bool {
	if version == "" {
		return false
	}
	have, need := strings.Split(version, "."), strings.Split(minimum, ".")
	for i, part := range need {
		wanted, _ := strconv.Atoi(part)
		got := 0
		if i < len(have) {
			got, _ = strconv.Atoi(have[i])
		}
		if got != wanted {
			return got < wanted
		}
	}
	return false
}

var issueText = map[string]string{
	"duplicate":    "networkingMode is set more than once; WSL is expected to use the first",
	"misplaced":    "networkingMode is outside [wsl2] and probably has no effect",
	"old-section":  "networkingMode is in the older [experimental] section; prefer [wsl2]",
	"unrecognized": "this networkingMode is not recognized; WSL falls back to NAT",
	"continuation": "a trailing backslash joins this line with another, so the setting is unclear",
}

var reasonText = map[string]string{
	"restart-needed":  ".wslconfig changed after WSL started, so the change has probably not taken effect. Save your work, then run: wsl --shutdown",
	"config-issue":    "The .wslconfig problems above may be the cause.",
	"windows-version": "Windows may be too old: mirrored mode needs Windows 11 22H2 (build 22621) or later.",
	"wsl-version":     "WSL may be too old: wslpp expects " + minWSLVersion + " or later for mirrored mode. Run: wsl --update",
	"ipv6-disabled":   "IPv6 is disabled in the Windows registry (DisabledComponents = 0xFF), which may make WSL fall back from mirrored mode.",
	"network-failed":  "WSL networking may have failed to start. Open WSL in a terminal and look for a warning.",
	"other":           "A company policy or an unsupported system may be the cause. Open WSL in a terminal and look for a warning.",
}

// Lines renders the report for a terminal.
func (r Report) Lines() []string {
	effective := r.Effective
	if r.Inferred {
		effective += " (inferred: wslinfo is not available)"
	}
	started := "unknown"
	if r.StartedAt != nil {
		started = r.StartedAt.Local().Format("2006-01-02 15:04")
	}
	if r.WSLState == "stopped" {
		effective, started = "not running", "not running"
	}
	distro := r.Distro
	if distro == "" {
		distro = "unknown"
	}
	out := []string{
		"Distribution:     " + distro + " (" + r.WSLState + ")",
		"Effective mode:   " + effective,
		"Configured mode:  " + r.Configured.text(),
		"WSL started:      " + started,
		"Windows version:  " + r.Windows.text(),
		"WSL version:      " + r.WSL.text(),
		"IPv6 disabled:    " + r.IPv6Disabled,
	}
	if r.ScanError != "" {
		out = append(out, "Scan error:       "+r.ScanError)
	}
	return append(append(out, ""), r.Notes()...)
}

// Notes explains the .wslconfig issues and ends with the conclusion.
func (r Report) Notes() []string {
	var out []string
	if r.Configured.SwitchUnfinished {
		out = append(out, "A network mode switch by wslpp is still running or was interrupted. If it is not running, go back with: wslpp network restore")
	}
	for _, issue := range r.Configured.Issues {
		out = append(out, fmt.Sprintf(".wslconfig line %s: %s.", joinLines(issue.Lines), issueText[issue.Code]))
	}
	return append(out, r.conclusion())
}

func (r Report) conclusion() string {
	if r.Status == "not-running" && r.OthersRunning {
		return "The distribution is not running, but another one is. WSL keeps its current mode until: wsl --shutdown"
	}
	return map[string]string{
		"match":       "The effective mode matches the configuration.",
		"mismatch":    "The effective mode differs from the configuration. " + reasonText[r.Reason],
		"not-running": "WSL is not running. The configured mode applies the next time it starts.",
		"unknown":     "Cannot compare the modes, because one of them could not be read.",
	}[r.Status]
}

func (v Value) text() string {
	if v.Error != "" {
		return "cannot read (" + v.Error + ")"
	}
	return v.Value
}

func (c Configured) text() string {
	return map[string]string{
		"set":        c.Mode + " (" + c.Path + ")",
		"unset":      "not set, WSL uses its default (" + c.Path + ")",
		"missing":    "not set, WSL uses its default (no " + c.Path + ")",
		"ambiguous":  "unclear (" + c.Path + ")",
		"unreadable": "cannot read (" + c.Error + ")",
	}[c.State]
}

func joinLines(lines []int) string {
	parts := make([]string, len(lines))
	for i, n := range lines {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ", ")
}
