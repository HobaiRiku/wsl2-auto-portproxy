package service

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// New code must use Command for WSL, which checks the rights of wslpp first.
func TestOnlyKnownFilesStartPrograms(t *testing.T) {
	allowed := []string{
		"internal/hvfirewall/run_windows.go",      // PowerShell
		"internal/windowsservice/task_windows.go", // schtasks and netsh
		"lib/service/exec_other.go",
		"lib/service/exec_windows.go",
	}
	const root = "../.."
	found := []string{}
	for _, dir := range []string{"cmd", "internal", "lib"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.Contains(string(data), "exec.Command") || strings.Contains(string(data), "os.StartProcess") {
				name, _ := filepath.Rel(root, path)
				found = append(found, filepath.ToSlash(name))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(found, allowed) {
		t.Errorf("programs are started in %q, expected only %q", found, allowed)
	}
}
