package main

import (
	"os"
	"path/filepath"
	"testing"
)

const cleanProject = `{
  "name": "clean",
  "data": {
    "trees": [
      {"id":"t1","title":"main","root":"r","nodes":{
        "r":{"id":"r","name":"Sequence","category":"composite","children":["w"]},
        "w":{"id":"w","name":"Wait","category":"action","properties":{"milliseconds":100}}
      }}
    ],
    "custom_nodes": []
  }
}`

const badProject = `{
  "name": "bad",
  "data": {
    "trees": [
      {"id":"t1","title":"main","root":"missing","nodes":{
        "r":{"id":"r","name":"Sequence","category":"composite","children":["ghost"]}
      }}
    ],
    "custom_nodes": []
  }
}`

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRun_CleanExitsZero(t *testing.T) {
	proj := writeTemp(t, "clean.b3", cleanProject)
	schemaPath := "../../nodes.schema.json"
	code, err := run(proj, schemaPath, false, false, os.Stdout)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if code != 0 {
		t.Errorf("clean project exit code = %d, want 0", code)
	}
}

func TestRun_BadExitsNonZero(t *testing.T) {
	proj := writeTemp(t, "bad.b3", badProject)
	schemaPath := "../../nodes.schema.json"
	code, err := run(proj, schemaPath, false, false, os.Stdout)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if code == 0 {
		t.Errorf("bad project exit code = 0, want non-zero")
	}
}

func TestRun_JSONOutput(t *testing.T) {
	proj := writeTemp(t, "bad.b3", badProject)
	code, err := run(proj, "../../nodes.schema.json", true, false, os.Stdout)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if code == 0 {
		t.Errorf("expected non-zero for bad project")
	}
}

func TestRun_NoSchemaStillRuns(t *testing.T) {
	// No schema available; structural checks must still catch the bad reference.
	proj := writeTemp(t, "bad.b3", badProject)
	code, err := run(proj, "", false, false, os.Stdout)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if code == 0 {
		t.Errorf("structural errors should still fail without a schema")
	}
}
