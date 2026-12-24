package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/bun"
	"github.com/nuxt-apps/couchfusion/internal/couchdb"
)

type unavailableBun struct{}

func (unavailableBun) Probe(context.Context) (bun.Status, error) {
	return bun.Status{}, errors.New("unsafe executable path")
}

type readyCouch struct{}

func (readyCouch) Probe(context.Context) (couchdb.Status, error) {
	return couchdb.Status{Running: true}, nil
}

func TestOptionalBunCheckCannotBlockNodeSetup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	for name, version := range map[string]string{"node": "v22.12.0", "npm": "10.0.0", "git": "git version 2"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho '"+version+"'\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	h := systemHealth{bun: unavailableBun{}, couchDB: readyCouch{}}
	got, err := h.Check(t.Context(), "")
	if err != nil || !got.Git.Available || !got.Node.Available || !got.CouchDB.Available || got.Bun.Available ||
		got.Bun.Problem == "" || got.Bun.InstallMethod != "" {
		t.Fatalf("one failed optional probe affected unrelated tools: %+v, %v", got, err)
	}
}

func TestNodeToolchainRequiresBothProgramsAndSupportsNuxt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	write := func(name, version string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho '"+version+"'\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, version := range []string{"v18.20.8", "v20.18.9", "v21.5.0", "v22.11.0", "unknown"} {
		write("node", version)
		if status := NodeToolchain(t.Context()); status.Available || status.InstallMethod != "" {
			t.Fatalf("unexpected Node health for %s: %+v", version, status)
		}
	}
	write("node", "v20.19.2")
	if status := NodeToolchain(t.Context()); status.Available || !strings.Contains(status.Problem, "npm") {
		t.Fatalf("missing npm: %+v", status)
	}
	write("npm", "9.2.0")
	for _, version := range []string{"v20.19.2", "v22.12.0", "v24.5.0"} {
		write("node", version)
		if status := NodeToolchain(t.Context()); !status.Available || !strings.Contains(status.Version, version) || !strings.Contains(status.Version, "npm 9.2.0") {
			t.Fatalf("missing usable Node without Bun: %+v", status)
		}
	}
}

func TestNodeRepairDoesNotReplaceCustomOrIncompatibleVersions(t *testing.T) {
	host := repairHost{system: "linux", distro: "debian", canElevate: func() bool { return true }, has: func(string) bool { return true }}
	for _, tt := range []struct{ path, version, candidate, want string }{
		{"/usr/bin/node", "v20.19.2", "", "apt"},
		{"/home/me/.local/bin/node", "v20.19.2", "", ""},
		{"/usr/bin/node", "v18.20.2", "", ""},
		{"", "", "18.19.0+dfsg", ""},
		{"", "", "20.19.2+dfsg-1", "apt"},
	} {
		status := DependencyHealth{Path: tt.path, Version: tt.version}
		host.nodeRepair(&status, tt.candidate)
		if status.InstallMethod != tt.want {
			t.Fatalf("%+v => %+v", tt, status)
		}
	}
}
