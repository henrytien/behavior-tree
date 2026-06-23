package core

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	bt "github.com/henrytien/behavior-tree"
	. "github.com/henrytien/behavior-tree/config"
)

// --- test node helpers -------------------------------------------------------

// statusAction is a leaf action that returns a fixed status and, optionally,
// reads/writes the blackboard so blackboard-access tracing can be exercised.
type statusAction struct {
	Action
	status   bt.Status
	setKey   string      // if non-empty, SetMem(setKey, setVal) on tick
	setVal   interface{} //
	getKey   string      // if non-empty, GetMem(getKey) on tick
	treeSet  string      // if non-empty, SetTree(treeSetKey,...) under this tree scope
	treeSetK string
}

func (a *statusAction) OnTick(tick *Tick) bt.Status {
	if a.setKey != "" {
		tick.Blackboard.SetMem(a.setKey, a.setVal)
	}
	if a.getKey != "" {
		tick.Blackboard.GetMem(a.getKey)
	}
	if a.treeSetK != "" {
		tick.Blackboard.SetTree(a.treeSetK, 1, a.treeSet)
	}
	return a.status
}

// panicAction panics on tick, to verify the tracer re-panics (never swallows).
type panicAction struct {
	Action
	msg string
}

func (a *panicAction) OnTick(tick *Tick) bt.Status {
	panic(a.msg)
}

// newAction wires a node the same way the loader does.
func newNode(node IBaseNode, id, name string) IBaseNode {
	node.Ctor()
	node.Initialize(&BTNodeCfg{Id: id, Name: name, Title: name})
	node.SetBaseNodeWorker(node.(IBaseWorker))
	return node
}

// newSequence builds a Sequence composite with the given children.
type seq struct {
	Composite
}

func (s *seq) OnTick(tick *Tick) bt.Status {
	for i := 0; i < s.GetChildCount(); i++ {
		if st := s.GetChild(i).Execute(tick); st != bt.SUCCESS {
			return st
		}
	}
	return bt.SUCCESS
}

func newSeq(id string, children ...IBaseNode) *seq {
	s := &seq{}
	newNode(s, id, "Sequence")
	for _, c := range children {
		s.AddChild(c)
	}
	return s
}

// buildTree wires a root into a BehaviorTree.
func buildTree(root IBaseNode) *BehaviorTree {
	tree := NewBehaviorTree()
	tree.root = root
	return tree
}

// --- tests -------------------------------------------------------------------

func TestTrace_RecordsNodeVisits(t *testing.T) {
	leafA := newNode(&statusAction{status: bt.SUCCESS}, "a", "ActionA")
	leafB := newNode(&statusAction{status: bt.SUCCESS}, "b", "ActionB")
	root := newSeq("root", leafA, leafB)

	tree := buildTree(root)
	tracer := NewExecutionTracer()
	tree.SetTrace(tracer)

	tree.Tick(nil, NewBlackboard())

	recs := tracer.Records()
	if len(recs) != 3 {
		t.Fatalf("got %d records, want 3 (seq + 2 leaves)", len(recs))
	}

	// Seq is visited first (seq=0), then its children in order.
	if recs[0].NodeID != "root" || recs[0].Seq != 0 {
		t.Fatalf("record[0] = %+v, want root seq 0", recs[0])
	}
	if recs[1].NodeID != "a" || recs[1].Seq != 1 {
		t.Fatalf("record[1] = %+v, want a seq 1", recs[1])
	}
	if recs[2].NodeID != "b" || recs[2].Seq != 2 {
		t.Fatalf("record[2] = %+v, want b seq 2", recs[2])
	}

	for _, r := range recs {
		if r.Status != "success" {
			t.Fatalf("node %s status=%q, want success", r.NodeID, r.Status)
		}
		if r.TickID != 1 {
			t.Fatalf("node %s tickID=%d, want 1", r.NodeID, r.TickID)
		}
		if r.Duration < 0 {
			t.Fatalf("node %s duration negative: %d", r.NodeID, r.Duration)
		}
		if r.TreeID != tree.GetID() {
			t.Fatalf("node %s treeID=%q, want %q", r.NodeID, r.TreeID, tree.GetID())
		}
	}
}

