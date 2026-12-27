//go:build !windows

package windowsservice

func escapeArg(s string) string { return s }
