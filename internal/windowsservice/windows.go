//go:build windows

package windowsservice

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/atomicfile"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/paths"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
	kservice "github.com/kardianos/service"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func root() string       { return filepath.Join(os.Getenv("ProgramData"), "wslpp") }
func SystemHome() string { return filepath.Join(root(), "data") }

// Elevated reports whether this process has administrator rights.
func Elevated() (bool, error) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return false, err
	}
	defer token.Close()
	return token.IsElevated(), nil
}

// Elevate starts this program again with administrator rights and exactly these
// arguments. It returns false when the process already has those rights.
func Elevate(args []string) (bool, error) {
	if elevated, err := Elevated(); err != nil || elevated {
		return false, err
	}
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	// The elevated console closes on exit; keep it open so its result is seen.
	args = append(args[:len(args):len(args)], "--pause-on-exit")
	escaped := make([]string, len(args))
	for i, arg := range args {
		escaped[i] = syscall.EscapeArg(arg)
	}
	params, _ := windows.UTF16PtrFromString(strings.Join(escaped, " "))
	err = windows.ShellExecute(0, verb, file, params, nil, 1)
	if err != nil {
		return false, fmt.Errorf("UAC: %w", err)
	}
	fmt.Fprintln(os.Stderr, "wslpp: continuing in an elevated window")
	return true, nil
}
func OpenBrowser(url string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	target, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, target, nil, nil, 1)
}
func serviceConfig(d Deployment, password string) *kservice.Config {
	args := []string{"run", "--home", d.Home, "--listen", d.Listen}
	return &kservice.Config{Name: Name, DisplayName: "WSL Port Proxy", Description: "Windows to WSL TCP/UDP forwarding", Executable: d.Executable, Arguments: args, UserName: d.Account, WorkingDirectory: d.Home, Option: kservice.KeyValue{"Password": password, "DelayedAutoStart": true, "OnFailure": "restart", "OnFailureDelayDuration": "5s", "OnFailureResetPeriod": 86400}}
}
func loadDeployment() (Deployment, error) {
	var d Deployment
	data, err := os.ReadFile(filepath.Join(root(), "deployment.json"))
	if err != nil {
		return d, err
	}
	err = json.Unmarshal(data, &d)
	return d, err
}
func dataAccess(path, sid string) error {
	return setAccess(path, sid, "FA")
}
func setAccess(path, sid, access string) error {
	descriptor, err := windows.SecurityDescriptorFromString(fmt.Sprintf("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;%s;;;%s)", access, sid))
	if err != nil {
		return err
	}
	acl, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}
