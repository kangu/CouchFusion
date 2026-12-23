//go:build linux || darwin

package managed

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"golang.org/x/sys/unix"
)

const snapshotLayout = "20060102T150405Z"

var (
	releaseID  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,99}$`)
	revisionID = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
)

type releaseRepo struct {
	Head  string `json:"head"`
	Dirty bool   `json:"dirty"`
}

type releaseMetadata struct {
	App      string                 `json:"app"`
	Snapshot string                 `json:"snapshot"`
	Source   string                 `json:"source"`
	Repos    map[string]releaseRepo `json:"repos"`
}

type releaseInfo struct {
	ID          string `json:"id"`
	CreatedAt   string `json:"createdAt,omitempty"`
	AppHead     string `json:"appHead,omitempty"`
	AppDirty    bool   `json:"appDirty"`
	LayersHead  string `json:"layersHead,omitempty"`
	LayersDirty bool   `json:"layersDirty"`
	Current     bool   `json:"current"`
}

type admission struct {
	OK                 bool    `json:"ok"`
	MemoryAvailableMiB *uint64 `json:"memoryAvailableMib,omitempty"`
	DiskFreeGiB        *uint64 `json:"diskFreeGib,omitempty"`
	Problem            string  `json:"problem,omitempty"`
}

type prodView struct {
	SiteID      string          `json:"siteId"`
	Unit        string          `json:"unit"`
	Port        int             `json:"port"`
	Service     serviceSnapshot `json:"service"`
	Current     string          `json:"current,omitempty"`
	Releases    []releaseInfo   `json:"releases"`
	Admission   admission       `json:"admission"`
	ActiveJobID string          `json:"activeJobId,omitempty"`
	PreviewURL  string          `json:"previewUrl,omitempty"`
	PublicURL   string          `json:"publicUrl,omitempty"`
	Dev         []devDrift      `json:"dev,omitempty"`
}

type devDrift struct {
	Repo             string   `json:"repo"`
	LiveHead         string   `json:"liveHead,omitempty"`
	DevHead          string   `json:"devHead,omitempty"`
	Ahead            *int     `json:"ahead,omitempty"`
	Behind           *int     `json:"behind,omitempty"`
	LiveDirty        bool     `json:"liveDirty"`
	Uncommitted      int      `json:"uncommitted"`
	ChangedFiles     []string `json:"changedFiles"`
	ChangedFileCount int      `json:"changedFileCount"`
	Changed          bool     `json:"changed"`
}

func currentRelease(p *config.Production) (string, error) {
	target, err := os.Readlink(filepath.Join(p.WWWDir, "current"))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	id, ok := strings.CutPrefix(target, "releases/")
	if !ok || !releaseID.MatchString(id) {
		return "", fs.ErrInvalid
	}
	return id, nil
}

func releases(p *config.Production) tree { return tree{root: p.WWWDir, prefix: "releases"} }

func hasEntry(files tree, name string) bool {
	info, err := fs.Stat(files, name+"/server/index.mjs")
	return err == nil && info.Mode().IsRegular()
}

func metadata(files tree, id string) (releaseMetadata, error) {
	var meta releaseMetadata
	b, err := files.read(id+"/release.json", 1<<20)
	if err != nil {
		return meta, err
	}
	err = json.Unmarshal(b, &meta)
	return meta, err
}

func listReleases(site *config.Site) []releaseInfo {
	p := site.Prod
	current, _ := currentRelease(p)
	root := releases(p)
	entries, _ := fs.ReadDir(root, ".")
	out := []releaseInfo{}
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || !releaseID.MatchString(id) || !hasEntry(root, id) {
			continue
		}
		info := releaseInfo{ID: id, Current: id == current}
		if ts, _, _ := strings.Cut(id, "-"); len(ts) == len(snapshotLayout) {
			if made, err := time.Parse(snapshotLayout, ts); err == nil {
				info.CreatedAt = made.Format(time.RFC3339)
			}
		}
		if meta, err := metadata(root, id); err == nil {
			app, layers := meta.Repos["apps/"+site.ID], meta.Repos["layers"]
			info.AppDirty, info.LayersDirty = app.Dirty, layers.Dirty
			if app.Head != "unknown" {
				info.AppHead = app.Head
			}
			if layers.Head != "unknown" {
				info.LayersHead = layers.Head
			}
		}
		out = append(out, info)
	}
	// fs.ReadDir sorts by name. The timestamp prefix puts newest builds last.
	slices.Reverse(out)
	return out
}

func (g repository) releaseStatus(ctx context.Context) repoStatus {
	if g.check(ctx) != nil {
		return repoStatus{}
	}
	status, _ := g.status(ctx)
	return status
}

func (g repository) drift(ctx context.Context, liveHead string, dirty bool, built time.Time) devDrift {
	item := devDrift{Repo: g.id, LiveHead: liveHead, LiveDirty: dirty, ChangedFiles: []string{}}
	status := g.releaseStatus(ctx)
	if status.Head != nil {
		item.DevHead = status.Head.SHA
		if liveHead == item.DevHead {
			item.Ahead, item.Behind = new(int), new(int)
		} else if revisionID.MatchString(liveHead) {
			if out, p := g.run(ctx, "rev-list", "--left-right", "--count", liveHead+"...HEAD", "--"); p == nil {
				var behind, ahead int
				if _, err := fmt.Sscan(string(out), &behind, &ahead); err == nil {
					item.Ahead = &ahead
					item.Behind = &behind
				}
			}
		}
	}
	item.Uncommitted = len(status.Files)
	files := tree{root: g.s.cfg.Workspace.Root, prefix: g.id}
	for _, file := range status.Files {
		if dirty && !built.IsZero() {
			info, err := fs.Stat(files, file.Path)
			if err != nil || info.ModTime().Unix() <= built.Unix() {
				continue
			}
		}
		item.ChangedFileCount++
		if len(item.ChangedFiles) < 20 {
			item.ChangedFiles = append(item.ChangedFiles, file.Path)
		}
	}
	item.Changed = liveHead == "" || liveHead != item.DevHead || item.ChangedFileCount > 0 || (dirty && item.Uncommitted == 0)
	return item
}

func buildAdmission(p *config.Production) admission {
	adm := admission{}
	problems := []string{}
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "MemAvailable:" {
				if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
					m := kb / 1024
					adm.MemoryAvailableMiB = &m
				}
				break
			}
		}
	}
	var disk unix.Statfs_t
	if unix.Statfs(p.BuildDir, &disk) == nil {
		gib := uint64(disk.Bavail) * uint64(disk.Bsize) >> 30
		adm.DiskFreeGiB = &gib
	}
	if min := p.MinMemoryMiB; min != nil && *min > 0 {
		if adm.MemoryAvailableMiB == nil && runtime.GOOS == "linux" {
			problems = append(problems, "Could not check available memory.")
		}
		if adm.MemoryAvailableMiB != nil && *adm.MemoryAvailableMiB < *min {
			problems = append(problems, fmt.Sprintf("Only %d MiB free. A build requires %d MiB.", *adm.MemoryAvailableMiB, *min))
		}
	}
	if adm.DiskFreeGiB == nil {
		problems = append(problems, "Could not check build disk space.")
	} else if p.MinDiskGiB != nil && *adm.DiskFreeGiB < *p.MinDiskGiB {
		problems = append(problems, fmt.Sprintf("Only %d GiB free. A build requires %d GiB.", *adm.DiskFreeGiB, *p.MinDiskGiB))
	}
	adm.OK = len(problems) == 0
	adm.Problem = strings.Join(problems, " ")
	return adm
}

func (s *server) production(w http.ResponseWriter, r *http.Request, site *config.Site) {
	p := site.Prod
	view := prodView{SiteID: site.ID, Unit: p.Unit, Port: p.Port, PublicURL: p.PublicURL, Service: s.showService(r.Context(), p.Unit), Releases: listReleases(site), Admission: buildAdmission(p)}
	view.ActiveJobID, _ = s.queue.current(site.ID)
	if p.PreviewPort != 0 {
		view.PreviewURL = fmt.Sprintf("https://%s:%d/", s.cfg.Server.PublicHost, p.PreviewPort)
	}
	for _, live := range view.Releases {
		if !live.Current {
			continue
		}
		view.Current = live.ID
		built, _ := time.Parse(time.RFC3339, live.CreatedAt)
		for _, repo := range []struct {
			id, head string
			dirty    bool
		}{{"apps/" + site.ID, live.AppHead, live.AppDirty}, {"layers", live.LayersHead, live.LayersDirty}} {
			if s.allowedRepo(repo.id) && (tree{root: s.cfg.Workspace.Root}).isDir(repo.id) {
				view.Dev = append(view.Dev, s.repository(repo.id).drift(r.Context(), repo.head, repo.dirty, built))
			}
		}
		break
	}
	controlapi.WriteData(w, 200, view)
}
