package netswitch

import (
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

// wslPath does not search the PATH, where another program could be first.
func wslPath() (string, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	return filepath.Join(system, "wsl.exe"), nil
}

// withoutWindow also keeps Ctrl+C from reaching wsl.exe, so that a shutdown is
// not cut short halfway.
func withoutWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
