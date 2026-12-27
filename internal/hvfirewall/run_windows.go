package hvfirewall

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// runPowerShell starts Windows PowerShell by its full path, taken from Windows
// and not from the environment, which the user can change.
func runPowerShell(ctx context.Context, script string, input []byte) ([]byte, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	home := filepath.Join(system, "WindowsPowerShell", "v1.0")
	cmd := exec.CommandContext(ctx, filepath.Join(home, "powershell.exe"), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Dir = system
	cmd.Env = environment(os.Environ(), system)
	cmd.Stdin = bytes.NewReader(input)
	cmd.WaitDelay = time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("reading the firewall timed out: %w", ctx.Err())
	}
	if err != nil {
		return nil, fmt.Errorf("PowerShell: %w", err)
	}
	return []byte(strings.TrimSpace(string(out))), nil
}
