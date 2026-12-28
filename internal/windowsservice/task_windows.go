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

// running reports whether the background instance of the task runs, without
// parsing localized schtasks output.
func running(d Deployment) (bool, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), filepath.Base(d.Executable)) || entry.ProcessID == windows.GetCurrentProcessId() {
			continue
		}
		if p, ok := readProcess(entry.ProcessID); ok && d.background(p) {
			return true, nil
		}
	}
	if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return false, nil
	}
	return false, err
}

// readProcess returns false when the process has ended or is not accessible.
func readProcess(id uint32) (process, bool) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, id)
	if err != nil {
		return process{}, false
	}
	defer windows.CloseHandle(handle)
	image := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(image))
	if err := windows.QueryFullProcessImageName(handle, 0, &image[0], &size); err != nil {
		return process{}, false
	}
	p := process{image: windows.UTF16ToString(image[:size])}
	if line, err := commandLine(handle); err == nil {
		if args, err := windows.DecomposeCommandLine(line); err == nil && len(args) > 0 {
			p.args, p.readable = args[1:], true
		}
	}
	return p, true
}

func commandLine(handle windows.Handle) (string, error) {
	var size uint32
	err := windows.NtQueryInformationProcess(handle, windows.ProcessCommandLineInformation, nil, 0, &size)
	if size < uint32(unsafe.Sizeof(windows.NTUnicodeString{})) {
		return "", fmt.Errorf("read the command line: %w", err)
	}
	// Pointers inside the buffer need its alignment.
	buffer := make([]uintptr, uintptr(size)/unsafe.Sizeof(uintptr(0))+1)
	if err := windows.NtQueryInformationProcess(handle, windows.ProcessCommandLineInformation, unsafe.Pointer(&buffer[0]), size, &size); err != nil {
		return "", fmt.Errorf("read the command line: %w", err)
	}
	text := (*windows.NTUnicodeString)(unsafe.Pointer(&buffer[0]))
	if text.Buffer == nil {
		return "", errors.New("read the command line: it is empty")
	}
	// Length is in bytes.
	return windows.UTF16ToString(unsafe.Slice(text.Buffer, text.Length/2)), nil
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
func startTask(d Deployment) error { return d.task().start() }
func stopTask(d Deployment) error  { return d.task().stop() }

func (d Deployment) task() taskOperations {
	command := func(args ...string) func() error { return func() error { return schtasks(args...) } }
	return taskOperations{
		enable:  command("/Change", "/TN", Name, "/ENABLE"),
		disable: command("/Change", "/TN", Name, "/DISABLE"),
		run:     command("/Run", "/TN", Name),
		end:     command("/End", "/TN", Name),
		running: func() (bool, error) { return running(d) },
		awaitExit: func() error {
			return waitFor("wslpp to exit", 20*time.Second, func() (bool, error) {
				ok, err := running(d)
				return !ok, err
			})
		},
		awaitHealthy: func() error {
			if err := healthy(d.Listen, 20*time.Second); err != nil {
				return fmt.Errorf("the background wslpp does not answer: %w; the task runs only while %s is signed in to Windows", err, d.Account)
			}
			return nil
		},
	}
}
