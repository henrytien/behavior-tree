// Package validate is the phase-0 behavior-tree project validator.
//
// It loads a tree project (the editor's .b3 export, wrapped as
// {name, data, path}) plus the generated nodes.schema.json, and reports the
// class of errors that come from humans or scripts hand-editing the JSON:
//
//   - reference integrity: every children/child id, every tree root, and every
//     subtree reference (a category:"tree" node whose name is a tree id) resolves;
//   - category legality: a node's category is one of the known kinds and matches
//     the contract the runtime declares for that node type;
//   - child-count correctness: a decorator has exactly one child (via "child"),
//     a composite has at least one (via "children"), a leaf has none;
//   - parameter correctness: no unknown property keys, enum values are legal,
//     and values are type-plausible against the schema.
//
// The contract for a node type comes from two sources, merged:
//
//   - nodes.schema.json (the runtime-derived schema) for built-in nodes;
//   - the project's own custom_nodes[] block for project-specific nodes
//     (MailPull, FriendOp, ...), which the editor stores alongside the trees.
//
// A node type present in neither is reported as unknown (its params cannot be
// checked) but is otherwise treated leniently so old projects still validate.
//
// The package has no dependency on the runtime core/loader packages; it works
// purely off JSON + the schema package, so it is fully unit-testable and the
// CLI in cmd/btvalidate is a thin wrapper.
package validate

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/henrytien/behavior-tree/schema"
)

// Severity classifies a finding.
type Severity string

const (
	// Error is a contract violation that would break load/execution or is a
	// definite editing mistake.
	Error Severity = "error"
	// Warning is suspicious but non-fatal (e.g. an unknown node type whose
	// params cannot be checked).
	Warning Severity = "warning"
)

// Finding is a single validation result, located at a tree+node when possible.
type Finding struct {
	Severity Severity `json:"severity"`
	Tree     string   `json:"tree,omitempty"`      // tree title or id
	Node     string   `json:"node,omitempty"`      // node id
	NodeName string   `json:"node_name,omitempty"` // node type name
	Field    string   `json:"field,omitempty"`     // property/pin name when relevant
	Message  string   `json:"message"`
}

func (f Finding) String() string {
	var b strings.Builder
	b.WriteString(string(f.Severity))
	b.WriteString(": ")
	if f.Tree != "" {
		b.WriteString("[" + f.Tree)
		if f.Node != "" {
			b.WriteString("/" + f.Node)
		}
		b.WriteString("] ")
	}
	if f.NodeName != "" {
		b.WriteString(f.NodeName)
		if f.Field != "" {
			b.WriteString("." + f.Field)
		}
		b.WriteString(": ")
	} else if f.Field != "" {
		b.WriteString(f.Field + ": ")
	}
	b.WriteString(f.Message)
	return b.String()
}

// Report is the full result of validating one project.
type Report struct {
	Project  string    `json:"project"`
	Findings []Finding `json:"findings"`
}

// HasErrors reports whether any finding is an Error.
func (r *Report) HasErrors() bool {
	for _, f := range r.Findings {
		if f.Severity == Error {
			return true
		}
	}
	return false
}

// Counts returns the number of error and warning findings.
func (r *Report) Counts() (errors, warnings int) {
	for _, f := range r.Findings {
		switch f.Severity {
		case Error:
			errors++
		case Warning:
			warnings++
		}
	}
	return
}

// ----- project JSON model -----------------------------------------------------

// Project is the editor's .b3 export. The {name, data, path} wrapper is handled
// by Parse: a wrapped file has a top-level "data"; a bare data block is also
// accepted.
type Project struct {
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Path        string       `json:"path"`
	Data        *ProjectData `json:"data"`
}

// ProjectData is the editor scope object.
type ProjectData struct {
	Version      string        `json:"version"`
	Scope        string        `json:"scope"`
	SelectedTree string        `json:"selectedTree"`
	Trees        []*Tree       `json:"trees"`
	CustomNodes  []*CustomNode `json:"custom_nodes"`
}

// Tree is one behavior tree within a project.
type Tree struct {
	ID    string           `json:"id"`
	Title string           `json:"title"`
	Root  string           `json:"root"`
	Nodes map[string]*Node `json:"nodes"`
}

