package proxy

import (
	"encoding/binary"
	"net/netip"
)

// pktinfo is the content of an IPV6_PKTINFO control message (RFC 3542): the
// local address a datagram arrived on, or the source address of a reply.
type pktinfo struct {
	addr    netip.Addr
	ifindex uint32
}

func (p pktinfo) valid() bool { return p.addr.IsValid() }

// key separates sessions of one client port that uses two of our addresses.
func (p pktinfo) key() string {
	if !p.valid() {
		return ""
	}
	return "|" + p.addr.String()
}

// controlLayout describes the OS-specific control message header: a length of
// lenSize bytes, then a 32-bit level and type. Data and messages are aligned.
type controlLayout struct {
	lenSize int
	align   int
	kind    uint32
}

const (
	ipv6Level       = 41 // IPPROTO_IPV6
	in6PktinfoBytes = 20
)

func (l controlLayout) round(n int) int { return (n + l.align - 1) / l.align * l.align }
func (l controlLayout) header() int     { return l.round(l.lenSize + 8) }

func (l controlLayout) parse(data []byte) pktinfo {
	order := binary.NativeEndian
	for len(data) >= l.header() {
		size := int(order.Uint32(data)) // both supported layouts are little-endian
		if size < l.header() || size > len(data) {
			break
		}
		if order.Uint32(data[l.lenSize:]) == ipv6Level && order.Uint32(data[l.lenSize+4:]) == l.kind && size >= l.header()+in6PktinfoBytes {
			body := data[l.header():]
			info := pktinfo{addr: netip.AddrFrom16([16]byte(body[:16]))}
			// A multicast destination cannot be a source address.
			if info.addr.IsMulticast() || info.addr.IsUnspecified() {
				return pktinfo{}
			}
			// Only link-local sources need the interface; pinning it for
			// others would override routing.
			if info.addr.IsLinkLocalUnicast() {
				info.ifindex = order.Uint32(body[16:])
			}
			return info
		}
		data = data[min(l.round(size), len(data)):]
	}
	return pktinfo{}
}
func (l controlLayout) build(info pktinfo) []byte {
	order := binary.NativeEndian
	size := l.header() + in6PktinfoBytes
	out := make([]byte, l.round(size))
	order.PutUint32(out, uint32(size))
	order.PutUint32(out[l.lenSize:], ipv6Level)
	order.PutUint32(out[l.lenSize+4:], l.kind)
	addr := info.addr.As16()
	copy(out[l.header():], addr[:])
	order.PutUint32(out[l.header()+16:], info.ifindex)
	return out
}
