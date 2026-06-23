// Command btschema generates nodes.schema.json from the built-in node registry.
//
// It walks loader.BaseStructMaps() (the actions/composites/decorators that ship
// with this module), calls Schema() on every node that implements the
// schema.Schemaer interface, and writes a single object-keyed nodes.schema.json.
//
// Usage:
//
//	go run ./cmd/btschema                 # writes ./nodes.schema.json
//	go run ./cmd/btschema -o path.json    # writes a single file
//	go run ./cmd/btschema -o a.json -o b.json  # writes the same content to many paths
//	go run ./cmd/btschema -check          # exit non-zero if -o files are stale (CI)
//
// Custom nodes that live in a consumer module (e.g. haibot, with protobuf-backed
// enums) cannot be scanned here without creating an import cycle. Such modules
// run their OWN generator that imports this module's schema + loader packages,
// merges loader.BaseStructMaps() with their custom registry, and reuses
// schema.Build. See docs/SCHEMA.md for the recipe.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"reflect"

	bt "github.com/henrytien/behavior-tree"
	"github.com/henrytien/behavior-tree/loader"
	"github.com/henrytien/behavior-tree/schema"
)

type stringList []string

func (s *stringList) String() string { return fmt.Sprint(*s) }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func main() {
	var outputs stringList
	flag.Var(&outputs, "o", "output path (repeatable); default ./nodes.schema.json")
	check := flag.Bool("check", false, "do not write; exit non-zero if any -o file differs from generated content")
	flag.Parse()

	if len(outputs) == 0 {
		outputs = stringList{"nodes.schema.json"}
	}

	data, err := generate(loader.BaseStructMaps())
	if err != nil {
		fmt.Fprintln(os.Stderr, "btschema: generate:", err)
		os.Exit(1)
	}

	if *check {
		stale := false
		for _, path := range outputs {
			existing, readErr := os.ReadFile(path)
			if readErr != nil || !bytes.Equal(existing, data) {
				fmt.Fprintf(os.Stderr, "btschema: %s is stale; run `go generate` / `go run ./cmd/btschema`\n", path)
				stale = true
			}
		}
		if stale {
			os.Exit(2)
		}
		return
	}

	for _, path := range outputs {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "btschema: write %s: %v\n", path, err)
			os.Exit(1)
		}
		fmt.Println("btschema: wrote", path)
	}
}

// generate builds the schema file bytes from a registry. Kept separate from main
// so it is unit-testable.
func generate(reg *bt.RegisterStructMaps) ([]byte, error) {
	file, err := schema.Build(schema.SchemaVersion, func(fn func(name string, t reflect.Type)) {
		reg.Each(fn)
	})
	if err != nil {
		return nil, err
	}
	return file.Marshal()
}
