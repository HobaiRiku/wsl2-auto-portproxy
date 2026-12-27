//go:build !windows

package netmode

import "errors"

var errUnsupported = errors.New("only available on Windows")

func windowsVersion() (string, error) { return "", errUnsupported }
func userProfile() (string, error)    { return "", errUnsupported }
func ipv6Disabled() string            { return "unknown" }