func Install(o InstallOptions) (result error) {
	host, port, err := net.SplitHostPort(o.Listen)
	ip := net.ParseIP(host)
	number, parseErr := strconv.Atoi(port)
	if err != nil || parseErr != nil || ip == nil || !ip.IsLoopback() || number <= 0 || number > 65535 {
		return errors.New("installed management listen must use a loopback IP and fixed port")
	}
	if os.Getenv("ProgramData") == "" {
		return errors.New("ProgramData unavailable")
	}
	if o.Account == "" || o.OwnerSID == "" {
		return errors.New("explicit WSL owner account and SID required")
	}
	account, err := user.Lookup(o.Account)
	if err != nil {
		return err
	}
	if account.Uid != o.OwnerSID {
		return errors.New("service account does not match the WSL owner SID")
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	if existing, err := m.OpenService(Name); err == nil {
		existing.Close()
		return errors.New("wslpp already installed; use update to replace its binary")
	} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	if taskExists() {
		return errors.New("wslpp already installed as a scheduled task; use update to replace its binary")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(exe), "go-build") {
		return errors.New("install from a stable release binary, not go run")
	}
	var password string
	if o.Service {
		if err := checkServiceAccount(o.OwnerSID); err != nil {
			return err
		}
		if password, err = servicePassword(o); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(root(), 0700); err != nil {
		return err
	}
	release, err := paths.Lock(root())
	if err != nil {
		return err
	}
	defer release()
	if existing, err := m.OpenService(Name); err == nil {
		existing.Close()
		return errors.New("wslpp was installed concurrently")
	} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	if taskExists() {
		return errors.New("wslpp was installed concurrently")
	}
	// Otherwise the post-install health check would pass against it.
	if healthy(o.Listen, 0) == nil {
		return fmt.Errorf("another wslpp already answers on %s; stop it before installing", o.Listen)
	}
	if err := setAccess(root(), o.OwnerSID, "GRGX"); err != nil {
		return err
	}
	bin := filepath.Join(root(), "bin")
	if err := paths.Ensure(bin); err != nil {
		return err
	}
	if err := setAccess(bin, o.OwnerSID, "GRGX"); err != nil {
		return err
	}
	home := SystemHome()
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	if err := dataAccess(home, o.OwnerSID); err != nil {
		return err
	}
	if o.ImportConfig != "" {
		raw, err := os.ReadFile(o.ImportConfig)
		if err != nil {
			return err
		}
		if _, err := config.Parse(raw); err != nil {
			return err
		}
		target := filepath.Join(home, "config.json")
		if _, err := os.Stat(target); os.IsNotExist(err) {
			if err := atomicfile.Write(target, raw, 0600); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	dest := filepath.Join(bin, "wslpp.exe")
	metadata := filepath.Join(root(), "deployment.json")
	if _, err := os.Stat(metadata); err == nil {
		return errors.New("unregistered deployment metadata exists; run uninstall to clean it up first")
	} else if !os.IsNotExist(err) {
		return err
	}
	if _, err := os.Stat(dest); err == nil {
		return errors.New("unregistered installation binary exists; preserve or remove it before installing")
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := atomicfile.Write(dest, data, 0700); err != nil {
		return err
	}
	d := Deployment{Home: home, Listen: o.Listen, Account: o.Account, OwnerSID: o.OwnerSID, Executable: dest, Mode: modeTask}
	if o.Service {
		d.Mode = modeService
	}
	installAttempted := false
	success := false
	defer func() {
		if success {
			return
		}
		removeFirewallRule(dest)
		if installAttempted && d.Mode == modeTask {
			stopTask(d)
			if err := schtasks("/Delete", "/TN", Name, "/F"); err != nil && taskExists() {
				result = errors.Join(result, fmt.Errorf("installation rollback: %w", err))
				return
			}
		} else if installAttempted {
			existing, err := m.OpenService(Name)
			if err == nil {
				existing.Close()
				s, createErr := kservice.New(&program{}, serviceConfig(d, ""))
				if createErr == nil {
					createErr = s.Uninstall()
				}
				if createErr != nil {
					// Keep the binary and deployment record so a failed SCM
					// cleanup can be diagnosed and retried with uninstall.
					result = errors.Join(result, fmt.Errorf("installation rollback: %w", createErr))
					return
				}
			} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
				result = errors.Join(result, fmt.Errorf("installation rollback: %w", err))
				return
			}
		}
		result = errors.Join(result, removeInstalled(d, metadata, removeFirewallRule))
	}()
	encoded, _ := json.MarshalIndent(d, "", "  ")
	if err := atomicfile.Write(metadata, encoded, 0600); err != nil {
		return err
	}
	if err := addFirewallRule(dest); err != nil {
		return err
	}
	if d.Mode == modeTask {
		installAttempted = true
		if err := registerTask(d); err != nil {
			return err
		}
		if err := startTask(d); err != nil {
			return err
		}
		success = true
		return nil
	}
	service, err := kservice.New(&program{}, serviceConfig(d, password))
	password = ""
	if err != nil {
		return err
	}
	installAttempted = true // Install may create the service before returning an error.
	if err := service.Install(); err != nil {
		return err
	}
	success = true
	return nil
}

// checkServiceAccount refuses accounts whose services have administrator
// rights, because wslpp then cannot read WSL. This runs elevated, so the
// current account is an administrator; other accounts are checked by the
// service itself, which reports it in its status.
func checkServiceAccount(owner string) error {
	current, err := user.Current()
	if err != nil {
		return err
	}
	if current.Uid != owner {
		return nil
	}
	return errors.New("a Windows service of an administrator account always has administrator rights, and wslpp reads WSL only with standard user rights. Nothing was changed. Use the scheduled task instead: run uninstall if wslpp is installed, then install without --service")
}

// DetachConsole closes the console window that Windows opens for a background
// instance.
func DetachConsole() {
	windows.NewLazySystemDLL("kernel32.dll").NewProc("FreeConsole").Call()
}

// servicePassword grants the logon right and reads the account password,
// checking it the way SCM will so a PIN or a typo fails here.
func servicePassword(o InstallOptions) (string, error) {
	if err := grantServiceLogon(o.OwnerSID); err != nil {
		return "", err
	}
	// Capture the password in this elevated console, never in process arguments.
	for attempt := 1; ; attempt++ {
		password, err := readPassword()
		if err != nil {
			return "", err
		}
		err = verifyLogon(o.Account, password)
		if err == nil {
			return password, nil
		}
		if !errors.Is(err, errBadPassword) || attempt == 3 {
			return "", err
		}
		fmt.Fprintln(os.Stderr, "Incorrect password, try again.")
	}
}
func Control(action string) error {
	d, err := loadDeployment()
	if os.IsNotExist(err) && action == "uninstall" {
		// Port rules may still exist when wslpp only ran in the foreground.
		cleanPortRules()
		return nil
	}
	if err != nil {
		return err
	}
	// Windows does not delete a program that runs, so refuse before anything
	// has changed.
	if exe, err := os.Executable(); action == "uninstall" && (err != nil || strings.EqualFold(exe, d.Executable)) {
		return errors.Join(err, errors.New("run uninstall from a wslpp.exe outside the installed bin directory, such as the one you installed from; nothing was changed"))
	}
	release, err := paths.Lock(root())
	if err != nil {
		return err
	}
	defer release()
	if d.Mode == modeTask {
		return controlTask(d, action)
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(Name)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) && action == "uninstall" {
		return finishUninstall(d, filepath.Join(root(), "deployment.json"), cleanPortRules, removeFirewallRule)
	}
	if err != nil {
		return err
	}
	defer s.Close()
	wait := func(state svc.State) error {
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			status, err := s.Query()
			if err != nil {
				return err
			}
			if status.State == state {
				return nil
			}
			select {
			case <-timer.C:
				return errors.New("SCM transition timed out")
			case <-ticker.C:
			}
		}
	}
	stop := func() error {
		status, err := s.Query()
		if err != nil {
			return err
		}
		if status.State == svc.Stopped {
			return nil
		}
		if status.State != svc.StopPending {
			if _, err := s.Control(svc.Stop); err != nil {
				return err
			}
		}
		return wait(svc.Stopped)
	}
	start := func() error {
		status, err := s.Query()
		if err != nil {
			return err
		}
		if status.State != svc.Running && status.State != svc.StartPending {
			if err := s.Start(); err != nil {
				return err
			}
		}
		if err := wait(svc.Running); err != nil {
			return err
		}
		if err := healthy(d.Listen, 20*time.Second); err != nil {
			return fmt.Errorf("the background wslpp does not answer: %w", err)
		}
		return nil
	}
	switch action {
	case "start":
		return start()
	case "stop":
		return stop()
	case "restart":
		if err := stop(); err != nil {
			return err
		}
		return start()
	case "uninstall":
		if err := stop(); err != nil {
			return err
		}
		service, err := kservice.New(&program{}, serviceConfig(d, ""))
		if err != nil {
			return err
		}
		// An earlier uninstall leaves the service marked for deletion while
		// another program, such as services.msc, holds it open.
		if err := service.Uninstall(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
			return err
		}
		return finishUninstall(d, filepath.Join(root(), "deployment.json"), cleanPortRules, removeFirewallRule)
	case "update":
		if err := checkServiceAccount(d.OwnerSID); err != nil {
			return err
		}
		return updateDeployment(d, stop, start)
	default:
		return fmt.Errorf("unknown service action %q", action)
	}
}

func controlTask(d Deployment, action string) error {
	if !taskExists() {
		if action == "uninstall" {
			return finishUninstall(d, filepath.Join(root(), "deployment.json"), cleanPortRules, removeFirewallRule)
		}
		return errors.New("the wslpp scheduled task is missing; run uninstall, then install")
	}
	switch action {
	case "start":
		return startTask(d)
	case "stop":
		return stopTask(d)
	case "restart":
		if err := stopTask(d); err != nil {
			return err
		}
		return startTask(d)
	case "uninstall":
		if err := stopTask(d); err != nil {
			return err
		}
		if err := schtasks("/Delete", "/TN", Name, "/F"); err != nil {
			return err
		}
		return finishUninstall(d, filepath.Join(root(), "deployment.json"), cleanPortRules, removeFirewallRule)
	case "update":
		return updateDeployment(d, func() error { return stopTask(d) }, func() error { return startTask(d) })
	default:
		return fmt.Errorf("unknown action %q", action)
	}
}

// updateDeployment swaps in the running binary, rolling back when the new one
// does not come up healthy.
func updateDeployment(d Deployment, stop, start func() error) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.EqualFold(exe, d.Executable) {
		return errors.New("run update from the new release binary outside the installed bin directory")
	}
	next, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(d.Executable)
	if err != nil {
		return err
	}
	write := func(program []byte) error { return atomicfile.Write(d.Executable, program, 0700) }
	replace, restore := func() error { return write(next) }, func() error { return write(old) }
	register := func() error { return nil }
	current := bytes.Equal(next, old)
	if d.Mode == modeTask {
		definition, err := registeredTask()
		if err != nil {
			return fmt.Errorf("read the scheduled task: %w", err)
		}
		update := taskUpdate{write: write, register: registerDefinition, next: next, old: old, nextTask: utf16File(taskXML(d)), oldTask: definition}
		replace, restore, current = update.replace, update.restore, update.current()
		register = func() error { return registerDefinition(update.nextTask) }
	}
	if current {
		serving := func() (bool, error) {
			if healthy(d.Listen, 5*time.Second) != nil {
				return false, nil
			}
			if d.Mode != modeTask {
				return true, nil
			}
			return running(d)
		}
		repaired, err := repairInstance(serving, stop, register, start)
		if err != nil {
			return err
		}
		if !repaired {
			fmt.Fprintln(os.Stderr, "This version is already installed and running; nothing was changed.")
			return nil
		}
		reportDiscovery(d, "This version was already installed, but was not running. It was started again.")
		return nil
	}
	err = updateBinary(updateOperations{
		stop: stop, start: start,
		backup:  func() error { return atomicfile.Write(d.Executable+".bak", old, 0700) },
		replace: replace,
		restore: restore,
		cleanup: func() { os.Remove(d.Executable + ".bak") },
		healthy: func() error { return healthy(d.Listen, 10*time.Second) },
	})
	if err != nil {
		return err
	}
	reportDiscovery(d, "wslpp was updated and is running.")
	return nil
}

// reportDiscovery tells what was done, and whether the instance can read WSL.
func reportDiscovery(d Deployment, done string) {
	fmt.Fprintln(os.Stderr, done+" Waiting for it to read WSL; this can take a minute.")
	// The time covers one patient scan, listings included. The old binary is not restored for a
	// failure: the cause can be WSL itself, and the old version would hide it.
	if problem := discoveryProblem("http://"+d.Listen, 80*time.Second, 500*time.Millisecond); problem != nil {
		fmt.Fprintf(os.Stderr, "WARNING: wslpp is running, but it cannot read WSL, so no ports are forwarded: %v\nRun wslpp status for the current state.\n", problem)
	}
}
