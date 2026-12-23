package gitutil

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestUnattendedHTTPCloneUsesHelperWithoutAskingForCredentials(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX test helper")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git unavailable")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_ALLOW_PROTOCOL", "http")
	t.Setenv("NO_PROXY", "127.0.0.1")
	t.Setenv("no_proxy", "127.0.0.1")
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	ask := filepath.Join(home, "ask")
	marker := filepath.Join(home, "asked")
	t.Setenv("GIT_ASKPASS", ask)
	t.Setenv("SSH_ASKPASS", ask)
	t.Setenv("CF_ASK_MARKER", marker)
	if err := os.WriteFile(ask, []byte("#!/bin/sh\n: > \"$CF_ASK_MARKER\"\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var authorized atomic.Bool
	repo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, password, ok := r.BasicAuth(); ok && name == "fixture" && password == "test-only" {
			authorized.Store(true)
			http.Error(w, "fixture has no Git data", http.StatusNotFound)
			return
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="test fixture"`)
		http.Error(w, "private helper data", http.StatusUnauthorized)
	}))
	defer repo.Close()
	for _, helper := range []bool{false, true} {
		if helper {
			config := "[credential]\n  helper = \"!f() { echo username=fixture; echo password=test-only; }; f\"\n"
			if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(WithoutPrompts(t.Context()), 5*time.Second)
		var output bytes.Buffer
		err := Clone(ctx, repo.URL+"/private.git", "main", filepath.Join(home, "site"), "https", false, WithOutput(&output), WithLogger(nil))
		cancel()
		if !errors.Is(err, ErrUnattendedClone) || output.Len() != 0 {
			t.Fatal("unexpected output from private Git request")
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("unattended Git invoked an interactive prompt")
		}
		if authorized.Load() != helper {
			t.Fatalf("expected credential helper use: %v", helper)
		}
	}
}
