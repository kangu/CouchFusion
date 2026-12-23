//go:build linux || darwin

package managed

import (
	"errors"
	"io"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

// Pin both directories. Never reuse a previous job's operations.json, remove
// a pre-existing directory, or follow a link placed in the app by a project.
type requestFolder struct {
	parent *os.File
	files  tree
}

func (t tree) directory(name string) (*os.File, error) {
	f, err := t.Open(name)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil || !st.IsDir() {
		f.Close()
		return nil, fs.ErrInvalid
	}
	return f.(*os.File), nil
}

func newRequestFolder(app tree) (*requestFolder, error) {
	d, err := app.directory(".")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	if err = unix.Mkdirat(int(d.Fd()), ".couchfusion", 0775); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	parent, err := (tree{dir: d}).directory(".couchfusion")
	if err != nil {
		return nil, err
	}
	folder := tree{dir: parent}
	if err = folder.createExclusive(".gitignore", []byte("*\n"), 0664); err != nil && !errors.Is(err, fs.ErrExist) {
		parent.Close()
		return nil, err
	}
	if err = unix.Mkdirat(int(parent.Fd()), "request", 0775); err != nil {
		parent.Close()
		return nil, err
	}
	dir, err := folder.directory("request")
	if err != nil {
		parent.Close()
		return nil, err
	}
	f := &requestFolder{parent: parent, files: tree{dir: dir}}
	if err = unix.Mkdirat(int(dir.Fd()), "pages", 0775); err != nil {
		f.close()
		return nil, err
	}
	return f, nil
}

func (f *requestFolder) write(name string, data []byte) error {
	return f.files.createExclusive(name, data, 0664)
}

func (f *requestFolder) close() error {
	defer f.parent.Close()
	defer f.files.dir.Close()
	return removePinned(f.parent, "request", f.files.dir, 0)
}

func removePinned(parent *os.File, name string, dir *os.File, depth int) error {
	if depth > 64 {
		return fs.ErrInvalid
	}
	fd := int(dir.Fd())
	for {
		names, err := dir.Readdirnames(100)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		for _, n := range names {
			if err = unix.Unlinkat(fd, n, 0); err == nil || errors.Is(err, fs.ErrNotExist) {
				continue
			}
			// A directory cannot be unlinked as a file. Open it without following links.
			child, e := (tree{dir: dir}).directory(n)
			if e != nil {
				return e
			}
			e = removePinned(dir, n, child, depth+1)
			child.Close()
			if e != nil {
				return e
			}
		}
	}
	var pinned, entry unix.Stat_t
	if err := unix.Fstat(fd, &pinned); err != nil {
		return err
	}
	if err := unix.Fstatat(int(parent.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if pinned.Dev != entry.Dev || pinned.Ino != entry.Ino {
		return fs.ErrInvalid
	}
	return unix.Unlinkat(int(parent.Fd()), name, unix.AT_REMOVEDIR)
}
