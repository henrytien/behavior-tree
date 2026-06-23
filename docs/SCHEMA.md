# Node Schema

`nodes.schema.json` is the single source of truth for a node's editable surface:
its category, child-count contract, typed parameters (with enum option labels),
and the data pins it consumes (`inputs`) or produces on the blackboard
(`outputs`). The editor renders typed forms/pins from it; a validator uses it to
reject malformed trees. Because it is generated from the Go node definitions,
the runtime, editor, and validator cannot drift.

This document covers Phase A of the unified plan
(`behavior-tree-editor/docs/NODE_PINS_AND_TRACE_PLAN.md`): the Go schema
mechanism and the `btschema` generator. The editor consumption and the trace
system are separate phases.

## The contract

A node opts into the schema by implementing the optional `Schemaer` interface
from `github.com/henrytien/behavior-tree/schema`:

```go
type Schemaer interface {
    Schema() *schema.NodeSchema
}
```

The generator instantiates each registered node with `reflect.New` and calls
`Schema()` on the ones that implement it. Nodes that don't implement it are
skipped (no error). Implement `Schema()` on the concrete node type and return a
**literal** — `reflect.New` zeroes any field, so a field-derived schema would be
lost (just as it would be for a real freshly-constructed node).

Categories are restricted to `composite | decorator | action | condition`. The
editor's `"tree"` is an export convention, not a schema category; the generator
never emits it.

`default` in a param is an **editor placeholder only**, never a runtime default.
The runtime nodes read their `properties` directly. `required: true` is enforced
by the editor at export (and by an optional validator), so a tree that would
panic the runtime can't be saved.

### Helpers

`schema` ships builders so node authors don't hand-write structs:

```go
schema.Leaf()      // ChildCount{0,0}   — actions / conditions
schema.Single()    // ChildCount{1,1}   — decorators
schema.Many()      // ChildCount{1,-1}  — composites (-1 = unlimited)

schema.IntParam(name, def, required, desc)
schema.FloatParam(name, def, required, desc)
schema.StringParam(name, def, required, desc)
schema.BoolParam(name, def, required, desc)
schema.EnumParam(name, def, required, desc, *EnumDef)
schema.UInt64ListParam(name, required, desc)
```

`NodeSchema.Validate()` checks a schema for internal consistency (valid
category, child-count, param types, enum options, output scopes). `schema.Build`
calls it on every node, so an authoring mistake fails generation (and the
`go test` that drives generation) rather than producing a bad file.

## Built-in nodes

Each built-in package has a `schema.go` holding the `Schema()` methods:

- `actions/schema.go` — Error, Failer, Runner, Succeeder, Wait, RandWait, Log
- `composites/schema.go` — Priority, Sequence, MemPriority, MemSequence
- `decorators/schema.go` — Inverter, Limiter, MaxTime, Repeater,
  RepeatUntilFailure, RepeatUntilSuccess, Probability

Registry aliases (e.g. `RandomSleep` registered to `*RandWait`) emit their own
entry keyed by the alias, because `schema.Build` keys output by the **registry
name**, not the schema's title.

## Regenerating

```sh
go generate ./...                       # writes ./nodes.schema.json
# or explicitly:
go run ./cmd/btschema -o nodes.schema.json
```

`go run ./cmd/btschema -check -o nodes.schema.json` exits non-zero if the file is
stale (use in CI). The test `cmd/btschema.TestCommittedSchemaUpToDate` enforces
the same thing inside `go test ./...`, so a forgotten regeneration fails the
build.

The generator is deterministic: object keys are sorted, so output is
diff-friendly and stable across runs.

## Custom nodes in a consumer module (e.g. haibot)

`cmd/btschema` in this module covers the **built-in** nodes only. A consumer
module that registers its own nodes — and especially one whose enums come from
protobuf (`OpFriendType`, `RecommendFriendType`, …) — runs its **own** generator.
This avoids an import cycle: the runtime must not import the consumer.

### 1. Implement `Schema()` on the custom node

In, say, `haibot/service/friend/register.go`:

```go
import "github.com/henrytien/behavior-tree/schema"

func (n *FriendOp) Schema() *schema.NodeSchema {
    return &schema.NodeSchema{
        Title:      "Friend Operation",
        Category:   schema.CategoryAction,
        Description: "Performs an OpFriend operation on a set of role ids.",
        ChildCount: schema.Leaf(),
        Params: []*schema.ParamSchema{
            schema.EnumParam("op", int(pb.OpFriendType_OpFriend_SendInvite), true,
                "Friend operation to perform", enumFromProto("OpFriendType", pb.OpFriendType_name)),
            schema.UInt64ListParam("roleids", false,
                "Explicit role IDs; falls back to blackboard friend_targets"),
            schema.IntParam("limit", 1, false, "Max number of targets to act on"),
        },
        Inputs: []*schema.PinSchema{
            {Pin: "roleids", Type: schema.TypeUInt64List},
        },
    }
}

func (n *RecommendFriend) Schema() *schema.NodeSchema {
    return &schema.NodeSchema{
        Title:      "Recommend Friend",
        Category:   schema.CategoryAction,
        ChildCount: schema.Leaf(),
        Params: []*schema.ParamSchema{
            schema.IntParam("type", 1, false, "RecommendFriendType selector"),
        },
        // outputs cannot be introspected from a SetMem call; declare them.
        Outputs: []*schema.PinSchema{
            {Pin: "friend_targets", Type: schema.TypeUInt64List,
             BlackboardKey: "friend_targets", Scope: schema.ScopeGlobal,
             Description: "RPC result role ids; written to blackboard via SetMem"},
        },
    }
}
```

### 2. Source enum options from the protobuf enum map

A small helper turns a generated `_name map[int32]string` into sorted options,
so labels never drift from the protocol:

```go
func enumFromProto(sourceProto string, names map[int32]string) *schema.EnumDef {
    vals := make([]int, 0, len(names))
    for v := range names {
        vals = append(vals, int(v))
    }
    sort.Ints(vals)
    opts := make([]schema.EnumOption, 0, len(vals))
    for _, v := range vals {
        opts = append(opts, schema.EnumOption{Value: v, Label: names[int32(v)]})
    }
    return &schema.EnumDef{SourceProto: sourceProto, Options: opts}
}
```

### 3. Run a consumer-side generator

`haibot/cmd/btschema/main.go` merges the base registry with the custom one and
reuses `schema.Build`:

```go
package main

import (
    "os"
    "reflect"

    "github.com/henrytien/behavior-tree/loader"
    "github.com/henrytien/behavior-tree/schema"
    "haibot/service/login" // RegisterNodes() builds the full custom registry
)

func main() {
    base := loader.BaseStructMaps()
    custom := login.RegisterNodes() // already includes friend/chat/... nodes

    file, err := schema.Build(schema.SchemaVersion, func(fn func(string, reflect.Type)) {
        base.Each(fn)
        custom.Each(fn) // custom names win on collision (registered last)
    })
    if err != nil { panic(err) }

    data, _ := file.Marshal()
    // committed reference + bundled editor copy:
    _ = os.WriteFile("nodes.schema.json", data, 0o644)
    _ = os.WriteFile("../behavior-tree-editor/src/assets/data/nodes.schema.json", data, 0o644)
}
```

This binary lives in haibot (which already imports behavior-tree via a `replace`
directive), so the protobuf packages are in scope and there is no circular
import. The base nodes are scanned through the exported `RegisterStructMaps.Each`
accessor and `loader.BaseStructMaps()`; custom nodes are scanned in the same
binary.
