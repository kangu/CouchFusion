//go:build linux || darwin

package managed

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
)

type agentUsage struct {
	Input  uint64 `json:"inputTokens"`
	Cached uint64 `json:"cachedInputTokens"`
	Output uint64 `json:"outputTokens"`
}

type agentOutcome struct {
	thread, message                   string
	usage                             *agentUsage
	completed, failed, sandboxFailure bool
	partial                           []byte
}

type jsonlUsage struct {
	Input  uint64 `json:"input_tokens"`
	Cached uint64 `json:"cached_input_tokens"`
	Output uint64 `json:"output_tokens"`
}

func sandboxError(text string) bool {
	s := strings.ToLower(text)
	return strings.Contains(s, "sandbox") && (strings.Contains(s, "not supported") || strings.Contains(s, "failed to apply") || strings.Contains(s, "unavailable") || strings.Contains(s, "landlock") || strings.Contains(s, "bwrap"))
}

// Project an allowlist of public events. Raw commands, terminal output,
// private reasoning and unrecognised event payloads never enter the job store.
func (a *agentOutcome) consume(t *task, line []byte) {
	var event struct {
		Type, Message string
		ThreadID      string `json:"thread_id"`
		Error         struct{ Message string }
		Usage         *jsonlUsage
		Item          struct {
			Type, Text string
			Exit       int    `json:"exit_code"`
			Output     string `json:"aggregated_output"`
			Changes    []struct{ Path string }
		}
	}
	if json.Unmarshal(line, &event) != nil {
		return
	}
	switch event.Type {
	case "thread.started":
		if agentID.MatchString(event.ThreadID) {
			a.thread = event.ThreadID
		}
	case "turn.started":
		t.info("codex.turn", "Codex started working.")
	case "turn.completed":
		a.completed = true
		if u := event.Usage; u != nil {
			a.usage = &agentUsage{u.Input, u.Cached, u.Output}
		}
		t.info("codex.done", "Codex finished.")
	case "turn.failed", "thread.failed", "error":
		if sandboxError(event.Error.Message) || sandboxError(event.Message) {
			a.sandboxFailure = true
		}
		if event.Type == "error" {
			t.warn("codex.error", "Codex reported an error.")
		} else {
			a.failed = true
		}
	case "item.completed":
		item := event.Item
		switch item.Type {
		case "agent_message":
			if text := strings.TrimSpace(item.Text); text != "" {
				a.message = redact.Text(text)
				t.info("codex.message", a.message)
			}
		case "command_execution":
			if sandboxError(item.Output) {
				a.sandboxFailure = true
				return
			}
			label := "Running a project command"
			if item.Exit != 0 {
				label += fmt.Sprintf(" (exit %d)", item.Exit)
			}
			t.info("codex.command", label)
		case "file_change":
			root := t.s.cfg.AppDir(t.snapshot.SiteID)
			var files []string
			for _, c := range item.Changes {
				name := strings.TrimPrefix(c.Path, root+string(filepath.Separator))
				if fs.ValidPath(name) && !strings.HasPrefix(name, ".couchfusion/") {
					files = append(files, name)
				}
			}
			if len(files) > 0 {
				t.info("codex.files", "Changed: "+strings.Join(files, ", "))
			}
		}
	}
}

// EOF can land in the middle of a JSON record while the unit is still
// appending. Keep only the incomplete line and consume it on the next poll.
func (a *agentOutcome) drain(t *task, reader *bufio.Reader, final bool) error {
	for {
		if err := t.ctx.Err(); err != nil {
			return err
		}
		b, err := reader.ReadSlice('\n')
		if len(a.partial)+len(b) > 4<<20 {
			return errFileTooLarge
		}
		a.partial = append(a.partial, b...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == nil || (err == io.EOF && final && len(a.partial) > 0) {
			a.consume(t, a.partial)
			a.partial = a.partial[:0]
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
