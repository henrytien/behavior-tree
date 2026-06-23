/*
trace_example demonstrates the ExecutionTrace system.

It builds two trees that share one blackboard: a "producer" tree writes a value
into GLOBAL memory (SetMem), and a "consumer" tree reads it back (GetMem). One
consumer leaf is an Error node, so the trace also captures a failure. After
ticking, the example exports the trace as JSON and runs a few queries
(by-node, errors-only, cross-tree blackboard accesses) — the same operations a
debugging tool would use to answer "why did this tree error, and where did its
inputs come from?".
*/
package main

import (
	"encoding/json"
	"fmt"
	"os"

	bt "github.com/henrytien/behavior-tree"
	. "github.com/henrytien/behavior-tree/config"
	. "github.com/henrytien/behavior-tree/core"
	. "github.com/henrytien/behavior-tree/examples/share"
	. "github.com/henrytien/behavior-tree/loader"
)

// producerCfg writes friend_targets into global memory via the SetValue node.
const producerCfg = `{
  "id": "producer-tree",
  "title": "Producer",
  "root": "p-root",
  "properties": {},
  "nodes": {
    "p-root": { "id": "p-root", "name": "MemSequence", "title": "seq", "children": ["p-set"] },
    "p-set":  { "id": "p-set", "name": "SetValue", "title": "store friend_targets",
                "properties": { "key": "friend_targets", "value": 7 } }
  }
}`

// consumerCfg reads friend_targets, then runs an Error node to show a failure.
const consumerCfg = `{
  "id": "consumer-tree",
  "title": "Consumer",
  "root": "c-root",
  "properties": {},
  "nodes": {
    "c-root": { "id": "c-root", "name": "MemSequence", "title": "seq", "children": ["c-check","c-err"] },
    "c-check":{ "id": "c-check", "name": "IsValue", "title": "read friend_targets",
                "properties": { "key": "friend_targets", "value": 7 } },
    "c-err":  { "id": "c-err", "name": "Error", "title": "boom" }
  }
}`

func main() {
	maps := bt.NewRegisterStructMaps()
	maps.Register("SetValue", new(SetValue))
	maps.Register("IsValue", new(IsValue))

	var pCfg, cCfg BTTreeCfg
	must(json.Unmarshal([]byte(producerCfg), &pCfg))
	must(json.Unmarshal([]byte(consumerCfg), &cCfg))

	producer := CreateBehaviorTreeFromConfig(&pCfg, maps)
	consumer := CreateBehaviorTreeFromConfig(&cCfg, maps)

	// One tracer shared by both trees: cross-tree parameter passing is exactly
	// what we want to see in a single trace.
	tracer := NewExecutionTracer()
	tracer.SetCaptureBlackboardOld(true)
	producer.SetTrace(tracer)
	consumer.SetTrace(tracer)

	// One blackboard shared by both trees (global memory is the bridge).
	board := NewBlackboard()

	// The Error node panics is not expected here; Error returns bt.ERROR as a
	// status, so no recover is needed.
	producer.Tick(nil, board)
	consumer.Tick(nil, board)

	// --- query the trace ----------------------------------------------------

	fmt.Println("== all node records ==")
	for _, r := range tracer.Records() {
		fmt.Printf("tick=%d seq=%d tree=%s node=%s(%s) status=%s dur=%dns\n",
			r.TickID, r.Seq, short(r.TreeID), r.NodeID, r.NodeName, r.Status, r.Duration)
	}

	fmt.Println("\n== errors only ==")
	for _, r := range tracer.QueryRecords(TraceFilter{OnlyError: true}) {
		fmt.Printf("tree=%s node=%s status=%s err=%q\n", short(r.TreeID), r.NodeID, r.Status, r.Error)
	}

	fmt.Println("\n== cross-tree blackboard accesses (the inter-tree bridge) ==")
	for _, a := range tracer.CrossTreeAccesses() {
		if a.Key == "friend_targets" {
			fmt.Printf("%s key=%s value=%v node=%s tree=%s found=%v\n",
				a.Op, a.Key, a.Value, a.NodeID, short(a.TreeID), a.Found)
		}
	}

	fmt.Println("\n== full trace JSON ==")
	data, err := tracer.ExportJSON()
	must(err)
	os.Stdout.Write(data)
	fmt.Println()
}

func short(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
