// Package homepage installs the editable blocks and first-start content of a
// new CouchFusion site. The Content layer remains the sole writer of pages.
package homepage

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nuxt-apps/couchfusion/internal/atomicfile"
	"github.com/nuxt-apps/couchfusion/internal/dirlock"
)

const (
	Pending = "pending"
	Empty   = "empty"
	File    = "starter-homepage.json"
)

type Option struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

var catalog = []Option{
	{Empty, "Empty site", "Start without a page. Add your own in Content Builder."},
	{"stillwater", "Stillwater", "A lakeside retreat with a cabin gallery and a guide for guests."},
	{"forma", "Forma", "A product showcase with a working light switch and finish selector."},
	{"offset", "Offset Studio", "A design portfolio with a project index and print case studies."},
}

func Options() []Option { return slices.Clone(catalog) }

func Valid(id string) bool {
	return slices.ContainsFunc(catalog, func(item Option) bool { return item.ID == id })
}

func ValidateChoice(modules []string, id string) error {
	if !Valid(id) {
		return errors.New("Choose an empty site or one of the available homepage templates")
	}
	if !slices.Contains(modules, "content") {
		return errors.New("Homepage setup requires the Content module")
	}
	return nil
}

//go:embed starter media templates
var files embed.FS

var (
	ErrUnavailable = errors.New("homepage setup requires the matching CouchFusion starter and Content layer")
	ErrConflict    = errors.New("homepage setup is already complete or the starter files have changed")
)

type Setup struct {
	Template string   `json:"template"`
	Name     string   `json:"name,omitempty"`
	Choices  []Option `json:"choices,omitempty"`
}

// Selected reports the human name without duplicating the catalog in clients.
func Selected(id string) *Setup {
	for _, option := range catalog {
		if option.ID == id {
			return &Setup{Template: id, Name: option.Name}
		}
	}
	return nil
}

// CanRender verifies the page against the site's generated registry. A
// successful install may have left an old registry if scripts were disabled.
func CanRender(id string, registered func(string) bool) bool {
	if !Valid(id) || id == Empty {
		return id == Empty
	}
	data, err := files.ReadFile("templates/" + id + ".json")
	var page struct {
		Body [][]json.RawMessage `json:"body"`
	}
	if err != nil || json.Unmarshal(data, &page) != nil || len(page.Body) == 0 {
		return false
	}
	for _, block := range page.Body {
		var name string
		if len(block) != 2 || json.Unmarshal(block[0], &name) != nil || !registered(name) {
			return false
		}
	}
	return true
}

type selection struct {
	Template string          `json:"template"`
	Page     json.RawMessage `json:"page"`
	Images   []string        `json:"images,omitempty"`
}

// Inspect returns only the choice, never the editable content, to Workbench.
// Sites created before the chooser, and starters with their own setup, opt out.
func Inspect(site string) *Setup {
	name := filepath.Join(site, File)
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil
	}
	file, err := os.Open(name)
	if err != nil {
		return nil
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 1<<20))
	var choice selection
	if err != nil || json.Unmarshal(data, &choice) != nil {
		return nil
	}
	if choice.Template == Pending && bytes.Equal(bytes.TrimSpace(data), []byte(pendingJSON)) {
		return &Setup{Template: Pending, Choices: Options()}
	}
	return Selected(choice.Template)
}

// Never expose the starter's default welcome while a decision is outstanding.
const pendingJSON = `{"template":"pending","page":false}`

// Choose commits the document last. A reload or a second Workbench cannot
// overwrite a choice, and a failed media copy is safe to retry.
func Choose(site, id string) error {
	if !Valid(id) {
		return ErrUnavailable
	}
	unlock, err := dirlock.Try(site)
	if errors.Is(err, dirlock.ErrBusy) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	defer unlock()
	if setup := Inspect(site); setup == nil || setup.Template != Pending {
		return ErrConflict
	}
	choice := selection{Template: id, Page: json.RawMessage("false")}
	if id != Empty {
		choice.Page, err = files.ReadFile("templates/" + id + ".json")
		if err != nil {
			return err
		}
		if err := installFiles(site, "media/"+id, "public/images/starter"); err != nil {
			return err
		}
		// Static, site-relative URLs let an editor reuse every supplied photo
		// without needing an account with permission to manage local uploads.
		assets, err := files.ReadDir("media/" + id)
		if err != nil {
			return err
		}
		for _, asset := range assets {
			choice.Images = append(choice.Images, "/images/starter/"+asset.Name())
		}
	}
	data, err := json.MarshalIndent(choice, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(site, File), append(data, '\n'), 0o644)
}

// All paths come from the embedded tree. Walk parents before children, refuse
// symlinks, and never replace files a starter or the site owner supplied.
func installFiles(site, source, destination string) error {
	root, err := os.OpenRoot(site)
	if err != nil {
		return err
	}
	defer root.Close()
	tree, err := fs.Sub(files, source)
	if err != nil {
		return err
	}
	parent := ""
	for _, part := range strings.Split(filepath.Dir(destination), string(filepath.Separator)) {
		parent = filepath.Join(parent, part)
		if err := directory(root, parent); err != nil {
			return err
		}
	}
	// Check the whole selection before copying. A name conflict must not
	// leave photos from a rejected template in a subsequent empty site.
	type asset struct {
		name string
		data []byte
	}
	var missing []asset
	err = fs.WalkDir(tree, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := filepath.Join(destination, filepath.FromSlash(path))
		if entry.IsDir() {
			return directory(root, name)
		}
		data, err := fs.ReadFile(tree, path)
		if err != nil {
			return err
		}
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, asset{name, data})
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && info.Size() == int64(len(data)) {
			existing, err := fs.ReadFile(root.FS(), filepath.ToSlash(name))
			if err == nil && bytes.Equal(existing, data) {
				return nil // Retry after an interrupted copy.
			}
		}
		return fmt.Errorf("%w: %s", ErrConflict, name)
	})
	if err != nil {
		return err
	}
	for _, file := range missing {
		if err := createFile(root, file.name, file.data); err != nil {
			return err
		}
	}
	return nil
}

func directory(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return root.Mkdir(name, 0o755)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s", ErrConflict, name)
	}
	return nil
}

func createFile(root *os.Root, name string, data []byte) error {
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %s", ErrConflict, name)
	}
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = root.Remove(name)
		return err
	}
	return nil
}
