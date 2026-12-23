//go:build linux || darwin

package managed

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/logging"
)

var redact = logging.NewRedactor(nil)

const toolTimeout = 10 * time.Second

type cappedOutput struct {
	data     bytes.Buffer
	limit    int
	exceeded bool
}

func (b *cappedOutput) Write(p []byte) (int, error) {
	// Keep draining stdout so a subprocess cannot block on a full pipe.
	room := b.limit - b.data.Len()
	if room < len(p) {
		b.exceeded = true
		b.data.Write(p[:room])
		return len(p), nil
	}
	return b.data.Write(p)
}

func limitedCommand(ctx context.Context, bin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent", "LC_ALL=C"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = time.Second
	return cmd
}

// runTool is for short, read-only status commands with an operator-provided
// binary path. No inherited deployment credentials, shell or interactive input.
func runTool(parent context.Context, limit int, bin string, pathDirs []string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, toolTimeout)
	defer cancel()
	cmd := limitedCommand(ctx, bin, args...)
	if len(pathDirs) > 0 {
		cmd.Env = append(cmd.Env, "PATH="+strings.Join(pathDirs, ":")+":/usr/bin:/bin")
	}
	out := &cappedOutput{limit: limit}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if out.exceeded {
		return nil, errFileTooLarge
	}
	return out.data.Bytes(), nil
}
