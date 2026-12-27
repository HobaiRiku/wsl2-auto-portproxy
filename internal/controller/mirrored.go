package controller

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/reachability"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

// mirroredChoice holds two behaviors that were decided for mirrored mode.
type mirroredChoice struct {
	// Open the port mappings in the config without asking again. They were
	// written for NAT mode, where they were open too.
	Open bool
	// LoopbackTargets allows mappings to services that only listen on
	// 127.0.0.1, which NAT mode cannot reach.
	LoopbackTargets bool
}

var ownerChoice = mirroredChoice{Open: true, LoopbackTargets: false}

const mirroredTarget = "127.0.0.1" // Windows cannot reach WSL at ::1

// MaxDatagram is the largest UDP payload that was seen to pass between Windows
// and WSL over loopback in mirrored mode. Larger ones are lost without an error.
const MaxDatagram = 1472

// Mapping is one port mapping in mirrored mode. State is forwarded, partial or
// blocked like in NAT mode, or why the mapping is not opened:
//
//   - set by the config: same-number, reserved, chained, management,
//     udp-disabled, ignored, off
//   - ignored-port: listed in ignoredPorts, so Windows may use it too
//   - depending on WSL: ports-unreadable, not-listening, loopback-only, no-ipv4
//   - depending on Windows: owners-unreadable, conflict
type Mapping struct {
	Protocol string               `json:"protocol"`
	Port     int64                `json:"port"`
	WSLPort  int64                `json:"wslPort"`
	State    string               `json:"state"`
	Owners   []reachability.Owner `json:"owners"`
}

func mappingsOf(c config.Config, protocol string) (mappings []config.PortProxy, ignore []int64) {
	if protocol == "udp" {
		return c.Predefined.Udp, c.Ignore.Udp
	}
	return c.Predefined.Tcp, c.Ignore.Tcp
}

// RefusedInMirrored tells why the config alone keeps a mapping from being
// opened in mirrored mode, or nothing.
func RefusedInMirrored(c config.Config, protocol string, m config.PortProxy) string {
	return refused(c, protocol, m, 0, ownerChoice)
}

func refused(c config.Config, protocol string, m config.PortProxy, managementPort int, choice mirroredChoice) string {
	mappings, ignore := mappingsOf(c, protocol)
	for _, rule := range []struct {
		state   string
		applies bool
	}{
		// WSL has the port on Windows as well, so it is reachable without wslpp.
		{"same-number", m.Local == m.Remote},
		{"udp-disabled", protocol == "udp" && !c.UDPEnabled},
		{"reserved", reachability.Reserved(protocol, m.Remote)},
		{"management", protocol == "tcp" && managementPort != 0 && m.Remote == int64(managementPort)},
		// wslpp would connect to itself. Same-number mappings are never opened,
		// so their ports still belong to WSL.
		{"chained", slices.ContainsFunc(mappings, func(o config.PortProxy) bool { return o.Local == m.Remote && o.Local != o.Remote })},
		{"ignored", slices.Contains(ignore, m.Remote)},
		{"off", !choice.Open},
	} {
		if rule.applies {
			return rule.state
		}
	}
	return ""
}

// planMirrored opens port mappings only. All other ports are reachable without
// wslpp, and a proxy could not listen on them anyway.
func planMirrored(c config.Config, s service.Snapshot, ignoredPorts []int64, managementPort int, choice mirroredChoice) ([]Route, []Mapping) {
	routes, out := []Route{}, []Mapping{}
	for _, protocol := range []string{"tcp", "udp"} {
		mappings, _ := mappingsOf(c, protocol)
		for _, m := range mappings {
			state := refused(c, protocol, m, managementPort, choice)
			if state == "" && slices.Contains(ignoredPorts, m.Remote) {
				state = "ignored-port"
			}
			owners := reachability.OwnersOf(protocol, m.Remote, s.Host.Listeners)
			if state == "" {
				state = targetState(s, protocol, m.Remote, owners, choice)
			}
			out = append(out, Mapping{Protocol: protocol, Port: m.Local, WSLPort: m.Remote, State: state, Owners: owners})
			if state != "forwarded" {
				continue
			}
			for _, host := range c.ListenAddress.Hosts() {
				routes = append(routes, Route{
					Distro: s.Distro, Protocol: protocol, Host: host, IP: mirroredTarget, Mirrored: true, Remote: m.Remote, Local: m.Local,
					Listen: net.JoinHostPort(host, strconv.FormatInt(m.Local, 10)), Target: net.JoinHostPort(mirroredTarget, strconv.FormatInt(m.Remote, 10)),
					Max: c.MaxConnections, Idle: time.Duration(c.UDPIdleSeconds) * time.Second,
				})
			}
		}
	}
	slices.SortFunc(out, func(a, b Mapping) int {
		return cmp.Or(strings.Compare(a.Protocol, b.Protocol), cmp.Compare(a.Port, b.Port))
	})
	return routes, out
}

// targetState decides whether 127.0.0.1 at this port is certainly the WSL
// service that the mapping means. In doubt, the answer is no.
func targetState(s service.Snapshot, protocol string, port int64, owners []reachability.Owner, choice mirroredChoice) string {
	addresses := reachability.AddressesOf(s, protocol, port)
	// A listener on 127.0.0.1 gets the connection even beside a wildcard one.
	local := slices.ContainsFunc(addresses, func(a reachability.Address) bool { return a.Address == mirroredTarget })
	wildcard := slices.ContainsFunc(addresses, func(a reachability.Address) bool {
		return a.Scope == "wildcard" && (a.Family == "ipv4" || a.Family == "dual")
	})
	onlyLoopback := !slices.ContainsFunc(addresses, func(a reachability.Address) bool { return a.Scope != "loopback" })
	for _, rule := range []struct {
		state   string
		applies bool
	}{
		{"ports-unreadable", s.ListenersError != ""},
		{"not-listening", len(addresses) == 0},
		{"loopback-only", !choice.LoopbackTargets && (local || onlyLoopback)},
		{"no-ipv4", !wildcard && !local},
		{"owners-unreadable", s.Host.ListenersError != ""},
		{"conflict", len(owners) > 0},
	} {
		if rule.applies {
			return rule.state
		}
	}
	return "forwarded"
}

// targetCheck looks again right before a connection. A Windows program may have
// taken the port since the last scan, and might be meant for this PC only.
func (c *Controller) targetCheck(protocol string, port int64) func() error {
	return func() error {
		pids, err := c.holders(protocol, port)
		if err != nil {
			return fmt.Errorf("not connected, because the Windows programs using port %d could not be read: %w", port, err)
		}
		if len(pids) > 0 {
			return errors.New("not connected, because a Windows program (PID " + strconv.FormatUint(uint64(pids[0]), 10) + ") now uses port " + strconv.FormatInt(port, 10) + " instead of WSL")
		}
		return nil
	}
}

func (c *Controller) pauseLocked() {
	for _, entry := range c.resources {
		if entry.proxy != nil {
			entry.proxy.SetPaused(true)
		}
	}
}
