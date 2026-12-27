//go:build !windows

package service

import (
	"context"
	"os/exec"
)

func runWSL(ctx context.Context, args, env []string) (stdout, stderr []byte, err error) {
	return output(exec.CommandContext(ctx, "wsl.exe", args...), env)
}
