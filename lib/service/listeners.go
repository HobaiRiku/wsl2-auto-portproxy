package service

import (
	"encoding/binary"
	"errors"
	"net/netip"
)

// Host is the Windows side of mirrored networking. A non-empty error means
// that list is incomplete, which is not the same as empty.
type Host struct {
	Listeners      []WindowsListener
	ListenersError string
	Addresses      []netip.Addr
	AddressesError string
}

// WindowsListener is one row of the Windows TCP listener or UDP endpoint table.
type WindowsListener struct {
	Protocol string
	Address  netip.Addr
	Port     int64
	PID      uint32
	Process  string // executable name, empty when unknown
}

// tableLayout holds the field offsets of an iphlpapi OWNER_PID row. Tables are
// a DWORD row count followed by the rows.
type tableLayout struct {
	protocol                              string
	addressSize, address, port, pid, size int
}

var (
	tcp4Layout = tableLayout{protocol: "tcp", addressSize: 4, address: 4, port: 8, pid: 20, size: 24}
	tcp6Layout = tableLayout{protocol: "tcp", addressSize: 16, address: 0, port: 20, pid: 52, size: 56}
	udp4Layout = tableLayout{protocol: "udp", addressSize: 4, address: 0, port: 4, pid: 8, size: 12}
	udp6Layout = tableLayout{protocol: "udp", addressSize: 16, address: 0, port: 20, pid: 24, size: 28}
)

func (l tableLayout) parse(table []byte) ([]WindowsListener, error) {
	if len(table) < 4 {
		return nil, errors.New("truncated Windows listener table")
	}
	count := int(binary.LittleEndian.Uint32(table))
	rows := table[4:]
	if count > len(rows)/l.size {
		return nil, errors.New("truncated Windows listener table")
	}
	out := make([]WindowsListener, 0, count)
	for i := range count {
		row := rows[i*l.size:]
		address, _ := netip.AddrFromSlice(row[l.address : l.address+l.addressSize])
		out = append(out, WindowsListener{
			Protocol: l.protocol,
			Address:  address,
			Port:     int64(binary.BigEndian.Uint16(row[l.port:])), // network byte order
			PID:      binary.LittleEndian.Uint32(row[l.pid:]),
		})
	}
	return out, nil
}
