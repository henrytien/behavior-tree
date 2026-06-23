package core

import (
	"encoding/json"
	"io"
	"sync"

	bt "github.com/henrytien/behavior-tree"
)

// ExecutionTrace records what happened during ticks so that a failing tree can
// be diagnosed after the fact. It is the trace counterpart to Debugger: attach
// one with BehaviorTree.SetTrace and it is consulted on the tick path; when no
// tracer is set, BehaviorTree.trace and Tick.trace are nil and the tree pays
// nothing (a single nil check per node, no allocation).
//
// Two kinds of events are captured, both keyed by tree id + node id + a
// per-tick sequence number:
//
//   - TraceRecord: a node's enter/exit, returned status, wall-clock duration
//     and, on panic, the error. One record per visited node per tick.
//   - BlackboardAccess: a read or write on the blackboard, with the key, scope
//     (global / per-tree / per-node) and a cross-tree flag. This is what lets a
//     reader see, e.g., that tree A wrote friend_targets to global memory and
//     tree B later read it, then erred.
//
// Both streams are stored in bounded ring buffers so a long-running tree cannot
// grow memory without limit. Records are exportable (ExportJSON / ExportJSONL)
// and queryable (QueryRecords / QueryAccesses) in memory.

// statusString maps a bt.Status to a stable human-readable token used in the
// trace. bt.Status has no String method, so the trace owns this mapping.
func statusString(s bt.Status) string {
	switch s {
	case bt.SUCCESS:
		return "success"
	case bt.FAILURE:
		return "failure"
	case bt.RUNNING:
		return "running"
	case bt.ERROR:
		return "error"
	default:
		return "unknown"
	}
}

