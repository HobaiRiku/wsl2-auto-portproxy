//go:build !windows

package proxy

import (
	"errors"
	"net"
	"runtime"
	"syscall"
)

// wslpp ships for Windows only; this keeps development builds and tests on
// Linux and macOS running the same UDP code.
const (
	errNoFamily  = syscall.EAFNOSUPPORT
	errNoAddress = syscall.EADDRNOTAVAIL
)

var controlFormat = map[string]controlLayout{
	"linux":  {lenSize: 8, align: 8, kind: 50},
	"darwin": {lenSize: 4, align: 4, kind: 46},
}[runtime.GOOS]
var recvPktinfo = map[string]int{"linux": 49, "darwin": 61}[runtime.GOOS]

func enablePktinfo(conn *net.UDPConn) error {
	if recvPktinfo == 0 {
		return errors.ErrUnsupported
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var result error
	if err := raw.Control(func(fd uintptr) {
		result = syscall.SetsockoptInt(int(fd), ipv6Level, recvPktinfo, 1)
	}); err != nil {
		return err
	}
	return result
}
