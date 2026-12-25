package proxy

import (
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	errNoFamily  = windows.WSAEAFNOSUPPORT
	errNoAddress = windows.WSAEADDRNOTAVAIL
)

// WSACMSGHDR starts with a SIZE_T and is aligned to it.
var controlFormat = controlLayout{lenSize: int(unsafe.Sizeof(uintptr(0))), align: int(unsafe.Sizeof(uintptr(0))), kind: windows.IPV6_PKTINFO}

func enablePktinfo(conn *net.UDPConn) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var result error
	if err := raw.Control(func(fd uintptr) {
		result = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IPV6, windows.IPV6_PKTINFO, 1)
	}); err != nil {
		return err
	}
	return result
}
