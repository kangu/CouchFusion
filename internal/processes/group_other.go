//go:build !unix && !windows

package processes

import (
	"os"
	"os/exec"
)

func configureTaskGroup(*exec.Cmd)            {}
func interruptTask(process *os.Process) error { return process.Signal(os.Interrupt) }
func killTask(process *os.Process) error      { return process.Kill() }
