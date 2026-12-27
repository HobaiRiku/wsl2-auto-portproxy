package service

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iphlpapi            = windows.NewLazySystemDLL("iphlpapi.dll")
	getExtendedTCPTable = iphlpapi.NewProc("GetExtendedTcpTable")
	getExtendedUDPTable = iphlpapi.NewProc("GetExtendedUdpTable")
)

const (
	tcpTableOwnerPIDListener = 3
	udpTableOwnerPID         = 1
)

// ReadHost lists the Windows listeners and adapter addresses.
func ReadHost() Host {
	var host Host
	listeners, err := windowsListeners()
	host.Listeners = listeners
	if err != nil {
		host.ListenersError = err.Error()
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		host.AddressesError = err.Error()
	}
	for _, a := range addresses {
		prefix, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if ip, ok := netip.AddrFromSlice(prefix.IP); ok {
			host.Addresses = append(host.Addresses, ip.Unmap())
		}
	}
	return host
}

// Holders returns the Windows processes that use a port. It is meant to be
// called before every connection, so it reads no process names.
func Holders(protocol string, port int64) ([]uint32, error) {
	proc, class := getExtendedTCPTable, uintptr(tcpTableOwnerPIDListener)
	layouts := map[uintptr]tableLayout{windows.AF_INET: tcp4Layout, windows.AF_INET6: tcp6Layout}
	if protocol == "udp" {
		proc, class = getExtendedUDPTable, udpTableOwnerPID
		layouts = map[uintptr]tableLayout{windows.AF_INET: udp4Layout, windows.AF_INET6: udp6Layout}
	}
	var out []uint32
	for family, layout := range layouts {
		table, err := readTable(proc, family, class)
		if err != nil {
			return nil, err
		}
		rows, err := layout.parse(table)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.Port == port {
				out = append(out, row.PID)
			}
		}
	}
	return out, nil
}

func windowsListeners() ([]WindowsListener, error) {
	var out []WindowsListener
	var failures []error
	for _, t := range []struct {
		proc   *windows.LazyProc
		family uintptr
		class  uintptr
		layout tableLayout
	}{
		{getExtendedTCPTable, windows.AF_INET, tcpTableOwnerPIDListener, tcp4Layout},
		{getExtendedTCPTable, windows.AF_INET6, tcpTableOwnerPIDListener, tcp6Layout},
		{getExtendedUDPTable, windows.AF_INET, udpTableOwnerPID, udp4Layout},
		{getExtendedUDPTable, windows.AF_INET6, udpTableOwnerPID, udp6Layout},
	} {
		table, err := readTable(t.proc, t.family, t.class)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		rows, err := t.layout.parse(table)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		out = append(out, rows...)
	}
	// Without names the owners are reported as unknown, so this is no failure.
	names := processNames()
	for i := range out {
		out[i].Process = names[out[i].PID]
	}
	return out, errors.Join(failures...)
}

func readTable(proc *windows.LazyProc, family, class uintptr) ([]byte, error) {
	if err := proc.Find(); err != nil {
		return nil, err
	}
	size := uint32(16 << 10)
	// The table can grow between two calls, so leave room and retry.
	for range 5 {
		buffer := make([]byte, size)
		code, _, _ := proc.Call(uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&size)), 0, family, class, 0)
		if code == 0 {
			return buffer, nil
		}
		if err := windows.Errno(code); err != windows.ERROR_INSUFFICIENT_BUFFER {
			return nil, fmt.Errorf("%s: %w", proc.Name, err)
		}
		size += 4 << 10
	}
	return nil, fmt.Errorf("%s: %w", proc.Name, windows.ERROR_INSUFFICIENT_BUFFER)
}

func processNames() map[uint32]string {
	names := map[uint32]string{}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return names
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err := windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		names[entry.ProcessID] = windows.UTF16ToString(entry.ExeFile[:])
	}
	return names
}
