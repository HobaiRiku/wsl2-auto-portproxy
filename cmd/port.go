package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/controller"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/hvfirewall"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/ports"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/windowsservice"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
	"github.com/spf13/cobra"
)

// target is one port to change, checked before anything else happens.
type target struct {
	protocol string
	port     int
	sources  []string // empty means every source; only used by allow
	yes      bool
}

func (t target) String() string { return strings.ToUpper(t.protocol) + " " + strconv.Itoa(t.port) }

// elevatedArgs repeats the checked values for the elevated process, which
// checks them again. It gets nothing else: the config and the local API can be
// changed by programs without administrator rights.
func (t target) elevatedArgs(action string) []string {
	args := []string{"port", "elevated", action}
	if action != "clean" {
		args = append(args, strconv.Itoa(t.port), "--protocol", t.protocol)
	}
	if action == "allow" {
		for _, source := range orAny(t.sources) {
			args = append(args, "--from", source)
		}
	}
	if t.yes {
		args = append(args, "--yes")
	}
	return args
}
func orAny(sources []string) []string {
	if len(sources) == 0 {
		return []string{"any"}
	}
	return sources
}

// portOperations are the steps with effects outside this process.
type portOperations struct {
	connect  func(*cobra.Command) (*client, error)
	elevate  func([]string) (bool, error)
	elevated func() (bool, error)
	firewall hvfirewall.Manager
}

func (o *options) portCommand() *cobra.Command {
	return newPortCommand(portOperations{connect: o.connect, elevate: windowsservice.Elevate, elevated: windowsservice.Elevated})
}

func newPortCommand(ops portOperations) *cobra.Command {
	root := &cobra.Command{Use: "port", Short: "See and change which ports other devices can use"}
	root.AddCommand(&cobra.Command{Use: "list", Short: "List WSL ports and who may connect", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		_, report, err := ops.report(cmd)
		if err != nil {
			return err
		}
		return printPorts(cmd.OutOrStdout(), report)
	}})

	var t target
	var protocol string
	var from []string
	parse := func(args []string, allow bool) error {
		var err error
		if t.protocol, err = hvfirewall.ParseProtocol(protocol); err != nil {
			return err
		}
		if t.port, err = hvfirewall.ParsePort(args[0]); err != nil || !allow {
			return err
		}
		t.sources, err = hvfirewall.ParseSources(from)
		return err
	}
	flags := func(cmd *cobra.Command, allow bool) *cobra.Command {
		cmd.Flags().StringVar(&protocol, "protocol", "", "tcp or udp")
		cmd.MarkFlagRequired("protocol")
		if allow {
			cmd.Flags().StringArrayVar(&from, "from", nil, "IP address or subnet that may connect, or any; can be repeated")
			cmd.MarkFlagRequired("from")
		}
		cmd.Flags().BoolVar(&t.yes, "yes", false, "do not ask for confirmation")
		return cmd
	}
	root.AddCommand(flags(&cobra.Command{Use: "allow <port>", Short: "Let other devices use a port", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if err := parse(args, true); err != nil {
			return err
		}
		return ops.allow(cmd, t)
	}}, true))
	root.AddCommand(flags(&cobra.Command{Use: "revoke <port>", Short: "Undo allow, so that wslpp lets only this PC use a port", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if err := parse(args, false); err != nil {
			return err
		}
		return ops.revoke(cmd, t)
	}}, false))
	clean := &cobra.Command{Use: "clean", Short: "Remove every Hyper-V firewall rule wslpp added", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		return ops.asAdministrator(cmd, "clean", t)
	}}
	clean.Flags().BoolVar(&t.yes, "yes", false, "do not ask for confirmation")
	root.AddCommand(clean)

	// The elevated half. Its arguments are parsed exactly like the user's.
	elevated := &cobra.Command{Use: "elevated", Hidden: true, PersistentPreRunE: func(*cobra.Command, []string) error {
		ok, err := ops.elevated()
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("this command needs administrator rights; use wslpp port instead")
		}
		return nil
	}}
	elevated.AddCommand(flags(&cobra.Command{Use: "allow <port>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if err := parse(args, true); err != nil {
			return err
		}
		return ops.apply(cmd, "allow", t)
	}}, true))
	elevated.AddCommand(flags(&cobra.Command{Use: "revoke <port>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if err := parse(args, false); err != nil {
			return err
		}
		return ops.apply(cmd, "revoke", t)
	}}, false))
	elevatedClean := &cobra.Command{Use: "clean", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return ops.apply(cmd, "clean", t) }}
	elevatedClean.Flags().BoolVar(&t.yes, "yes", false, "")
	elevated.AddCommand(elevatedClean)
	root.AddCommand(elevated)
	return root
}

