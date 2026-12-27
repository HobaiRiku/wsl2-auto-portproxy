package netswitch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procReplaceFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")

// replaceFile keeps the attributes and access rights of the file, which moving
// a new file over it would not.
func replaceFile(path string, data []byte) error {
	security, err := readSecurity(path)
	if err != nil {
		return fmt.Errorf("read the access rights of %s: %w", path, err)
	}
	name, err := writeTemporary(path, data, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(name)
	target, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	replacement, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	// Without a name for the old file, a failure halfway can lose it.
	aside := name + ".old"
	old, err := windows.UTF16PtrFromString(aside)
	if err != nil {
		return err
	}
	ok, _, callErr := procReplaceFile.Call(uintptr(unsafe.Pointer(target)), uintptr(unsafe.Pointer(replacement)), uintptr(unsafe.Pointer(old)), 0, 0, 0)
	if ok != 0 {
		os.Remove(aside) // the caller has its own backup
		if err := restoreSecurity(path, security); err != nil {
			return &accessError{err}
		}
		return nil
	}
	err = fmt.Errorf("replace %s: %w", path, callErr)
	if _, statErr := os.Lstat(path); errors.Is(statErr, fs.ErrNotExist) {
		return errors.Join(err, move(aside, path))
	}
	return err
}

func createFile(path string, data []byte) error {
	name, err := writeTemporary(path, data, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(name)
	return move(name, path)
}

// move fails when the destination exists.
func move(from, to string) error {
	source, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	destination, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(source, destination, windows.MOVEFILE_WRITE_THROUGH)
}
