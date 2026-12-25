package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/couchdb"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

func TestCouchDBInstallReportsProgressBeforeTheCommandFinishes(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses Linux shell fixtures")
	}
	// The simulated apt install also runs on hosts without a Debian codename.
	t.Setenv("VERSION_CODENAME", "trixie")
	for _, platform := range []string{"linux", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			for name, body := range map[string]string{
				"curl": "echo fixture",
				"gpg":  "cat",
				"sudo": `test "$1" = -n || exit 13
case "$*" in
  *"debconf-set-selections"*|*"tee "*) cat ;;
  *"apt "*"install -y couchdb"*)
    case "$*" in *"APT::Status-Fd=1"*) ;; *) exit 14 ;; esac
    echo "dlstatus:1:42.8950:private-fixture"
    while [ ! -e "$HOME/release" ]; do sleep 0.02; done
    echo "dlstatus:1:100.0000:private-fixture"
    echo "pmstatus:couchdb:18.2000:private-fixture"
    ;;
  *"systemctl restart"*) exit 15 ;;
esac`,
				"brew": `case "$1" in
  list) exit 1 ;;
  install) while [ ! -e "$HOME/release" ]; do sleep 0.02; done ;;
  --prefix) echo "$HOME"; exit 0 ;;
  services) exit 15 ;;
esac`,
			} {
				script := "#!/bin/sh\necho private-fixture >&2\n" + body + "\necho private-fixture\n"
				if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
					t.Fatal(err)
				}
			}
			manager := jobs.NewManager(jobs.Options{})
			release := func() { _ = os.WriteFile(filepath.Join(dir, "release"), nil, 0600) }
			defer func() {
				release()
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				_ = manager.Shutdown(ctx)
			}()
			job, err := manager.Start(jobs.Request{Type: "dependency.install.couchdb", Run: func(ctx context.Context, reporter jobs.Reporter) error {
				installer := couchdb.SystemInstaller{Runner: couchDBRunner(ctx, reporter), OS: platform, SkipPhoton: true}
				_, err := installer.Install(ctx, couchdb.InstallOptions{})
				return err
			}})
			if err != nil {
				t.Fatal(err)
			}
			events, unsubscribe, err := manager.Subscribe(job.ID, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer unsubscribe()
			var stages []string
			seenLive, installing := false, false
			deadline := time.After(5 * time.Second)
			for {
				select {
				case event, open := <-events:
					if !open {
						if !seenLive || !installing || !strings.Contains(strings.Join(stages, " "), "couchdb.start") {
							t.Fatalf("missing live stages: %v", stages)
						}
						return
					}
					stages = append(stages, event.Code)
					if strings.Contains(event.Text, "private-fixture") || strings.Contains(event.Text, "couchdb/") {
						t.Fatal("package output or login data escaped into a job event")
					}
					if event.Code == "couchdb.download" && event.Percent == 42 || event.Code == "couchdb.brew.install" {
						snapshot, err := manager.Get(job.ID)
						if err != nil || snapshot.Status != jobs.Running {
							t.Fatal("progress must arrive while the command is still running")
						}
						seenLive = true
						release()
					}
					if event.Code == "couchdb.install" && event.Percent == 18 || event.Code == "couchdb.configure" && platform == "darwin" {
						installing = true
					}
				case <-deadline:
					t.Fatalf("no live progress before the package command finished: %v", stages)
				}
			}
		})
	}
}
