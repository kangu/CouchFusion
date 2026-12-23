//go:build linux || darwin

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedAgentRunnerAcceptsExistingSpecAndUsesSandbox(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "apps/blog"), 0700); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "fake")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\ncat\n"), 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"agent-runner", "--spec-dir", dir, "--workspace", dir, "--codex", fake, "--app", "blog"}
	var out bytes.Buffer
	write := func(body string) {
		out.Reset()
		if err := os.WriteFile(filepath.Join(dir, "blog.json"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"jobId":"abc","kind":"component","prompt":"make a page hero","model":"test-model","reasoningEffort":"high"}`)
	if err := run(t.Context(), args, &out); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"exec\n--json", "-C\n" + filepath.Join(dir, "apps/blog"), "--sandbox\nworkspace-write", "sandbox_workspace_write.network_access=false", `approval_policy="never"`, "-m\ntest-model", `model_reasoning_effort="high"`, "never start nuxt dev", "Component request:\n\nmake a page hero"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("missing runner input %q", part)
		}
	}
	write(`{"jobId":"abc","kind":"request","prompt":"make a page"}`)
	if err := run(t.Context(), args, &out); err != nil || !strings.Contains(out.String(), ".couchfusion/request/operations.json") || !strings.Contains(out.String(), "page.create") {
		t.Fatal("missing request context", err)
	}
	write(`{"jobId":"abc","prompt":"continue","threadId":"thread-2"}`)
	if err := run(t.Context(), args, &out); err != nil || !strings.HasSuffix(out.String(), "resume\nthread-2\n-\ncontinue") {
		t.Fatal("bad resume", err)
	}
	for _, bad := range []string{
		`{"jobId":"t","prompt":""}`, `{"jobId":"../abc","prompt":"test"}`,
		`{"jobId":"t","prompt":"x","threadId":"--flag"}`, `{"jobId":"t","prompt":"test","kind":"unrelated"}`,
		`{"jobId":"t","prompt":"x","model":"--flag"}`, `{"jobId":"t","prompt":"x","reasoningEffort":"other"}`,
	} {
		write(bad)
		if err := run(t.Context(), args, &out); err == nil || out.Len() > 0 {
			t.Fatal("ran malformed spec")
		}
	}
	args[len(args)-1] = "../blog"
	if err := run(t.Context(), args, &out); err == nil {
		t.Fatal("unsafe app name")
	}
}
