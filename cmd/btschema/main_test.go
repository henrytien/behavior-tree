package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/henrytien/behavior-tree/loader"
	"github.com/henrytien/behavior-tree/schema"
)

// TestGenerate_AllBuiltinsHaveSchema asserts every node in the built-in registry
// implements Schemaer, so the editor never sees a built-in node it can't render.
// If a new built-in node is added without a Schema(), this fails.
func TestGenerate_AllBuiltinsHaveSchema(t *testing.T) {
	reg := loader.BaseStructMaps()
	data, err := generate(reg)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	var f schema.File
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for _, name := range reg.Names() {
		if _, ok := f.Nodes[name]; !ok {
			t.Errorf("built-in node %q has no Schema(); add one in its package's schema.go", name)
		}
	}
	if f.SchemaVersion != schema.SchemaVersion {
		t.Errorf("schemaVersion = %d, want %d", f.SchemaVersion, schema.SchemaVersion)
	}
}

// TestGenerate_SchemasValid asserts each emitted schema passes self-validation
// (valid category, child-count, param types, enum options).
func TestGenerate_SchemasValid(t *testing.T) {
	data, err := generate(loader.BaseStructMaps())
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	var f schema.File
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for name, ns := range f.Nodes {
		ns.Name = name // Name is json:"-", restore for Validate
		if err := ns.Validate(); err != nil {
			t.Errorf("node %q invalid: %v", name, err)
		}
	}
}

// TestGenerate_AliasMatchesBase asserts the RandomSleep alias reports the same
// schema as RandWait (they share a concrete type).
func TestGenerate_AliasMatchesBase(t *testing.T) {
	data, _ := generate(loader.BaseStructMaps())
	var f schema.File
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	rw, ok1 := f.Nodes["RandWait"]
	rs, ok2 := f.Nodes["RandomSleep"]
	if !ok1 || !ok2 {
		t.Fatalf("expected both RandWait and RandomSleep: %v %v", ok1, ok2)
	}
	if rw.Title != rs.Title || len(rw.Params) != len(rs.Params) {
		t.Errorf("alias schema diverged from base: %+v vs %+v", rw, rs)
	}
}

// TestCommittedSchemaUpToDate guards against a stale checked-in nodes.schema.json.
// If a built-in node's Schema() changes, regenerate with
// `go run ./cmd/btschema -o nodes.schema.json` (or `go generate ./...`).
func TestCommittedSchemaUpToDate(t *testing.T) {
	data, err := generate(loader.BaseStructMaps())
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	// cmd/btschema -> module root is ../..
	path := filepath.Join("..", "..", "nodes.schema.json")
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(committed) != string(data) {
		t.Errorf("%s is stale; run `go generate ./...` to regenerate", path)
	}
}
