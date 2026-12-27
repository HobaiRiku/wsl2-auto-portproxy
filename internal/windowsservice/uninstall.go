package windowsservice

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/hvfirewall"
)

// A stopped process can hold its image briefly after SCM reports it stopped.
const removeAttempts = 10

var removeRetryDelay = 200 * time.Millisecond

// finishUninstall runs once the background task or service is gone. Port rules
// that cannot be removed do not stop it: a firewall that stays unreadable would
// otherwise make wslpp impossible to uninstall. Install's rollback must not use
// it, because the port rules were there before that install.
func finishUninstall(d Deployment, record string, cleanPorts func(), removeRule func(program string)) error {
	cleanPorts()
	return removeInstalled(d, record, removeRule)
}

// cleanPortRules removes the Hyper-V firewall rules added by wslpp port allow.
func cleanPortRules() { cleanPortRulesWith(hvfirewall.Manager{}, os.Stdout) }

func cleanPortRulesWith(m hvfirewall.Manager, out io.Writer) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	removed, remaining, err := m.Clean(ctx)
	for _, name := range removed {
		fmt.Fprintln(out, "Removed the firewall rule "+name)
	}
	if err == nil {
		return
	}
	fmt.Fprint(out, portRulesWarning(remaining, err))
}

// portRulesWarning tells how to finish by hand. Without names the rules could
// not be read, so there may or may not be any.
func portRulesWarning(remaining []string, err error) string {
	var b strings.Builder
	if len(remaining) == 0 {
		fmt.Fprintf(&b, "\nWARNING: the Hyper-V firewall could not be read: %v\n", err)
		fmt.Fprintln(&b, "Rules added by \"wslpp port allow\" may still be there and keep their ports open. The rest of uninstall continues.")
	} else {
		fmt.Fprintf(&b, "\nWARNING: not all firewall rules added by wslpp could be removed: %v\n", err)
		fmt.Fprintln(&b, "These may still be there and keep their ports open. The rest of uninstall continues.")
		for _, name := range remaining {
			fmt.Fprintln(&b, "  "+name)
		}
	}
	fmt.Fprintln(&b, "\nTheir names are wslpp-tcp-<port> or wslpp-udp-<port>. To list them, run in PowerShell as administrator:")
	fmt.Fprintln(&b, "  "+hvfirewall.ListOwnCommand)
	fmt.Fprintln(&b, "Then remove each one by its name:")
	names := remaining
	if len(names) == 0 {
		names = []string{"wslpp-tcp-<port>"}
	}
	for _, name := range names {
		fmt.Fprintln(&b, "  "+hvfirewall.RemoveCommand(name))
	}
	fmt.Fprintln(&b, "Always give -Name: without it, the command deletes every Hyper-V firewall rule on this PC.")
	return b.String()
}

// removeInstalled deletes what install leaves outside SCM and Task Scheduler.
// It also runs when the registration is already gone, so the firewall rule must
// be removed here and not only after a successful unregistration. It is
// independent of Windows so that it is exercised on every development platform.
// The record goes last: without it a repeated uninstall has nothing to clean.
func removeInstalled(d Deployment, record string, removeRule func(program string)) error {
	removeRule(d.Executable)
	err := removeIfExists(d.Executable)
	for attempt := 1; err != nil && attempt < removeAttempts; attempt++ {
		time.Sleep(removeRetryDelay)
		err = removeIfExists(d.Executable)
	}
	if err != nil {
		return fmt.Errorf("program file not removed; close whatever is using it, then run uninstall again from a wslpp.exe outside its directory: %w", err)
	}
	return removeIfExists(record)
}
func removeIfExists(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
