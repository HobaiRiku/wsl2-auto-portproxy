package cmd

import (
	"context"
	"encoding/json"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/netmode"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/netswitch"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/paths"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/ports"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/windowsservice"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// networkSwitchCommands change .wslconfig and restart WSL. They exist only
// here: the local API has no login and must not be able to end the user's work.
func (o *options) networkSwitchCommands() []*cobra.Command {
	var settings netswitch.Options
	flags := func(cmd *cobra.Command) *cobra.Command {
		cmd.Flags().StringVar(&settings.Distro, "distro", "", "WSL distribution to start for checking the result (default: the one wslpp uses)")
		cmd.Flags().BoolVar(&settings.NoRestart, "no-restart", false, "only change .wslconfig, and leave restarting WSL to you")
		cmd.Flags().BoolVar(&settings.Yes, "yes", false, "do not ask for confirmation; WSL is restarted and unsaved work in it is lost")
		return cmd
	}
	run := func(cmd *cobra.Command, action func(context.Context, *netswitch.Switcher) error) error {
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		input := o.switchInput(cmd)
		if settings.Distro == "" && input.Config != nil {
			settings.Distro = input.Config.Distro
		}
		wsl := netswitch.SystemWSL
		checker := &netmode.Checker{WSLVersion: func(ctx context.Context) (string, error) { return netswitch.Version(ctx, wsl) }}
		return action(ctx, &netswitch.Switcher{
			In: cmd.InOrStdin(), Out: cmd.OutOrStdout(), Interactive: term.IsTerminal(int(os.Stdin.Fd())),
			Elevated: windowsservice.Elevated, Owner: windowsservice.CheckOwner, Profile: netmode.UserProfile, WSL: wsl, Check: checker.Check,
			Impact: func(mode string, state service.Snapshot) []string {
				input.WSL = state
				return ports.SwitchImpact(mode, input)
			},
		})
	}
	return []*cobra.Command{
		flags(&cobra.Command{
			Use: "set <mirrored|nat>", Short: "Switch the WSL network mode: change .wslconfig, restart WSL and check the result",
			Args: cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs), ValidArgs: netswitch.Modes,
			RunE: func(cmd *cobra.Command, args []string) error {
				return run(cmd, func(ctx context.Context, s *netswitch.Switcher) error { return s.Set(ctx, args[0], settings) })
			},
		}),
		flags(&cobra.Command{
			Use: "restore", Short: "Take back the last network mode switch by wslpp", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return run(cmd, func(ctx context.Context, s *netswitch.Switcher) error { return s.Restore(ctx, settings) })
			},
		}),
	}
}

// switchInput asks the running wslpp, or reads the config it would use.
func (o *options) switchInput(cmd *cobra.Command) ports.SwitchInput {
	var in ports.SwitchInput
	if c, err := o.connect(cmd); err == nil {
		in.Running = true
		var doc struct {
			Config json.RawMessage `json:"config"`
		}
		if c.request("GET", "/config", nil, &doc) == nil {
			if parsed, err := config.Parse(doc.Config); err == nil {
				in.Config = &parsed
			}
		}
		var report ports.Report
		if c.request("GET", "/ports?refresh=1", nil, &report) == nil {
			in.Current = &report
		}
		return in
	}
	homes := []string{}
	if home, err := paths.Resolve(o.home); err == nil {
		homes = append(homes, home)
	}
	if system := windowsservice.SystemHome(); system != "" && o.home == "" {
		homes = append([]string{system}, homes...)
	}
	for _, home := range homes {
		data, err := os.ReadFile(filepath.Join(home, "config.json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return in
		}
		if c, err := config.Parse(data); err == nil {
			in.Config = &c
		}
		return in
	}
	in.Config = &config.Config{} // wslpp's defaults
	return in
}
