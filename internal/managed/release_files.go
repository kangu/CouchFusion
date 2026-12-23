//go:build linux || darwin

package managed

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// Snapshots are shared with the build account. Releases must be readable by
// the production group and immune to subsequent changes in the build tree.
type copyMode struct {
	directory, regular, executable os.FileMode
	snapshot                       bool
}

var (
	snapshotMode = copyMode{0770, 0660, 0770, true}
	releaseMode  = copyMode{0750, 0640, 0750, false}
)

func excludedFromBuild(name string) bool {
	switch name {
	case "node_modules", ".nuxt", ".nuxt-public", ".nuxt-admin", ".output", ".output_admin", ".git", "test-results", ".couchfusion":
		return true
	}
	return strings.HasPrefix(name, ".env") || strings.HasPrefix(name, "._")
}

// Packaged directories are setgid. Let the kernel propagate that bit and the
// owning group. The controller service forbids manually setting special bits.
func newDirectory(parent *os.File, name string, mode os.FileMode) (*os.File, error) {
	if !fs.ValidPath(name) || name == "." || strings.Contains(name, "/") {
		return nil, fs.ErrInvalid
	}
	if err := unix.Mkdirat(int(parent.Fd()), name, uint32(mode.Perm())); err != nil {
		return nil, err
	}
	dir, err := (tree{dir: parent}).directory(name)
	if err != nil {
		return nil, err
	}
	st, err := dir.Stat()
	if err == nil && st.Mode()&os.ModeSetgid == 0 && st.Mode().Perm() != mode.Perm() {
		err = dir.Chmod(mode)
	}
	if err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}

func makeParents(root *os.File, name string, mode os.FileMode) (*os.File, error) {
	d, err := (tree{dir: root}).openRoot()
	if err != nil {
		return nil, err
	}
	if name == "." {
		return d, nil
	}
	for part := range strings.SplitSeq(name, "/") {
		next, err := (tree{dir: d}).directory(part)
		if errors.Is(err, fs.ErrNotExist) {
			next, err = newDirectory(d, part, mode)
		}
		d.Close()
		if err != nil {
			return nil, err
		}
		d = next
	}
	return d, nil
}

func copyRegular(ctx context.Context, src, dst *os.File, name string, mode copyMode, buffer []byte) error {
	in, err := (tree{dir: src}).Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	perm := mode.regular
	if st.Mode().Perm()&0111 != 0 {
		perm = mode.executable
	}
	fd, err := unix.Openat(int(dst.Fd()), name, unix.O_EXCL|unix.O_CREAT|unix.O_WRONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	out := os.NewFile(uintptr(fd), name)
	defer out.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := in.Read(buffer)
		if n > 0 {
			if _, e := out.Write(buffer[:n]); e != nil {
				return e
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if err = out.Chmod(perm); err != nil {
		return err
	}
	return out.Close()
}

func copyLink(src, dst *os.File, relative, name string) error {
	raw := make([]byte, 4096)
	n, err := unix.Readlinkat(int(src.Fd()), name, raw)
	if err != nil {
		return err
	}
	target := string(raw[:n])
	// Keep internal relative links (including Nitro's node_modules links).
	// Reject absolute targets and traversals through other link components.
	if n == 0 || n == len(raw) || path.IsAbs(target) || !fs.ValidPath(path.Join(relative, target)) || strings.ContainsAny(target, "\\\x00") {
		return fs.ErrInvalid
	}
	if path.Clean(target) != strings.TrimPrefix(target, "./") {
		return fs.ErrInvalid
	}
	return unix.Symlinkat(target, int(dst.Fd()), name)
}

func copyDirectory(ctx context.Context, src, dst *os.File, relative string, mode copyMode, buffer []byte) (int, error) {
	if strings.Count(relative, "/") > 128 {
		return 0, fs.ErrInvalid
	}
	total := 0
	for {
		names, err := src.Readdirnames(100)
		if err == io.EOF {
			return total, nil
		}
		if err != nil {
			return total, err
		}
		for _, name := range names {
			if err = ctx.Err(); err != nil {
				return total, err
			}
			if mode.snapshot && excludedFromBuild(name) {
				continue
			}
			if !utf8.ValidString(name) {
				return total, fs.ErrInvalid
			}
			var stat unix.Stat_t
			if err = unix.Fstatat(int(src.Fd()), name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				return total, err
			}
			switch stat.Mode & unix.S_IFMT {
			case unix.S_IFREG:
				err = copyRegular(ctx, src, dst, name, mode, buffer)
				total++
			case unix.S_IFLNK:
				err = copyLink(src, dst, relative, name)
			case unix.S_IFDIR:
				from, e := (tree{dir: src}).directory(name)
				if e != nil {
					return total, e
				}
				to, e := newDirectory(dst, name, mode.directory)
				if e != nil {
					from.Close()
					return total, e
				}
				var n int
				n, err = copyDirectory(ctx, from, to, path.Join(relative, name), mode, buffer)
				from.Close()
				to.Close()
				total += n
			default:
				return total, fs.ErrInvalid
			}
			if err != nil {
				return total, err
			}
		}
	}
}

func copySubtree(ctx context.Context, src tree, parent *os.File, name, relative string, mode copyMode, meta []byte) (int, error) {
	from, err := src.directory(".")
	if err != nil {
		return 0, err
	}
	defer from.Close()
	dst, err := newDirectory(parent, name, mode.directory)
	if err != nil {
		return 0, err
	}
	defer dst.Close()
	n, err := copyDirectory(ctx, from, dst, relative, mode, make([]byte, 128<<10))
	if err == nil && meta != nil {
		err = (tree{dir: dst}).createExclusive("release.json", meta, 0640)
	}
	if err != nil {
		_ = removePinned(parent, name, dst, 0)
	}
	return n, err
}

func switchLink(dir *os.File, name, target string) error {
	fd := int(dir.Fd())
	var entry unix.Stat_t
	if err := unix.Fstatat(fd, name, &entry, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if entry.Mode&unix.S_IFMT != unix.S_IFLNK {
			return fs.ErrInvalid
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp := ".link-" + randomID()
	if err := unix.Symlinkat(target, fd, tmp); err != nil {
		return err
	}
	defer unix.Unlinkat(fd, tmp, 0)
	return unix.Renameat(fd, tmp, fd, name)
}

// Only prune directories identifiable as this site's own dated builds.
// Preserve the current and previous targets even if they fall outside retention.
func pruneBuilds(root tree, site string, releases bool, keep int, protect ...string) int {
	dir, err := root.directory(".")
	if err != nil {
		return 0
	}
	defer dir.Close()
	files := tree{dir: dir}
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return 0
	}
	var names []string
	for _, entry := range entries {
		id := entry.Name()
		stamp, _, hasSuffix := strings.Cut(id, "-")
		if !entry.IsDir() || !releaseID.MatchString(id) || hasSuffix != releases {
			continue
		}
		if _, err := time.Parse(snapshotLayout, stamp); err != nil {
			continue
		}
		if meta, err := metadata(files, id); err == nil && meta.App == site && meta.Snapshot == stamp {
			names = append(names, id)
		}
	}
	removed := 0
	for _, id := range names[:max(0, len(names)-keep)] {
		if slices.Contains(protect, id) {
			continue
		}
		child, err := files.directory(id)
		if err != nil {
			continue
		}
		if removePinned(dir, id, child, 0) == nil {
			removed++
		}
		child.Close()
	}
	return removed
}
