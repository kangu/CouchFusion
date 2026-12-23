//go:build linux || darwin

package managed

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

type workbenchNote struct {
	JobID       string    `json:"jobId"`
	Type        string    `json:"type"`
	CompletedAt time.Time `json:"completedAt"`
	Title       string    `json:"title"`
	Text        string    `json:"text,omitempty"`
	Files       []string  `json:"files"`
}

func subject(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	sentence, _, _ := strings.Cut(line, ". ")
	sentence = strings.TrimSuffix(strings.TrimSpace(sentence), ".")
	if len([]rune(sentence)) <= 72 {
		return sentence
	}
	cut := string([]rune(sentence)[:71])
	if space := strings.LastIndex(cut, " "); space > 36 {
		cut = cut[:space]
	}
	return strings.TrimRight(cut, " ,;:") + "…"
}

// Workbench commit suggestions must disappear once the corresponding changes
// are committed, even if a later edit makes the same path dirty again.
func (g repository) notes(ctx context.Context, files []repoFile) []workbenchNote {
	site, ok := strings.CutPrefix(g.id, "apps/")
	if !ok || g.s.cfg.Site(site) == nil || len(files) == 0 {
		return nil
	}
	dirty := make(map[string]bool, len(files))
	for _, f := range files {
		dirty[f.Path] = true
	}
	var history []jobs.Snapshot
	for _, kind := range []string{"llm.request", "component.generate", "component.delete", "component.restore", "component-registry.rebuild"} {
		saved, err := g.s.store.History(ctx, site, kind, 50)
		if err == nil {
			history = append(history, saved...)
		}
	}
	if len(history) == 0 {
		return nil
	}
	raw, err := g.run(ctx, "-c", "core.quotePath=false", "log", "-n", "500", "--format=%x01%ct", "--name-only", "--no-renames")
	if err != nil {
		return nil
	}
	committed := map[string]int64{}
	var ts int64
	for line := range strings.SplitSeq(string(raw), "\n") {
		if stamp, ok := strings.CutPrefix(line, "\x01"); ok {
			ts, _ = strconv.ParseInt(stamp, 10, 64)
		} else if dirty[line] && committed[line] == 0 {
			committed[line] = ts
		}
	}
	var notes []workbenchNote
	for _, j := range history {
		if j.Status != jobs.Succeeded || j.CompletedAt.IsZero() || !g.s.visible(&j) {
			continue
		}
		var result struct {
			ChangedFiles                          []string
			TrashID, ComponentID, Prompt, Summary string
		}
		_ = json.Unmarshal(j.Result, &result)
		if result.ComponentID == "" {
			result.ComponentID = "a component"
		}
		note := workbenchNote{JobID: j.ID, Type: j.Type, CompletedAt: j.CompletedAt}
		switch j.Type {
		case "component.generate":
			note.Title = "Add component " + result.ComponentID
			note.Text = result.Prompt
		case "component.delete", "component.restore":
			tid := j.ID
			note.Title = "Delete component " + result.ComponentID
			if j.Type == "component.restore" {
				tid = result.TrashID
				note.Title = "Restore component " + result.ComponentID
			}
			if entry, _ := g.s.store.Entry(ctx, site, tid); entry != nil {
				result.ChangedFiles = []string{entry.Source}
			}
		case "component-registry.rebuild":
			note.Title = "Rebuild the component registry"
			result.ChangedFiles = []string{"app/content-builder/component-definitions.json", "app/content-builder/component-definitions.ts"}
		default:
			note.Text = strings.TrimSpace(result.Summary)
			if note.Text == "" {
				note.Text = result.Prompt
			}
			note.Title = subject(note.Text)
			if note.Title == "" {
				note.Title = "LLM request"
			}
		}
		note.Text = strings.Join(strings.Fields(note.Text), " ")
		if strings.TrimRight(note.Text, ".") == note.Title {
			note.Text = ""
		}
		for _, name := range result.ChangedFiles {
			if dirty[name] && j.CompletedAt.Unix() > committed[name] {
				note.Files = append(note.Files, name)
			}
		}
		if len(note.Files) > 0 {
			notes = append(notes, note)
		}
	}
	slices.SortStableFunc(notes, func(a, b workbenchNote) int { return a.CompletedAt.Compare(b.CompletedAt) })
	return notes
}
