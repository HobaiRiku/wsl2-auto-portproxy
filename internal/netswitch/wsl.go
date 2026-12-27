package netswitch

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

// WSL runs wsl.exe and returns what it printed. The context is the only limit
// on how long it takes.
type WSL func(ctx context.Context, args ...string) (stdout, stderr string, err error)

// SystemWSL runs the wsl.exe of Windows.
func SystemWSL(ctx context.Context, args ...string) (stdout, stderr string, err error) {
	path, err := wslPath()
	if err != nil {
		return "", "", err
	}
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), "WSL_UTF8=1")
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &out, &errOut, time.Second
	withoutWindow(cmd)
	err = cmd.Run()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return service.DecodeOutput(out.Bytes()), service.DecodeOutput(errOut.Bytes()), err
}

const (
	listTimeout = 15 * time.Second
	scanTimeout = 45 * time.Second // a command into a distribution that just started can take half a minute
)

// runner lets the existing scanner use a WSL, with a time limit per command.
type runner struct{ wsl WSL }

func (r runner) Output(ctx context.Context, args ...string) ([]byte, error) {
	limit := listTimeout
	if len(args) > 0 && args[0] == "--distribution" {
		limit = scanTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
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
	return service.Scanner{Runner: runner{wsl}}.Version(ctx)
}
