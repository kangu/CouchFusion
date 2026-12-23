//go:build linux || darwin

package managed

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"golang.org/x/sys/unix"
)

func (t tree) parent(name string) (*os.File, string, error) {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") {
		return nil, "", fs.ErrInvalid
	}
	f, err := t.Open(path.Dir(name))
	if err != nil {
		return nil, "", err
	}
	return f.(*os.File), path.Base(name), nil
}

func (t tree) absent(name string) bool {
	parent, base, err := t.parent(name)
	if err != nil {
		return false
	}
	defer parent.Close()
	var stat unix.Stat_t
	return errors.Is(unix.Fstatat(int(parent.Fd()), base, &stat, unix.AT_SYMLINK_NOFOLLOW), unix.ENOENT)
}

// createExclusive publishes the complete file with linkat. A new component or
// a dangling symlink appearing during restore wins, without being overwritten.
func (t tree) createExclusive(name string, b []byte, mode uint32) error {
	parent, base, err := t.parent(name)
	if err != nil {
		return err
	}
	defer parent.Close()
	dir := int(parent.Fd())
	temp := ".restore-" + randomID()
	fd, err := unix.Openat(dir, temp, unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_WRONLY|unix.O_NOFOLLOW, mode)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(dir, temp, 0)
	f := os.NewFile(uintptr(fd), temp)
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return unix.Linkat(dir, temp, dir, base, 0)
}

// Source and trash can be separate systemd bind mounts. First keep a complete
// private backup. Verify both contents and identity again at the point of removal.
func (t tree) removeMatching(name, expected string) error {
	parent, base, err := t.parent(name)
	if err != nil {
		return err
	}
	defer parent.Close()
	dir := int(parent.Fd())
	fd, err := unix.Openat(dir, base, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), base)
	defer f.Close()
	var file, entry unix.Stat_t
	if err = unix.Fstat(fd, &file); err != nil || file.Mode&unix.S_IFMT != unix.S_IFREG {
		return fs.ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(f, maxComponentBytes+1))
	if err != nil || len(b) > maxComponentBytes || fileHash(b) != expected {
		return fs.ErrInvalid
	}
	if err = unix.Fstatat(dir, base, &entry, unix.AT_SYMLINK_NOFOLLOW); err != nil || entry.Dev != file.Dev || entry.Ino != file.Ino || entry.Size != file.Size {
		return fs.ErrInvalid
	}
	return unix.Unlinkat(dir, base, 0)
}
