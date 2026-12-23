//go:build linux || darwin

package managed

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/dirlock"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

// Serve runs one configured control plane. The caller owns the database.
func Serve(ctx context.Context, c *config.Config, db *state.Store) error {
	s := newServer(c, db)
	defer s.cancel()
	return s.serve(ctx)
}

type endpoint struct {
	net.Listener
	server *http.Server
}

func (s *server) serve(ctx context.Context) error {
	cfg := s.cfg.Server
	release, err := dirlock.Try(cfg.StateDir)
	if err != nil {
		return fmt.Errorf("lock managed state: %w", err)
	}
	defer release()
	if err = os.MkdirAll(cfg.RunDir, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(filepath.Clean(cfg.RunDir)); err != nil || !info.IsDir() {
		return errors.New("invalid managed run directory")
	}

	var endpoints []endpoint
	defer func() {
		for _, ep := range endpoints {
			ep.Listener.Close()
		}
	}()
	bind := func(port int, handler func(bool) http.Handler) error {
		for _, tailnet := range []bool{false, true} {
			if tailnet && !cfg.UnixListeners || !tailnet && !cfg.TCPListeners {
				continue
			}
			var ln net.Listener
			var err error
			if tailnet {
				ln, err = listenPrivate(s.cfg.Socket(port))
			} else {
				ln, err = net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
			}
			if err != nil {
				return fmt.Errorf("bind managed port %d: %w", port, err)
			}
			endpoints = append(endpoints, endpoint{ln, &http.Server{
				Handler:           handler(tailnet),
				ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10,
				BaseContext: func(net.Listener) context.Context { return s.ctx },
			}})
		}
		return nil
	}
	if err = bind(cfg.ControlPort, s.control); err != nil {
		return err
	}
	for i := range s.cfg.Sites {
		site := &s.cfg.Sites[i]
		if err = bind(site.SlotPort, func(tailnet bool) http.Handler { return s.slot(site, tailnet) }); err != nil {
			return err
		}
	}
	// A competing serving process may own the database. Only recover after
	// acquiring the directory lock and all of the configured listeners.
	if err = s.store.Recover(ctx); err != nil {
		return fmt.Errorf("recover interrupted jobs: %w", err)
	}
	defer s.close()
	for _, site := range s.cfg.Sites {
		_ = os.Remove(s.marker(site.ID))
	}
	s.monitorDev()
	stopped := make(chan error, len(endpoints))
	for _, ep := range endpoints {
		go func() { stopped <- ep.server.Serve(ep.Listener) }()
	}
	select {
	case <-ctx.Done():
	case err = <-stopped:
	}
	s.cancel()
	drain, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	var wg sync.WaitGroup
	for _, ep := range endpoints {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ep.server.Shutdown(drain) != nil {
				ep.server.Close()
			}
		}()
	}
	wg.Wait()
	return err
}

type privateListener struct {
	net.Listener
	path string
	info os.FileInfo
	once sync.Once
}

func (l *privateListener) Close() error {
	l.once.Do(func() {
		if f, err := os.Lstat(l.path); err == nil && os.SameFile(l.info, f) {
			os.Remove(l.path)
		}
	})
	return l.Listener.Close()
}

// Unix socket addresses have a small platform-specific byte limit. A temporary
// private alias lets long staging paths work without changing the process cwd.
func shortSocketDir(dir string) (string, func(), error) {
	if len(dir) < 65 {
		return dir, func() {}, nil
	}
	temp, err := os.MkdirTemp("/tmp", "cf-")
	if err != nil {
		return "", nil, err
	}
	alias := filepath.Join(temp, "r")
	cleanup := func() { os.Remove(alias); os.Remove(temp) }
	if err = os.Symlink(dir, alias); err != nil {
		cleanup()
		return "", nil, err
	}
	return alias, cleanup, nil
}

func listenPrivate(path string) (net.Listener, error) {
	dir, cleanup, err := shortSocketDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer cleanup()
	addr := filepath.Join(dir, filepath.Base(path))
	if info, err := os.Lstat(addr); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("refusing to replace non-socket %s", path)
		}
		conn, err := net.DialTimeout("unix", addr, time.Second)
		if err == nil {
			conn.Close()
			return nil, fmt.Errorf("listener already active at %s", path)
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, err
		}
		current, err := os.Lstat(addr)
		if err != nil || !os.SameFile(info, current) {
			return nil, fmt.Errorf("socket changed at %s", path)
		}
		if err = os.Remove(addr); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	// The packaged service uses umask 0002. Publish the socket atomically only
	// once its permissions have been reduced, without replacing an active peer.
	tmp, err := os.MkdirTemp(dir, ".bind-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp)
	staged := filepath.Join(tmp, "s")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: staged, Net: "unix"})
	if err != nil {
		return nil, err
	}
	ln.SetUnlinkOnClose(false)
	defer os.Remove(staged)
	if err = os.Chmod(staged, 0600); err != nil {
		ln.Close()
		return nil, err
	}
	info, err := os.Lstat(staged)
	if err != nil {
		ln.Close()
		return nil, err
	}
	if err = os.Link(staged, addr); err != nil {
		ln.Close()
		return nil, err
	}
	return &privateListener{Listener: ln, path: path, info: info}, nil
}
