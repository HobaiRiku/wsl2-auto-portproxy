//go:build !windows

package windowsservice

// CheckOwner has nothing to check: wslpp can only be installed on Windows.
func CheckOwner() error { return nil }
