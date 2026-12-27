package netswitch

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/atomicfile"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/paths"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/wslconfig"
)

const (
	maxFileSize = 1 << 20
	keepBackups = 3
)

var errChanged = errors.New(".wslconfig was changed by another program in the meantime")

// content is a file's bytes, or its absence.
type content struct {
	data   []byte
	exists bool
}

func (c content) equal(other content) bool {
	return c.exists == other.exists && bytes.Equal(c.data, other.data)
}
func (c content) hash() string {
	if !c.exists {
		return ""
	}
	sum := sha256.Sum256(c.data)
	return hex.EncodeToString(sum[:])
}

// accessError means that a file was replaced, but that its owner or access
// rights are not exactly the earlier ones.
type accessError struct{ err error }

func (e *accessError) Error() string { return e.err.Error() }
func (e *accessError) Unwrap() error { return e.err }

// fileOperations are the single steps that change something on disk.
type fileOperations struct {
	replace func(path string, data []byte) error // keeps attributes and access rights
	create  func(path string, data []byte) error // fails when the file exists
	remove  func(path string) error
	record  func(path string, data []byte) error
}

func systemFiles() fileOperations {
	return fileOperations{
		replace: replaceFile, create: createFile, remove: os.Remove,
		record: func(path string, data []byte) error { return atomicfile.Write(path, data, 0600) },
	}
}

// store is the .wslconfig of one user profile.
type store struct {
	profile string
	link    string // the name in the profile
	path    string // the file itself, which differs for a symbolic link
	fileOperations
	warn func(error) // told about an accessError; may be nil
}

func openStore(profile string, operations fileOperations) (*store, error) {
	link := filepath.Join(profile, ".wslconfig")
	s := &store{profile: profile, link: link, path: link, fileOperations: operations}
	if _, err := os.Stat(profile); err != nil {
		return nil, err
	}
	info, err := os.Lstat(link)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		if s.path, err = filepath.EvalSymlinks(link); err != nil {
			return nil, fmt.Errorf("%s is a link that cannot be followed: %w", link, err)
		}
		if info, err = os.Stat(s.path); err != nil {
			return nil, err
		}
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not an ordinary file", s.path)
	}
	return s, nil
}

func readContent(path string) (content, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return content{}, nil
	}
	if err != nil {
		return content{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil {
		return content{}, err
	}
	if len(data) > maxFileSize {
		return content{}, errors.New(path + " exceeds 1 MiB")
	}
	return content{data: data, exists: true}, nil
}
func (s *store) read() (content, error) { return readContent(s.path) }

// write changes the file only if it still has the expected content, and checks
// the result.
func (s *store) write(from, to content) error {
	now, err := s.read()
	if err != nil {
		return err
	}
	if !now.equal(from) {
		return errChanged
	}
	if from.equal(to) {
		return nil
	}
	err = s.put(from, to)
	var access *accessError
	if err != nil && !errors.As(err, &access) {
		return err
	}
	if now, err = s.read(); err != nil {
		return fmt.Errorf("the file was written but cannot be read: %w", err)
	}
	if !now.equal(to) {
		return errors.New("the file was written but contains something else")
	}
	if access != nil && s.warn != nil {
		s.warn(access)
	}
	return nil
}

func (s *store) put(from, to content) error {
	if !to.exists {
		return s.remove(s.path)
	}
	if !from.exists {
		return s.create(s.path, to.data)
	}
	return s.replace(s.path, to.data)
}

func (s *store) saveRecord(r wslconfig.Record) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return s.record(wslconfig.RecordPath(s.profile), append(data, '\n'))
}

// lock keeps two switches apart. It is the first thing written, so it is only
// taken after the user has confirmed.
func (s *store) lock() (func(), error) {
	dir := filepath.Dir(wslconfig.RecordPath(s.profile))
	if err := paths.Ensure(dir); err != nil {
		return nil, err
	}
	release, err := paths.LockFile(filepath.Join(dir, "network-switch.lock"))
	if err != nil {
		return nil, fmt.Errorf("another network mode switch may be running: %w", err)
	}
	return release, nil
}

var backupName = regexp.MustCompile(`^\.wslconfig\.wslpp-[0-9]{8}-[0-9]{6}(-[0-9]+)?\.bak$`)

// backup copies the content next to .wslconfig and checks the copy.
func (s *store) backup(c content, now time.Time) (string, error) {
	base := s.link + ".wslpp-" + now.Format("20060102-150405")
	path := base + ".bak"
	for i := 2; ; i++ {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			break
		}
		if i > 100 {
			return "", errors.New("cannot find a free name for the backup")
		}
		path = fmt.Sprintf("%s-%d.bak", base, i)
	}
	if err := s.create(path, c.data); err != nil {
		return "", err
	}
	saved, err := readContent(path)
	if err != nil {
		return "", err
	}
	if !saved.equal(c) {
		return "", errors.New("the backup does not match the file")
	}
	return path, nil
}

// prune deletes all but the newest backups, and never one that is in use.
func (s *store) prune(inUse string) {
	entries, err := os.ReadDir(s.profile)
	if err != nil {
		return
	}
	type backup struct {
		path string
		at   time.Time
	}
	var backups []backup
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && info.Mode().IsRegular() && backupName.MatchString(e.Name()) {
			backups = append(backups, backup{filepath.Join(s.profile, e.Name()), info.ModTime()})
		}
	}
	slices.SortFunc(backups, func(a, b backup) int { return b.at.Compare(a.at) })
	for i, b := range backups {
		if i >= keepBackups && b.path != inUse {
			os.Remove(b.path)
		}
	}
}

// original returns what the file contained before the recorded change.
func (s *store) original(r wslconfig.Record) (content, error) {
	if !r.Existed {
		return content{}, nil
	}
	saved, err := readContent(r.Backup)
	if err != nil {
		return content{}, err
	}
	if !saved.exists {
		return content{}, fmt.Errorf("the backup %s is missing", r.Backup)
	}
	if saved.hash() != r.Before {
		return content{}, fmt.Errorf("the backup %s was changed", r.Backup)
	}
	return saved, nil
}

// undoing works out the content that takes the recorded change back. When the
// file was edited afterwards, only networkingMode goes back and edited is true.
func (s *store) undoing(r wslconfig.Record, now content) (to content, edited bool, err error) {
	if now.hash() == r.Before { // both are empty when there was no file
		return now, false, nil
	}
	if now.hash() == r.After || !now.exists {
		to, err = s.original(r)
		return to, false, err
	}
	change := func() (wslconfig.Edit, error) { return wslconfig.RemoveMode(now.data) }
	if r.HadMode {
		change = func() (wslconfig.Edit, error) { return wslconfig.SetMode(now.data, r.OldMode) }
	}
	e, err := change()
	if err != nil {
		return content{}, true, err
	}
	return content{data: e.Data, exists: true}, true, nil
}

// writeTemporary puts the data next to the target, ready to be moved there.
func writeTemporary(target string, data []byte, mode os.FileMode) (name string, err error) {
	file, err := os.CreateTemp(filepath.Dir(target), ".wslconfig.wslpp-*.tmp")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			os.Remove(file.Name())
		}
	}()
	if err = file.Chmod(mode); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	return file.Name(), errors.Join(err, file.Close())
}
