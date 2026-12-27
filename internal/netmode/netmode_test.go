package netmode

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

func checker(profile string) *Checker {
	return &Checker{
		WSLVersion: func(context.Context) (string, error) { return "2.4.11.0", nil },
		Profile:    func() (string, error) { return profile, nil },
		Windows:    func() (string, error) { return "10.0.26100", nil },
		IPv6:       func() string { return "no" },
	}
}
func running(mode string, started time.Time) service.Snapshot {
	return service.Snapshot{State: "running", Distro: "Ubuntu", NetworkMode: mode, StartedAt: &started}
}

func TestComparison(t *testing.T) {
	now := time.Now()
	const mirrored = "[wsl2]\nnetworkingMode=mirrored\n"
	for _, tc := range []struct {
		name, file, mode string
		saved            time.Duration // relative to the WSL start
		change           func(*Checker)
		status, reason   string
		issue            string
	}{
		{name: "same", file: mirrored, mode: "mirrored", saved: -time.Hour, status: "match"},
		{name: "same, other case", file: "[wsl2]\nnetworkingMode=Mirrored", mode: "mirrored", saved: -time.Hour, status: "match"},
		{name: "default", file: "[wsl2]\nmemory=4GB", mode: "nat", saved: -time.Hour, status: "match"},
		{name: "changed after start", file: mirrored, mode: "nat", saved: time.Hour, status: "mismatch", reason: "restart-needed"},
		{name: "removed after start", file: "[wsl2]\n", mode: "mirrored", saved: time.Hour, status: "mismatch", reason: "restart-needed"},
		{name: "too close to tell", file: mirrored, mode: "nat", saved: 59 * time.Second, status: "mismatch", reason: "other"},
		{name: "unrecognized", file: "[wsl2]\nnetworkingMode=mirored", mode: "nat", saved: -time.Hour, status: "mismatch", reason: "config-issue", issue: "unrecognized"},
		{name: "duplicate", file: mirrored + "networkingMode=nat", mode: "nat", saved: -time.Hour, status: "mismatch", reason: "config-issue", issue: "duplicate"},
		{name: "misplaced", file: "[network]\nnetworkingMode=mirrored", mode: "nat", saved: -time.Hour, status: "match", issue: "misplaced"},
		{name: "old section", file: "[experimental]\nnetworkingMode=mirrored", mode: "mirrored", saved: -time.Hour, status: "match", issue: "old-section"},
		{name: "continuation", file: "[wsl2]\nnetworkingMode=mirrored\\\nx=y", mode: "nat", saved: -time.Hour, status: "unknown", issue: "continuation"},
		{name: "old Windows", file: mirrored, mode: "nat", saved: -time.Hour, status: "mismatch", reason: "windows-version",
			change: func(c *Checker) { c.Windows = func() (string, error) { return "10.0.22000", nil } }},
		{name: "old WSL", file: mirrored, mode: "nat", saved: -time.Hour, status: "mismatch", reason: "wsl-version",
			change: func(c *Checker) {
				c.WSLVersion = func(context.Context) (string, error) { return "2.0.8.0", nil }
			}},
		{name: "unreadable versions are not old", file: mirrored, mode: "nat", saved: -time.Hour, status: "mismatch", reason: "other",
			change: func(c *Checker) {
				c.WSLVersion = func(context.Context) (string, error) { return "", errors.New("x") }
				c.Windows = func() (string, error) { return "", errors.New("x") }
			}},
		{name: "IPv6 disabled", file: mirrored, mode: "none", saved: -time.Hour, status: "mismatch", reason: "ipv6-disabled",
			change: func(c *Checker) { c.IPv6 = func() string { return "yes" } }},
		{name: "network failed", file: mirrored, mode: "none", saved: -time.Hour, status: "mismatch", reason: "network-failed"},
		{name: "other", file: mirrored, mode: "nat", saved: -time.Hour, status: "mismatch", reason: "other"},
		{name: "mode unknown", file: mirrored, mode: "unknown", saved: -time.Hour, status: "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, ".wslconfig")
			if err := os.WriteFile(path, []byte(tc.file), 0600); err != nil {
				t.Fatal(err)
			}
			started := now.Add(-2 * time.Hour)
			saved := started.Add(tc.saved)
			if err := os.Chtimes(path, saved, saved); err != nil {
				t.Fatal(err)
			}
			c := checker(dir)
			if tc.change != nil {
				tc.change(c)
			}
			r := c.Check(running(tc.mode, started))
			if r.Status != tc.status || r.Reason != tc.reason {
				t.Fatalf("%+v", r)
			}
			if tc.issue == "" && len(r.Configured.Issues) > 0 || tc.issue != "" && (len(r.Configured.Issues) != 1 || r.Configured.Issues[0].Code != tc.issue) {
				t.Fatalf("issues: %+v", r.Configured.Issues)
			}
			text := strings.Join(r.Lines(), "\n")
			if strings.Contains(text, ": .\n") || strings.HasSuffix(strings.TrimSpace(text), "configuration.") && r.Reason != "" {
				t.Fatalf("missing text:\n%s", text)
			}
		})
	}
}

