//go:build !windows

package netswitch

import (
	"errors"
	"os/exec"
)

func wslPath() (string, error) { return "", errors.New("only available on Windows") }
func withoutWindow(*exec.Cmd)  {}
