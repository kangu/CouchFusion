//go:build linux || darwin

package managed

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// tree implements fs.FS with stricter semantics than os.DirFS. Only the
// operator-supplied root is trusted. Workspace files and parent directories
// are opened relative to directory descriptors, never through symlinks.
type tree struct {
	root   string
	prefix string
	dir    *os.File // optional pinned root for short-lived writable directories
}

func (s *server) appFiles(id string) tree {
	return tree{root: s.cfg.Workspace.Root, prefix: "apps/" + id}
}

func (t tree) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
		return nil, fs.ErrInvalid
	}
	if t.prefix != "" {
		if name == "." {
			name = t.prefix
		} else {
			name = t.prefix + "/" + name
		}
	}
	if !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	f, err := t.openRoot()
	if err != nil {
		return nil, err
	}
	if name == "." {
		return f, nil
	}
	for part := range strings.SplitSeq(name, "/") {
		fd, err := unix.Openat(int(f.Fd()), part, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
		f.Close()
		if err != nil {
			return nil, &fs.PathError{Op: "openat", Path: name, Err: err}
		}
		f = os.NewFile(uintptr(fd), part)
	}
	info, err := f.Stat()
	if err != nil || (!info.Mode().IsRegular() && !info.IsDir()) {
		f.Close()
		return nil, fs.ErrInvalid
	}
	return f, nil
}

func (t tree) openRoot() (*os.File, error) {
	if t.dir == nil {
		return os.Open(t.root)
	}
	fd, err := unix.Openat(int(t.dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "."), nil
}

func (t tree) isDir(name string) bool {
	info, err := fs.Stat(t, name)
	return err == nil && info.IsDir()
}

var errFileTooLarge = errors.New("file exceeds size limit")

func (t tree) read(name string, limit int64) ([]byte, error) {
	f, err := t.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, errFileTooLarge
	}
	return data, err
}