func (ops portOperations) report(cmd *cobra.Command) (*client, ports.Report, error) {
	var report ports.Report
	c, err := ops.connect(cmd)
	if err != nil {
		return nil, report, err
	}
	return c, report, c.request("GET", "/ports?refresh=1", nil, &report)
}

// errMode is deliberate: allowing a port through the wrong mechanism would do
// nothing now and might open it later.
var errMode = errors.New("the WSL network mode is not known, probably because WSL is not running; start WSL and try again")

func (ops portOperations) allow(cmd *cobra.Command, t target) error {
	c, report, err := ops.report(cmd)
	if err != nil {
		return err
	}
	return dispatch(report.Mode, map[string]func() error{
		ports.NAT: func() error {
			return ops.changeConfig(cmd, c, t, natText(t), func(cfg config.Config) (ports.Change, error) {
				return ports.AllowConfig(cfg, t.protocol, int64(t.port), t.sources)
			})
		},
		ports.Mirrored: func() error {
			if m := mapping(report, t); m != nil {
				return ops.changeMapping(cmd, c, t, *m, func(cfg config.Config) (ports.Change, error) {
					return ports.AllowConfig(cfg, t.protocol, int64(t.port), t.sources)
				})
			}
			notes, err := checkDirect(report, t)
			if err != nil {
				return err
			}
			for _, note := range notes {
				fmt.Fprintln(cmd.OutOrStdout(), "Note: "+note)
			}
			return ops.asAdministrator(cmd, "allow", t)
		},
	})
}

func (ops portOperations) revoke(cmd *cobra.Command, t target) error {
	c, report, err := ops.report(cmd)
	if err != nil {
		return err
	}
	return dispatch(report.Mode, map[string]func() error{
		ports.NAT: func() error {
			return ops.changeConfig(cmd, c, t, natText(t), func(cfg config.Config) (ports.Change, error) {
				return ports.RevokeConfig(cfg, t.protocol, int64(t.port))
			})
		},
		ports.Mirrored: func() error {
			m := mapping(report, t)
			if m == nil {
				return ops.asAdministrator(cmd, "revoke", t)
			}
			err := ops.changeMapping(cmd, c, t, *m, func(cfg config.Config) (ports.Change, error) {
				return ports.RevokeConfig(cfg, t.protocol, int64(t.port))
			})
			rule := slices.ContainsFunc(report.Rules, func(r ports.Rule) bool { return r.Protocol == t.protocol && r.Port == int64(t.port) })
			if err != nil {
				return err
			}
			if !rule && report.Firewall.State != "ok" {
				fmt.Fprintln(cmd.OutOrStdout(), "Note: the Hyper-V firewall could not be read, so there may also be a rule of wslpp for this port number. wslpp port clean lists and removes all of them.")
			}
			if !rule {
				return nil
			}
			fmt.Fprintln(cmd.OutOrStdout(), "There is also a Hyper-V firewall rule of wslpp for this port number.")
			return ops.asAdministrator(cmd, "revoke", t)
		},
	})
}

func natText(t target) string { return "WSL uses NAT, so wslpp forwards " + t.String() + "." }

func dispatch(mode string, actions map[string]func() error) error {
	action, known := actions[mode]
	if !known {
		return errMode
	}
	return action()
}

func findPort(report ports.Report, t target) *ports.Port {
	i := slices.IndexFunc(report.Ports, func(p ports.Port) bool { return !p.Mapped && p.Protocol == t.protocol && p.Port == int64(t.port) })
	if i < 0 {
		return nil
	}
	return &report.Ports[i]
}

