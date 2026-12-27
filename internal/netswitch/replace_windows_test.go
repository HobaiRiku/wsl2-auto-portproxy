package netswitch

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestReplaceKeepsTheFilesProperties(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".wslconfig")
	if err := createFile(path, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := createFile(path, []byte("two")); err == nil {
		t.Error("an existing file was replaced")
	}
	name, _ := windows.UTF16PtrFromString(path)
	// Only the owner may use the file, and nothing is inherited.
	descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;OW)(A;;FA;;;SY)(A;;FA;;;BA)(A;;FR;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := descriptor.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	if err := windows.SetFileAttributes(name, windows.FILE_ATTRIBUTE_HIDDEN); err != nil {
		t.Fatal(err)
	}
	access := func() string {
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		return sd.String()
	}
	want := access()
	if err := replaceFile(path, []byte("three")); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	attributes, _ := windows.GetFileAttributes(name)
	if string(data) != "three" || attributes&windows.FILE_ATTRIBUTE_HIDDEN == 0 || access() != want {
		t.Errorf("%q, attributes %x, access %s, want %s", data, attributes, access(), want)
	}
	left, _ := os.ReadDir(filepath.Dir(path))
	if len(left) != 1 {
		t.Errorf("files left behind: %v", left)
	}
}

// The folder passes entries on, as a user profile does. ReplaceFileW was seen
// to add an entry to a file that only had inherited ones.
func TestReplaceKeepsTheSecurityDescriptor(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	me := user.User.Sid.String()
	apply := func(path, sddl string) {
		t.Helper()
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err != nil {
			t.Fatal(err)
		}
		acl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		control, _, err := sd.Control()
		if err != nil {
			t.Fatal(err)
		}
		protection := windows.SECURITY_INFORMATION(windows.UNPROTECTED_DACL_SECURITY_INFORMATION)
		if control&windows.SE_DACL_PROTECTED != 0 {
			protection = windows.PROTECTED_DACL_SECURITY_INFORMATION
		}
		if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|protection, nil, nil, acl, nil); err != nil {
			t.Fatal(err)
		}
	}
	for name, sddl := range map[string]string{
		"as created":             "",
		"inherited only":         "D:",
		"inherited and explicit": "D:(A;;FR;;;WD)",
		"explicit deny":          "D:(D;;DC;;;WD)(A;;FR;;;BU)",
		"protected":              "D:P(A;;FA;;;" + me + ")(A;;FA;;;SY)",
		"protected, no admins":   "D:P(A;;FA;;;" + me + ")",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			apply(dir, "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;"+me+")")
			path := filepath.Join(dir, ".wslconfig")
			if err := os.WriteFile(path, []byte("one"), 0600); err != nil {
				t.Fatal(err)
			}
			if sddl != "" {
				apply(path, sddl)
			}
			want, err := readSecurity(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{"two", "three"} {
				if err := replaceFile(path, []byte(text)); err != nil {
					t.Fatal(err)
				}
				got, err := readSecurity(path)
				if err != nil {
					t.Fatal(err)
				}
				if data, _ := os.ReadFile(path); string(data) != text || got.String() != want.String() {
					t.Errorf("%q has %s, want %s", data, got, want)
				}
			}
		})
	}
}

// Without the real ReplaceFileW quirk, the repair itself must still work.
func TestRestoreSecurityRemovesAnAddedEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	want, err := readSecurity(path)
	if err != nil {
		t.Fatal(err)
	}
	added, err := windows.SecurityDescriptorFromString("D:(A;;FA;;;BG)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, _ := added.DACL()
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	if changed, _ := readSecurity(path); changed.String() == want.String() {
		t.Fatal("the entry was not added")
	}
	if err := restoreSecurity(path, want); err != nil {
		t.Fatal(err)
	}
	if got, _ := readSecurity(path); got.String() != want.String() {
		t.Errorf("%s, want %s", got, want)
	}
}
