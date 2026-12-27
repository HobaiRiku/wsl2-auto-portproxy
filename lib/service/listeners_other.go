//go:build !windows

package service

// ReadHost only works on Windows.
func ReadHost() Host {
	const unsupported = "only available on Windows"
	return Host{ListenersError: unsupported, AddressesError: unsupported}
}
