package config

import (
	"fmt"
	"reflect"
	"strings"

	"go.yaml.in/yaml/v3"
)

// structureCheck compares a YAML node tree with the yaml-tagged fields of the
// configuration structs before decoding.
//
// yaml.v3 can reject unknown keys by itself (Decoder.KnownFields), but its
// messages name Go types ("field drivr not found in type
// config.DatabaseConfig"). Walking the tree instead lets us report the
// setting's path, its line and the valid alternatives.
type structureCheck struct {
	// lines maps each setting's dotted path ("schema.exclude[0]") to the line
	// of its value, so later validation errors can point at it.
	lines map[string]int
	// unknown holds keys that match no setting.
	unknown []Issue
	// shape holds values of the wrong kind (a list where a mapping is
	// expected, ...). They make decoding impossible.
	shape []Issue
}

func newStructureCheck() *structureCheck {
	return &structureCheck{lines: make(map[string]int)}
}

// mapping checks a mapping node against struct type t. path is the dotted
// path of the mapping ("" for the top level).
func (s *structureCheck) mapping(node *yaml.Node, t reflect.Type, path string) {
	fields := yamlFields(t)
	for i := 0; i+1 < len(node.Content); i += 2 {
		keyNode, valueNode := node.Content[i], node.Content[i+1]
		if keyNode.Kind != yaml.ScalarNode {
			s.shape = append(s.shape, Issue{Field: path, Line: keyNode.Line, Message: "setting names must be plain strings"})
			continue
		}
		fieldPath := joinPath(path, keyNode.Value)
		fieldType, ok := fields.types[keyNode.Value]
		if !ok {
			s.unknown = append(s.unknown, Issue{
				Field:   fieldPath,
				Line:    keyNode.Line,
				Message: "unknown setting; " + validSettingsHint(path, fields.names),
			})
			continue
		}
		s.value(valueNode, fieldType, fieldPath)
	}
}

// value checks that node has the kind expected for a value of type t.
func (s *structureCheck) value(node *yaml.Node, t reflect.Type, path string) {
	s.lines[path] = node.Line
	if node.Kind == yaml.AliasNode {
		s.shape = append(s.shape, Issue{Field: path, Line: node.Line, Message: "YAML aliases are not supported in configuration files"})
		return
	}
	if node.Kind == yaml.ScalarNode && node.ShortTag() == "!!null" {
		return // an empty value is the same as an omitted setting
	}
	switch t.Kind() {
	case reflect.Struct:
		if node.Kind != yaml.MappingNode {
			s.shape = append(s.shape, Issue{Field: path, Line: node.Line, Message: "must be a mapping of settings"})
			return
		}
		s.mapping(node, t, path)
	case reflect.Slice:
		if node.Kind != yaml.SequenceNode {
			s.shape = append(s.shape, Issue{Field: path, Line: node.Line, Message: "must be a list"})
			return
		}
		for i, item := range node.Content {
			s.value(item, t.Elem(), fmt.Sprintf("%s[%d]", path, i))
		}
	default:
		if node.Kind != yaml.ScalarNode {
			s.shape = append(s.shape, Issue{Field: path, Line: node.Line, Message: "must be a single value, not a list or a mapping"})
		}
	}
}

// fieldSet describes the settings a struct accepts.
type fieldSet struct {
	names []string // in declaration order
	types map[string]reflect.Type
}

// yamlFields returns the settings of struct type t, named by their yaml tags.
// Fields without a yaml tag, tagged "-" or unexported are not settings.
func yamlFields(t reflect.Type) fieldSet {
	fields := fieldSet{types: make(map[string]reflect.Type)}
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if !f.IsExported() || name == "" || name == "-" {
			continue
		}
		fields.names = append(fields.names, name)
		fields.types[name] = f.Type
	}
	return fields
}

func validSettingsHint(path string, names []string) string {
	if path == "" {
		return "valid top-level settings: " + strings.Join(names, ", ")
	}
	return fmt.Sprintf("valid settings in %s: %s", path, strings.Join(names, ", "))
}

func joinPath(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}
