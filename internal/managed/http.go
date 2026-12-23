//go:build linux || darwin

// Package managed implements the operator-configured control plane. It does
// not register the local launcher's setup, shell or workspace editing APIs.
package managed

import (
	"context"
	"fmt"
	"log"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

const sessionCookie = "cf_cp_s"
const sitePrefix = "/api/v1/workspaces/{ws}/sites/{site}"

type server struct {
	releaseTiming releaseTiming
	registryQuiet time.Duration
	dev           map[string]*devSession
	bg            sync.WaitGroup
	units         *unitManager
	queue         *queue
	uploadSlots   chan struct{}
	feeds         map[string]*siteFeed
	client        *http.Client
	couchURL      string
	cfg           *config.Config
	store         *state.Store
	mux           *http.ServeMux
	ctx           context.Context
	cancel        context.CancelFunc
}

func newServer(c *config.Config, db *state.Store) *server {
	ctx, cancel := context.WithCancel(context.Background())
	s := &server{
		registryQuiet: 4 * time.Second,
		units:         newUnits(c),
		queue:         newQueue(),
		uploadSlots:   make(chan struct{}, 2),
		feeds:         map[string]*siteFeed{},
		client:        localClient(),
		couchURL:      "http://127.0.0.1:5984/",
		cfg:           c,
		store:         db,
		ctx:           ctx,
		cancel:        cancel,
		mux:           http.NewServeMux(),
	}
	for _, site := range c.Sites {
		s.feeds[site.ID] = newFeed()
	}
	s.mux.HandleFunc("GET /auth/exchange", s.exchange)
	s.mux.HandleFunc("POST /api/v1/jobs/{id}/cancel", s.cancelJob)
	s.mux.HandleFunc("GET "+sitePrefix+"/events", s.siteHandler(s.siteEvents))
	s.mux.HandleFunc("GET /api/v1/bootstrap", s.bootstrap)
	s.registerReads()
	s.registerGit()
	s.registerDev()
	s.registerComponents()
	s.registerRequests()
	s.registerProduction()
	s.units.log = s.devLog
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { fail(w, "not_found", "Unknown API route.") })
	s.mux.HandleFunc("/", s.spa)
	return s
}

func (s *server) close() {
	s.queue.mu.Lock()
	s.cancel()
	s.queue.mu.Unlock()
	s.queue.workers.Wait()
	s.bg.Wait()
	s.units.close()
	s.client.CloseIdleConnections()
}

func (s *server) background(fn func()) {
	s.bg.Add(1)
	go func() { defer s.bg.Done(); fn() }()
}

type caller struct {
	host  string
	port  int
	login string // nonempty only on the private Tailscale listener
}

func (c caller) origin(port int) string {
	proto := "http"
	if c.login != "" {
		proto = "https"
	}
	return fmt.Sprintf("%s://%s:%d", proto, c.host, port)
}

type callerKey struct{}

func identity(r *http.Request) caller { return r.Context().Value(callerKey{}).(caller) }

func (s *server) control(tailnet bool) http.Handler {
	return s.guard(tailnet, s.cfg.Server.ControlPort, s.mux)
}

func (s *server) guard(tailnet bool, port int, next http.Handler) http.Handler {
	control := port == s.cfg.Server.ControlPort
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		api := control && strings.HasPrefix(path, "/api/")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		host, ok := s.authority(r, tailnet, port)
		if !ok {
			if api {
				fail(w, "forbidden", "Host not allowed.")
			} else {
				http.Error(w, "Host not allowed.", 403)
			}
			return
		}
		c := caller{host: host, port: port}
		if tailnet {
			logins := r.Header.Values("Tailscale-User-Login")
			if len(logins) == 1 {
				for _, allowed := range s.cfg.Auth.AllowedLogins {
					if strings.EqualFold(allowed, logins[0]) {
						c.login = allowed
						break
					}
				}
			}
			if c.login == "" {
				unauthorized(w, api, true)
				return
			}
		} else if !(control && path == "/auth/exchange" && r.Method == "GET") {
			cookie, err := r.Cookie(sessionCookie)
			if err != nil {
				unauthorized(w, api, false)
				return
			}
			valid, err := s.store.Authenticated(r.Context(), cookie.Value)
			if err != nil || !valid {
				unauthorized(w, api, false)
				return
			}
		}
		if api && r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
			if !mutationAllowed(r, c) {
				fail(w, "forbidden", "Cross-origin request refused.")
				return
			}
			media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
				fail(w, "unsupported_media_type", "Requests must use application/json.")
				return
			}
			audit := &auditWriter{ResponseWriter: w, status: http.StatusOK}
			w = audit
			defer func() {
				if err := s.store.Audit(context.WithoutCancel(r.Context()), c.login, r.Method, r.URL.EscapedPath(), audit.status); err != nil {
					log.Print("unable to record managed API audit entry")
				}
			}()
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, c)))
	})
}

