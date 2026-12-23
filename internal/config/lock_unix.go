//go:build !windows

package config

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// Lock the directory because the configuration file may not exist yet and
// replacing it changes its inode. Closing the descriptor releases the lock.
func lockWorkspace(root string) (func(), error) {
	dir, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		dir.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrConfigChanged
		}
		return nil, err
	}
	return func() { dir.Close() }, nil
}