func TestTrace_TickIDIncrements(t *testing.T) {
	root := newNode(&statusAction{status: bt.SUCCESS}, "a", "ActionA")
	tree := buildTree(root)
	tracer := NewExecutionTracer()
	tree.SetTrace(tracer)

	bb := NewBlackboard()
	tree.Tick(nil, bb)
	tree.Tick(nil, bb)
	tree.Tick(nil, bb)

	recs := tracer.Records()
	if len(recs) != 3 {
		t.Fatalf("got %d records, want 3", len(recs))
	}
	for i, r := range recs {
		if r.TickID != uint64(i+1) {
			t.Fatalf("record[%d] tickID=%d, want %d", i, r.TickID, i+1)
		}
		if r.Seq != 0 {
			t.Fatalf("record[%d] seq=%d, want 0 (reset each tick)", i, r.Seq)
		}
	}
}

func TestTrace_BlackboardSetGetCaptured(t *testing.T) {
	writer := newNode(&statusAction{status: bt.SUCCESS, setKey: "k", setVal: 42}, "w", "Writer")
	reader := newNode(&statusAction{status: bt.SUCCESS, getKey: "k"}, "r", "Reader")
	root := newSeq("root", writer, reader)

	tree := buildTree(root)
	tracer := NewExecutionTracer()
	tree.SetTrace(tracer)
	tree.Tick(nil, NewBlackboard())

	accesses := tracer.Accesses()

	var sawSet, sawGet bool
	for _, a := range accesses {
		if a.Op == "set" && a.Key == "k" {
			sawSet = true
			if a.NodeID != "w" {
				t.Fatalf("set k attributed to %q, want w", a.NodeID)
			}
			if a.Value != 42 {
				t.Fatalf("set k value=%v, want 42", a.Value)
			}
			if !a.CrossTree {
				t.Fatalf("set on global memory should be cross-tree")
			}
		}
		if a.Op == "get" && a.Key == "k" {
			sawGet = true
			if a.NodeID != "r" {
				t.Fatalf("get k attributed to %q, want r", a.NodeID)
			}
			if !a.Found {
				t.Fatalf("get k should be found")
			}
			if a.Value != 42 {
				t.Fatalf("get k value=%v, want 42", a.Value)
			}
		}
	}
	if !sawSet || !sawGet {
		t.Fatalf("missing access: set=%v get=%v", sawSet, sawGet)
	}
}

func TestTrace_TreeScopedAccessNotCrossTree(t *testing.T) {
	root := newNode(&statusAction{status: bt.SUCCESS}, "a", "ActionA")
	tree := buildTree(root)
	// Action writes a key into its OWN tree scope.
	root.(*statusAction).treeSetK = "local"
	root.(*statusAction).treeSet = tree.GetID()

	tracer := NewExecutionTracer()
	tree.SetTrace(tracer)
	tree.Tick(nil, NewBlackboard())

	var found bool
	for _, a := range tracer.Accesses() {
		if a.Key == "local" {
			found = true
			if a.CrossTree {
				t.Fatalf("same-tree write must not be cross-tree: %+v", a)
			}
		}
	}
	if !found {
		t.Fatalf("tree-scoped set not recorded")
	}
}

func TestTrace_CaptureOldValue(t *testing.T) {
	root := newNode(&statusAction{status: bt.SUCCESS, setKey: "k", setVal: 2}, "a", "A")
	tree := buildTree(root)
	tracer := NewExecutionTracer()
	tracer.SetCaptureBlackboardOld(true)
	tree.SetTrace(tracer)

	bb := NewBlackboard()
	bb.SetMem("k", 1) // pre-existing value, set before tracing context is active
	tree.Tick(nil, bb)

	var got *BlackboardAccess
	for _, a := range tracer.Accesses() {
		if a.Op == "set" && a.Key == "k" {
			got = a
		}
	}
	if got == nil {
		t.Fatal("set k not recorded")
	}
	if got.OldValue != 1 {
		t.Fatalf("old value = %v, want 1", got.OldValue)
	}
	if got.Value != 2 {
		t.Fatalf("new value = %v, want 2", got.Value)
	}
}

