package windowsservice

import "syscall"

func escapeArg(s string) string { return syscall.EscapeArg(s) }
