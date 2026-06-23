package behaviortree

// Regenerate nodes.schema.json from the built-in node registry. Run `go generate ./...`
// from the module root after adding or changing a built-in node's Schema().
//
//go:generate go run ./cmd/btschema -o nodes.schema.json
