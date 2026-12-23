package config

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"

	yaml "gopkg.in/yaml.v3"
)

// Edit the original node tree so unrecognized keys and comments survive.
// Only the typed patch is encoded from a Go struct.
func patchLayer(current []byte, override Override, global bool) ([]byte, error) {
	var doc, patch yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(current))
	var out bytes.Buffer
	switch err := decoder.Decode(&doc); {
	case errors.Is(err, io.EOF):
		// A file containing only comments has no document node.
		out.Write(current)
		if len(current) > 0 && current[len(current)-1] != '\n' {
			out.WriteByte('\n')
		}
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	case err != nil:
		return nil, err
	default:
		if err := decoder.Decode(&yaml.Node{}); !errors.Is(err, io.EOF) {
			return nil, errors.New("expected a single YAML document")
		}
		if err := doc.Decode(&Override{}); err != nil {
			return nil, err
		}
	}
	// Determine this before merging. Supplying the last missing starter
	// must not turn a file of overrides into a standalone configuration.
	inherited := global && !standaloneConfig(&doc)
	// Patch a legacy-only starter in place. A second "new" entry would
	// shadow all the fields that were not submitted. Never write an edit
	// under a legacy key that an explicit "new" would silently ignore.
	repos := mappingValue(doc.Content[0], "repos")
	starter, currentKey := override.Repos["new"]
	_, legacyKey := override.Repos["create_app"]
	hasNew := mappingValue(repos, "new") != nil
	if legacyKey && (currentKey || hasNew) {
		return nil, errors.New("ambiguous create_app and new repository settings")
	}
	if currentKey && !hasNew && mappingValue(repos, "create_app") != nil {
		override.Repos = maps.Clone(override.Repos)
		override.Repos["create_app"] = starter
		delete(override.Repos, "new")
	}
	if err := patch.Encode(override); err != nil {
		return nil, err
	}
	for _, field := range override.Reset {
		parts := strings.Split(field, ".")
		if parts[0] == "repos" && parts[1] == "new" && !hasNew {
			parts[1] = "create_app"
		}
		if err := resetField(doc.Content[0], &patch, parts); err != nil {
			return nil, err
		}
	}
	changed, err := mergeMapping(doc.Content[0], &patch)
	if err != nil || (!changed && len(override.Reset) == 0) {
		return current, err
	}
	if global && (inherited || !standaloneConfig(&doc)) {
		root := doc.Content[0]
		if marker := mappingValue(root, "inherits"); marker == nil {
			root.Content = append(root.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "inherits"},
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "embedded"})
		} else if marker.Value != "embedded" {
			return nil, errors.New("unknown configuration inheritance mode")
		}
	}
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&doc); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func standaloneConfig(doc *yaml.Node) bool {
	var cfg Config
	if err := doc.Decode(&cfg); err != nil {
		return false
	}
	cfg.normalizeRepoKeys()
	return cfg.validate() == nil
}

func editableMapping(dst *yaml.Node) error {
	if dst.Kind != yaml.MappingNode || dst.Anchor != "" {
		return errors.New("cannot update a shared or non-mapping setting")
	}
	// An alias's Value is its anchor name, not the resolved key. A YAML
	// merge could also hide inherited siblings when we insert a new field.
	for i := 0; i < len(dst.Content); i += 2 {
		if key := dst.Content[i]; key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" {
			return errors.New("cannot update a mapping with non-string or merged keys")
		}
	}
	return nil
}

// Paths have been checked against the editable schema. Never discard unknown
// children when removing a module, or reveal a shadowed create_app alias.
func resetField(dst, patch *yaml.Node, path []string) error {
	if err := editableMapping(dst); err != nil {
		return err
	}
	key := path[0]
	child, update := mappingValue(dst, key), mappingValue(patch, key)
	if child == nil || child.Anchor != "" || child.Kind == yaml.AliasNode {
		return errors.New("cannot reset a missing or shared setting")
	}
	if len(path) > 1 {
		if err := resetField(child, update, path[1:]); err != nil {
			return err
		}
		if len(child.Content) > 0 || (key == "new" && mappingValue(dst, "create_app") != nil) {
			return nil
		}
	} else if update != nil {
		return errors.New("cannot reset and set the same field")
	} else if child.Kind == yaml.MappingNode {
		if err := editableMapping(child); err != nil {
			return err
		}
		for i := 0; i < len(child.Content); i += 2 {
			field, value := child.Content[i].Value, child.Content[i+1]
			if (field != "description" && field != "extends") || value.Anchor != "" || value.Kind != yaml.ScalarNode {
				return errors.New("cannot remove a module with other settings")
			}
		}
	}
	for i := 0; i < len(dst.Content); i += 2 {
		if dst.Content[i].Value == key {
			dst.Content = slices.Delete(dst.Content, i, i+2)
			break
		}
	}
	return nil
}

func mergeMapping(dst, patch *yaml.Node) (bool, error) {
	if err := editableMapping(dst); err != nil {
		return false, err
	}
	changed := false
	for i := 0; i < len(patch.Content); i += 2 {
		key, value := patch.Content[i], patch.Content[i+1]
		child := mappingValue(dst, key.Value)
		missing := child == nil
		if missing {
			child = &yaml.Node{Kind: value.Kind}
		}
		if value.Kind == yaml.MappingNode {
			updated, err := mergeMapping(child, value)
			if err != nil {
				return false, err
			}
			if !updated {
				continue
			}
		} else {
			if !missing && sameValue(child, value) {
				continue
			}
			if child.Anchor != "" || child.Kind == yaml.AliasNode {
				return false, errors.New("cannot update a shared YAML value")
			}
			// A supplied sequence replaces the entire selection. Keep the
			// original field's comments even when its value is changed.
			value.HeadComment, value.LineComment, value.FootComment = child.HeadComment, child.LineComment, child.FootComment
			*child = *value
		}
		if missing {
			dst.Content = append(dst.Content, key, child)
		}
		changed = true
	}
	return changed, nil
}

// Keep existing quoting, comments and sequence layout for an unchanged field.
func sameValue(a, b *yaml.Node) bool {
	return a.Kind == b.Kind && a.ShortTag() == b.ShortTag() && a.Value == b.Value &&
		slices.EqualFunc(a.Content, b.Content, sameValue)
}

func mappingValue(mapping *yaml.Node, key string) *yaml.Node {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Kind == yaml.ScalarNode && mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}
