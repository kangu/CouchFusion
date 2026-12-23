//go:build linux || darwin

package managed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"github.com/nuxt-apps/couchfusion/internal/project"
)

const contentDir = "app/components/content"
const registryBase = "app/content-builder/component-definitions"
const maxComponentBytes = 16 << 20

type componentSource struct {
	ComponentID string `json:"componentId"`
	Path        string `json:"path"`
	SHA256      string `json:"sha256"`
	Size        int    `json:"size"`
	Content     string `json:"content"`
	Truncated   bool   `json:"truncated"`
}

type pageRef struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	Title string `json:"title"`
}

type codeReference struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

type componentUsage struct {
	ComponentID    string          `json:"componentId"`
	Source         string          `json:"source"`
	SHA256         string          `json:"sha256"`
	Git            string          `json:"git"`
	Pages          []pageRef       `json:"pages"`
	CodeReferences []codeReference `json:"codeReferences"`
	PageScan       string          `json:"pageScan"`
}

func (s *server) registerComponents() {
	for route, h := range map[string]siteHandler{
		"POST /generate":            s.generate,
		"GET /{cid}/source":         s.componentSource,
		"GET /{cid}/usage":          s.componentUsage,
		"DELETE /{cid}":             s.deleteComponent,
		"GET /trash":                s.trash,
		"POST /trash/{tid}/restore": s.restoreComponent,
		"POST /registry/rebuild":    s.rebuild,
	} {
		method, suffix, _ := strings.Cut(route, " ")
		s.mux.HandleFunc(method+" "+sitePrefix+"/components"+suffix, s.siteHandler(h))
	}
}

func fileHash(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func contentPath(p string) bool {
	return fs.ValidPath(p) && strings.HasPrefix(p, contentDir+"/") && path.Ext(p) == ".vue" && !strings.ContainsAny(p, "\\\x00")
}

func usable(reg project.ComponentRegistry) bool {
	return reg.Status == project.ComponentRegistryReady || reg.Status == project.ComponentRegistryStale
}

func (s *server) registry(ctx context.Context, id string) project.ComponentRegistry {
	return (project.ComponentInspector{}).InspectFS(ctx, s.appFiles(id))
}

func (s *server) resolve(ctx context.Context, site, id string) (string, []byte, *controlapi.Error) {
	if !project.ValidComponentID(id) {
		return "", nil, problem("validation", "Invalid component ID.")
	}
	reg := s.registry(ctx, site)
	if !usable(reg) {
		return "", nil, problem("config", "The component registry is "+string(reg.Status)+".")
	}
	for _, component := range reg.Components {
		if component.ID != id {
			continue
		}
		if !contentPath(component.Source) {
			return "", nil, problem("validation", "Only app content components are supported.")
		}
		b, err := s.appFiles(site).read(component.Source, maxComponentBytes)
		if err != nil {
			return "", nil, problem("validation", "The component source is unsafe, too large or unavailable.")
		}
		return component.Source, b, nil
	}
	return "", nil, problem("not_found", "Component not found in the registry.")
}

func (s *server) componentSource(w http.ResponseWriter, r *http.Request, site *config.Site) {
	id := r.PathValue("cid")
	name, b, p := s.resolve(r.Context(), site.ID, id)
	if p != nil {
		controlapi.WriteError(w, p)
		return
	}
	const limit = 256 << 10
	text := strings.ToValidUTF8(string(b), "�")
	truncated := len(text) > limit
	if truncated {
		end := limit
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
	}
	controlapi.WriteData(w, 200, componentSource{ComponentID: id, Path: name, SHA256: fileHash(b), Size: len(b), Content: text, Truncated: truncated})
}

func (s *server) componentUsage(w http.ResponseWriter, r *http.Request, site *config.Site) {
	use, err := s.usage(r.Context(), site, r.PathValue("cid"))
	respond(w, 200, use, err)
}

func (s *server) usage(ctx context.Context, site *config.Site, id string) (componentUsage, *controlapi.Error) {
	name, b, p := s.resolve(ctx, site.ID, id)
	if p != nil {
		return componentUsage{}, p
	}
	use := componentUsage{ComponentID: id, Source: name, SHA256: fileHash(b), Pages: []pageRef{}, Git: "unknown", PageScan: "unavailable",
		CodeReferences: references(ctx, s.appFiles(site.ID), id, name)}
	g := s.repository("apps/" + site.ID)
	if g.check(ctx) == nil {
		if raw, err := g.run(ctx, "status", "--porcelain=v1", "--", name); err == nil {
			switch {
			case len(raw) == 0:
				use.Git = "tracked_clean"
			case strings.HasPrefix(string(raw), "??"):
				use.Git = "untracked"
			default:
				use.Git = "tracked_modified"
			}
		}
	}
	d := s.dev[site.ID]
	if row := d.current(); row.Status == "ready" && row.Token != "" {
		status, b, err := d.control(ctx, "GET", "/__couchfusion/control/component-usage?id="+url.QueryEscape(id), row.Token, nil, 20*time.Second, 2<<20)
		var payload struct{ Pages []pageRef }
		if err == nil && status == 200 && json.Unmarshal(b, &payload) == nil && payload.Pages != nil {
			use.PageScan, use.Pages = "ok", payload.Pages
		}
	}
	return use, nil
}

func skipDir(name string) bool {
	switch name {
	case "node_modules", ".nuxt", ".output", ".git", ".data", "dist", "test-results", ".cache", ".couchfusion":
		return true
	}
	return false
}

func pascal(id string) string {
	var b strings.Builder
	for _, part := range strings.Split(id, "-") {
		if part == "" {
			continue
		}
		r, n := utf8.DecodeRuneInString(part)
		b.WriteRune(unicode.ToUpper(r))
		b.WriteString(part[n:])
	}
	return b.String()
}

func references(ctx context.Context, files tree, id, source string) []codeReference {
	names := "(?:" + regexp.QuoteMeta(pascal(id)) + "|" + regexp.QuoteMeta(id) + ")"
	re := regexp.MustCompile(`<` + names + `(?:[\s/>]|$)|resolveComponent\(\s*['"]` + names + `['"]|['"/]` + regexp.QuoteMeta(path.Base(source)) + `['"]`)
	var candidates []string
	_ = fs.WalkDir(files, "app", func(name string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipDir(d.Name()) || name == "app/content-builder" {
				return fs.SkipDir
			}
		} else if d.Type().IsRegular() && name != source {
			switch path.Ext(name) {
			case ".vue", ".js", ".ts", ".mjs":
				candidates = append(candidates, name)
			}
		}
		return nil
	})
	slices.Sort(candidates)
	out := []codeReference{}
	for _, name := range candidates {
		if ctx.Err() != nil {
			break
		}
		b, err := files.read(name, 8<<20)
		if err != nil {
			continue
		}
		n := 0
		for line := range strings.SplitSeq(string(b), "\n") {
			n++
			if re.MatchString(line) {
				out = append(out, codeReference{Path: name, Line: n})
				if len(out) == 200 {
					return out
				}
			}
		}
	}
	return out
}
