package schema

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The fakes below mirror how real nodes implement Schemaer: Schema() returns a
// literal (reflect.New zeroes any field, so a field-stored schema would be lost,
// exactly as it would be for a real node). Distinct concrete types let one test
// registry hold different schemas. These avoid importing the runtime node
// packages, which would create an import cycle (they import this package).

// goodAction is a valid action Schemaer.
type goodAction struct{}

func (goodAction) Schema() *NodeSchema {
	return &NodeSchema{Title: "Good", Category: CategoryAction, ChildCount: Leaf()}
}

// plainNode does NOT implement Schemaer and must be skipped by Build.
type plainNode struct{}

// badCategory returns a schema with an invalid category.
type badCategory struct{}

func (badCategory) Schema() *NodeSchema {
	return &NodeSchema{Title: "Bad", Category: "nonsense", ChildCount: Leaf()}
}

func eachOf(types map[string]reflect.Type) EachFunc {
	return func(fn func(name string, t reflect.Type)) {
		for name, t := range types {
			fn(name, t)
		}
	}
}

func TestBuild_SkipsNodesWithoutSchema(t *testing.T) {
	types := map[string]reflect.Type{
		"WithSchema": reflect.TypeOf(goodAction{}),
		"Plain":      reflect.TypeOf(plainNode{}),
	}
	file, err := Build(SchemaVersion, eachOf(types))
	if err != nil {
		t.Fatalf("Build error: %v", err)
	}
	if _, ok := file.Nodes["WithSchema"]; !ok {
		t.Errorf("expected WithSchema in output")
	}
	if _, ok := file.Nodes["Plain"]; ok {
		t.Errorf("plain node without Schema() must be skipped")
	}
}

func TestBuild_NameFromRegistryKey(t *testing.T) {
	// The Schema()'s own Title says "Good"; the registry key is the alias.
	// Build must set Name to the registry key so aliases get distinct entries.
	types := map[string]reflect.Type{
		"AliasName": reflect.TypeOf(goodAction{}),
	}
	file, err := Build(SchemaVersion, eachOf(types))
	if err != nil {
		t.Fatalf("Build error: %v", err)
	}
	ns := file.Nodes["AliasName"]
	if ns == nil {
		t.Fatal("AliasName missing")
	}
	if ns.Name != "AliasName" {
		t.Errorf("Name = %q, want AliasName", ns.Name)
	}
}

func TestBuild_NilSlicesNormalized(t *testing.T) {
	types := map[string]reflect.Type{
		"N": reflect.TypeOf(goodAction{}),
	}
	file, err := Build(SchemaVersion, eachOf(types))
	if err != nil {
		t.Fatalf("Build error: %v", err)
	}
	ns := file.Nodes["N"]
	if ns.Params == nil || ns.Inputs == nil || ns.Outputs == nil {
		t.Errorf("nil slices should be normalized to empty: params=%v inputs=%v outputs=%v",
			ns.Params, ns.Inputs, ns.Outputs)
	}
	// And they must marshal as [] not null.
	b, _ := file.Marshal()
	if got := string(b); !contains(got, `"params": []`) {
		t.Errorf("empty params should marshal as []: %s", got)
	}
}

func TestBuild_RejectsInvalidSchema(t *testing.T) {
	types := map[string]reflect.Type{
		"Bad": reflect.TypeOf(badCategory{}),
	}
	if _, err := Build(SchemaVersion, eachOf(types)); err == nil {
		t.Fatal("expected error for invalid category")
	}
}

func TestNodeSchema_Validate(t *testing.T) {
	cases := []struct {
		name string
		ns   *NodeSchema
		ok   bool
	}{
		{"valid action", &NodeSchema{Name: "A", Category: CategoryAction, ChildCount: Leaf()}, true},
		{"empty name", &NodeSchema{Category: CategoryAction}, false},
		{"bad category", &NodeSchema{Name: "A", Category: "tree"}, false},
		{"childcount inverted", &NodeSchema{Name: "A", Category: CategoryDecorator, ChildCount: ChildCount{Min: 2, Max: 1}}, false},
		{"unlimited ok", &NodeSchema{Name: "A", Category: CategoryComposite, ChildCount: Many()}, true},
		{"dup param", &NodeSchema{Name: "A", Category: CategoryAction, Params: []*ParamSchema{
			IntParam("x", 0, false, ""), IntParam("x", 0, false, ""),
		}}, false},
		{"bad param type", &NodeSchema{Name: "A", Category: CategoryAction, Params: []*ParamSchema{
			{Name: "x", Type: "color"},
		}}, false},
		{"enum without options", &NodeSchema{Name: "A", Category: CategoryAction, Params: []*ParamSchema{
			{Name: "e", Type: TypeEnum},
		}}, false},
		{"enum ok", &NodeSchema{Name: "A", Category: CategoryAction, Params: []*ParamSchema{
			EnumParam("e", 0, false, "", &EnumDef{Options: []EnumOption{{Value: 0, Label: "z"}}}),
		}}, true},
		{"non-enum with enum", &NodeSchema{Name: "A", Category: CategoryAction, Params: []*ParamSchema{
			{Name: "x", Type: TypeInt, Enum: &EnumDef{Options: []EnumOption{{Value: 0, Label: "z"}}}},
		}}, false},
		{"bad output scope", &NodeSchema{Name: "A", Category: CategoryAction, Outputs: []*PinSchema{
			{Pin: "p", Type: TypeUInt64List, Scope: "weird"},
		}}, false},
	}
	for _, c := range cases {
		err := c.ns.Validate()
		if c.ok && err != nil {
			t.Errorf("%s: unexpected error: %v", c.name, err)
		}
		if !c.ok && err == nil {
			t.Errorf("%s: expected error, got nil", c.name)
		}
	}
}

func TestMarshal_Deterministic(t *testing.T) {
	// Two registry keys A and B mapping to the same Schemaer type; output keys
	// must sort A before B regardless of map iteration order.
	types := map[string]reflect.Type{
		"B": reflect.TypeOf(goodAction{}),
		"A": reflect.TypeOf(goodAction{}),
	}
	file, _ := Build(SchemaVersion, eachOf(types))
	b1, _ := file.Marshal()
	b2, _ := file.Marshal()
	if string(b1) != string(b2) {
		t.Fatal("marshal not deterministic")
	}
	// schemaVersion present, valid JSON, keys sorted (A before B).
	var f File
	if err := json.Unmarshal(b1, &f); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if f.SchemaVersion != SchemaVersion {
		t.Errorf("schemaVersion = %d", f.SchemaVersion)
	}
	ia := indexOf(string(b1), `"A"`)
	ib := indexOf(string(b1), `"B"`)
	if ia < 0 || ib < 0 || ia > ib {
		t.Errorf("node keys should be sorted A before B: A@%d B@%d", ia, ib)
	}
}

func contains(s, sub string) bool { return indexOf(s, sub) >= 0 }

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
