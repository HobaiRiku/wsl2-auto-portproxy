package windowsservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/hvfirewall"
)

func TestRemoveInstalledCleansFirewallRuleAndFiles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files bool
	}{
		{"files present", true},
		{"files already gone", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			d := Deployment{Executable: filepath.Join(dir, "wslpp.exe")}
			record := filepath.Join(dir, "deployment.json")
			if tc.files {
				for _, path := range []string{d.Executable, record} {
					if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			var rules []string
			if err := removeInstalled(d, record, func(program string) { rules = append(rules, program) }); err != nil {
				t.Fatal(err)
			}
			if want := []string{d.Executable}; !reflect.DeepEqual(rules, want) {
				t.Errorf("firewall rules removed for %v, want %v", rules, want)
			}
			for _, path := range []string{d.Executable, record} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("%s left behind: %v", path, err)
				}
			}
		})
	}
}

// blockedInstall makes the program file undeletable on every platform by
// putting a non-empty directory in its place; removing blocker releases it.
func blockedInstall(t *testing.T) (d Deployment, record, blocker string) {
	t.Helper()
	dir := t.TempDir()
	d = Deployment{Executable: filepath.Join(dir, "wslpp.exe")}
	record = filepath.Join(dir, "deployment.json")
	blocker = filepath.Join(d.Executable, "in-use")
	if err := os.Mkdir(d.Executable, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{blocker, record} {
		if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return d, record, blocker
}
func assertGone(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s left behind: %v", path, err)
		}
	}
}
func TestRemoveInstalledKeepsRecordUntilProgramIsRemoved(t *testing.T) {
	delay := removeRetryDelay
	removeRetryDelay = time.Millisecond
	defer func() { removeRetryDelay = delay }()
	d, record, blocker := blockedInstall(t)
	rules := 0
	removeRule := func(string) { rules++ }
	if err := removeInstalled(d, record, removeRule); err == nil {
		t.Fatal("undeletable program file reported as removed")
	}
	if _, err := os.Stat(record); err != nil {
		t.Fatal("deployment record lost, uninstall cannot be retried:", err)
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if err := removeInstalled(d, record, removeRule); err != nil {
		t.Fatal(err)
	}
	assertGone(t, d.Executable, record)
	if rules != 2 {
		t.Errorf("firewall rule removed %d times, want once per attempt", rules)
	}
}
func TestRemoveInstalledWaitsForBrieflyLockedProgram(t *testing.T) {
	d, record, blocker := blockedInstall(t)
	timer := time.AfterFunc(removeRetryDelay/2, func() { os.Remove(blocker) })
	defer timer.Stop()
	if err := removeInstalled(d, record, func(string) {}); err != nil {
		t.Fatal(err)
	}
	assertGone(t, d.Executable, record)
}

func TestFinishUninstallContinuesWhenPortRulesRemain(t *testing.T) {
	for _, tc := range []struct {
		name    string
		reads   []string // rule names per read; "!" fails the read
		removal error
		wants   []string
		absent  []string
	}{
		{"unreadable", []string{"!"}, nil,
			[]string{"could not be read: access denied", "wslpp-tcp-<port> or wslpp-udp-<port>", hvfirewall.ListOwnCommand, "Remove-NetFirewallHyperVRule -Name 'wslpp-tcp-<port>'", "Always give -Name"},
			[]string{"Removed the firewall rule"}},
		{"one of two removed", []string{"wslpp-tcp-8080 wslpp-udp-53", "wslpp-udp-53"}, errors.New("removal failed"),
			[]string{"Removed the firewall rule wslpp-tcp-8080", "could be removed: removal failed", "\n  wslpp-udp-53\n", "-Name 'wslpp-udp-53'", "Always give -Name"},
			[]string{"-Name 'wslpp-tcp-8080'", "<port>'"}},
		{"unreadable after the failed removal", []string{"wslpp-tcp-8080 wslpp-udp-53", "!"}, errors.New("removal failed"),
			[]string{"-Name 'wslpp-tcp-8080'", "-Name 'wslpp-udp-53'"},
			[]string{"Removed the firewall rule"}},
		{"all removed", []string{"wslpp-tcp-8080"}, nil,
			[]string{"Removed the firewall rule wslpp-tcp-8080"},
			[]string{"WARNING"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			d := Deployment{Executable: filepath.Join(dir, "wslpp.exe")}
			record := filepath.Join(dir, "deployment.json")
			for _, path := range []string{d.Executable, record} {
				if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			reads := tc.reads
			run := func(_ context.Context, _ string, input []byte) ([]byte, error) {
				if input != nil { // only the removal has input
					return []byte("{}"), tc.removal
				}
				names := reads[0]
				reads = reads[1:]
				if names == "!" {
					return nil, errors.New("access denied")
				}
				var policy hvfirewall.Policy
				for _, name := range strings.Fields(names) {
					policy.Saved = append(policy.Saved, hvfirewall.Rule{Name: name, Creator: hvfirewall.WSLCreator, Direction: "Inbound"})
				}
				return json.Marshal(policy)
			}
			var out strings.Builder
			programRules := 0
			clean := func() { cleanPortRulesWith(hvfirewall.Manager{Run: run}, &out) }
			if err := finishUninstall(d, record, clean, func(string) { programRules++ }); err != nil {
				t.Fatal(err)
			}
			assertGone(t, d.Executable, record)
			if programRules != 1 || len(reads) != 0 {
				t.Errorf("program rule removed %d times, %d reads left", programRules, len(reads))
			}
			for _, text := range tc.wants {
				if !strings.Contains(out.String(), text) {
					t.Errorf("missing %q in:\n%s", text, out.String())
				}
			}
			for _, text := range tc.absent {
				if strings.Contains(out.String(), text) {
					t.Errorf("unexpected %q in:\n%s", text, out.String())
				}
			}
			// The cmdlet without -Name deletes every rule.
			if strings.Count(out.String(), "Remove-NetFirewallHyperVRule") != strings.Count(out.String(), "Remove-NetFirewallHyperVRule -Name 'wslpp-") {
				t.Errorf("a removal command has no name:\n%s", out.String())
			}
		})
	}
}

// A failed install must not delete rules the user added before it.
func TestInstallRollbackKeepsPortRules(t *testing.T) {
	source, err := os.ReadFile("windows.go")
	if err != nil {
		t.Fatal(err)
	}
	install, _, found := strings.Cut(string(source), "func Control(")
	if !found || strings.Contains(install, "cleanPortRules") || strings.Contains(install, "finishUninstall") {
		t.Error("install must use removeInstalled only")
	}
}
