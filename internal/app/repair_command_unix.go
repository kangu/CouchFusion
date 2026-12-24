//go:build darwin || linux

package app

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"syscall"
)

func runRepairCommand(ctx context.Context, env []string, script string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "bash", "--noprofile", "--norc", "-s")
	cmd.Env = append(env, "BASH_ENV=/dev/null")
	// Bash defers a trapped signal until its foreground command completes.
	// Signal only the shell, so apt, brew and the Bun pipeline finish their
	// current operation while the job still owns the system mutation lease.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.Stdin = strings.NewReader("trap 'exit 130' TERM\n{\n" + script + "\n} </dev/null\n")
	output, err := cmd.Output()
	if err != nil {
		return nil, errors.New("noninteractive install failed")
	}
	return output, nil
}
