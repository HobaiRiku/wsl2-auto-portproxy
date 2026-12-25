package windowsservice

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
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
