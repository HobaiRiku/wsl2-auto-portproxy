//go:build windows

package windowsservice

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/atomicfile"
	"golang.org/x/sys/windows"
)

// systemCommand runs a tool from the Windows system directory, not from PATH.
func systemCommand(name string, args ...string) *exec.Cmd {
	directory, err := windows.GetSystemDirectory()
	cmd := exec.Command(filepath.Join(directory, name), args...)
	if err != nil {
		cmd.Err = err
	}
	return cmd
}
func schtasks(args ...string) error {
	out, err := systemCommand("schtasks.exe", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("schtasks %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}
func taskExists() bool { return systemCommand("schtasks.exe", "/Query", "/TN", Name).Run() == nil }

// registerTask creates or replaces the task. The definition is a UTF-16 file,
// the encoding schtasks expects for /XML.
func registerTask(d Deployment) error { return registerDefinition(utf16File(taskXML(d))) }
func registerDefinition(data []byte) error {
	file := filepath.Join(root(), "task.xml")
	if err := atomicfile.Write(file, data, 0600); err != nil {
		return err
	}
	defer os.Remove(file)
	return schtasks("/Create", "/F", "/TN", Name, "/XML", file)
}

// registeredTask reads the definition the way Task Scheduler stores it, so an
// update that fails can put the same one back.
func registeredTask() ([]byte, error) {
	directory, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(directory, "Tasks", Name))
}

// The rule follows the installed binary: without it, inbound connections from
// other devices are dropped because background processes get no firewall prompt.
func addFirewallRule(program string) error {
	removeFirewallRule(program)
	out, err := systemCommand("netsh.exe", "advfirewall", "firewall", "add", "rule", "name="+Name, "dir=in", "action=allow", "enable=yes", "profile=any", "program="+program).CombinedOutput()
	if err != nil {
		return fmt.Errorf("firewall rule: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
func removeFirewallRule(program string) {
	systemCommand("netsh.exe", "advfirewall", "firewall", "delete", "rule", "name="+Name, "program="+program).Run()
}

// running reports whether any process runs the given image, which is how a
// task's state is checked without parsing localized schtasks output.
func running(image string) (bool, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), filepath.Base(image)) {
			continue
		}
		process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
		if err != nil {
			continue
		}
		buf := make([]uint16, windows.MAX_LONG_PATH)
		size := uint32(len(buf))
		err = windows.QueryFullProcessImageName(process, 0, &buf[0], &size)
		windows.CloseHandle(process)
		if err == nil && strings.EqualFold(windows.UTF16ToString(buf[:size]), image) {
			return true, nil
		}
	}
	if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return false, nil
	}
	return false, err
}
func waitFor(what string, timeout time.Duration, done func() (bool, error)) error {
	deadline := time.Now().Add(timeout)
	for {
		ok, err := done()
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s", what)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
func healthy(listen string, timeout time.Duration) error {
	client := &http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return waitFor("the management API", timeout, func() (bool, error) {
		response, err := client.Get("http://" + listen + "/api/health")
		if err != nil {
			return false, nil
		}
		response.Body.Close()
		return response.StatusCode == 200, nil
	})
}

// startTask and stopTask also enable and disable it, so the watchdog
// repetition neither revives a stopped instance nor skips a started one.
func startTask(d Deployment) error {
	if err := schtasks("/Change", "/TN", Name, "/ENABLE"); err != nil {
		return err
	}
	if ok, err := running(d.Executable); err != nil || ok {
		return err
	}
	if err := schtasks("/Run", "/TN", Name); err != nil {
		return err
	}
	if err := healthy(d.Listen, 20*time.Second); err != nil {
		return fmt.Errorf("%w; the task runs only while %s is signed in to Windows", err, d.Account)
	}
	return nil
}
func stopTask(d Deployment) error {
	if err := schtasks("/Change", "/TN", Name, "/DISABLE"); err != nil {
		return err
	}
	schtasks("/End", "/TN", Name) // fails harmlessly when not running
	return waitFor("wslpp to exit", 20*time.Second, func() (bool, error) {
		ok, err := running(d.Executable)
		return !ok, err
	})
}
