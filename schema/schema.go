// Package schema defines the node-schema contract shared by the behavior-tree
// runtime and the visual editor.
//
// A schema is the single source of truth for a node's editable surface: its
// category, child-count contract, typed parameters (with enum option labels),
// and the data pins it consumes (inputs) or produces on the blackboard
// (outputs). The editor renders typed forms/pins from it and a validator uses
// it to reject malformed trees, so neither drifts from the runtime definition.
//
// A node opts in by implementing Schemaer. The btschema generator walks the
// node registry, calls Schema() on every node that implements it, and emits a
// single object-keyed nodes.schema.json (see schema.File).
//
// IMPORTANT: the schema package must not import the core/loader packages, so
// that node packages (actions, decorators, composites) can import it without
// creating an import cycle. It depends only on the standard library.
package schema

// Schemaer is OPTIONAL. A node opts in by implementing Schema(); the generator
// skips nodes that don't. Implement it on the concrete node type (not via an
// embedded base) so each node reports its own metadata.
type Schemaer interface {
	Schema() *NodeSchema
}

// Category values. The schema category set is intentionally restricted to the
// four runtime node kinds; "tree" is an editor-only export convention and is
// never emitted by the generator [A2].
const (
	CategoryComposite = "composite"
	CategoryDecorator = "decorator"
	CategoryAction    = "action"
	CategoryCondition = "condition"
)

// Param type values. int and float are kept distinct for editor UX even though
// the runtime only ever sees a JSON number (float64) [B2].
const (
	TypeInt        = "int"
	TypeFloat      = "float"
	TypeBool       = "bool"
	TypeString     = "string"
	TypeEnum       = "enum"
	TypeUInt64List = "uint64list"
)

// Pin scope values for output pins.
const (
	ScopeGlobal = "global"
	ScopeTree   = "tree"
)

// NodeSchema describes a single node type. Name is the registry key and the map
// key in File.Nodes; it is not emitted inline.
type NodeSchema struct {
	Name        string         `json:"-"`
	Title       string         `json:"title"`
	Category    string         `json:"category"`
	Description string         `json:"description,omitempty"`
	ChildCount  ChildCount     `json:"childCount"`
	Params      []*ParamSchema `json:"params"`
	Inputs      []*PinSchema   `json:"inputs"`
	Outputs     []*PinSchema   `json:"outputs"`
}

// ChildCount is the decorator/composite child-count contract. Max == -1 means
// unlimited (composites); a leaf is {0,0}; a decorator is {1,1}.
type ChildCount struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// ParamSchema describes one editable parameter.
type ParamSchema struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Default is an EDITOR PLACEHOLDER ONLY, never a runtime default. The
	// runtime nodes read their properties directly and do not consult schema
	// defaults [B1].
	Default     interface{} `json:"default"`
	Required    bool        `json:"required"`
	Description string      `json:"description,omitempty"`
	// Enum is set only when Type == TypeEnum.
	Enum *EnumDef `json:"enum,omitempty"`
}

// EnumDef holds the selectable options for an enum parameter. SourceProto names
// the protobuf enum the options were derived from (custom nodes only); it is
// informational and may be empty.
type EnumDef struct {
	SourceProto string       `json:"sourceProto,omitempty"`
	Options     []EnumOption `json:"options"`
}

// EnumOption is one selectable value. Storage is the numeric Value; Label is
// display only.
type EnumOption struct {
	Value int    `json:"value"`
	Label string `json:"label"`
}

// PinSchema describes a data pin. An input pin is a wirable parameter; an output
// pin is a blackboard-key producer (a SetMem the node performs). BlackboardKey
// and Scope apply to outputs only.
type PinSchema struct {
	Pin           string `json:"pin"`
	Type          string `json:"type"`
	Label         string `json:"label,omitempty"`
	BlackboardKey string `json:"blackboardKey,omitempty"`
	Scope         string `json:"scope,omitempty"`
	Description   string `json:"description,omitempty"`
	SourcePath    string `json:"sourcePath,omitempty"`
	TargetPath    string `json:"targetPath,omitempty"`
	ValuePath     string `json:"valuePath,omitempty"`
}

// File is the top-level emitted shape: object-keyed by node name for O(1)
// editor lookup [A1].
type File struct {
	SchemaVersion int                    `json:"schemaVersion"`
	Nodes         map[string]*NodeSchema `json:"nodes"`
}

// SchemaVersion is the current schema format version.
const SchemaVersion = 1
