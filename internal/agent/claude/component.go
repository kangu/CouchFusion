package claude

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Metadata retained with the conversation. The source stays in the site.
type Component struct {
	Name   string
	Digest string
}

// Proposal is held in memory until the user approves this exact source.
type Proposal struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

const maxSource = 128 << 10

var (
	componentName = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,95}$`)
	ErrChanged    = errors.New("The component already exists, changed outside this conversation or is not a regular file. Your files were left untouched.")
)

func (p Proposal) Path() string { return "app/components/content/" + p.Name + ".vue" }

func (p Proposal) valid(prior Component) bool {
	return componentName.MatchString(p.Name) && (prior.Name == "" || p.Name == prior.Name) &&
		len(p.Source) <= maxSource && strings.Contains(p.Source, "<template") && strings.Contains(p.Source, "</template>") && !strings.ContainsRune(p.Source, 0)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Never follow a linked component or a linked content directory. A missing
// directory can only be created by an approved first generation.
func contentRoot(siteRoot string, create bool) (*os.Root, error) {
	if info, err := os.Lstat(siteRoot); err != nil || !info.IsDir() {
		return nil, ErrChanged
	}
	root, err := os.OpenRoot(siteRoot)
	if err != nil {
		return nil, ErrChanged
	}
	for _, part := range []string{"app", "components", "content"} {
		info, err := root.Lstat(part)
		if errors.Is(err, os.ErrNotExist) {
			if !create {
				root.Close()
				return nil, os.ErrNotExist
			}
			if err = root.Mkdir(part, 0755); err == nil {
				info, err = root.Lstat(part)
			}
		}
		if err != nil || !info.IsDir() {
			root.Close()
			return nil, ErrChanged
		}
		child, err := root.OpenRoot(part)
		root.Close()
		if err != nil {
			return nil, ErrChanged
		}
		root = child
	}
	return root, nil
}

func (c Component) read(siteRoot string) ([]byte, error) {
	if c.Name == "" && c.Digest == "" {
		return nil, nil
	}
	if !componentName.MatchString(c.Name) || c.Digest == "" {
		return nil, ErrChanged
	}
	root, err := contentRoot(siteRoot, false)
	if err != nil {
		return nil, ErrChanged
	}
	defer root.Close()
	name := c.Name + ".vue"
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSource {
		return nil, ErrChanged
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, ErrChanged
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSource+1))
	if err != nil || len(data) > maxSource || digest(data) != c.Digest {
		return nil, ErrChanged
	}
	return data, nil
}

func (p Proposal) checkTarget(siteRoot string, prior Component) error {
	if prior.Name != "" {
		_, err := prior.read(siteRoot)
		return err
	}
	root, err := contentRoot(siteRoot, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return ErrChanged
	}
	defer root.Close()
	if _, err := root.Lstat(p.Name + ".vue"); !errors.Is(err, os.ErrNotExist) {
		return ErrChanged
	}
	return nil
}

func (p Proposal) Apply(siteRoot string, prior Component) (Component, error) {
	if !p.valid(prior) || p.checkTarget(siteRoot, prior) != nil {
		return Component{}, ErrChanged
	}
	root, err := contentRoot(siteRoot, prior.Name == "")
	if err != nil {
		return Component{}, ErrChanged
	}
	defer root.Close()
	temp := ".component-" + rand.Text()
	file, err := root.OpenFile(temp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if err != nil {
		return Component{}, ErrChanged
	}
	defer root.Remove(temp)
	_, err = file.WriteString(p.Source)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil || p.checkTarget(siteRoot, prior) != nil {
		return Component{}, ErrChanged
	}
	name := p.Name + ".vue"
	// Link installs a new file exclusively. A follow-up only replaces our
	// own previously approved file after verifying its exact contents.
	if bounded, ok := any(root).(interface {
		Link(string, string) error
		Rename(string, string) error
	}); ok {
		if prior.Name == "" {
			err = bounded.Link(temp, name)
		} else {
			err = bounded.Rename(temp, name)
		}
	} else {
		// Go 1.24 lacks Root.Link and Root.Rename, and the name of a
		// nested root can be just "content". Resolve the selected site
		// explicitly and verify that it still names the opened directory.
		to := filepath.Join(siteRoot, filepath.FromSlash(p.Path()))
		dir := filepath.Dir(to)
		opened, openErr := root.Stat(".")
		current, statErr := os.Lstat(dir)
		if openErr != nil || statErr != nil || !os.SameFile(opened, current) {
			return Component{}, ErrChanged
		}
		from := filepath.Join(dir, temp)
		if prior.Name == "" {
			err = os.Link(from, to)
		} else {
			err = os.Rename(from, to)
		}
	}
	if err != nil {
		return Component{}, ErrChanged
	}
	return Component{Name: p.Name, Digest: digest([]byte(p.Source))}, nil
}