// Node is one node within a tree. Children/Child are mutually exclusive in
// practice (composite vs decorator). Properties holds the raw param values.
type Node struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Title      string                 `json:"title"`
	Category   string                 `json:"category"`
	Properties map[string]interface{} `json:"properties"`
	Children   []string               `json:"children"`
	Child      string                 `json:"child"`
}

// CustomNode is a project-local node-type definition stored in custom_nodes[].
// Its Properties give the param names (and example values) the editor knows for
// the type; the validator uses the key set as the allowed-params contract.
type CustomNode struct {
	Name       string                 `json:"name"`
	Category   string                 `json:"category"`
	Title      string                 `json:"title"`
	Properties map[string]interface{} `json:"properties"`
}

// Parse decodes a project file, transparently unwrapping {name,data,path}. If
// the file has no "data" key it is treated as a bare ProjectData.
func Parse(raw []byte) (*Project, error) {
	// Peek for a "data" key.
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, fmt.Errorf("not valid JSON: %w", err)
	}
	p := &Project{}
	if _, wrapped := probe["data"]; wrapped {
		if err := json.Unmarshal(raw, p); err != nil {
			return nil, err
		}
	} else {
		var d ProjectData
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, err
		}
		p.Data = &d
		p.Name = "(unwrapped)"
	}
	if p.Data == nil {
		return nil, fmt.Errorf("project has no data block")
	}
	return p, nil
}

// ----- node contracts ----------------------------------------------------------

// CategoryTree is the editor-only category for a subtree-reference node. It is
// not a runtime/schema category; its name field points at a tree id.
const CategoryTree = "tree"

// validCategories is the set a node.category may legally take in a project.
// "tree" is editor-only but legal in a project file.
var validCategories = map[string]bool{
	schema.CategoryComposite: true,
	schema.CategoryDecorator: true,
	schema.CategoryAction:    true,
	schema.CategoryCondition: true,
	CategoryTree:             true,
}

// contract is the merged, normalized type contract used to check a node.
type contract struct {
	category string // expected category, "" if unknown
	// allowedParams is the set of legal property keys. nil means "unknown,
	// do not flag extras" (custom node with no declared params, or unknown type).
	allowedParams map[string]bool
	// params indexes the schema param definitions by name for type/enum checks.
	// nil for custom nodes (schema-less): only key membership is checked.
	params map[string]*schema.ParamSchema
	known  bool // a contract source exists for this type
}

// buildContracts merges the schema nodes with the project custom_nodes into a
// per-type contract map. Schema wins for type/enum detail; custom_nodes supply
// the category and allowed-key set for project-specific types.
func buildContracts(sch *schema.File, custom []*CustomNode) map[string]*contract {
	out := map[string]*contract{}
	if sch != nil {
		for name, ns := range sch.Nodes {
			c := &contract{
				category:      ns.Category,
				allowedParams: map[string]bool{},
				params:        map[string]*schema.ParamSchema{},
				known:         true,
			}
			for _, p := range ns.Params {
				c.allowedParams[p.Name] = true
				c.params[p.Name] = p
			}
			out[name] = c
		}
	}
	for _, cn := range custom {
		if cn == nil || cn.Name == "" {
			continue
		}
		// A schema entry, when present, is the more precise contract; keep it
		// but let the custom_node fill in a missing category and widen the
		// allowed-param set (the project may legitimately use extra keys the
		// editor knows about).
		c := out[cn.Name]
		if c == nil {
			c = &contract{known: true}
			out[cn.Name] = c
		}
		if c.category == "" {
			c.category = cn.Category
		}
		if cn.Category == CategoryTree {
			// Subtree-reference definitions never carry params.
			c.category = CategoryTree
		}
		if len(cn.Properties) > 0 {
			if c.allowedParams == nil {
				c.allowedParams = map[string]bool{}
			}
			for k := range cn.Properties {
				c.allowedParams[k] = true
			}
		}
	}
	return out
}

// ----- validation --------------------------------------------------------------

