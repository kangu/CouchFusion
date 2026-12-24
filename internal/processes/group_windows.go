package processes

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

func configureTaskGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

func interruptTask(process *os.Process) error {
	return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(process.Pid))
}

func killTask(process *os.Process) error {
	if dir, err := windows.GetSystemDirectory(); err == nil {
		if exec.Command(filepath.Join(dir, "taskkill.exe"), "/PID", strconv.Itoa(process.Pid), "/T", "/F").Run() == nil {
			return nil
		}
	}
	return process.Kill()
}
