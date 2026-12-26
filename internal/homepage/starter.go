package homepage

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/nuxt-apps/couchfusion/internal/atomicfile"
)

// Only replace the shared StarterApp's welcome seed, on a fresh checkout.
// In particular, do not try to parse arbitrary TypeScript in a custom starter.
const welcome = `starterHomepage: hasContent && {
                title: 'Home',
                description: 'Welcome to your new site.',
                body: [['analytics-example', {
                    __builderSectionId: 'welcome',
                    ...starterWelcome,
                }]],
                meta: { builder: { sectionNamesById: { welcome: 'Welcome' } } },
            },`

const homepageImport = `import starterHomepage from "./starter-homepage.json";`

// Prepare adds components before postinstall builds the registry. A web setup
// with no choice yet waits until dependency installation has finished.
func Prepare(site, choice string) (bool, error) {
	config := filepath.Join(site, "nuxt.config.ts")
	source, err := os.ReadFile(config)
	if err != nil {
		return false, err
	}
	lineBreak := "\n"
	if bytes.Contains(source, []byte("\r\n")) {
		lineBreak = "\r\n"
	}
	original := strings.ReplaceAll(welcome, "\n", lineBreak)
	layer := filepath.Join(site, "../../layers/content/server/utils/starter-homepage.ts")
	info, err := os.Stat(layer)
	if err != nil || !info.Mode().IsRegular() || strings.Count(string(source), original) != 1 {
		if choice != "" {
			return false, ErrUnavailable
		}
		return false, nil
	}
	if err := installFiles(site, "starter", ""); err != nil {
		return false, err
	}
	root, err := os.OpenRoot(site)
	if err != nil {
		return false, err
	}
	defer root.Close()
	if err := createFile(root, File, []byte(pendingJSON+"\n")); err != nil {
		return false, err
	}
	updated := homepageImport + lineBreak + strings.Replace(string(source), original, "starterHomepage: hasContent && starterHomepage.page,", 1)
	if err := retireDemos(root, &updated); err != nil {
		return false, err
	}
	if err := atomicfile.Write(config, []byte(updated), 0o644); err != nil {
		return false, err
	}
	if choice != "" {
		return true, Choose(site, choice)
	}
	return true, nil
}

// These are the unmodified demos in StarterApp dc3fec3. A fork may have
// repurposed any of them. Keep those, and keep the non-Content route working
// if the owner later removes the Content layer.
func retireDemos(root *os.Root, config *string) error {
	const counter = "app/components/content/AnalyticsExample.vue"
	for name, digest := range map[string]string{
		counter: "6151d80fd0721adcb4f5325874e838e118d7f7e1b505e38a1220dca6828da7e5",
		"app/components/content/ContentPlusMainImage.vue": "2b4cbb7dd9aadd6c03c3ca1c508e13796fab5e4663916218e22c899ba59bb5c5",
		"app/components/content/Parallax.vue":             "e200dfd5656ca4217411d2af5aed082ddf336e539009db7208a5ddd8b9699fb2",
		"public/testparallax.jpeg":                        "cb90cde7cd9afa70d5426ae1b2bfb5f7927e1522b9d8b5be551edfd1dd49eece",
	} {
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			continue
		}
		data, err := fs.ReadFile(root.FS(), name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(name, ".vue") {
			data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
			continue
		}
		if name == counter {
			const fallback = "app/components/StarterWelcome.vue"
			if err := createFile(root, fallback, data); err != nil {
				return err
			}
			*config = strings.ReplaceAll(*config, counter, fallback)
		}
		if err := root.Remove(name); err != nil {
			return err
		}
	}
	return nil
}
