package netswitch

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

const fileSecurity = windows.OWNER_SECURITY_INFORMATION | windows.GROUP_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION

// readSecurity returns the owner, group and access rights of a file, with the
// marks that tell inherited entries from the file's own.
func readSecurity(path string) (*windows.SECURITY_DESCRIPTOR, error) {
	return windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, fileSecurity)
}

// restoreSecurity gives the file exactly the descriptor it had. ReplaceFileW
// merges access rights, and was seen to leave an entry that the file did not
// have before.
func restoreSecurity(path string, want *windows.SECURITY_DESCRIPTOR) error {
	now, err := readSecurity(path)
	if err != nil {
		return err
	}
	if now.String() == want.String() {
		return nil
	}
	// SetNamedSecurityInfo would work out the inherited entries again. This
	// call stores the list as it is.
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	control, _, err := want.Control()
	if err != nil {
		return err
	}
	if control&windows.SE_DACL_AUTO_INHERITED != 0 {
		// Without the request, Windows drops the mark when storing the list.
		if err := want.SetControl(windows.SE_DACL_AUTO_INHERIT_REQ, windows.SE_DACL_AUTO_INHERIT_REQ); err != nil {
			return err
		}
		defer want.SetControl(windows.SE_DACL_AUTO_INHERIT_REQ, 0)
	}
	set := func(access uint32, parts windows.SECURITY_INFORMATION) error {
		file, err := windows.CreateFile(name, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(file)
		return windows.SetKernelObjectSecurity(file, parts, want)
	}
	failure := set(windows.WRITE_DAC, windows.DACL_SECURITY_INFORMATION)
	if owners(now) != owners(want) {
		failure = errors.Join(failure, set(windows.WRITE_OWNER, windows.OWNER_SECURITY_INFORMATION|windows.GROUP_SECURITY_INFORMATION))
	}
	if now, err = readSecurity(path); err != nil {
		return errors.Join(failure, err)
	}
	if now.String() != want.String() {
		return errors.Join(failure, fmt.Errorf("they are %s and were %s", now, want))
	}
	return nil
}

func owners(sd *windows.SECURITY_DESCRIPTOR) string {
	owner, _, _ := sd.Owner()
	group, _, _ := sd.Group()
	return owner.String() + " " + group.String()
}