// mapping finds the port mapping that a command is about in mirrored mode, or
// nil when the port belongs to WSL itself.
func mapping(report ports.Report, t target) *ports.Port {
	i := slices.IndexFunc(report.Ports, func(p ports.Port) bool { return p.Mapped && p.Protocol == t.protocol && p.Port == int64(t.port) })
	if i < 0 {
		return nil
	}
	// A WSL service with this number keeps the mapping from opening.
	if report.Ports[i].Handler != "wslpp" && findPort(report, t) != nil {
		return nil
	}
	return &report.Ports[i]
}

var datagramNote = fmt.Sprintf("in mirrored mode, UDP datagrams larger than %d bytes are lost between Windows and WSL. The sender gets no error.", controller.MaxDatagram)

var mappingRefusals = map[string]string{
	"reserved":     "Windows never passes the WSL port to WSL in mirrored mode, not even through a mapping; make the service use another port",
	"chained":      "the WSL port is also the Windows port of another mapping, so wslpp would connect to itself",
	"management":   "the WSL port is the one wslpp uses for its own management page",
	"ignored-port": "the WSL port is listed in ignoredPorts in .wslconfig, so Windows programs may use it too",
	"udp-disabled": "UDP forwarding is off. Turning on udpEnabled opens every UDP mapping, so change that setting yourself first",
	"off":          "port mappings are off in mirrored mode",
}

// mappingNotes explain why a mapping is not open although it is allowed.
var mappingNotes = map[string]string{
	"not-listening":     "nothing listens on the WSL port now. The mapping opens as soon as something does.",
	"loopback-only":     "the service only listens on 127.0.0.1 in WSL, so the mapping stays closed. Have it listen on 0.0.0.0.",
	"no-ipv4":           "the service does not listen on all IPv4 addresses in WSL, so the mapping stays closed. Have it listen on 0.0.0.0.",
	"conflict":          "a Windows program uses the WSL port number, so the mapping stays closed.",
	"blocked":           "the Windows port could not be opened; wslpp keeps trying.",
	"ports-unreadable":  "the WSL ports could not be read, so the mapping stays closed for now.",
	"owners-unreadable": "the ports used by Windows programs could not be read, so the mapping stays closed for now.",
}

func (ops portOperations) changeMapping(cmd *cobra.Command, c *client, t target, m ports.Port, edit func(config.Config) (ports.Change, error)) error {
	if !m.Changeable() {
		return fmt.Errorf("the mapping of %s to WSL port %d cannot be opened: %s", t, m.WSLPort, mappingRefusals[m.State])
	}
	out := cmd.OutOrStdout()
	if note := mappingNotes[m.State]; note != "" {
		fmt.Fprintln(out, "Note: "+note)
	}
	if t.protocol == "udp" {
		fmt.Fprintln(out, "Note: "+datagramNote)
	}
	return ops.changeConfig(cmd, c, t, fmt.Sprintf("wslpp forwards %s to WSL port %d.", t, m.WSLPort), edit)
}

// checkDirect refuses a rule that cannot work, and explains one that may not
// be enough.
func checkDirect(report ports.Report, t target) ([]string, error) {
	if report.Firewall.State == "unsupported" {
		return nil, hvfirewall.ErrUnsupported
	}
	if report.Firewall.LocalPolicy {
		return nil, errors.New("a policy makes Windows ignore firewall rules added on this PC; ask your administrator")
	}
	p := findPort(report, t)
	if p == nil {
		return []string{"nothing listens on " + t.String() + " in WSL now. The rule applies as soon as something does."}, nil
	}
	if p.State == "reserved" {
		return nil, fmt.Errorf("Windows never passes %s to WSL, so a rule has no effect; make the service use another port", t)
	}
	return map[string][]string{
		"loopback-only": {"the service only listens on loopback. A rule alone does not make it reachable; have it listen on 0.0.0.0."},
		"internal-only": {"the service only listens inside WSL. A rule alone does not make it reachable; have it listen on 0.0.0.0."},
		"conflict":      {"a Windows program also uses this port, so connections may not reach WSL."},
	}[p.State], nil
}

