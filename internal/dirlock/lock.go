// Package dirlock provides a nonblocking, process-scoped directory lock.
// Try returns a release function on success. The OS also releases the lock
// if the process exits without calling it.
package dirlock

import "errors"

var ErrBusy = errors.New("directory is locked by another launcher")
