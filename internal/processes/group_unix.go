//go:build unix

package processes

import (
	"os"
	"os/exec"
	"syscall"
)

func configureTaskGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func signalTaskGroup(process *os.Process, signal syscall.Signal) error {
	err := syscall.Kill(-process.Pid, signal)
	if err == syscall.ESRCH {
		return os.ErrProcessDone
	}
	return err
}

func interruptTask(process *os.Process) error { return signalTaskGroup(process, syscall.SIGINT) }
func killTask(process *os.Process) error      { return signalTaskGroup(process, syscall.SIGKILL) }
