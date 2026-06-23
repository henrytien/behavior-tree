// Command btvalidate validates a behavior-tree project (.b3) against the node
// schema and the project's own custom_nodes contracts.
//
// It checks reference integrity (children/child/root/subtree resolution),
// category legality, decorator/composite/leaf child-count correctness, and
// unknown/mistyped parameters. It exits non-zero when any error-severity
// finding is reported, so it can gate a CI pipeline.
//
// Usage:
//
//	btvalidate path/to/project.b3
//	btvalidate -schema nodes.schema.json path/to/project.b3
//	btvalidate -json path/to/project.b3      # machine-readable report
//	btvalidate -strict ...                   # treat warnings as failures too
//
// If -schema is omitted, btvalidate looks for nodes.schema.json next to the
// project file and then in the current directory.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/henrytien/behavior-tree/schema"
	"github.com/henrytien/behavior-tree/validate"
)

func main() {
	schemaPath := flag.String("schema", "", "path to nodes.schema.json (default: alongside project, then ./nodes.schema.json)")
	asJSON := flag.Bool("json", false, "emit the report as JSON")
	strict := flag.Bool("strict", false, "exit non-zero on warnings as well as errors")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: btvalidate [-schema nodes.schema.json] [-json] [-strict] project.b3")
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	projectPath := flag.Arg(0)

	code, err := run(projectPath, *schemaPath, *asJSON, *strict, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "btvalidate:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

// run loads, validates, and prints. It returns the process exit code.
func run(projectPath, schemaPath string, asJSON, strict bool, out *os.File) (int, error) {
	raw, err := os.ReadFile(projectPath)
	if err != nil {
		return 0, fmt.Errorf("read project: %w", err)
	}
	project, err := validate.Parse(raw)
	if err != nil {
		return 0, fmt.Errorf("parse project: %w", err)
	}

	sch, schemaUsed, err := loadSchema(schemaPath, projectPath)
	if err != nil {
		return 0, err
	}

	report := validate.Validate(project, sch)
	errCount, warnCount := report.Counts()

	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return 0, err
		}
	} else {
		fmt.Fprintf(out, "btvalidate: project %q (%s)\n", report.Project, projectPath)
		if schemaUsed == "" {
			fmt.Fprintln(out, "  schema: NONE (only custom_nodes + structural checks applied)")
		} else {
			fmt.Fprintf(out, "  schema: %s\n", schemaUsed)
		}
		for _, f := range report.Findings {
			fmt.Fprintln(out, "  "+f.String())
		}
		fmt.Fprintf(out, "  summary: %d error(s), %d warning(s)\n", errCount, warnCount)
	}

	if errCount > 0 || (strict && warnCount > 0) {
		return 1, nil
	}
	return 0, nil
}

// loadSchema resolves and parses the schema. Returns (schema, pathUsed, err).
// A missing schema is not fatal: the validator still runs structural and
// custom_nodes checks, so (nil, "", nil) is a valid result.
func loadSchema(schemaPath, projectPath string) (*schema.File, string, error) {
	candidates := []string{}
	if schemaPath != "" {
		candidates = append(candidates, schemaPath)
	} else {
		candidates = append(candidates,
			filepath.Join(filepath.Dir(projectPath), "nodes.schema.json"),
			"nodes.schema.json",
		)
	}
	for _, c := range candidates {
		raw, err := os.ReadFile(c)
		if err != nil {
			continue
		}
		sch, err := validate.LoadSchema(raw)
		if err != nil {
			return nil, c, fmt.Errorf("load schema %s: %w", c, err)
		}
		return sch, c, nil
	}
	if schemaPath != "" {
		// An explicitly requested schema that cannot be read is an error.
		return nil, "", fmt.Errorf("schema %s not found or unreadable", schemaPath)
	}
	return nil, "", nil
}