// Validate runs every check against a project using the given schema (which may
// be nil; with no schema only custom_nodes contracts and structural checks
// apply). Findings are returned sorted for stable output.
func Validate(p *Project, sch *schema.File) *Report {
	r := &Report{Project: p.Name}
	if p.Data == nil {
		r.add(Finding{Severity: Error, Message: "project has no data block"})
		return r
	}

	// Index all tree ids so subtree references can be resolved project-wide.
	treeByID := map[string]*Tree{}
	for _, t := range p.Data.Trees {
		if t == nil {
			continue
		}
		if t.ID != "" {
			if _, dup := treeByID[t.ID]; dup {
				r.add(Finding{Severity: Error, Tree: t.label(), Message: "duplicate tree id " + t.ID})
			}
			treeByID[t.ID] = t
		}
	}

	contracts := buildContracts(sch, p.Data.CustomNodes)

	if p.Data.SelectedTree != "" {
		if _, ok := treeByID[p.Data.SelectedTree]; !ok {
			r.add(Finding{Severity: Error, Message: "selectedTree " + p.Data.SelectedTree + " does not resolve to any tree"})
		}
	}

	for _, t := range p.Data.Trees {
		if t == nil {
			continue
		}
		validateTree(r, t, treeByID, contracts)
	}

	sort.SliceStable(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i], r.Findings[j]
		if a.Tree != b.Tree {
			return a.Tree < b.Tree
		}
		if a.Node != b.Node {
			return a.Node < b.Node
		}
		return a.Field < b.Field
	})
	return r
}

func (t *Tree) label() string {
	if t.Title != "" {
		return t.Title
	}
	return t.ID
}

func validateTree(r *Report, t *Tree, treeByID map[string]*Tree, contracts map[string]*contract) {
	label := t.label()

	if t.Nodes == nil {
		r.add(Finding{Severity: Error, Tree: label, Message: "tree has no nodes map"})
		return
	}

	// Root must resolve.
	if t.Root == "" {
		r.add(Finding{Severity: Error, Tree: label, Message: "tree has no root"})
	} else if _, ok := t.Nodes[t.Root]; !ok {
		r.add(Finding{Severity: Error, Tree: label, Field: "root", Message: "root " + t.Root + " does not resolve to a node in this tree"})
	}

	// Map-key vs node.id consistency, then per-node checks.
	for key, n := range t.Nodes {
		if n == nil {
			r.add(Finding{Severity: Error, Tree: label, Node: key, Message: "null node entry"})
			continue
		}
		if n.ID != "" && n.ID != key {
			r.add(Finding{Severity: Error, Tree: label, Node: key,
				Message: fmt.Sprintf("node map key %q != node.id %q", key, n.ID)})
		}
		validateNode(r, label, key, n, t, treeByID, contracts)
	}

	// Orphan detection: every node must be reachable from the root by following
	// child/children edges. Unreachable nodes are dead weight that the editor or
	// a hand-edit left behind and are almost always a mistake. Skipped when the
	// root itself does not resolve (already reported above) since there is no
	// anchor to walk from.
	if t.Root != "" {
		if _, ok := t.Nodes[t.Root]; ok {
			reachable := reachableFrom(t)
			// Report orphans in stable key order so output is deterministic.
			keys := make([]string, 0, len(t.Nodes))
			for k := range t.Nodes {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, key := range keys {
				n := t.Nodes[key]
				if n == nil || reachable[key] {
					continue
				}
				name := ""
				if n != nil {
					name = n.Name
				}
				r.add(Finding{Severity: Error, Tree: label, Node: key, NodeName: name,
					Message: "orphan node: not reachable from root " + t.Root})
			}
		}
	}
}

// reachableFrom returns the set of node keys reachable from the tree root by
// following child/children edges. Subtree-reference nodes (category "tree")
// terminate a branch: their target lives in another tree, so they have no
// in-tree children to walk. Dangling references are ignored here (they are
// reported separately as unresolved child references).
func reachableFrom(t *Tree) map[string]bool {
	reachable := map[string]bool{}
	stack := []string{t.Root}
	for len(stack) > 0 {
		key := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if reachable[key] {
			continue
		}
		n, ok := t.Nodes[key]
		if !ok || n == nil {
			continue
		}
		reachable[key] = true
		for _, c := range n.Children {
			if !reachable[c] {
				stack = append(stack, c)
			}
		}
		if n.Child != "" && !reachable[n.Child] {
			stack = append(stack, n.Child)
		}
	}
	return reachable
}

func validateNode(r *Report, treeLabel, key string, n *Node, t *Tree, treeByID map[string]*Tree, contracts map[string]*contract) {
	// --- category legality ---
	cat := n.Category
	if cat == "" {
		r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name, Message: "missing category"})
	} else if !validCategories[cat] {
		r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name, Field: "category",
			Message: fmt.Sprintf("illegal category %q (want composite|decorator|action|condition|tree)", cat)})
	}

	// --- reference integrity for child / children ---
	for _, child := range n.Children {
		if _, ok := t.Nodes[child]; !ok {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name,
				Message: "child reference " + child + " does not resolve in this tree"})
		}
	}
	if n.Child != "" {
		if _, ok := t.Nodes[n.Child]; !ok {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name,
				Message: "child reference " + n.Child + " does not resolve in this tree"})
		}
	}

	// --- subtree reference resolution ---
	if cat == CategoryTree {
		if n.Name == "" {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, Message: "subtree node has empty name (expected a tree id)"})
		} else if _, ok := treeByID[n.Name]; !ok {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name,
				Message: "subtree reference " + n.Name + " does not resolve to any tree id in the project"})
		}
		// A subtree node carries no children/child and no params.
		if len(n.Children) > 0 || n.Child != "" {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name, Message: "subtree node must not have children"})
		}
		return
	}

	// --- look up the type contract ---
	c := contracts[n.Name]
	if c == nil || !c.known {
		r.add(Finding{Severity: Warning, Tree: treeLabel, Node: key, NodeName: n.Name,
			Message: "unknown node type (not in schema or custom_nodes); params unchecked"})
		// Still apply structural child-count checks below using declared category.
		validateChildCount(r, treeLabel, key, n, cat)
		return
	}

	// --- category vs contract ---
	if c.category != "" && cat != "" && cat != c.category {
		r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name, Field: "category",
			Message: fmt.Sprintf("category %q disagrees with the node's declared category %q", cat, c.category)})
	}

	// --- child-count correctness (use the authoritative contract category) ---
	effectiveCat := c.category
	if effectiveCat == "" {
		effectiveCat = cat
	}
	validateChildCount(r, treeLabel, key, n, effectiveCat)

	// --- params: unknown keys + type/enum plausibility ---
	validateParams(r, treeLabel, key, n, c)
}

