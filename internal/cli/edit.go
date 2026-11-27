package cli

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// editor rewrites souk.yaml as text, guided by its parse tree: every mutation
// is a line splice, so the comments, blank lines, key order and quoting of
// everything the command did not touch survive byte for byte. Marshalling the
// descriptor back from structs would not: yaml.v3 drops blank lines and
// normalises what it re-emits.
type editor struct {
	name  string   // the file being edited, for the diagnostics it raises
	lines []string // the file split on newlines, terminators dropped
	orig  []byte   // the bytes it was opened on, to roll a failed mutation back
	top   *yaml.Node
}

func openEditor(root string) (*editor, error) {
	b, err := os.ReadFile(filepath.Join(root, DescriptorName))
	if err != nil {
		return nil, errf(ExitConfig, "descriptor-unreadable", "cannot read %s: %v", DescriptorName, err)
	}
	return newEditor(b)
}

// newEditor opens an in-memory descriptor: `presets apply` chains several
// edits before deciding whether to write anything at all.
func newEditor(b []byte) (*editor, error) { return newNamedEditor(b, DescriptorName) }

// newNamedEditor opens any YAML mapping the same way. The marked block in the
// project's `Taskfile.yaml` is spliced by the same line-splice machinery, on a
// file souk does not own, so its diagnostics have to name that file.
func newNamedEditor(b []byte, name string) (*editor, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, errf(ExitConfig, "invalid-yaml", "%s is not valid YAML: %v", name, err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errf(ExitConfig, "invalid-descriptor", "%s is not a mapping", name)
	}
	return &editor{name: name, lines: strings.Split(strings.TrimSuffix(string(b), "\n"), "\n"), orig: b, top: doc.Content[0]}, nil
}

// bytes is the descriptor the edits made so far would write.
func (e *editor) bytes() []byte { return []byte(strings.Join(e.lines, "\n") + "\n") }

// save validates what the edit produced before replacing the descriptor: a
// mutation that would leave an unloadable souk.yaml is never written.
func (e *editor) save(root string) (*Descriptor, error) {
	b := e.bytes()
	d, err := ParseDescriptor(b, root)
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(root, DescriptorName), b, 0o644); err != nil {
		return nil, err
	}
	return d, nil
}

// find returns the key and value nodes of a top-level key.
func (e *editor) find(name string) (key, val *yaml.Node) { return mapChild(e.top, name) }

// splice replaces the 1-based inclusive line range [from, to] with repl; from
// greater than to inserts before `from` without removing anything. The parse
// tree is rebuilt from the result, so a later mutation of the same editor sees
// the keys and the line numbers the earlier ones left behind.
func (e *editor) splice(from, to int, repl []string) {
	out := append([]string{}, e.lines[:from-1]...)
	out = append(out, repl...)
	e.lines = append(out, e.lines[to:]...)
	// A splice that produced something unparseable keeps the stale tree: save
	// re-parses and refuses the write anyway, with the error the file explains.
	if ne, err := newNamedEditor(e.bytes(), e.name); err == nil {
		e.top = ne.top
	}
}

// endLine is the last line a node occupies: its own, or the deepest line of
// anything it contains.
func endLine(n *yaml.Node) int {
	last := n.Line
	for _, c := range n.Content {
		if l := endLine(c); l > last {
			last = l
		}
	}
	return last
}

func isNull(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Tag == "!!null" }

func indentOf(line string) string { return line[:len(line)-len(strings.TrimLeft(line, " "))] }

func indentAll(lines []string, indent string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if l == "" {
			out = append(out, l)
			continue
		}
		out = append(out, indent+l)
	}
	return out
}

// insert adds rendered lines to a top-level section of the given kind,
// creating the section at the end of the file when it is not there yet.
func (e *editor) insert(section string, kind yaml.Kind, body []string) error {
	key, val := e.find(section)
	if key == nil {
		e.splice(len(e.lines)+1, len(e.lines), append([]string{"", section + ":"}, indentAll(body, "  ")...))
		return nil
	}
	return e.insertUnder(section, key, val, kind, body)
}

