package netswitch

import (
	"context"
	"fmt"
	"strings"

	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

// WSL runs wsl.exe and returns what it printed. The context is the only limit
// on how long it takes.
type WSL func(ctx context.Context, args ...string) (stdout, stderr string, err error)

// SystemWSL runs the wsl.exe of Windows, and only with standard user rights.
func SystemWSL(ctx context.Context, args ...string) (stdout, stderr string, err error) {
	return service.Command(ctx, args...)
}

// runner lets the scanner use a WSL. The scanner sets the time limits.
type runner struct{ wsl WSL }

func (r runner) Output(ctx context.Context, args ...string) ([]byte, error) {
	stdout, stderr, err := r.wsl(ctx, args...)
	if err != nil {
		return nil, commandError(args[0], stdout, stderr, err)
	}
	return []byte(stdout), nil
}

func commandError(name, stdout, stderr string, err error) error {
	detail := strings.TrimSpace(stderr)
	if detail == "" {
		detail = strings.TrimSpace(stdout)
	}
	if detail == "" {
		return fmt.Errorf("wsl %s: %w", name, err)
	}
	return fmt.Errorf("wsl %s: %w: %s", name, err, detail)
}

// Version reads the WSL version without starting WSL.
func Version(ctx context.Context, wsl WSL) (string, error) {
	return service.Scanner{Runner: runner{wsl}}.Patient().Version(ctx)
}
