package netswitch

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/windowsservice"
)

func TestSystemWSLRefusesAdministratorRights(t *testing.T) {
	elevated, err := windowsservice.Elevated()
	if err != nil {
		t.Fatal(err)
	}
	if !elevated {
		t.Skip("needs an elevated test process")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, args := range [][]string{{"--version"}, {"--list", "--running", "--quiet"}} {
		stdout, stderr, err := SystemWSL(ctx, args...)
		if err == nil || !strings.Contains(err.Error(), "standard user rights") || stdout+stderr != "" {
			t.Errorf("%q: %q %q %v", args, stdout, stderr, err)
		}
	}
	if _, err := Version(ctx, SystemWSL); err == nil || !strings.Contains(err.Error(), "standard user rights") {
		t.Errorf("version: %v", err)
	}
}