// insertUnder adds rendered lines under one key/value pair of the tree, which
// need not be a top-level one: a leaf is written into whatever
// nested mapping already exists on the way down.
func (e *editor) insertUnder(section string, key, val *yaml.Node, kind yaml.Kind, body []string) error {
	indent := strings.Repeat(" ", key.Column-1) + "  "
	if isNull(val) {
		e.splice(key.Line+1, key.Line, indentAll(body, indent))
		return nil
	}
	if val.Kind != kind {
		what := "a list"
		if kind == yaml.MappingNode {
			what = "a mapping"
		}
		return errf(ExitConfig, "invalid-descriptor",
			"%s:%d: %s is not %s", e.name, val.Line, section, what)
	}
	if val.Style == 0 && len(val.Content) > 0 {
		at := endLine(val)
		e.splice(at+1, at, indentAll(body, indentOf(e.lines[val.Content[0].Line-1])))
		return nil
	}
	// A flow collection has no comments and no blank lines to lose, so it is the
	// one shape the writer re-renders: as a block one, with the addition last.
	var kept []string
	if len(val.Content) > 0 {
		var err error
		if kept, err = renderNode(&yaml.Node{Kind: kind, Content: val.Content}); err != nil {
			return err
		}
	}
	e.splice(key.Line, endLine(val),
		append([]string{strings.Repeat(" ", key.Column-1) + section + ":"}, indentAll(append(kept, body...), indent)...))
	return nil
}

// appendItem adds one rendered list item to a top-level sequence.
func (e *editor) appendItem(section string, item []string) error {
	return e.insert(section, yaml.SequenceNode, item)
}

// headStart is the first line a node occupies, the comment lines written
// directly above it included: they document the entry that is going away.
func (e *editor) headStart(n *yaml.Node) int {
	from := n.Line
	if n.HeadComment != "" {
		for range strings.Split(n.HeadComment, "\n") {
			if from > 1 && strings.HasPrefix(strings.TrimSpace(e.lines[from-2]), "#") {
				from--
			}
		}
	}
	return from
}

// removeNode deletes the lines a node occupies, its head comment included.
func (e *editor) removeNode(n *yaml.Node) {
	e.splice(e.headStart(n), endLine(n), nil)
}

// removeItem deletes one item of a top-level sequence, and the section itself
// when that item was the last one: an empty `skills:` is not a valid list.
func (e *editor) removeItem(section string, item *yaml.Node) {
	key, val := e.find(section)
	if len(val.Content) == 1 {
		e.splice(key.Line, endLine(val), nil)
		return
	}
	e.removeNode(item)
}

// item is the sequence item of a top-level section that starts at line.
func (e *editor) item(section string, line int) *yaml.Node {
	_, val := e.find(section)
	if val == nil || val.Kind != yaml.SequenceNode {
		return nil
	}
	for _, n := range val.Content {
		if n.Line == line {
			return n
		}
	}
	return nil
}

// removeInclude drops one path from an entry that declares several, leaving
// the rest of the entry alone. A block list loses the line the path is on; a
// flow list is re-rendered, since it holds nothing else.
func (e *editor) removeInclude(item *yaml.Node, p string) error {
	for i := 0; i+1 < len(item.Content); i += 2 {
		if item.Content[i].Value != "include" {
			continue
		}
		key, val := item.Content[i], item.Content[i+1]
		idx := -1
		var kept []string
		for j, n := range val.Content {
			if n.Value == p && idx < 0 {
				idx = j
				continue
			}
			kept = append(kept, n.Value)
		}
		if idx < 0 {
			return errf(ExitConfig, "invalid-descriptor",
				"%s:%d: include does not list %s", DescriptorName, val.Line, p)
		}
		if val.Style == 0 {
			e.removeNode(val.Content[idx])
			return nil
		}
		line, err := renderNode(mapNode("include", seq(kept)))
		if err != nil {
			return err
		}
		e.splice(key.Line, endLine(val), indentAll(line, indentOf(e.lines[key.Line-1])))
		return nil
	}
	return errf(ExitConfig, "invalid-descriptor",
		"%s:%d: the entry has no include to narrow", DescriptorName, item.Line)
}

// setKey writes one key of a top-level mapping, adding it after the last one.
func (e *editor) setKey(section, name string, value *yaml.Node) error {
	pair, err := renderNode(mapNode(name, value))
	if err != nil {
		return err
	}
	return e.insert(section, yaml.MappingNode, pair)
}