func TestTrace_PanicRePropagatesAndRecordsError(t *testing.T) {
	boom := newNode(&panicAction{msg: "kaboom"}, "p", "Panicker")
	root := newSeq("root", boom)
	tree := buildTree(root)
	tracer := NewExecutionTracer()
	tree.SetTrace(tracer)

	var recovered interface{}
	func() {
		defer func() { recovered = recover() }()
		tree.Tick(nil, NewBlackboard())
	}()

	if recovered == nil {
		t.Fatal("panic was swallowed; it must re-propagate")
	}
	if s, _ := recovered.(string); s != "kaboom" {
		t.Fatalf("recovered %v, want kaboom", recovered)
	}

	// The panic finalizes the panicking node AND its ancestor (the sequence) as
	// errors, since both saw the panic unwind through them.
	errs := tracer.QueryRecords(TraceFilter{OnlyError: true})
	var leafErr *TraceRecord
	for _, e := range errs {
		if e.Status != "error" {
			t.Fatalf("OnlyError returned non-error: %+v", e)
		}
		if e.Error != "kaboom" {
			t.Fatalf("error record msg=%q, want kaboom", e.Error)
		}
		if e.NodeID == "p" {
			leafErr = e
		}
	}
	if leafErr == nil {
		t.Fatalf("panicking node 'p' missing from error records: %+v", errs)
	}
	// Querying by the specific node yields exactly its one error record.
	byNode := tracer.QueryRecords(TraceFilter{NodeID: "p", OnlyError: true})
	if len(byNode) != 1 {
		t.Fatalf("got %d error records for node p, want 1", len(byNode))
	}
}

func TestTrace_RingBufferRolls(t *testing.T) {
	root := newNode(&statusAction{status: bt.SUCCESS}, "a", "A")
	tree := buildTree(root)
	tracer := NewExecutionTracerSize(3, 3) // tiny ring
	tree.SetTrace(tracer)

	bb := NewBlackboard()
	for i := 0; i < 5; i++ {
		tree.Tick(nil, bb)
	}

	recs := tracer.Records()
	if len(recs) != 3 {
		t.Fatalf("ring should hold 3, got %d", len(recs))
	}
	// Oldest two (ticks 1,2) rolled off; remaining are ticks 3,4,5 in order.
	wantTicks := []uint64{3, 4, 5}
	for i, r := range recs {
		if r.TickID != wantTicks[i] {
			t.Fatalf("record[%d] tickID=%d, want %d (ring order)", i, r.TickID, wantTicks[i])
		}
	}
}

func TestTrace_ZeroCostWhenNil(t *testing.T) {
	// No tracer attached. The tick must run, produce no records, and not touch
	// the blackboard trace context.
	root := newNode(&statusAction{status: bt.SUCCESS, setKey: "k", setVal: 1}, "a", "A")
	tree := buildTree(root)

	bb := NewBlackboard()
	if got := tree.Tick(nil, bb); got != bt.SUCCESS {
		t.Fatalf("tick status=%v, want SUCCESS", got)
	}
	if bb.trace != nil {
		t.Fatalf("blackboard trace context should be nil when no tracer attached")
	}
	if tree.GetTrace() != nil {
		t.Fatalf("GetTrace should be nil")
	}
}

func TestTrace_QueryByNode(t *testing.T) {
	leafA := newNode(&statusAction{status: bt.SUCCESS}, "a", "ActionA")
	leafB := newNode(&statusAction{status: bt.FAILURE}, "b", "ActionB")
	root := newSeq("root", leafA, leafB)
	tree := buildTree(root)
	tracer := NewExecutionTracer()
	tree.SetTrace(tracer)
	tree.Tick(nil, NewBlackboard())

	byB := tracer.QueryRecords(TraceFilter{NodeID: "b"})
	if len(byB) != 1 || byB[0].Status != "failure" {
		t.Fatalf("query by node b = %+v, want one failure", byB)
	}
	byName := tracer.QueryRecords(TraceFilter{NodeName: "ActionA"})
	if len(byName) != 1 || byName[0].NodeID != "a" {
		t.Fatalf("query by name ActionA = %+v", byName)
	}
}

func TestTrace_CrossTreeAccessesView(t *testing.T) {
	root := newNode(&statusAction{status: bt.SUCCESS, setKey: "shared", setVal: 7}, "a", "A")
	tree := buildTree(root)
	tracer := NewExecutionTracer()
	tree.SetTrace(tracer)
	tree.Tick(nil, NewBlackboard())

	cross := tracer.CrossTreeAccesses()
	var found bool
	for _, a := range cross {
		if a.Key == "shared" {
			found = true
		}
	}
	if !found {
		t.Fatalf("global SetMem should appear in cross-tree view, got %+v", cross)
	}
}

