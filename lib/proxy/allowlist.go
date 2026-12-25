package proxy

import "net"

func cloneNets(nets []*net.IPNet) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(nets))
	for _, n := range nets {
		if n != nil {
			out = append(out, &net.IPNet{IP: append(net.IP(nil), n.IP...), Mask: append(net.IPMask(nil), n.Mask...)})
		}
	}
	return out
}
func peerIP(peer net.Addr) net.IP {
	switch a := peer.(type) {
	case *net.TCPAddr:
		return a.IP
	case *net.UDPAddr:
		return a.IP
	}
	return nil
}

// allowedBy treats IPv4-mapped clients and rules as IPv4. IPv4 rules never
// match other IPv6 clients, and IPv6 rules such as ::/0 never match IPv4.
func allowedBy(nets []*net.IPNet, restricted bool, peer net.Addr) bool {
	if !restricted {
		return true
	}
	// Zones are left out: a rule for fe80::1 matches it on every interface.
	ip := peerIP(peer)
	if ip.IsLoopback() {
		return true
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
