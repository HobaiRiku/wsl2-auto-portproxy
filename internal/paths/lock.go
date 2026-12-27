package paths

import (
	"fmt"
	"os"
	"path/filepath"
)

// Lock holds an OS file lock for this data root. The persistent file is harmless;
// the kernel releases the lock on exit, including a crashed process.
func Lock(home string) (func(), error) {
	release, err := LockFile(filepath.Join(home, "instance.lock"))
	if err != nil {
		return nil, fmt.Errorf("data root already in use or cannot be locked: %w", err)
	}
	return release, nil
}

// LockFile is Lock for a file of any name.
func LockFile(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(file); err != nil {
		file.Close()
		return nil, err
	}
	return func() { file.Close() }, nil
}
