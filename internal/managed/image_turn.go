//go:build linux || darwin

package managed

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/agent/protocol"
)

// Use a native image input on an ephemeral thread. Neither app-server stderr
// nor protocol errors (which can echo the original input) go to the journal.
func runScreenshot(ctx context.Context, spec runSpec, specDir, dir, codex string, out io.Writer) error {
	image, err := readScreenshot(ctx, specDir, spec.JobID)
	if err != nil {
		return errors.New("could not receive screenshot")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, codex, "app-server", "-c", "notify=[]", "-c", "sandbox_workspace_write.network_access=false")
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	client := protocol.NewClient(stdin, stdout, protocol.Options{MaxMessageBytes: 16 << 20})
	defer client.Close()
	if err = imageTurn(ctx, client, spec, dir, image, json.NewEncoder(out)); err != nil {
		return errors.New("Codex did not complete the screenshot request")
	}
	return nil
}

func imageTurn(ctx context.Context, c *protocol.Client, spec runSpec, dir, image string, out *json.Encoder) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Refuse interactive requests even if they arrive before turn/start returns.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-c.Done():
				return
			case req := <-c.ServerRequests():
				if err := c.Respond(ctx, req.ID, nil, &protocol.RPCError{Code: -32601, Message: "Interactive requests are unavailable"}); err != nil {
					cancel()
					return
				}
			}
		}
	}()
	init := protocol.InitializeParams{ClientInfo: protocol.ClientInfo{Name: "couchfusion", Version: "1"}}
	if err := c.Call(ctx, "initialize", init, nil); err != nil {
		return err
	}
	if err := c.Notify(ctx, "initialized", nil); err != nil {
		return err
	}
	var thread protocol.ThreadResponse
	params := map[string]any{"cwd": dir, "ephemeral": true, "sandbox": "workspace-write", "approvalPolicy": "never", "model": optional(spec.Model)}
	if err := c.Call(ctx, "thread/start", params, &thread); err != nil {
		return err
	}
	if thread.Thread.ID == "" {
		return protocol.ErrProtocol
	}
	turn := map[string]any{
		"threadId": thread.Thread.ID, "effort": optional(spec.ReasoningEffort),
		"input": []map[string]string{{"type": "text", "text": spec.text()}, {"type": "image", "url": image}},
	}
	if err := c.Call(ctx, "turn/start", turn, nil); err != nil {
		return err
	}
	var usage *jsonlUsage
	for {
		var n protocol.Notification
		select {
		case <-ctx.Done():
			return ctx.Err()
		case n = <-c.Notifications():
		case <-c.Done():
			// A short-lived app-server can close immediately after its last line.
			select {
			case n = <-c.Notifications():
			default:
				return protocol.ErrClosed
			}
		}
		var event struct {
			Item       struct{ Type, Text string }
			TokenUsage struct{ Total *agentUsage }
			Turn       struct{ Status string }
		}
		switch n.Method {
		case "turn/started", "item/completed", "thread/tokenUsage/updated", "turn/completed":
			if err := json.Unmarshal(n.Params, &event); err != nil {
				return err
			}
		default:
			continue
		}
		var line map[string]any
		switch n.Method {
		case "turn/started":
			line = map[string]any{"type": "turn.started"}
		case "item/completed":
			if event.Item.Type == "agentMessage" && !strings.Contains(event.Item.Text, "data:image/") {
				line = map[string]any{"type": "item.completed", "item": map[string]string{"type": "agent_message", "text": event.Item.Text}}
			}
		case "thread/tokenUsage/updated":
			if u := event.TokenUsage.Total; u != nil {
				usage = &jsonlUsage{u.Input, u.Cached, u.Output}
			}
		case "turn/completed":
			if event.Turn.Status != "completed" {
				return protocol.ErrProtocol
			}
			return out.Encode(map[string]any{"type": "turn.completed", "usage": usage})
		}
		if line != nil {
			if err := out.Encode(line); err != nil {
				return err
			}
		}
	}
}