// validateChildCount enforces the structural contract per category:
// decorator => exactly one child (the "child" field, never "children");
// composite => at least one child (the "children" field);
// action/condition => no children.
func validateChildCount(r *Report, treeLabel, key string, n *Node, cat string) {
	switch cat {
	case schema.CategoryDecorator:
		if len(n.Children) > 0 {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name,
				Message: "decorator uses children[]; decorators take a single child via \"child\""})
		}
		if n.Child == "" {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name,
				Message: "decorator must have exactly one child"})
		}
	case schema.CategoryComposite:
		if n.Child != "" {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name,
				Message: "composite uses single \"child\"; composites take children[]"})
		}
		if len(n.Children) == 0 {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name,
				Message: "composite must have at least one child"})
		}
	case schema.CategoryAction, schema.CategoryCondition:
		if len(n.Children) > 0 || n.Child != "" {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name,
				Message: cat + " (leaf) must not have children"})
		}
	}
}

// validateParams checks each property against the contract: unknown keys are
// flagged, and when a schema param definition exists, enum legality and type
// plausibility are checked. Custom-node contracts (allowedParams without a
// schema param) only get the unknown-key check.
func validateParams(r *Report, treeLabel, key string, n *Node, c *contract) {
	if n.Properties == nil {
		// Missing required params (schema-driven) are still worth flagging.
		flagMissingRequired(r, treeLabel, key, n, c, nil)
		return
	}
	for name, val := range n.Properties {
		if c.allowedParams != nil && !c.allowedParams[name] {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name, Field: name,
				Message: "unknown property (not in this node's contract)"})
			continue
		}
		ps := c.params[name]
		if ps == nil {
			continue // custom-node key with no typed schema: membership-only.
		}
		if msg := checkParamValue(ps, val); msg != "" {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name, Field: name, Message: msg})
		}
	}
	flagMissingRequired(r, treeLabel, key, n, c, n.Properties)
}

func flagMissingRequired(r *Report, treeLabel, key string, n *Node, c *contract, props map[string]interface{}) {
	for name, ps := range c.params {
		if ps == nil || !ps.Required {
			continue
		}
		if _, present := props[name]; !present {
			r.add(Finding{Severity: Error, Tree: treeLabel, Node: key, NodeName: n.Name, Field: name,
				Message: "required property is missing"})
		}
	}
}

