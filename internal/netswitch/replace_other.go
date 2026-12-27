//go:build !windows

package netswitch

import "os"

func replaceFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	name, err := writeTemporary(path, data, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer os.Remove(name)
	return os.Rename(name, path)
}

func createFile(path string, data []byte) error {
	name, err := writeTemporary(path, data, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(name)
	return os.Link(name, path) // unlike Rename, never replaces a file
}
