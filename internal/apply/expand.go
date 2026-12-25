package apply

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	varRe = regexp.MustCompile(`\$?\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	// markRe finds the stand-ins Expand puts in for variables: a number
	// between two private-use characters, which YAML takes for plain text
	// also where the braces of ${VAR} would end a value.
	markRe = regexp.MustCompile("\uE000([0-9]+)\uE001")
)

// Expand replaces ${VAR} from lookup inside the document's values and
// keys. A value is put in after parsing, so nothing in it can change the
// document around it, and it stays text whatever it looks like: a token
// 12345678 is no number. Only where the schema wants something else than
// text (a port, public:) does an unquoted ${VAR} read as YAML would.
// $${VAR} is a literal ${VAR}. An unset variable is an error, so a
// missing token never lands in the server as an empty string.
//
// A document without ${VAR} comes back as it is, another one as JSON,
// which Parse reads like YAML.
func Expand(data []byte, lookup func(string) (string, bool)) ([]byte, error) {
	var refs []string
	marked := varRe.ReplaceAllFunc(data, func(m []byte) []byte {
		refs = append(refs, string(m))
		return []byte("\uE000" + strconv.Itoa(len(refs)-1) + "\uE001")
	})
	if len(refs) == 0 {
		return data, nil
	}
	var root yaml.Node
	if err := yaml.Unmarshal(marked, &root); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	if root.Kind != yaml.DocumentNode {
		return data, nil // nothing but comments
	}
	var missing []string
	text := func(s string) string {
		return markRe.ReplaceAllStringFunc(s, func(m string) string {
			n, err := strconv.Atoi(markRe.FindStringSubmatch(m)[1])
			if err != nil || n >= len(refs) {
				return m
			}
			if strings.HasPrefix(refs[n], "$$") {
				return refs[n][1:]
			}
			name := varRe.FindStringSubmatch(refs[n])[1]
			v, ok := lookup(name)
			if !ok && !slices.Contains(missing, name) {
				missing = append(missing, name)
			}
			return v
		})
	}
	var defs map[string]any
	if err := json.Unmarshal(schemaJSON, &defs); err != nil {
		return nil, err
	}
	doc := root.Content[0]
	branch := "project_file"
	for i := 0; i+1 < len(doc.Content) && doc.Kind == yaml.MappingNode; i += 2 {
		if doc.Content[i].Value == "projects" {
			branch = "org_file"
		}
	}
	expandNode(doc, shape{defs: defs, at: map[string]any{"$ref": "#/$defs/" + branch}}.resolved(), text)
	if len(missing) > 0 {
		return nil, fmt.Errorf("environment variable%s not set: %s", plural(len(missing)), strings.Join(missing, ", "))
	}
	var out any
	if err := root.Decode(&out); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	return raw, nil
}

// ExpandEnv expands from the process environment.
func ExpandEnv(data []byte) ([]byte, error) { return Expand(data, os.LookupEnv) }

// expandNode expands n and what is below it. An alias is left to the
// node it points to, which is expanded where it stands.
func expandNode(n *yaml.Node, want shape, text func(string) string) {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			expandNode(n.Content[i], shape{}, text)
			expandNode(n.Content[i+1], want.field(n.Content[i].Value), text)
		}
	case yaml.SequenceNode:
		for _, c := range n.Content {
			expandNode(c, want.item(), text)
		}
	case yaml.ScalarNode:
		v := text(n.Value)
		if v == n.Value {
			return
		}
		n.Value = v
		if n.Style == 0 && !want.isText() {
			n.Tag = "" // resolved again from the new value
		}
	}
}

// shape is the schema at one place of the document; at is nil where the
// schema says nothing, as for most fields of a channel.
type shape struct {
	defs, at map[string]any
}

// resolved follows a $ref into the schema's $defs.
func (s shape) resolved() shape {
	for {
		ref, ok := s.at["$ref"].(string)
		if !ok {
			return s
		}
		all, _ := s.defs["$defs"].(map[string]any)
		s.at, _ = all[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any)
	}
}

func (s shape) field(name string) shape {
	props, _ := s.at["properties"].(map[string]any)
	at, ok := props[name].(map[string]any)
	if !ok {
		at, _ = s.at["additionalProperties"].(map[string]any)
	}
	return shape{s.defs, at}.resolved()
}

func (s shape) item() shape {
	at, _ := s.at["items"].(map[string]any)
	return shape{s.defs, at}.resolved()
}

// isText: a string, or a field the schema does not know. A string with a
// format is a time, which YAML may write in several ways.
func (s shape) isText() bool {
	return s.at == nil || (s.at["type"] == "string" && s.at["format"] == nil)
}