// TraceRecord is one node visit during one tick.
type TraceRecord struct {
	TickID    uint64 `json:"tick_id"`
	TreeID    string `json:"tree_id"` // owning tree (subtree-aware, see Tick.traceTreeID)
	NodeID    string `json:"node_id"`
	Seq       uint32 `json:"seq"` // 0-based per-tick visit order
	NodeName  string `json:"node_name"`
	NodeTitle string `json:"node_title"`
	Category  string `json:"category"`
	EnterTime int64  `json:"enter_time_ns"`
	ExitTime  int64  `json:"exit_time_ns"`
	Duration  int64  `json:"duration_ns"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

// BlackboardAccess is one read or write on the blackboard during a tick.
type BlackboardAccess struct {
	TickID    uint64      `json:"tick_id"`
	TreeID    string      `json:"tree_id"`
	NodeID    string      `json:"node_id"`
	Seq       uint32      `json:"seq"`
	Timestamp int64       `json:"timestamp_ns"`
	Op        string      `json:"op"`         // "set" | "get"
	Key       string      `json:"key"`        // blackboard key
	TreeScope string      `json:"tree_scope"` // "" = global memory
	NodeScope string      `json:"node_scope"` // "" = per-tree (not per-node)
	CrossTree bool        `json:"cross_tree"` // true when the access target tree != the visiting node's tree
	Value     interface{} `json:"value,omitempty"`
	OldValue  interface{} `json:"old_value,omitempty"` // only when captureBBOld is on
	Found     bool        `json:"found"`               // for "get": key existed
}

// TraceWriter is the nilable hook the Blackboard calls. A nil TraceWriter means
// zero cost: the blackboard guards every call with `if w != nil`.
type TraceWriter interface {
	OnSet(*BlackboardAccess)
	OnGet(*BlackboardAccess)
}

// ExecutionTracer is the default ExecutionTrace implementation. It is safe for
// concurrent ticks of separate trees sharing one tracer because every mutation
// is guarded by its own mutex; it adds no lock to the blackboard's own data.
type ExecutionTracer struct {
	mu sync.Mutex

	records    []*TraceRecord
	recHead    int
	maxRecords int

	accesses    []*BlackboardAccess
	accHead     int
	maxAccesses int

	captureBBOld bool   // capture OldValue on Set (extra read-before-write)
	tickCounter  uint64 // monotonically increasing tick id
}

// DefaultMaxTraceRecords is the ring-buffer capacity used by NewExecutionTracer.
const DefaultMaxTraceRecords = 1000

// NewExecutionTracer returns a tracer with default ring-buffer capacities for
// both node records and blackboard accesses.
func NewExecutionTracer() *ExecutionTracer {
	return NewExecutionTracerSize(DefaultMaxTraceRecords, DefaultMaxTraceRecords)
}

// NewExecutionTracerSize returns a tracer with explicit ring-buffer capacities.
// A capacity <= 0 is treated as unbounded (the buffer simply grows).
func NewExecutionTracerSize(maxRecords, maxAccesses int) *ExecutionTracer {
	return &ExecutionTracer{
		maxRecords:  maxRecords,
		maxAccesses: maxAccesses,
	}
}

// SetCaptureBlackboardOld toggles capture of the previous value on each Set.
// It is off by default because it adds a read before every write.
func (t *ExecutionTracer) SetCaptureBlackboardOld(on bool) {
	t.mu.Lock()
	t.captureBBOld = on
	t.mu.Unlock()
}

// captureOld reports whether OldValue should be recorded on Set. Used by the
// blackboard hook to decide whether to do the extra read.
func (t *ExecutionTracer) captureOld() bool {
	t.mu.Lock()
	v := t.captureBBOld
	t.mu.Unlock()
	return v
}

// nextTickID increments and returns the tick counter. Called once per tick by
// the Tick setup.
func (t *ExecutionTracer) nextTickID() uint64 {
	t.mu.Lock()
	t.tickCounter++
	id := t.tickCounter
	t.mu.Unlock()
	return id
}

// addRecord appends a node record, rolling the ring buffer when full.
func (t *ExecutionTracer) addRecord(r *TraceRecord) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.maxRecords <= 0 {
		t.records = append(t.records, r)
		return
	}
	if len(t.records) < t.maxRecords {
		t.records = append(t.records, r)
		return
	}
	// Buffer full: overwrite the oldest slot.
	t.records[t.recHead] = r
	t.recHead = (t.recHead + 1) % t.maxRecords
}

// OnSet implements TraceWriter.
func (t *ExecutionTracer) OnSet(a *BlackboardAccess) {
	t.addAccess(a)
}

// OnGet implements TraceWriter.
func (t *ExecutionTracer) OnGet(a *BlackboardAccess) {
	t.addAccess(a)
}

func (t *ExecutionTracer) addAccess(a *BlackboardAccess) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.maxAccesses <= 0 {
		t.accesses = append(t.accesses, a)
		return
	}
	if len(t.accesses) < t.maxAccesses {
		t.accesses = append(t.accesses, a)
		return
	}
	t.accesses[t.accHead] = a
	t.accHead = (t.accHead + 1) % t.maxAccesses
}

// Records returns a copy of all buffered node records in chronological order
// (oldest first), accounting for ring-buffer wrap.
func (t *ExecutionTracer) Records() []*TraceRecord {
	t.mu.Lock()
	defer t.mu.Unlock()
	return orderedRecords(t.records, t.recHead, t.maxRecords)
}

// Accesses returns a copy of all buffered blackboard accesses in chronological
// order (oldest first).
func (t *ExecutionTracer) Accesses() []*BlackboardAccess {
	t.mu.Lock()
	defer t.mu.Unlock()
	return orderedAccesses(t.accesses, t.accHead, t.maxAccesses)
}

// orderedRecords returns buf in chronological order, handling the wrapped ring.
func orderedRecords(buf []*TraceRecord, head, max int) []*TraceRecord {
	out := make([]*TraceRecord, 0, len(buf))
	if max > 0 && len(buf) == max {
		for i := 0; i < max; i++ {
			out = append(out, buf[(head+i)%max])
		}
		return out
	}
	out = append(out, buf...)
	return out
}

func orderedAccesses(buf []*BlackboardAccess, head, max int) []*BlackboardAccess {
	out := make([]*BlackboardAccess, 0, len(buf))
	if max > 0 && len(buf) == max {
		for i := 0; i < max; i++ {
			out = append(out, buf[(head+i)%max])
		}
		return out
	}
	out = append(out, buf...)
	return out
}

// TraceFilter narrows a query. A zero-value field is ignored, so an empty
// filter matches everything.
type TraceFilter struct {
	TreeID    string // match owning tree id
	NodeID    string // match node id
	NodeName  string // match node name
	OnlyError bool   // only records whose status is "error" or that carry an Error
}

// QueryRecords returns the buffered node records matching filter, in
// chronological order.
func (t *ExecutionTracer) QueryRecords(filter TraceFilter) []*TraceRecord {
	all := t.Records()
	out := make([]*TraceRecord, 0, len(all))
	for _, r := range all {
		if filter.TreeID != "" && r.TreeID != filter.TreeID {
			continue
		}
		if filter.NodeID != "" && r.NodeID != filter.NodeID {
			continue
		}
		if filter.NodeName != "" && r.NodeName != filter.NodeName {
			continue
		}
		if filter.OnlyError && r.Status != "error" && r.Error == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// QueryAccesses returns the buffered blackboard accesses matching filter.
// OnlyError is ignored for accesses (they carry no status); a cross-tree query
// is available via filter on TreeID combined with the CrossTree field by the
// caller.
func (t *ExecutionTracer) QueryAccesses(filter TraceFilter) []*BlackboardAccess {
	all := t.Accesses()
	out := make([]*BlackboardAccess, 0, len(all))
	for _, a := range all {
		if filter.TreeID != "" && a.TreeID != filter.TreeID {
			continue
		}
		if filter.NodeID != "" && a.NodeID != filter.NodeID {
			continue
		}
		out = append(out, a)
	}
	return out
}

// CrossTreeAccesses returns only the blackboard accesses flagged cross-tree,
// i.e. a node in one tree touching another tree's / global memory. This is the
// view for diagnosing inter-tree parameter passing (SetMem/GetMem).
func (t *ExecutionTracer) CrossTreeAccesses() []*BlackboardAccess {
	all := t.Accesses()
	out := make([]*BlackboardAccess, 0)
	for _, a := range all {
		if a.CrossTree {
			out = append(out, a)
		}
	}
	return out
}

// TraceExport is the serializable shape produced by ExportJSON: both event
// streams in one document.
type TraceExport struct {
	Records  []*TraceRecord      `json:"records"`
	Accesses []*BlackboardAccess `json:"accesses"`
}

// ExportJSON marshals the whole trace (records + accesses) as a single JSON
// document.
func (t *ExecutionTracer) ExportJSON() ([]byte, error) {
	return json.MarshalIndent(TraceExport{
		Records:  t.Records(),
		Accesses: t.Accesses(),
	}, "", "  ")
}

// ExportJSONL writes the trace as JSON Lines to w: one JSON object per line.
// Node records are written first (tagged "kind":"record"), then blackboard
// accesses ("kind":"access"). JSONL streams well and is easy to grep.
func (t *ExecutionTracer) ExportJSONL(w io.Writer) error {
	enc := json.NewEncoder(w)
	for _, r := range t.Records() {
		line := struct {
			Kind string `json:"kind"`
			*TraceRecord
		}{Kind: "record", TraceRecord: r}
		if err := enc.Encode(line); err != nil {
			return err
		}
	}
	for _, a := range t.Accesses() {
		line := struct {
			Kind string `json:"kind"`
			*BlackboardAccess
		}{Kind: "access", BlackboardAccess: a}
		if err := enc.Encode(line); err != nil {
			return err
		}
	}
	return nil
}

// Reset clears all buffered events. The tick counter is preserved so tick ids
// remain monotonically increasing across resets.
func (t *ExecutionTracer) Reset() {
	t.mu.Lock()
	t.records = nil
	t.recHead = 0
	t.accesses = nil
	t.accHead = 0
	t.mu.Unlock()
}
