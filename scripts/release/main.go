// Command release validates the local launcher label and cross-built binaries.
package main

import (
	"bytes"
	"debug/buildinfo"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/nuxt-apps/couchfusion/internal/cli"
)

const number = `(0|[1-9][0-9]*)`

var (
	labelPattern = regexp.MustCompile(`^v` + number + `\.` + number + `\.` + number + `(-rc\.` + number + `)?$`)
	stampPattern = regexp.MustCompile(`CouchFusion\[v[0-9.rc-]+\]`)
)

func validLabel(label string) bool { return labelPattern.MatchString(label) }

func stamp(label string) string { return "CouchFusion[" + label + "]" }

func matchesVersion(data []byte, label string) bool {
	matches := stampPattern.FindAll(data, -1)
	for _, match := range matches {
		if string(match) != stamp(label) {
			return false
		}
	}
	return len(matches) > 0
}

func verify(path, system, arch, label string, assets fs.FS) error {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return err
	}
	settings := make(map[string]string)
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	if info.Path != "github.com/nuxt-apps/couchfusion" || settings["GOOS"] != system || settings["GOARCH"] != arch {
		return fmt.Errorf("expected a CouchFusion launcher for %s/%s", system, arch)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !matchesVersion(data, label) {
		return fmt.Errorf("embedded product version does not match %s", label)
	}
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil || !bytes.Contains(index, []byte("CouchFusion Workbench")) {
		return fmt.Errorf("missing workbench index")
	}
	return fs.WalkDir(assets, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected asset type at %s", name)
		}
		body, err := fs.ReadFile(assets, name)
		if err != nil {
			return err
		}
		if !bytes.Contains(data, body) {
			return fmt.Errorf("missing or stale workbench asset %s", name)
		}
		return nil
	})
}

func run(args []string) error {
	if len(args) == 1 && args[0] == "label" {
		args = append(args, "v"+cli.Version)
	}
	if len(args) < 2 || !validLabel(args[1]) {
		return fmt.Errorf("expected vX.Y.Z or vX.Y.Z-rc.N")
	}
	switch {
	case len(args) == 2 && args[0] == "label":
		fmt.Println(args[1])
	case len(args) == 2 && args[0] == "stamp":
		fmt.Println(stamp(args[1]))
	case len(args) == 5 && args[0] == "verify":
		if err := verify(args[4], args[2], args[3], args[1], os.DirFS(filepath.Join("internal", "web", "dist"))); err != nil {
			return fmt.Errorf("%s: %w", args[4], err)
		}
	default:
		return fmt.Errorf("usage: release label [tag] | stamp tag | verify tag os arch binary")
	}
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
