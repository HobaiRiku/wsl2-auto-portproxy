//go:build !windows

package hvfirewall

import "context"

func runPowerShell(context.Context, string, []byte) ([]byte, error) { return nil, ErrUnsupported }
