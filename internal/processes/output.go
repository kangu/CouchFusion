package processes

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// StartWithOutput starts cmd and returns its single-use wait function. Keep the
// read ends independent of cmd.Wait, which closes StdoutPipe and StderrPipe
// even when scanners still have unread data. Both callbacks may run concurrently.
func StartWithOutput(cmd *exec.Cmd, line func(stream, text string), incomplete func()) (func() error, error) {
	out, stdout, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer stdout.Close()
	errout, stderr, err := os.Pipe()
	if err != nil {
		out.Close()
		return nil, err
	}
	defer stderr.Close()
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		out.Close()
		errout.Close()
		return nil, err
	}
	var readers sync.WaitGroup
	scan := func(stream string, reader *os.File) {
		defer readers.Done()
		defer reader.Close()
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 16*1024), 64*1024)
		for scanner.Scan() {
			line(stream, scanner.Text())
		}
		if scanner.Err() != nil {
			incomplete()
			// A line above the capture limit must not block a child's writes.
			_, _ = io.Copy(io.Discard, reader)
		}
	}
	readers.Add(2)
	go scan("stdout", out)
	go scan("stderr", errout)
	return func() error {
		err := cmd.Wait()
		// A detached descendant may keep the inherited write end open.
		// Bound shutdown even when the main process has already exited.
		timer := time.AfterFunc(2*time.Second, func() {
			out.Close()
			errout.Close()
		})
		defer timer.Stop()
		readers.Wait()
		return err
	}, nil
}