func TestTrace_ExportJSON(t *testing.T) {
	root := newNode(&statusAction{status: bt.SUCCESS, setKey: "k", setVal: 1}, "a", "A")
	tree := buildTree(root)
	tracer := NewExecutionTracer()
	tree.SetTrace(tracer)
	tree.Tick(nil, NewBlackboard())

	data, err := tracer.ExportJSON()
	if err != nil {
		t.Fatalf("ExportJSON err: %v", err)
	}
	var out TraceExport
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("ExportJSON not valid JSON: %v", err)
	}
	if len(out.Records) != 1 {
		t.Fatalf("export records=%d, want 1", len(out.Records))
	}
	if len(out.Accesses) == 0 {
		t.Fatalf("export should contain accesses")
	}
}

func TestTrace_ExportJSONL(t *testing.T) {
	root := newNode(&statusAction{status: bt.SUCCESS, setKey: "k", setVal: 1}, "a", "A")
	tree := buildTree(root)
	tracer := NewExecutionTracer()
	tree.SetTrace(tracer)
	tree.Tick(nil, NewBlackboard())

	var buf bytes.Buffer
	if err := tracer.ExportJSONL(&buf); err != nil {
		t.Fatalf("ExportJSONL err: %v", err)
	}

	var lines, recordLines, accessLines int
	sc := bufio.NewScanner(&buf)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		lines++
		var probe map[string]interface{}
		if err := json.Unmarshal([]byte(line), &probe); err != nil {
			t.Fatalf("JSONL line not valid JSON: %q: %v", line, err)
		}
		switch probe["kind"] {
		case "record":
			recordLines++
		case "access":
			accessLines++
		default:
			t.Fatalf("JSONL line missing kind: %q", line)
		}
	}
	if recordLines != 1 {
		t.Fatalf("JSONL record lines=%d, want 1", recordLines)
	}
	if accessLines == 0 {
		t.Fatalf("JSONL should have access lines")
	}
}

func TestTrace_SubTreeTreeIDAttribution(t *testing.T) {
	// Build a subtree with a known id and register a loader for it. A SubTree
	// node in the main tree references it by name; the node's trace records
	// must be attributed to the subtree's id, not the main tree's [B5].
	subLeaf := newNode(&statusAction{status: bt.SUCCESS, setKey: "from_sub", setVal: 1}, "sub-leaf", "SubLeaf")
	subTree := buildTree(subLeaf)
	subID := subTree.GetID()

	prev := subTreeLoadFunc
	SetSubTreeLoadFunc(func(name string) *BehaviorTree {
		if name == "the-subtree" {
			return subTree
		}
		return nil
	})
	defer SetSubTreeLoadFunc(prev)

	st := &SubTree{}
	newNode(st, "st", "the-subtree") // name is the subtree key the loader resolves
	mainRoot := newSeq("main-root", st)
	mainTree := buildTree(mainRoot)

	tracer := NewExecutionTracer()
	mainTree.SetTrace(tracer)
	mainTree.Tick("target", NewBlackboard())

	// The sub-leaf record must carry the subtree's id.
	subRecs := tracer.QueryRecords(TraceFilter{NodeID: "sub-leaf"})
	if len(subRecs) != 1 {
		t.Fatalf("got %d sub-leaf records, want 1", len(subRecs))
	}
	if subRecs[0].TreeID != subID {
		t.Fatalf("sub-leaf treeID=%q, want subtree id %q", subRecs[0].TreeID, subID)
	}

	// The main root must carry the main tree's id.
	rootRecs := tracer.QueryRecords(TraceFilter{NodeID: "main-root"})
	if len(rootRecs) != 1 || rootRecs[0].TreeID != mainTree.GetID() {
		t.Fatalf("main-root treeID wrong: %+v", rootRecs)
	}

	// The blackboard write from inside the subtree must be attributed to it.
	for _, a := range tracer.Accesses() {
		if a.Key == "from_sub" && a.TreeID != subID {
			t.Fatalf("from_sub write treeID=%q, want %q", a.TreeID, subID)
		}
	}

	// Framework traversal bookkeeping must NOT leak into the trace. Before the
	// fix, per-node "isOpen" writes (scoped to the root tree id) were recorded
	// and, for subtree nodes, flagged cross-tree — flooding the access stream
	// and burying the real inter-tree writes the trace exists to surface.
	for _, a := range tracer.Accesses() {
		if a.Key == "isOpen" || a.Key == "nodeCount" {
			t.Fatalf("framework bookkeeping leaked into trace: %+v", a)
		}
	}
	for _, a := range tracer.CrossTreeAccesses() {
		if a.Key != "from_sub" {
			t.Fatalf("cross-tree view polluted by non-user access: %+v", a)
		}
	}
}