func TestStoppedWSL(t *testing.T) {
	c := checker(t.TempDir())
	r := c.Check(service.Snapshot{State: "stopped", Distro: "Ubuntu", NetworkMode: "unknown"})
	if r.Status != "not-running" || r.Effective != "unknown" || !strings.Contains(r.Notes()[0], "next time") {
		t.Fatalf("%+v", r)
	}
	r = c.Check(service.Snapshot{State: "stopped", Distro: "Ubuntu", OthersRunning: true})
	if !strings.Contains(r.Notes()[0], "wsl --shutdown") {
		t.Fatalf("%q", r.Notes())
	}
}

func TestUnreadableIsNotUnset(t *testing.T) {
	dir := t.TempDir()
	started := time.Now()
	state := func(c *Checker) Report { return c.Check(running("nat", started)) }
	if r := state(checker(dir)); r.Configured.State != "missing" || r.Status != "match" {
		t.Fatalf("missing file: %+v", r)
	}
	// An unreachable profile also reports "not found" for the file.
	if r := state(checker(filepath.Join(dir, "gone"))); r.Configured.State != "unreadable" || r.Status != "unknown" {
		t.Fatalf("missing profile: %+v", r)
	}
	c := checker(dir)
	c.Profile = func() (string, error) { return "", errors.New("no profile") }
	if r := state(c); r.Configured.State != "unreadable" || r.Configured.Error != "no profile" {
		t.Fatalf("profile error: %+v", r)
	}
	if err := os.WriteFile(filepath.Join(dir, ".wslconfig"), []byte("[\x00w\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	if r := state(checker(dir)); r.Configured.State != "unreadable" || r.Status != "unknown" {
		t.Fatalf("encoding: %+v", r)
	}
}

func TestStuckProfileTimesOutOnce(t *testing.T) {
	release := make(chan struct{})
	calls := make(chan struct{}, 10)
	dir := t.TempDir()
	c := checker(dir)
	c.timeout = 10 * time.Millisecond
	c.Profile = func() (string, error) { calls <- struct{}{}; <-release; return dir, nil }
	for range 3 {
		if got := c.configured(); got.State != "unreadable" {
			t.Fatalf("%+v", got)
		}
	}
	if len(calls) != 1 {
		t.Fatalf("%d reads started", len(calls))
	}
	c.fileMu.Lock()
	pending := c.pending
	c.fileMu.Unlock()
	close(release)
	<-pending.done
	c.timeout = 10 * time.Second
	if got := c.configured(); got.State != "missing" {
		t.Fatalf("did not recover: %+v", got)
	}
}

func TestWSLVersionIsCached(t *testing.T) {
	calls := 0
	c := checker(t.TempDir())
	c.WSLVersion = func(context.Context) (string, error) { calls++; return "2.4.11.0", nil }
	for range 3 {
		if v := c.wslVersion(); v.Value != "2.4.11.0" {
			t.Fatalf("%+v", v)
		}
	}
	if calls != 1 {
		t.Fatalf("%d calls", calls)
	}
}

func TestInferredModeIsMarked(t *testing.T) {
	s := running("nat", time.Now())
	s.ModeInferred = true
	if r := checker(t.TempDir()).Check(s); !r.Inferred || !strings.Contains(r.Lines()[1], "inferred") {
		t.Fatalf("%+v", r)
	}
}

func TestUnfinishedSwitchIsReported(t *testing.T) {
	dir := t.TempDir()
	c := &Checker{Profile: func() (string, error) { return dir, nil }, WSLVersion: func(context.Context) (string, error) { return "2.4.11", nil }}
	if err := os.Mkdir(filepath.Join(dir, ".wslpp"), 0700); err != nil {
		t.Fatal(err)
	}
	for phase, want := range map[string]bool{"": false, "changing": true, "restoring": true, "waiting": false, "done": false, "restored": false} {
		if phase != "" {
			os.WriteFile(filepath.Join(dir, ".wslpp", "network-switch.json"), []byte(`{"phase":"`+phase+`"}`), 0600)
		} else {
			os.Remove(filepath.Join(dir, ".wslpp", "network-switch.json"))
		}
		r := c.Check(service.Snapshot{State: "stopped"})
		if r.Configured.SwitchUnfinished != want || strings.Contains(strings.Join(r.Notes(), "\n"), "network restore") != want {
			t.Errorf("%q: %+v %v", phase, r.Configured, r.Notes())
		}
	}
}

func TestMirroredProblem(t *testing.T) {
	for _, tc := range []struct{ windows, wsl, want string }{
		{"10.0.22621", "2.0.9.0", ""}, {"10.0.26100", "2.4.11", ""},
		{"10.0.19045", "2.4.11", "Windows 11"}, {"10.0.26100", "2.0.8", "wsl --update"}, {"", "2.4.11", "Windows version"}, {"10.0.26100", "", "WSL version"},
	} {
		got := Report{Windows: Value{Value: tc.windows}, WSL: Value{Value: tc.wsl}}.MirroredProblem()
		if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}

// Seconds after WSL started, the file time alone proves nothing, but the record
// of the switch does.
func TestRecordTellsThatARestartIsNeeded(t *testing.T) {
	now := time.Now()
	const file = "[wsl2]\nnetworkingMode=mirrored\n"
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(file)))
	for _, tc := range []struct {
		name, record, mode string
		saved              time.Duration // relative to the start of WSL
		reason             string
	}{
		{"set --no-restart", `{"phase":"waiting","afterSHA256":"` + sum + `"}`, "nat", 5 * time.Second, "restart-needed"},
		{"restore --no-restart", `{"phase":"restored","beforeSHA256":"` + sum + `"}`, "nat", 5 * time.Second, "restart-needed"},
		{"restarted since", `{"phase":"waiting","afterSHA256":"` + sum + `"}`, "nat", -5 * time.Second, "other"},
		{"edited since", `{"phase":"waiting","afterSHA256":"other"}`, "nat", 5 * time.Second, "other"},
		{"edited long after the start", `{"phase":"waiting","afterSHA256":"other"}`, "nat", time.Hour, "restart-needed"},
		{"switched with a restart", `{"phase":"done","afterSHA256":"` + sum + `"}`, "nat", 5 * time.Second, "other"},
		{"restored, but edited since", `{"phase":"restored","beforeSHA256":"","afterSHA256":"` + sum + `"}`, "nat", 5 * time.Second, "other"},
		{"no record", "", "nat", 5 * time.Second, "other"},
		{"no record, long after the start", "", "nat", time.Hour, "restart-needed"},
		{"damaged record", "{", "nat", 5 * time.Second, "other"},
		{"in use already", `{"phase":"waiting","afterSHA256":"` + sum + `"}`, "mirrored", 5 * time.Second, ""},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, ".wslconfig")
		if err := errors.Join(os.WriteFile(path, []byte(file), 0600), os.Mkdir(filepath.Join(dir, ".wslpp"), 0700)); err != nil {
			t.Fatal(err)
		}
		if tc.record != "" {
			if err := os.WriteFile(filepath.Join(dir, ".wslpp", "network-switch.json"), []byte(tc.record), 0600); err != nil {
				t.Fatal(err)
			}
		}
		started := now.Add(-2 * time.Hour)
		if err := os.Chtimes(path, now, started.Add(tc.saved)); err != nil {
			t.Fatal(err)
		}
		r := checker(dir).Check(running(tc.mode, started))
		if r.Reason != tc.reason || tc.reason == "restart-needed" && !strings.Contains(strings.Join(r.Notes(), "\n"), "wsl --shutdown") {
			t.Errorf("%s: %s %q %q", tc.name, r.Status, r.Reason, r.Notes())
		}
	}
}
