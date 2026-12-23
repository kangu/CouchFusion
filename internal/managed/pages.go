//go:build linux || darwin

package managed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

const (
	controlPrefix      = "/__couchfusion/control/"
	maxControlResponse = 64 << 20
	maxPageContext     = 20 << 20
)

func (d *devSession) pageToken() (string, *controlapi.Error) {
	row := d.current()
	if row.Status != "ready" || row.Token == "" {
		return "", problem("conflict", "Start or restart the dev server to work with pages.")
	}
	return row.Token, nil
}

func pageError(status int, html bool) *controlapi.Error {
	if status == 404 || html {
		return problem("process", "The dev server has no page control routes. Update the content layer and restart dev.")
	}
	return problem("process", "The dev server did not return a valid page response.")
}

func (d *devSession) pageControl(ctx context.Context, route string, body []byte, timeout time.Duration) (int, json.RawMessage, *controlapi.Error) {
	token, p := d.pageToken()
	if p != nil {
		return 0, nil, p
	}
	method := "GET"
	if body != nil {
		method = "POST"
	}
	status, b, err := d.control(ctx, method, controlPrefix+route, token, body, timeout, maxControlResponse)
	b = bytes.TrimSpace(b)
	if err != nil || status == 404 || (body == nil && status != 200) || len(b) == 0 || b[0] != '{' || !json.Valid(b) {
		return status, nil, pageError(status, len(b) > 0 && b[0] == '<')
	}
	return status, b, nil
}

func (s *server) pages(w http.ResponseWriter, r *http.Request, site *config.Site) {
	_, list, p := s.dev[site.ID].pageControl(r.Context(), "pages", nil, 30*time.Second)
	respond(w, 200, list, p)
}

type pageDocument struct {
	Path      string          `json:"path"`
	Documents json.RawMessage `json:"documents"`
	index     int
}

type pageDocuments struct {
	pages     []pageDocument
	count     int
	truncated bool
}

// Decode one page at a time. Once the context budget is exceeded, retain the
// selected page only. Original JSON numbers and document revisions stay intact.
func (docs *pageDocuments) decode(r io.Reader, current string, limit int) error {
	dec := json.NewDecoder(r)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return fs.ErrInvalid
	}
	total := 0
	seen := false
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		if key != "pages" {
			var skip json.RawMessage
			if err = dec.Decode(&skip); err != nil {
				return err
			}
			continue
		}
		if tok, err := dec.Token(); err != nil || tok != json.Delim('[') || seen {
			return fs.ErrInvalid
		}
		seen = true
		for dec.More() {
			var page pageDocument
			if err = dec.Decode(&page); err != nil {
				return err
			}
			if page.Path == "" {
				return fs.ErrInvalid
			}
			if len(page.Documents) == 0 {
				page.Documents = json.RawMessage("[]")
			}
			if page.Documents[0] != '[' {
				return fs.ErrInvalid
			}
			docs.count++
			page.index = docs.count
			total += len(page.Documents)
			if !docs.truncated && total > limit {
				docs.truncated = true
				old := docs.pages
				docs.pages = nil
				for _, prev := range old {
					if prev.Path == current {
						docs.pages = append(docs.pages, prev)
					}
				}
			}
			if !docs.truncated || page.Path == current {
				docs.pages = append(docs.pages, page)
			}
		}
		if _, err = dec.Token(); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil || !seen || dec.Decode(new(json.RawMessage)) != io.EOF {
		return fs.ErrInvalid
	}
	return nil
}

func (d *devSession) documents(ctx context.Context, current string) (pageDocuments, *controlapi.Error) {
	token, p := d.pageToken()
	var docs pageDocuments
	if p != nil {
		return docs, p
	}
	status, err := d.controlStream(ctx, "GET", controlPrefix+"page-documents?all=1", token, nil, time.Minute, func(status int, r io.Reader) error {
		if status != 200 {
			return errors.New("page documents unavailable")
		}
		limited := &io.LimitedReader{R: r, N: maxControlResponse + 1}
		err := docs.decode(limited, current, maxPageContext)
		if limited.N == 0 {
			return errFileTooLarge
		}
		return err
	})
	if err != nil {
		return docs, pageError(status, false)
	}
	return docs, nil
}

func (f *requestFolder) writeContext(list json.RawMessage, docs pageDocuments, current string) (map[string]string, error) {
	revisions := map[string]string{}
	files := map[string]string{}
	for _, page := range docs.pages {
		name := fmt.Sprintf("pages/%03d.json", page.index)
		b, err := json.Marshal(page)
		if err != nil {
			return nil, err
		}
		if err = f.write(name, b); err != nil {
			return nil, err
		}
		files[page.Path] = name
		var rows []struct{ ID, Rev string }
		if err = json.Unmarshal(page.Documents, &rows); err != nil {
			return nil, err
		}
		for _, doc := range rows {
			if doc.ID != "" && doc.Rev != "" {
				revisions[doc.ID] = doc.Rev
			}
		}
	}
	var listing struct {
		DefaultLocale json.RawMessage
		Locales       json.RawMessage
		Pages         []map[string]json.RawMessage
	}
	if err := json.Unmarshal(list, &listing); err != nil {
		return nil, err
	}
	if listing.Locales == nil {
		listing.Locales = json.RawMessage("[]")
	}
	if listing.Pages == nil {
		listing.Pages = []map[string]json.RawMessage{}
	}
	for _, page := range listing.Pages {
		var path string
		delete(page, "file")
		if json.Unmarshal(page["path"], &path) == nil && files[path] != "" {
			page["file"], _ = json.Marshal(files[path])
		}
	}
	data, err := json.Marshal(map[string]any{"currentPath": optional(current), "defaultLocale": listing.DefaultLocale, "locales": listing.Locales, "truncated": docs.truncated, "pages": listing.Pages})
	if err != nil {
		return nil, err
	}
	return revisions, f.write("context.json", data)
}