// checkParamValue returns "" if val is plausible for the param type, else a
// message. JSON numbers arrive as float64; int is checked for integrality.
// Enums accept either the numeric value or the option label (the editor stores
// numeric, but hand-edited files sometimes use the label, e.g. skip_status).
func checkParamValue(ps *schema.ParamSchema, val interface{}) string {
	if val == nil {
		return "" // null is permissible (means "unset").
	}
	switch ps.Type {
	case schema.TypeInt:
		f, ok := asNumber(val)
		if !ok {
			return fmt.Sprintf("expected an int, got %s", jsonType(val))
		}
		if f != float64(int64(f)) {
			return fmt.Sprintf("expected an int, got non-integer %v", val)
		}
	case schema.TypeFloat:
		if _, ok := asNumber(val); !ok {
			return fmt.Sprintf("expected a number, got %s", jsonType(val))
		}
	case schema.TypeBool:
		if _, ok := val.(bool); !ok {
			return fmt.Sprintf("expected a bool, got %s", jsonType(val))
		}
	case schema.TypeString:
		if _, ok := val.(string); !ok {
			return fmt.Sprintf("expected a string, got %s", jsonType(val))
		}
	case schema.TypeEnum:
		return checkEnum(ps, val)
	case schema.TypeUInt64List:
		return checkUInt64List(val)
	}
	return ""
}

func checkEnum(ps *schema.ParamSchema, val interface{}) string {
	if ps.Enum == nil {
		return ""
	}
	// Numeric value match.
	if f, ok := asNumber(val); ok {
		for _, o := range ps.Enum.Options {
			if float64(o.Value) == f {
				return ""
			}
		}
		return fmt.Sprintf("enum value %v is not one of %s", val, enumValues(ps))
	}
	// Label match (string), case-insensitive (editor labels are lowercase).
	if s, ok := val.(string); ok {
		for _, o := range ps.Enum.Options {
			if strings.EqualFold(o.Label, s) {
				return ""
			}
		}
		// Some legacy files store the numeric value as a string.
		if iv, err := strconv.Atoi(s); err == nil {
			for _, o := range ps.Enum.Options {
				if o.Value == iv {
					return ""
				}
			}
		}
		return fmt.Sprintf("enum value %q is not one of %s", s, enumLabels(ps))
	}
	return fmt.Sprintf("expected an enum value, got %s", jsonType(val))
}

func checkUInt64List(val interface{}) string {
	arr, ok := val.([]interface{})
	if !ok {
		return fmt.Sprintf("expected a list of uint64, got %s", jsonType(val))
	}
	for i, e := range arr {
		switch v := e.(type) {
		case float64:
			if v < 0 || v != float64(uint64(v)) {
				return fmt.Sprintf("element %d (%v) is not a non-negative integer", i, e)
			}
		case string:
			if _, err := strconv.ParseUint(v, 10, 64); err != nil {
				return fmt.Sprintf("element %d (%q) is not a uint64 string", i, v)
			}
		default:
			return fmt.Sprintf("element %d is %s, expected number or numeric string", i, jsonType(e))
		}
	}
	return ""
}

func asNumber(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func jsonType(v interface{}) string {
	switch v.(type) {
	case bool:
		return "bool"
	case float64, json.Number:
		return "number"
	case string:
		return "string"
	case []interface{}:
		return "array"
	case map[string]interface{}:
		return "object"
	case nil:
		return "null"
	}
	return fmt.Sprintf("%T", v)
}

func enumValues(ps *schema.ParamSchema) string {
	parts := make([]string, 0, len(ps.Enum.Options))
	for _, o := range ps.Enum.Options {
		parts = append(parts, strconv.Itoa(o.Value))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func enumLabels(ps *schema.ParamSchema) string {
	parts := make([]string, 0, len(ps.Enum.Options))
	for _, o := range ps.Enum.Options {
		parts = append(parts, o.Label)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func (r *Report) add(f Finding) { r.Findings = append(r.Findings, f) }

// LoadSchema parses a nodes.schema.json byte slice.
func LoadSchema(raw []byte) (*schema.File, error) {
	var f schema.File
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("nodes.schema.json: %w", err)
	}
	// Backfill Name (json:"-") from the map keys.
	for name, ns := range f.Nodes {
		if ns != nil {
			ns.Name = name
		}
	}
	return &f, nil
}
