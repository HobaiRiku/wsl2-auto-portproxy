//go:build windows

package windowsservice

import (
	"os"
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
