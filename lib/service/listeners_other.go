//go:build !windows

package service

import "errors"

// Holders only works on Windows.
func Holders(string, int64) ([]uint32, error) { return nil, errors.New("only available on Windows") }

// ReadHost only works on Windows.
func ReadHost() Host {
	const unsupported = "only available on Windows"
	return Host{ListenersError: unsupported, AddressesError: unsupported}
}