// changeConfig edits the allowlist through the running wslpp, which rejects
// the edit when the config was changed in the meantime.
func (ops portOperations) changeConfig(cmd *cobra.Command, c *client, t target, how string, edit func(config.Config) (ports.Change, error)) error {
	out := cmd.OutOrStdout()
	var doc struct {
		Revision string          `json:"revision"`
		Config   json.RawMessage `json:"config"`
		Rejected *struct {
			Error string `json:"error"`
		} `json:"rejected"`
	}
	if err := c.request("GET", "/config", nil, &doc); err != nil {
		return err
	}
	if doc.Rejected != nil {
		return fmt.Errorf("the config file is invalid; fix it first: %s", doc.Rejected.Error)
	}
	current, err := config.Parse(doc.Config)
	if err != nil {
		return err
	}
	change, err := edit(current)
	if err != nil {
		return err
	}
	if len(change.Changes) == 0 {
		fmt.Fprintf(out, "The config already does this for %s; nothing was changed.\n", t)
		return nil
	}
	fmt.Fprintln(out, how+" This changes the wslpp config:")
	for _, line := range change.Changes {
		fmt.Fprintln(out, "  - "+line)
	}
	for _, line := range change.Warnings {
		fmt.Fprintln(out, "Note: "+line)
	}
	if err := confirm(cmd, t.yes); err != nil {
		return err
	}
	encoded, err := json.Marshal(change.Config)
	if err != nil {
		return err
	}
	var saved json.RawMessage
	if err := c.request("PUT", "/config", map[string]any{"revision": doc.Revision, "config": json.RawMessage(encoded)}, &saved); err != nil {
		return err
	}
	fmt.Fprintln(out, "Saved. Run wslpp port list to see the result.")
	return nil
}

// asAdministrator continues in an elevated window, or here when this one is
// elevated already. The confirmation belongs to the elevated half, because
// other programs cannot change what that window shows.
func (ops portOperations) asAdministrator(cmd *cobra.Command, action string, t target) error {
	launched, err := ops.elevate(t.elevatedArgs(action))
	if err != nil {
		return err
	}
	if launched {
		if action == "allow" {
			fmt.Fprintln(cmd.OutOrStdout(), "This rule will be added after you confirm it in the new window:")
			printLines(cmd.OutOrStdout(), hvfirewall.Describe(t.protocol, t.port, t.sources))
		}
		return nil
	}
	return ops.apply(cmd, action, t)
}

// apply runs with administrator rights. It must not read the config or use the
// local API.
func (ops portOperations) apply(cmd *cobra.Command, action string, t target) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Minute) // includes the confirmation
	defer cancel()
	policy, err := ops.read(ctx)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	return map[string]func() error{
		"allow":  func() error { return ops.applyAllow(ctx, cmd, out, policy, t) },
		"revoke": func() error { return ops.applyRevoke(ctx, cmd, out, policy, t) },
		"clean":  func() error { return ops.applyClean(ctx, cmd, out, policy, t) },
	}[action]()
}

func (ops portOperations) read(ctx context.Context) (hvfirewall.Policy, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return ops.firewall.Read(ctx)
}

func (ops portOperations) applyAllow(ctx context.Context, cmd *cobra.Command, out io.Writer, policy hvfirewall.Policy, t target) error {
	existing, err := policy.Find(t.protocol, t.port)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Hyper-V firewall rule:")
	printLines(out, hvfirewall.Describe(t.protocol, t.port, t.sources))
	if existing != nil {
		fmt.Fprintln(out, "This rule exists already. Its remote addresses change from: "+plain(strings.Join(existing.RemoteAddresses, ", ")))
	}
	if len(t.sources) == 0 {
		fmt.Fprintln(out, "WARNING: every device that can reach this PC may connect, over IPv4 and IPv6, on public networks too.")
	}
	if err := confirm(cmd, t.yes); err != nil {
		return err
	}
	if err := ops.firewall.Allow(ctx, policy, t.protocol, t.port, t.sources); err != nil {
		return err
	}
	after, err := ops.read(ctx)
	if err != nil {
		return fmt.Errorf("the rule was written, but could not be checked: %w", err)
	}
	if rule, err := after.Find(t.protocol, t.port); err != nil || rule == nil {
		return errors.New("Windows reported success, but the rule is not there")
	}
	fmt.Fprintln(out, "The rule is in place. Test from another device; wslpp cannot check that from this PC.")
	if access := hvfirewall.Evaluate(after, t.protocol, t.port, true, true); access.Verdict == hvfirewall.Blocked {
		fmt.Fprintln(out, "Another rule or a policy still blocks this port.")
	}
	return nil
}

