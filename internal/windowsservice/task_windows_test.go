//go:build windows

package windowsservice

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/atomicfile"
	"golang.org/x/sys/windows"
)

func TestSystemCommandUsesSystemDirectory(t *testing.T) {
	for _, name := range []string{"schtasks.exe", "netsh.exe"} {
		cmd := systemCommand(name, "/?")
		if cmd.Err != nil || !filepath.IsAbs(cmd.Path) {
			t.Fatalf("%q: %v", cmd.Path, cmd.Err)
		}
		if _, err := os.Stat(cmd.Path); err != nil {
			t.Fatal(err)
		}
	}
}

// The background task has standard rights, but install and earlier versions ran
// as administrator. What they wrote must stay writable for the owner account.
func TestDataFilesGiveTheOwnerFullControl(t *testing.T) {
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := dataAccess(dir, current.Uid); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"config.json", "wslpp.log"} {
		path := filepath.Join(dir, name)
		if err := atomicfile.Write(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		text := descriptor.String()
		// LA is how Windows writes the built-in Administrator.
		if !strings.Contains(text, "(A;ID;FA;;;"+current.Uid+")") && !strings.Contains(text, "(A;ID;FA;;;LA)") {
			t.Errorf("%s: %s", name, text)
		}
	}
}

// Started as wslpp with these arguments, the test program only waits.
func TestMain(m *testing.M) {
	if os.Getenv("WSLPP_TEST_WAIT") != "" {
		os.Stdout.WriteString("ready\n")
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// The commands and the background instance are the same program file.
func TestRunningFindsOnlyTheBackgroundInstance(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	d := Deployment{Executable: exe, Home: filepath.Join(t.TempDir(), "data with spaces")}
	check := func(when string, want bool) {
		t.Helper()
		if got, err := running(d); err != nil || got != want {
			t.Fatalf("%s: running %v, %v; want %v", when, got, err, want)
		}
	}
	start := func(args ...string) (stop func()) {
		t.Helper()
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), "WSLPP_TEST_WAIT=1")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		return func() { in.Close(); cmd.Wait() }
	}
	check("only this process", false)
	stopCommand := start("stop", "--pause-on-exit")
	defer stopCommand()
	check("a command is open", false)
	stopBackground := start("run", "--background", "--home", d.Home, "--listen", "127.0.0.1:1")
	check("background instance", true)
	stopBackground()
	check("background instance ended", false)
}
