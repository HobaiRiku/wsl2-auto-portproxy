package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestNothingRunsAsAdministrator(t *testing.T) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("injected failure")
	for _, tc := range []struct {
		name     string
		elevated bool
		err      error
		started  bool
	}{
		{"standard user", false, nil, true},
		{"administrator", true, nil, false},
		{"unknown", false, failure, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "started")
			elevated := func() (bool, error) { return tc.elevated, tc.err }
			_, _, err := runStandard(context.Background(), elevated, filepath.Join(system, "cmd.exe"), []string{"/d", "/c", "mkdir", marker}, os.Environ())
			if errors.Is(err, errStandardRights) == tc.started || tc.err != nil && !errors.Is(err, tc.err) {
				t.Fatalf("got %v", err)
			}
			if _, err := os.Stat(marker); (err == nil) != tc.started {
				t.Fatalf("started: %v", err)
			}
		})
	}
}

// Windows itself decides here, so this also covers accounts without UAC.
func TestProcessElevatedMatchesWindows(t *testing.T) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	got, err := processElevated()
	if err != nil {
		t.Fatal(err)
	}
	if token.IsElevated() && !got {
		t.Fatal("an elevated process was taken for a standard user")
	}
}

func TestAdministrativeGroups(t *testing.T) {
	for sid, want := range map[string]bool{
		"S-1-5-32-544": true, "S-1-5-32-551": true, "S-1-5-114": true, "S-1-5-21-1-2-3-512": true,
		"S-1-5-32-545": false, "S-1-5-11": false, "S-1-5-21-1-2-3-513": false, "S-1-5-21-1-2-3-1001": false,
	} {
		if got := administrative(sid); got != want {
			t.Errorf("%s: %v", sid, got)
		}
	}
}