func (ops portOperations) applyRevoke(ctx context.Context, cmd *cobra.Command, out io.Writer, policy hvfirewall.Policy, t target) error {
	existing, err := policy.Find(t.protocol, t.port)
	if err != nil {
		return err
	}
	if existing == nil {
		fmt.Fprintf(out, "wslpp has no firewall rule for %s; nothing was removed.\n", t)
		printRemaining(out, policy, t)
		return nil
	}
	fmt.Fprintln(out, "This removes the Hyper-V firewall rule "+existing.Name+", which allows: "+plain(strings.Join(existing.RemoteAddresses, ", ")))
	if err := confirm(cmd, t.yes); err != nil {
		return err
	}
	if err := ops.firewall.Remove(ctx, policy, []string{existing.Name}); err != nil {
		return err
	}
	fmt.Fprintln(out, "Removed.")
	after, err := ops.read(ctx)
	if err != nil {
		return fmt.Errorf("the rule was removed, but the remaining rules could not be read: %w", err)
	}
	printRemaining(out, after, t)
	return nil
}

// printRemaining says when a port stays open for a reason that wslpp did not
// create and therefore does not undo.
func printRemaining(out io.Writer, policy hvfirewall.Policy, t target) {
	access := hvfirewall.Evaluate(policy, t.protocol, t.port, true, true)
	if access.Verdict == hvfirewall.Blocked {
		return
	}
	if access.Verdict == hvfirewall.Unknown {
		fmt.Fprintln(out, "Whether other rules still allow this port could not be determined.")
		return
	}
	reason := "the firewall's default setting"
	if len(access.Rules) > 0 {
		reason = strings.Join(access.Rules, ", ")
	}
	fmt.Fprintf(out, "Other devices may still reach %s, because of: %s\nwslpp did not add this and leaves it alone.\n", t, plain(reason))
}

func (ops portOperations) applyClean(ctx context.Context, cmd *cobra.Command, out io.Writer, policy hvfirewall.Policy, t target) error {
	names := []string{}
	for _, r := range policy.Own() {
		names = append(names, r.Name)
	}
	if len(names) == 0 {
		fmt.Fprintln(out, "wslpp has added no Hyper-V firewall rules; nothing was removed.")
		return nil
	}
	fmt.Fprintln(out, "This removes the Hyper-V firewall rules added by wslpp:")
	printLines(out, names)
	if err := confirm(cmd, t.yes); err != nil {
		return err
	}
	if err := ops.firewall.Remove(ctx, policy, names); err != nil {
		return err
	}
	fmt.Fprintln(out, "Removed.")
	return nil
}

func confirm(cmd *cobra.Command, yes bool) error {
	if yes {
		return nil
	}
	fmt.Fprint(cmd.OutOrStdout(), "Continue? [y/N] ")
	answer, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if strings.EqualFold(strings.TrimSpace(answer), "y") {
		return nil
	}
	return errors.New("not confirmed; nothing was changed")
}

func printLines(out io.Writer, lines []string) {
	for _, line := range lines {
		fmt.Fprintln(out, "  "+line)
	}
}

