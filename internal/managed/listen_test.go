//go:build linux || darwin

package managed

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

func TestPrivateSocketDoesNotReplaceALiveListenerOrFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("x", 115))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "control.sock")
	putFile(t, path, "keep me")
	if ln, err := listenPrivate(path); err == nil {
		ln.Close()
		t.Fatal("overwrote a file")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "keep me" {
		t.Fatal("file lost")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	a, err := listenPrivate(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	meta, err := os.Lstat(path)
	if err != nil || meta.Mode().Perm() != 0600 || meta.Mode()&os.ModeSocket == 0 {
		t.Fatal("listener is not a private socket")
	}
	if b, err := listenPrivate(path); err == nil {
		b.Close()
		t.Fatal("took over active socket")
	}
	if after, err := os.Lstat(path); err != nil || !os.SameFile(meta, after) {
		t.Fatal("replaced another process's socket")
	}
}

func TestServeBindsBeforeRecoveryAndStopsBothTransports(t *testing.T) {
	s := testServer(t)
	reserved, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer reserved.Close()
	port := reserved.Addr().(*net.TCPAddr).Port
	s.cfg.Server.ControlPort = port
	s.cfg.Sites[0].SlotPort = unusedPort(t)
	short, err := os.MkdirTemp("/tmp", "cf-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(short)
	s.cfg.Server.RunDir = short
	if err = s.store.Save(t.Context(), jobs.Snapshot{ID: "test", Type: "test", Status: jobs.Running, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err = s.serve(t.Context()); err == nil {
		t.Fatal("started on occupied TCP port")
	}
	if j, err := s.store.Job(t.Context(), "test"); err != nil || j.Status != jobs.Running {
		t.Fatal("busy listener marked other process's jobs failed")
	}
	reserved.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.serve(ctx) }()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	socket := s.cfg.Socket(port)
	ts := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer ts.CloseIdleConnections()
	client := &http.Client{Transport: ts, Timeout: time.Second}
	for {
		r := tailRequest("GET", api+"/bootstrap", "").WithContext(ctx)
		r.RequestURI = ""
		r.Header.Set("X-Forwarded-Host", fmt.Sprintf("%s:%d", s.cfg.Server.PublicHost, port))
		response, err := client.Do(r)
		if err == nil {
			io.Copy(io.Discard, response.Body)
			response.Body.Close()
			if response.StatusCode != 200 {
				t.Fatal(response.StatusCode)
			}
			break
		}
		select {
		case err := <-done:
			t.Fatalf("exited early: %v", err)
		case <-ctx.Done():
			t.Fatalf("socket not ready: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
	if j, err := s.store.Job(ctx, "test"); err != nil || j.Status != jobs.Failed {
		t.Fatal("interrupted job not reconciled")
	}
	r, err := http.NewRequestWithContext(ctx, "GET", "http://"+addr+api+"/bootstrap", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Tailscale-User-Login", "operator@example.test")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("tunnel response %d", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("failed to drain listeners")
	}
	if _, err := os.Lstat(socket); !os.IsNotExist(err) {
		t.Fatal("leaked Unix socket")
	}
}