// setNested writes one leaf into a top-level mapping, creating along the way
// only the levels that are not there yet: an existing nested mapping keeps its
// comments and its other keys.
func (e *editor) setNested(section string, path []string, value *yaml.Node, comment string) error {
	body := func(rest []string) ([]string, error) {
		lines, err := renderNode(nestNode(rest, value))
		if err != nil {
			return nil, err
		}
		if comment != "" {
			lines = append([]string{comment}, lines...)
		}
		return lines, nil
	}
	key, val := e.find(section)
	if key == nil {
		lines, err := body(path)
		if err != nil {
			return err
		}
		e.splice(len(e.lines)+1, len(e.lines), append([]string{"", section + ":"}, indentAll(lines, "  ")...))
		return nil
	}
	name := section
	i := 0
	for i < len(path)-1 {
		ck, cv := mapChild(val, path[i])
		if cv == nil || cv.Kind != yaml.MappingNode || cv.Style != 0 {
			break
		}
		key, val, name = ck, cv, path[i]
		i++
	}
	lines, err := body(path[i:])
	if err != nil {
		return err
	}
	return e.insertUnder(name, key, val, yaml.MappingNode, lines)
}

// mapChild is the key/value pair of a mapping node, by key name.
func mapChild(n *yaml.Node, name string) (key, val *yaml.Node) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return n.Content[i], n.Content[i+1]
		}
	}
	return nil, nil
}

// nestNode wraps a value in the chain of mappings a key path describes.
func nestNode(path []string, v *yaml.Node) *yaml.Node {
	n := v
	for i := len(path) - 1; i >= 0; i-- {
		n = mapNode(path[i], n)
	}
	return n
}

// removeKey deletes one key of a top-level mapping, and the mapping itself when
// that key was the last one.
func (e *editor) removeKey(section, name string) bool {
	key, val := e.find(section)
	if key == nil || val.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(val.Content); i += 2 {
		if val.Content[i].Value != name {
			continue
		}
		if len(val.Content) == 2 {
			e.splice(key.Line, endLine(val), nil)
			return true
		}
		e.splice(e.headStart(val.Content[i]), endLine(val.Content[i+1]), nil)
		return true
	}
	return false
}

// renderNode is one node as the lines it would occupy at indentation zero.
func renderNode(n *yaml.Node) ([]string, error) {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(n); err != nil {
		return nil, errf(ExitConfig, "write-failed", "cannot render %s: %v", DescriptorName, err)
	}
	enc.Close()
	return strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n"), nil
}

func scalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func mapNode(kv ...any) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	for i := 0; i+1 < len(kv); i += 2 {
		n.Content = append(n.Content, scalar(kv[i].(string)), kv[i+1].(*yaml.Node))
	}
	return n
}

// seq is how include is written: a block list, one path per line, which stays
// readable when an entry selects a couple of dozen paths.
func seq(vs []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode}
	for _, v := range vs {
		n.Content = append(n.Content, scalar(v))
	}
	return n
}

// entryLines renders one descriptor entry as the list item it becomes, in the
// long form.
func entryLines(e Entry) ([]string, error) {
	if e.Type == TypeBundle {
		return bundleLines(e)
	}
	m := mapNode("source", scalar(e.Source))
	if e.Ref != "" {
		m.Content = append(m.Content, scalar("ref"), scalar(e.Ref))
	}
	m.Content = append(m.Content, scalar("include"), seq(e.Include))
	if len(e.Exclude) > 0 {
		m.Content = append(m.Content, scalar("exclude"), seq(e.Exclude))
	}
	if e.As != "" {
		m.Content = append(m.Content, scalar("as"), scalar(e.As))
	}
	return renderNode(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{m}})
}

// bundleLines renders a `bundles:` entry, in the key order the model lists.
func bundleLines(e Entry) ([]string, error) {
	m := mapNode("name", scalar(e.Name))
	for _, kv := range [][2]string{{"source", e.Source}, {"ref", e.Ref}, {"as", e.As}} {
		if kv[1] != "" {
			m.Content = append(m.Content, scalar(kv[0]), scalar(kv[1]))
		}
	}
	if len(e.Include) > 0 {
		m.Content = append(m.Content, scalar("include"), seq(e.Include))
	}
	if len(e.Excludes) > 0 {
		m.Content = append(m.Content, scalar("excludes"), seq(e.Excludes))
	}
	return renderNode(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{m}})
}