// plain drops control characters: rule names may come from other programs.
func plain(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

var firewallNotes = map[string]string{
	"reading":     "The firewall is still being read; run this command again in a moment.",
	"unsupported": "This Windows version has no Hyper-V firewall commands.",
}

func printPorts(out io.Writer, report ports.Report) error {
	if report.Mode == "" {
		return errMode
	}
	fmt.Fprintf(out, "Network mode: %s\n\n", report.Mode)
	if report.PortsError != "" {
		fmt.Fprintf(out, "The WSL ports could not be read: %s\n\n", plain(report.PortsError))
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "PROTOCOL\tPORT\tWSL PORT\tHANDLED BY\tWHO MAY CONNECT\tSTATE")
	for _, p := range report.Ports {
		handler := p.Handler
		if handler == "" {
			handler = "-"
		}
		fmt.Fprintf(table, "%s\t%d\t%d\t%s\t%s\t%s\n", strings.ToUpper(p.Protocol), p.Port, p.WSLPort, handler, plain(accessText(p)), p.State)
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if len(report.Ports) == 0 {
		fmt.Fprintln(out, "(no ports)")
	}
	fmt.Fprintln(out)
	if report.Mode == ports.Mirrored {
		fmt.Fprintln(out, "WHO MAY CONNECT is what the firewall rules say. It was not tested from another device.")
	}
	for _, note := range mappingFooter(report.Ports) {
		fmt.Fprintln(out, note)
	}
	if note := firewallNotes[report.Firewall.State]; note != "" {
		fmt.Fprintln(out, note)
	}
	if report.Firewall.State == "unreadable" {
		fmt.Fprintf(out, "The firewall could not be read: %s\nWhether wslpp has added rules is not known either; wslpp port revoke and wslpp port clean check that as administrator.\nTo see the rules, run this in an elevated PowerShell:\n  %s\n", plain(report.Firewall.Error), hvfirewall.CheckCommand)
	}
	if len(report.Rules) == 0 {
		return nil
	}
	fmt.Fprintln(out, "Hyper-V firewall rules added by wslpp:")
	for _, r := range report.Rules {
		note := ""
		if report.Mode == ports.NAT {
			note = " (not used in NAT mode)"
		}
		if report.Mode == ports.Mirrored && !r.Listening {
			note = " (nothing listens on this port)"
		}
		fmt.Fprintf(out, "  %s from %s%s\n", r.Name, plain(strings.Join(orAny(r.Sources), ", ")), note)
	}
	return nil
}

func accessText(p ports.Port) string {
	if p.Access != "limited" {
		return map[string]string{"everyone": "everyone", "local": "this PC only", "none": "nobody", "unknown": "unknown"}[p.Access]
	}
	parts := []string{}
	if len(p.Sources) > 0 {
		parts = append(parts, strings.Join(p.Sources, ", "))
	}
	if f := p.Firewall; f != nil {
		for _, limit := range []struct {
			label  string
			values []string
		}{{"not ", f.Except}, {"at local address ", f.Local}, {"on network profile ", f.Profiles}} {
			if len(limit.values) > 0 {
				parts = append(parts, limit.label+strings.Join(limit.values, ", "))
			}
		}
	}
	return strings.Join(parts, "; ")
}

// mappingFooter explains what is special about mappings in mirrored mode.
func mappingFooter(list []ports.Port) []string {
	var out []string
	if slices.ContainsFunc(list, func(p ports.Port) bool { return p.Mapped && p.Handler == "wslpp" }) {
		out = append(out, "For ports handled by wslpp, the allowlist decides. The WSL service sees every client as 127.0.0.1.")
	}
	if slices.ContainsFunc(list, func(p ports.Port) bool { return p.Mapped && p.Protocol == "udp" }) {
		out = append(out, "For UDP port mappings: "+datagramNote)
	}
	for _, p := range list {
		if slices.Contains(p.Reasons, "direct-open") {
			out = append(out, fmt.Sprintf("WARNING: the allowlist of %s %d can be bypassed: the firewall also lets other devices connect to WSL port %d directly.", strings.ToUpper(p.Protocol), p.Port, p.WSLPort))
		}
		if slices.Contains(p.Reasons, "direct-unknown") {
			out = append(out, fmt.Sprintf("Note: it is not known whether the firewall also lets other devices connect to WSL port %d directly, which would bypass the allowlist of %s %d.", p.WSLPort, strings.ToUpper(p.Protocol), p.Port))
		}
	}
	return out
}
