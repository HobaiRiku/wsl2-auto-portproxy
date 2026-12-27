package ports

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/controller"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/hvfirewall"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

// SwitchInput is what is known before the network mode changes.
type SwitchInput struct {
	WSL     service.Snapshot
	Config  *config.Config // nil when it could not be read
	Running bool           // wslpp runs, so it acts on the new mode at once
	Current *Report        // the port list before the switch, if any
}

// SwitchImpact describes what a new network mode means for other devices.
func SwitchImpact(mode string, in SwitchInput) []string {
	impact, known := map[string]func(SwitchInput) []string{Mirrored: toMirrored, NAT: toNAT}[mode]
	if !known {
		return nil
	}
	return impact(in)
}

const indent = "  - "

// planned lists what wslpp forwards in NAT mode for these WSL ports.
func planned(c config.Config, wslPorts []service.Port) []Port {
	s := service.Snapshot{State: "running", NetworkMode: NAT, IP: "127.0.0.1", Ports: wslPorts}
	report := Build(controller.Status{WSL: s, Discovered: controller.Explain(c, s)}, c, hvfirewall.View{}, "", "")
	return slices.DeleteFunc(report.Ports, func(p Port) bool { return p.Access != "everyone" && p.Access != "limited" })
}

func (p Port) label() string {
	text := fmt.Sprintf("%s %d", strings.ToUpper(p.Protocol), p.Port)
	if p.WSLPort != p.Port {
		text += fmt.Sprintf(" (WSL port %d)", p.WSLPort)
	}
	return text
}
func (p Port) who() string {
	if p.Access == "limited" {
		return strings.Join(p.Sources, ", ")
	}
	return "every device"
}

// refusals explain the mappings that end in mirrored mode.
var refusals = map[string]string{
	"reserved":   "Windows keeps this WSL port for itself in mirrored mode; let the service use another one",
	"chained":    "the WSL port is also the Windows port of another mapping",
	"management": "wslpp uses this port itself",
	"off":        "port mappings are off in mirrored mode",
}

func toMirrored(in SwitchInput) []string {
	out := []string{"", "In mirrored mode, wslpp forwards only port mappings to a different number, such as 666:22, and the allowlist applies to those. For every other port, the Hyper-V firewall decides who can connect."}
	if in.Config == nil {
		return append(out, "The wslpp config could not be read, so the ports this affects cannot be listed.")
	}
	if in.WSL.State != "running" || in.WSL.NetworkMode != NAT {
		return append(out, "The ports forwarded now are not known, because WSL is not running in NAT mode or could not be read.")
	}
	ports := planned(*in.Config, in.WSL.Ports)
	if len(ports) == 0 {
		return append(out, "wslpp forwards no port at the moment.")
	}
	var kept, ended []string
	for _, p := range ports {
		reason := controller.RefusedInMirrored(*in.Config, p.Protocol, config.PortProxy{Local: p.Port, Remote: p.WSLPort})
		if reason == "" {
			kept = append(kept, indent+p.label()+", open to "+p.who())
			continue
		}
		out := indent + p.label() + ", open to " + p.who() + " now"
		if note := refusals[reason]; note != "" {
			out += "; " + note
		}
		ended = append(ended, out)
	}
	if len(kept) > 0 {
		out = append(append(out, "Still forwarded by a port mapping, if WSL listens on all IPv4 addresses there:"), kept...)
	}
	if slices.ContainsFunc(kept, func(line string) bool { return strings.HasPrefix(line, indent+"UDP") }) {
		out = append(out, "UDP datagrams larger than "+strconv.Itoa(controller.MaxDatagram)+" bytes are lost in these mappings, and the sender gets no error.")
	}
	if len(ended) == 0 {
		return out
	}
	out = append(append(out, "No longer forwarded:"), ended...)
	return append(out, "To let other devices use a port afterwards, run: wslpp port allow <port> --protocol tcp --from <IP-or-subnet>")
}

func toNAT(in SwitchInput) []string {
	out := []string{"", "In NAT mode, wslpp forwards the WSL ports that listen on all addresses, and SO OPENS THEM TO YOUR NETWORK. The Hyper-V firewall rules added with wslpp port allow no longer matter."}
	if in.Config == nil {
		return append(out, "The wslpp config could not be read, so the ports that open cannot be listed.")
	}
	if !in.Running {
		out = append(out, "wslpp is not running now. The ports open once it runs.")
	}
	later := "Services that you start later are opened in the same way. To open only the ports in predefined, set onlyPredefined in the wslpp config first."
	if in.Config.OnlyPredefined {
		later = "onlyPredefined is set, so only the ports in predefined are opened."
	}
	if in.WSL.State != "running" || in.WSL.NetworkMode != Mirrored || in.WSL.ListenersError != "" {
		return append(out, "The ports cannot be listed, because WSL is not running in mirrored mode or could not be read.", later)
	}
	ports := planned(*in.Config, wildcardPorts(in.WSL.Listeners))
	if len(ports) == 0 {
		return append(out, "No port that listens now would be opened.", later)
	}
	out = append(out, "These ports open:")
	for _, p := range ports {
		out = append(out, indent+p.label()+", to "+p.who()+in.now(p))
	}
	return append(out, later)
}

// now says how a port that opens is different from before.
func (in SwitchInput) now(p Port) string {
	if in.Current == nil || in.Current.Mode != Mirrored {
		return ""
	}
	i := slices.IndexFunc(in.Current.Ports, func(c Port) bool { return c.Protocol == p.Protocol && c.Port == p.Port })
	if i < 0 {
		return ""
	}
	return map[string]string{
		"none":     " - NEW: no device can connect now",
		"local":    " - NEW: only this PC can connect now",
		"limited":  " - now only " + strings.Join(in.Current.Ports[i].Sources, ", "),
		"unknown":  " - who can connect now is not known",
		"everyone": " - open now too",
	}[in.Current.Ports[i].Access]
}

// wildcardPorts are the mirrored listeners that NAT mode would forward too.
func wildcardPorts(listeners []service.Listener) []service.Port {
	out := []service.Port{}
	for _, l := range listeners {
		p := service.Port{Type: l.Protocol, Port: l.Port, ProxyPort: l.Port}
		if l.Zone == "" && slices.Contains([]string{"*", "0.0.0.0", "::"}, l.Address) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}
