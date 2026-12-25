package windowsservice

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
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
