package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestReleaseLabel(t *testing.T) {
	for _, label := range []string{"v0.6.0", "v1.20.300", "v0.6.0-rc.1", "v2.0.0-rc.10"} {
		if !validLabel(label) {
			t.Errorf("rejected %q", label)
		}
	}
	for _, label := range []string{"", "0.6.0", "v0.6", "v0.6.0-rc", "v0.6.0-rc.", "v0.6.0-RC.1",
		"v0.6.0-rc.-1", "v0.6.0-rc.01", "v0.06.0", "v0.6.0-beta.1", "v1.2.3\n", "v1.2.3/../file"} {
		if validLabel(label) {
			t.Errorf("accepted %q", label)
		}
	}
}

func TestVerifyRequiresActualLauncherAndExactVersion(t *testing.T) {
	// Even a Go executable containing the expected text is not a launcher.
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := verify(path, runtime.GOOS, runtime.GOARCH, "v0.6.0", nil); err == nil {
		t.Fatal("accepted the wrong Go program")
	}
	path = filepath.Join(t.TempDir(), "couchfusion")
	if err := os.WriteFile(path, []byte("CouchFusion[v0.6.0] CouchFusion Workbench"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := verify(path, runtime.GOOS, runtime.GOARCH, "v0.6.0", nil); err == nil {
		t.Fatal("accepted a text fixture as a launcher")
	}
	if matchesVersion([]byte("CouchFusion[v0.6.0-rc.10]"), "v0.6.0-rc.1") ||
		matchesVersion([]byte("CouchFusion[v0.6.0-rc.1]"), "v0.6.0") ||
		matchesVersion([]byte("CouchFusion[v0.6.0] CouchFusion[v0.7.0]"), "v0.6.0") {
		t.Fatal("accepted ambiguous or mismatched product versions")
	}
}
