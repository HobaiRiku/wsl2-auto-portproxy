package windowsservice

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestUpdateFailureRecovery(t *testing.T) {
	for _, tc := range []struct {
		failed string
		calls  []string
	}{
		{"", []string{"stop", "backup", "replace", "start", "healthy", "cleanup"}},
		{"stop", []string{"stop"}},
		{"backup", []string{"stop", "backup", "start"}},
		{"replace", []string{"stop", "backup", "replace", "restore", "start"}},
		{"start", []string{"stop", "backup", "replace", "start", "stop", "restore", "start"}},
		{"healthy", []string{"stop", "backup", "replace", "start", "healthy", "stop", "restore", "start"}},
	} {
		t.Run(tc.failed, func(t *testing.T) {
			var calls []string
			failed := false
			operation := func(name string) func() error {
				return func() error {
					calls = append(calls, name)
					if !failed && name == tc.failed {
						failed = true
						return errors.New("injected failure")
					}
					return nil
				}
			}
			err := updateBinary(updateOperations{stop: operation("stop"), start: operation("start"), backup: operation("backup"), replace: operation("replace"), restore: operation("restore"), healthy: operation("healthy"), cleanup: func() { calls = append(calls, "cleanup") }})
			if (err != nil) != (tc.failed != "") || !reflect.DeepEqual(calls, tc.calls) {
				t.Fatalf("calls %v, err %v", calls, err)
			}
		})
	}
}
func TestUpdateReportsRollbackFailure(t *testing.T) {
	ok := func() error { return nil }
	failure := errors.New("restore denied")
	err := updateBinary(updateOperations{stop: ok, start: ok, backup: ok, replace: ok, restore: func() error { return failure }, healthy: func() error { return errors.New("unhealthy") }, cleanup: func() { t.Fatal("cleaned unsuccessful update") }})
	if !errors.Is(err, failure) {
		t.Fatal("lost rollback failure:", err)
	}
}

func TestDiscoveryProblem(t *testing.T) {
	for _, tc := range []struct{ name, first, later, want string }{
		{"scanned", `{"wsl":{"lastScan":"2026-01-02T03:04:05Z"}}`, "", ""},
		{"recovers", `{"wsl":{"error":"starting"}}`, `{"wsl":{"lastScan":"2026-01-02T03:04:05Z"}}`, ""},
		{"fails", `{"wsl":{"error":"cannot run WSL"}}`, "", "cannot run WSL"},
		{"fails after a scan", `{"wsl":{"error":"cannot run WSL","lastScan":"2026-01-02T03:04:05Z"}}`, "", "cannot run WSL"},
		{"fails with advice", `{"wsl":{"error":"no answer","hint":"restart WSL"}}`, "", "no answer\nrestart WSL"},
		{"no result", `{"wsl":{}}`, "", "no scan has finished yet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/api/status" {
					t.Errorf("path %s", r.URL.Path)
				}
				if calls > 1 && tc.later != "" {
					io.WriteString(w, tc.later)
					return
				}
				io.WriteString(w, tc.first)
			}))
			defer server.Close()
			got := ""
			if err := discoveryProblem(server.URL, 200*time.Millisecond, 10*time.Millisecond); err != nil {
				got = err.Error()
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUpdateOfTheSameVersionRepairsAStoppedInstance(t *testing.T) {
	for _, tc := range []struct {
		name, fail string
		serving    bool
		calls      []string
	}{
		{"running", "", true, nil},
		{"not running", "", false, []string{"stop", "register", "start"}},
		{"cannot stop", "stop", false, []string{"stop"}},
		{"cannot register", "register", false, []string{"stop", "register"}},
		{"cannot start", "start", false, []string{"stop", "register", "start"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			step := func(name string) func() error {
				return func() error {
					calls = append(calls, name)
					if name == tc.fail {
						return errors.New("injected failure")
					}
					return nil
				}
			}
			repaired, err := repairInstance(func() (bool, error) { return tc.serving, nil }, step("stop"), step("register"), step("start"))
			if !reflect.DeepEqual(calls, tc.calls) || (err != nil) != (tc.fail != "") || repaired != (!tc.serving && tc.fail == "") {
				t.Errorf("calls %v, repaired %v, err %v", calls, repaired, err)
			}
		})
	}
}