// Forwarded headers are only authoritative on the protected Unix socket.
func (s *server) authority(r *http.Request, tailnet bool, port int) (string, bool) {
	authority := r.Host
	if tailnet {
		forwarded := r.Header.Values("X-Forwarded-Host")
		if len(forwarded) != 1 {
			return "", false
		}
		authority = forwarded[0]
	}
	host, p, ok := strings.Cut(strings.ToLower(authority), ":")
	if !ok || p != fmt.Sprint(port) {
		return "", false
	}
	if tailnet {
		return host, strings.EqualFold(host, s.cfg.Server.PublicHost)
	}
	return host, host == "localhost" || host == "127.0.0.1"
}

func mutationAllowed(r *http.Request, c caller) bool {
	if sites := r.Header.Values("Sec-Fetch-Site"); len(sites) > 0 && (len(sites) != 1 || (sites[0] != "same-origin" && sites[0] != "none")) {
		return false
	}
	origins := r.Header.Values("Origin")
	return len(origins) == 0 || len(origins) == 1 && strings.EqualFold(origins[0], c.origin(c.port))
}

type auditWriter struct {
	http.ResponseWriter
	status int
}

func (w *auditWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *auditWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func fail(w http.ResponseWriter, code, message string) {
	controlapi.WriteError(w, &controlapi.Error{Code: code, Message: message})
}

func unauthorized(w http.ResponseWriter, api, tailnet bool) {
	message := "Not signed in. Open a single-use link from couchfusion-server login-url --config /etc/couchfusion/server.toml on the VPS."
	if tailnet {
		message = "This tailnet login is not allowed on the CouchFusion control plane."
	}
	if api {
		fail(w, "unauthorized", message)
		return
	}
	http.Error(w, message, http.StatusUnauthorized)
}

func (s *server) exchange(w http.ResponseWriter, r *http.Request) {
	if identity(r).login != "" || r.Method != "GET" {
		http.NotFound(w, r)
		return
	}
	session, err := s.store.Exchange(r.Context(), r.URL.Query().Get("token"))
	if err != nil {
		unauthorized(w, false, false)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: session, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(state.SessionLifetime / time.Second)})
	w.Header().Set("Location", "/")
	w.WriteHeader(http.StatusSeeOther)
}

func optional(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func (s *server) bootstrap(w http.ResponseWriter, r *http.Request) {
	// "rust" is a compatibility discriminator for cached, pre-mode clients.
	// New workbenches choose views from mode and capabilities alone.
	cfg := s.cfg
	b := controlapi.Bootstrap{
		Version: "1", Mode: "managed", Backend: "rust",
		Capabilities: []string{
			"dev-sessions", "component-delete", "component-generate", "git",
			"component-trash", "component-source", "registry-rebuild", "services",
			"git-remote", "git-discard", "prod-releases", "llm-request", "system-health",
		},
		WorkspaceID: cfg.Workspace.ID,
		Agent:       &controlapi.AgentInfo{Model: optional(cfg.Agent.Model), ReasoningEffort: optional(cfg.Agent.ReasoningEffort)},
	}
	if len(cfg.Sites) > 0 {
		b.SiteID = cfg.Sites[0].ID
	}
	for _, site := range cfg.Sites {
		b.DevOrigins = append(b.DevOrigins, identity(r).origin(site.SlotPort))
	}
	controlapi.WriteData(w, 200, b)
}
