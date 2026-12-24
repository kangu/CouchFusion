//go:build darwin || linux

package app

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"syscall"

	"github.com/nuxt-apps/couchfusion/internal/processes"
)

func runRepairCommand(ctx context.Context, env []string, script string, onOutput func(string)) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "bash", "--noprofile", "--norc", "-s")
	cmd.Env = append(env, "BASH_ENV=/dev/null")
	// Bash defers a trapped signal until its foreground command completes.
	// Signal only the shell, so apt, brew and the Bun pipeline finish their
	// current operation while the job still owns the system mutation lease.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.Stdin = strings.NewReader("trap 'exit 130' TERM\n{\n" + script + "\n} </dev/null\n")
	var output []byte
	var err error
	if onOutput == nil {
		output, err = cmd.Output()
	} else {
		// Never forward the command's raw output to the job log. Only the
		// installer-specific parser can turn stdout into public progress.
		var wait func() error
		wait, err = processes.StartWithOutput(cmd, func(stream, line string) {
			if stream == "stdout" {
				onOutput(line)
			}
		}, func() {})
		if err == nil {
			err = wait()
		}
	}
	if err != nil {
		return nil, errors.New("noninteractive install failed")
	}
	return output, nil
}
