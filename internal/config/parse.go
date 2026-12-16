package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

var (
	secretType     = reflect.TypeOf(Secret{})
	decimalInteger = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
)

func Parse(data []byte) (*Config, error) {
	root, err := singleDocument(data)
	if err != nil {
		return nil, &ValidationError{Issues: []Issue{{Message: err.Error()}}}
	}

	var issues issueList
	rejectAnchorsAndAliases(root, "", &issues)
	if err := issues.err(); err != nil {
		return nil, err
	}
	checkNode(root, reflect.TypeOf(Config{}), "", &issues)
	if err := issues.err(); err != nil {
		return nil, err
	}

	var cfg Config
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return nil, &ValidationError{Issues: []Issue{{Message: err.Error()}}}
	}

	if err := Validate(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func singleDocument(data []byte) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("config is empty")
		}
		return nil, fmt.Errorf("YAML syntax: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("config must contain exactly one YAML document")
	}
	if document.Kind != yaml.DocumentNode || len(document.Content) != 1 {
		return nil, errors.New("config must contain exactly one YAML document")
	}
	return document.Content[0], nil
}

func checkNode(node *yaml.Node, t reflect.Type, path string, issues *issueList) {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch {
	case t == secretType || t.Kind() == reflect.String:
		requireScalar(node, "!!str", "a string", path, issues)
	case t.Kind() == reflect.Bool:
		requireScalar(node, "!!bool", "true or false", path, issues)
	case t.Kind() == reflect.Int:
		if requireScalar(node, "!!int", "a whole number", path, issues) && !decimalInteger.MatchString(node.Value) {
			issues.add(path, "must be a plain decimal number, got %q", node.Value)
		}
	case t.Kind() == reflect.Slice:
		if node.Kind != yaml.SequenceNode {
			issues.add(path, "must be a list")
			return
		}
		for i, item := range node.Content {
			checkNode(item, t.Elem(), fmt.Sprintf("%s[%d]", path, i), issues)
		}
	case t.Kind() == reflect.Struct:
		checkMapping(node, t, path, issues)
	default:
		issues.add(path, "unsupported config field type %s", t)
	}
}

func rejectAnchorsAndAliases(node *yaml.Node, path string, issues *issueList) {
	if node.Kind == yaml.AliasNode || node.Anchor != "" {
		issues.add(path, "YAML anchors, aliases and merge keys are not allowed")
		return
	}
	for i, child := range node.Content {
		childPath := path
		if node.Kind == yaml.MappingNode && i%2 == 1 {
			childPath = joinPath(path, node.Content[i-1].Value)
		} else if node.Kind == yaml.SequenceNode {
			childPath = fmt.Sprintf("%s[%d]", path, i)
		}
		rejectAnchorsAndAliases(child, childPath, issues)
	}
}

func requireScalar(node *yaml.Node, tag, description, path string, issues *issueList) bool {
	if node.Kind != yaml.ScalarNode || node.ShortTag() != tag {
		issues.add(path, "must be %s", description)
		return false
	}
	return true
}

type fieldSpec struct {
	index    int
	required bool
}

func yamlFields(t reflect.Type) map[string]fieldSpec {
	fields := map[string]fieldSpec{}
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("yaml")
		name, options, _ := strings.Cut(tag, ",")
		if name == "" || name == "-" {
			continue
		}
		optional := strings.Contains(options, "omitempty") || t.Field(i).Type.Kind() == reflect.Pointer
		fields[name] = fieldSpec{index: i, required: !optional}
	}
	return fields
}

func checkMapping(node *yaml.Node, t reflect.Type, path string, issues *issueList) {
	if node.Kind != yaml.MappingNode {
		issues.add(path, "must be a mapping of keys to values")
		return
	}
	fields := yamlFields(t)
	seen := map[string]bool{}
	for i := 0; i+1 < len(node.Content); i += 2 {
		keyNode, valueNode := node.Content[i], node.Content[i+1]
		if keyNode.Kind != yaml.ScalarNode || keyNode.ShortTag() != "!!str" {
			issues.add(path, "keys must be plain strings")
			continue
		}
		key := keyNode.Value
		keyPath := joinPath(path, key)
		if seen[key] {
			issues.add(keyPath, "duplicate key")
			continue
		}
		seen[key] = true
		spec, known := fields[key]
		if !known {
			issues.add(keyPath, "unknown key%s", suggestion(key, fields))
			continue
		}
		checkNode(valueNode, t.Field(spec.index).Type, keyPath, issues)
	}
	for name, spec := range fields {
		if spec.required && !seen[name] {
			issues.add(joinPath(path, name), "missing required key")
		}
	}
}

func joinPath(parent, key string) string {
	if parent == "" {
		return key
	}
	return parent + "." + key
}

func suggestion(unknown string, fields map[string]fieldSpec) string {
	best, bestDistance := "", 3
	for name := range fields {
		if d := editDistance(unknown, name); d < bestDistance || d == bestDistance && name < best {
			best, bestDistance = name, d
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf(" (did you mean %q?)", best)
}

func editDistance(a, b string) int {
	previous := make([]int, len(b)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(a); i++ {
		current := make([]int, len(b)+1)
		current[0] = i
		for j := 1; j <= len(b); j++ {
			substitution := previous[j-1]
			if a[i-1] != b[j-1] {
				substitution++
			}
			current[j] = min(previous[j]+1, current[j-1]+1, substitution)
		}
		previous = current
	}
	return previous[len(b)]
}
