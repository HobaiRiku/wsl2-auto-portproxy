package ports

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
)

// Change is an edited config with every difference spelled out. Without
// differences the config already does what was asked.
type Change struct {
	Config   config.Config
	Changes  []string
	Warnings []string
}

func copyConfig(c config.Config) (config.Config, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return config.Config{}, err
	}
	return config.Parse(data)
}

// fields returns the parts of a config that belong to one protocol.
func fields(c *config.Config, protocol string) (mappings *[]config.PortProxy, ignore *[]int64, allow *map[int64][]*net.IPNet) {
	if protocol == "udp" {
		return &c.Predefined.Udp, &c.Ignore.Udp, &c.Allowlist.Udp
	}
	return &c.Predefined.Tcp, &c.Ignore.Tcp, &c.Allowlist.Tcp
}

// AllowConfig opens a forwarded port to the given sources, or to everyone when
// there are none. port is the Windows port.
func AllowConfig(c config.Config, protocol string, port int64, sources []string) (Change, error) {
	next, err := copyConfig(c)
	if err != nil {
		return Change{}, err
	}
	if protocol == "udp" && !next.UDPEnabled {
		return Change{}, errors.New("UDP forwarding is off; turning on udpEnabled would also forward other UDP ports, so change that setting yourself first")
	}
	out := Change{}
	mappings, ignore, allow := fields(&next, protocol)
	remote, mapped, taken := port, false, false
	for _, m := range *mappings {
		if m.Local == port {
			remote, mapped = m.Remote, true
		}
		taken = taken || m.Remote == port
	}
	if !mapped && (next.OnlyPredefined || taken) {
		*mappings = append(*mappings, config.PortProxy{Local: port, Remote: port})
		out.Changes = append(out.Changes, fmt.Sprintf("add %q to predefined.%s", fmt.Sprintf("%d:%d", port, port), protocol))
	}
	if slices.Contains(*ignore, remote) {
		*ignore = slices.DeleteFunc(*ignore, func(p int64) bool { return p == remote })
		out.Changes = append(out.Changes, fmt.Sprintf("remove WSL port %d from ignore.%s", remote, protocol))
		for _, m := range *mappings {
			if m.Remote == remote && m.Local != port {
				out.Warnings = append(out.Warnings, fmt.Sprintf("Windows port %d also maps to WSL port %d and will be forwarded again, with its own allowlist.", m.Local, remote))
			}
		}
	}
	current, limited := allowlist(next, protocol, port)
	if len(sources) == 0 && limited {
		delete(*allow, port)
		out.Changes = append(out.Changes, fmt.Sprintf("remove the allowlist.%s entry for port %d, so every source may connect", protocol, port))
	}
	if len(sources) > 0 && !(limited && slices.Equal(current, sources)) {
		nets, err := networks(sources)
		if err != nil {
			return Change{}, err
		}
		if *allow == nil {
			*allow = map[int64][]*net.IPNet{}
		}
		(*allow)[port] = nets
		out.Changes = append(out.Changes, fmt.Sprintf("set allowlist.%s for port %d to %s", protocol, port, strings.Join(sources, ", ")))
	}
	out.Config = next
	return out, nil
}

// RevokeConfig limits a forwarded port to this PC.
func RevokeConfig(c config.Config, protocol string, port int64) (Change, error) {
	next, err := copyConfig(c)
	if err != nil {
		return Change{}, err
	}
	out := Change{}
	_, _, allow := fields(&next, protocol)
	if current, limited := allowlist(next, protocol, port); !limited || len(current) > 0 {
		if *allow == nil {
			*allow = map[int64][]*net.IPNet{}
		}
		(*allow)[port] = []*net.IPNet{}
		out.Changes = append(out.Changes, fmt.Sprintf("set allowlist.%s for port %d to an empty list, so only this PC may connect", protocol, port))
	}
	out.Config = next
	return out, nil
}

func networks(sources []string) ([]*net.IPNet, error) {
	out := make([]*net.IPNet, 0, len(sources))
	for _, source := range sources {
		prefix, err := netip.ParsePrefix(source)
		if err != nil {
			addr, err := netip.ParseAddr(source)
			if err != nil {
				return nil, err
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		out = append(out, &net.IPNet{IP: prefix.Addr().AsSlice(), Mask: net.CIDRMask(prefix.Bits(), prefix.Addr().BitLen())})
	}
	return out, nil
}
