//go:build linux || darwin

package managed

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

type unitState struct {
	active, result string
	pid            int
	memory         *uint64
	exit           int
}

func (u unitState) running() bool {
	return u.active == "active" || u.active == "activating" || u.active == "reloading"
}

// Production delegates to preinstalled, isolated systemd units. The local
// runner only launches argv arrays from an explicit process_group fixture.
type unitManager struct {
	cfg   *config.Config
	mu    sync.Mutex
	local map[string]*localProcess
	log   func(unit, stream, text string)
}

type localProcess struct {
	pid  int
	done chan struct{}
	exit int
}

func newUnits(c *config.Config) *unitManager {
	return &unitManager{cfg: c, local: map[string]*localProcess{}}
}

func (m *unitManager) allowed(unit string) bool {
	for _, site := range m.cfg.Sites {
		if unit == site.DevUnit || unit == site.AgentUnit || unit == site.RegistryUnit {
			return true
		}
		if p := site.Prod; p != nil && (unit == p.Unit || unit == p.BuildUnit) {
			return true
		}
	}
	return false
}

func (m *unitManager) state(ctx context.Context, unit string) (unitState, error) {
	if !m.allowed(unit) {
		return unitState{}, errors.New("unknown workload unit")
	}
	if m.cfg.Server.Runner == "process_group" {
		m.mu.Lock()
		defer m.mu.Unlock()
		p := m.local[unit]
		if p == nil {
			return unitState{active: "inactive"}, nil
		}
		select {
		case <-p.done:
			if p.exit == 0 {
				return unitState{active: "inactive", result: "success"}, nil
			}
			return unitState{active: "failed", result: "exit-code", exit: p.exit}, nil
		default:
			return unitState{active: "active", pid: p.pid, result: "success"}, nil
		}
	}
	raw, err := runTool(ctx, 64<<10, m.cfg.Toolchain.Systemctl, nil, "show", unit, "-p", "ActiveState,MainPID,MemoryCurrent,Result,ExecMainStatus")
	if err != nil {
		return unitState{}, err
	}
	p := properties(raw)
	st := unitState{active: p["ActiveState"], result: p["Result"]}
	st.pid, _ = strconv.Atoi(p["MainPID"])
	st.exit, _ = strconv.Atoi(p["ExecMainStatus"])
	if n, err := strconv.ParseUint(p["MemoryCurrent"], 10, 64); err == nil {
		st.memory = &n
	}
	if st.active == "" {
		return unitState{}, errors.New("missing unit state")
	}
	return st, nil
}

func (m *unitManager) action(ctx context.Context, op, unit string) error {
	if !m.allowed(unit) || (op != "start" && op != "stop" && op != "restart") {
		return errors.New("operation is not configured")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.cfg.Server.Runner == "systemd" {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		return limitedCommand(ctx, m.cfg.Toolchain.Systemctl, op, unit).Run()
	}
	if op == "stop" || op == "restart" {
		if err := m.stopLocal(unit); err != nil {
			return err
		}
	}
	if op == "stop" {
		return nil
	}
	_, err := m.startLocal(unit, false, m.log)
	return err
}

func (m *unitManager) once(parent context.Context, unit string, timeout time.Duration) error {
	return m.onceLogged(parent, unit, timeout, m.log)
}

func (m *unitManager) onceLogged(parent context.Context, unit string, timeout time.Duration, log func(string, string, string)) error {
	if !m.allowed(unit) {
		return errors.New("unknown workload unit")
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.cfg.Server.Runner == "systemd" {
		err := limitedCommand(ctx, m.cfg.Toolchain.Systemctl, "start", unit).Run()
		if ctx.Err() != nil {
			_ = m.action(context.Background(), "stop", unit)
			return ctx.Err()
		}
		return err
	}
	p, err := m.startLocal(unit, true, log)
	if err != nil {
		return err
	}
	select {
	case <-p.done:
		if p.exit != 0 {
			return fmt.Errorf("%s exited with status %d", unit, p.exit)
		}
		return nil
	case <-ctx.Done():
		_ = m.stopLocal(unit)
		return ctx.Err()
	}
}

func (m *unitManager) startLocal(unit string, once bool, log func(string, string, string)) (*localProcess, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.local[unit]; p != nil {
		select {
		case <-p.done:
		default:
			if once {
				return nil, errors.New("unit already active")
			}
			return p, nil
		}
	}
	d, ok := m.cfg.ProcessGroup[unit]
	if !ok || len(d.Argv) == 0 {
		return nil, errors.New("no local definition for unit")
	}
	cmd := exec.Command(d.Argv[0], d.Argv[1:]...)
	cmd.Dir = d.CWD
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent", "LC_ALL=C"}
	for _, file := range d.EnvFiles {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		for line := range strings.SplitSeq(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if ok && k != "" {
				cmd.Env = append(cmd.Env, k+"="+strings.Trim(v, "\"'"))
			}
		}
	}
	for k, v := range d.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	if log != nil {
		cmd.Stdout = &unitWriter{stream: "stdout", unit: unit, log: log}
		cmd.Stderr = &unitWriter{stream: "stderr", unit: unit, log: log}
	}
	if d.StdoutAppend != "" {
		f, err := os.OpenFile(d.StdoutAppend, os.O_CREATE|os.O_WRONLY|os.O_APPEND|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		cmd.Stdout = f
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &localProcess{pid: cmd.Process.Pid, done: make(chan struct{})}
	m.local[unit] = p
	go func() {
		_ = cmd.Wait()
		p.exit = cmd.ProcessState.ExitCode()
		close(p.done)
	}()
	return p, nil
}

func (m *unitManager) stopLocal(unit string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.local[unit]
	if p == nil {
		return nil
	}
	select {
	case <-p.done:
		return nil
	default:
	}
	if err := syscall.Kill(-p.pid, syscall.SIGINT); err != nil && err != syscall.ESRCH {
		return err
	}
	select {
	case <-p.done:
		return nil
	case <-time.After(3 * time.Second):
		if err := syscall.Kill(-p.pid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
			return err
		}
		<-p.done
		return nil
	}
}

func (m *unitManager) close() {
	// Managed systemd units survive control-plane restarts. Stop only children
	// of this process in the local development runner.
	for unit := range m.cfg.ProcessGroup {
		_ = m.stopLocal(unit)
	}
}

type unitWriter struct {
	unit, stream, partial string
	log                   func(unit, stream, text string)
	dropping              bool
}

func (w *unitWriter) Write(b []byte) (int, error) {
	// Preserve line boundaries so a token split over two writes is still redacted.
	rest := string(b)
	for rest != "" {
		part, next, done := strings.Cut(rest, "\n")
		if len(w.partial)+len(part) > 64<<10 {
			w.partial = ""
			w.dropping = true
		}
		if !w.dropping {
			w.partial += part
		}
		if done {
			if !w.dropping {
				w.log(w.unit, w.stream, w.partial)
			}
			w.partial = ""
			w.dropping = false
		}
		rest = next
	}
	return len(b), nil
}
