package couchdb

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type interruptedRunner struct {
	t      *testing.T
	store  Store
	cancel context.CancelFunc
	called bool
}

func (r *interruptedRunner) Run(_ context.Context, _ string, args ...string) error {
	r.called = true
	login, ok, err := (Store{Path: r.store.Path + ".pending"}).Load()
	user, password, decodeErr := DecodeAdminAuth(login.AdminAuth)
	if err != nil || !ok || decodeErr != nil || user != "admin" || !strings.Contains(args[1], password) {
		r.t.Error("a package script received a login before its matching private recovery file existed")
	}
	if _, err := os.Lstat(r.store.Path); !errors.Is(err, os.ErrNotExist) {
		r.t.Error("unverified credentials became active")
	}
	r.cancel()
	return context.Canceled
}

func (r *interruptedRunner) Output(context.Context, string, ...string) ([]byte, error) {
	return nil, errors.New("unexpected command")
}

func TestInterruptedInstallRetainsPrivateLogin(t *testing.T) {
	store := Store{Path: filepath.Join(t.TempDir(), ".couchfusion", "couchdb.env")}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runner := &interruptedRunner{t: t, store: store, cancel: cancel}
	manager := Manager{Store: store, FreshInstall: true, AutoApprove: true, Probe: &fakeProbe{},
		Installer: SystemInstaller{OS: "linux", Runner: runner, SkipPhoton: true}}
	result, err := manager.Ensure(ctx)
	if !errors.Is(err, context.Canceled) || !runner.called || result.AdminPassword != "" {
		t.Fatal("interruption must never reveal the login")
	}
	if info, err := os.Lstat(store.Path + ".pending"); err != nil || info.Mode().Perm() != 0600 || !info.Mode().IsRegular() {
		t.Fatal("missing or insecure recovery file")
	}
	t.Setenv("COUCHDB_ADMIN_AUTH", "")
	if _, ok, err := LoadAdminAuth(store); ok || err != nil {
		t.Error("auth used unverified login")
	}
}

func TestFreshInstallNeverOverwritesAnExistingLogin(t *testing.T) {
	for _, path := range []string{"couchdb.env", "couchdb.env.pending"} {
		for _, kind := range []string{"file", "link"} {
			t.Run(path+"/"+kind, func(t *testing.T) {
				dir := t.TempDir()
				name := filepath.Join(dir, path)
				if kind == "link" {
					target := filepath.Join(dir, "outside")
					if err := os.Symlink(target, name); err != nil {
						t.Skip(err)
					}
					name = target
				}
				if err := os.WriteFile(name, []byte("preserve"), 0600); err != nil {
					t.Fatal(err)
				}
				installer := &fakeInstaller{}
				manager := Manager{Store: Store{Path: filepath.Join(dir, "couchdb.env")}, FreshInstall: true,
					AutoApprove: true, Probe: &fakeProbe{}, Installer: installer}
				if _, err := manager.Ensure(t.Context()); err == nil || installer.calls != 0 {
					t.Error("installer must stop before touching a protected login")
				}
				if data, err := os.ReadFile(name); err != nil || string(data) != "preserve" {
					t.Error("overwrote prior login")
				}
			})
		}
	}
}

type completingInstaller struct{ verify func(InstallOptions) }

func (i completingInstaller) Install(_ context.Context, opts InstallOptions) (InstallResult, error) {
	i.verify(opts)
	return InstallResult{AdminUser: opts.AdminUser, AdminAuth: EncodeAdminAuth(opts.AdminUser, opts.adminPassword),
		AdminPassword: opts.adminPassword, Version: "3.5.4", URL: opts.URL}, nil
}

func TestFreshInstallOnlyPublishesVerifiedLogin(t *testing.T) {
	for _, outcome := range []string{"success", "concurrent save", "already running", "pending replaced"} {
		t.Run(outcome, func(t *testing.T) {
			store := Store{Path: filepath.Join(t.TempDir(), "couchdb.env")}
			pending := Store{Path: store.Path + ".pending"}
			installer := completingInstaller{verify: func(opts InstallOptions) {
				staged, ok, err := pending.Load()
				if opts.adminPassword == "" || err != nil || !ok || staged.AdminAuth != EncodeAdminAuth("admin", opts.adminPassword) || staged.AcceptedVersion != "" {
					t.Error("missing staged login")
				}
				switch outcome {
				case "concurrent save":
					if err := store.Save(Credentials{AdminAuth: "prior"}); err != nil {
						t.Fatal(err)
					}
				case "pending replaced":
					if err := os.WriteFile(pending.Path, []byte("preserve"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}}
			manager := Manager{Store: store, FreshInstall: true, AutoApprove: true, Installer: installer,
				Probe: &fakeProbe{status: Status{Running: outcome == "already running"}}}
			result, err := manager.Ensure(t.Context())
			saved, ok, loadErr := store.Load()
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			switch outcome {
			case "already running":
				if err == nil || ok {
					t.Error("installation must not change an existing service")
				}
			case "concurrent save":
				if err == nil || !ok || saved.AdminAuth != "prior" || result.AdminPassword != "" {
					t.Error("concurrent save was lost or new login was revealed")
				}
				if _, err := os.Stat(pending.Path); err != nil {
					t.Error("failed save lost staged credentials")
				}
			default:
				if err != nil || !ok || !result.Installed || result.AdminPassword == "" || saved.AdminAuth != EncodeAdminAuth("admin", result.AdminPassword) || saved.AcceptedVersion != "3.5.4" {
					t.Error("verified login did not match the successful installation")
				}
				data, err := os.ReadFile(pending.Path)
				if outcome == "pending replaced" && (err != nil || string(data) != "preserve") {
					t.Error("deleted a modified recovery file")
				} else if outcome == "success" && !os.IsNotExist(err) {
					t.Error("unnecessary copy of login after success")
				}
			}
		})
	}
}
