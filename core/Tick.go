package core

import (
	_ "fmt"

	bt "github.com/henrytien/behavior-tree"
)

/**
 * A new Tick object is instantiated every tick by BehaviorTree. It is passed
 * as parameter to the nodes through the tree during the traversal.
 *
 * The role of the Tick class is to store the instances of tree, debug,
 * target and blackboard. So, all nodes can access these informations.
 *
 * For internal uses, the Tick also is useful to store the open node after
 * the tick signal, in order to let `BehaviorTree` to keep track and close
 * them when necessary.
 *
 * This class also makes a bridge between nodes and the debug, passing the
 * node state to the debug if the last is provided.
 *
 * @module b3
 * @class Tick
**/
type Tick struct {
	/**
	 * The tree reference.
	 * @property {b3.BehaviorTree} tree
	 * @readOnly
	**/
	tree *BehaviorTree
	/**
	 * The debug reference.
	 * @property {Object} debug
	 * @readOnly
	 */
	debug interface{}
	/**
	 * The execution trace reference. Independent of debug: a tree may have a
	 * tracer, a debugger, both, or neither. nil = no tracing, zero cost.
	 * @property {*ExecutionTracer} trace
	 * @readOnly
	 */
	trace *ExecutionTracer
	/**
	 * tickID identifies the current tick within the tracer. Set once per tick
	 * when a tracer is attached; 0 otherwise.
	**/
	tickID uint64
	/**
	 * seq is the 0-based per-tick visit counter. Incremented as each node is
	 * entered so trace records preserve traversal order.
	**/
	seq uint32
	/**
	 * The target object reference.
	 * @property {Object} target
	 * @readOnly
	**/
	target interface{}
	/**
	 * The blackboard reference.
	 * @property {b3.Blackboard} blackboard
	 * @readOnly
	**/
	Blackboard *Blackboard
	/**
	 * The list of open nodes. Update during the tree traversal.
	 * @property {Array} _openNodes
	 * @protected
	 * @readOnly
	**/
	_openNodes []IBaseNode

	/**
	 * The list of open subtree node.
	 * push subtree node before execute subtree.
	 * pop subtree node after execute subtree.
	**/
	_openSubtreeNodes []*SubTree

	/**
	 * The number of nodes entered during the tick. Update during the tree
	 * traversal.
	 *
	 * @property {Integer} _nodeCount
	 * @protected
	 * @readOnly
	**/
	_nodeCount int
}

func NewTick() *Tick {
	tick := &Tick{}
	tick.Initialize()
	return tick
}

/**
 * Initialization method.
 * @method Initialize
 * @construCtor
**/
func (this *Tick) Initialize() {
	// set by BehaviorTree
	this.tree = nil
	this.debug = nil
	this.trace = nil
	this.tickID = 0
	this.seq = 0
	this.target = nil
	this.Blackboard = nil

	// updated during the tick signal
	this._openNodes = nil
	this._openSubtreeNodes = nil
	this._nodeCount = 0
}

func (this *Tick) GetTree() *BehaviorTree {
	return this.tree
}

/**
 * Called when entering a node (called by BaseNode).
 * @method _enterNode
 * @param {Object} node The node that called this method.
 * @protected
**/
func (this *Tick) _enterNode(node IBaseNode) {
	this._nodeCount++
	this._openNodes = append(this._openNodes, node)

	// TODO: call debug here
}

/**
 * Callback when opening a node (called by BaseNode).
 * @method _openNode
 * @param {Object} node The node that called this method.
 * @protected
**/
func (this *Tick) _openNode(node IBaseNode) {
	// TODO: call debug here
}

/**
 * Callback when ticking a node (called by BaseNode).
 * @method _tickNode
 * @param {Object} node The node that called this method.
 * @protected
**/
func (this *Tick) _tickNode(node IBaseNode) {
	// TODO: call debug here
	//fmt.Println("Tick _tickNode :", this.debug, " id:", node.GetID(), node.GetTitle())
}

/**
 * Callback when closing a node (called by BaseNode).
 * @method _closeNode
 * @param {Object} node The node that called this method.
 * @protected
**/
func (this *Tick) _closeNode(node IBaseNode) {
	// TODO: call debug here

	ulen := len(this._openNodes)
	if ulen > 0 {
		this._openNodes = this._openNodes[:ulen-1]
	}

}

func (this *Tick) pushSubtreeNode(node *SubTree) {
	this._openSubtreeNodes = append(this._openSubtreeNodes, node)
}
func (this *Tick) popSubtreeNode() {
	ulen := len(this._openSubtreeNodes)
	if ulen > 0 {
		this._openSubtreeNodes = this._openSubtreeNodes[:ulen-1]
	}
}

/**
 * return top subtree node.
 * return nil when it is runing at major tree
 *
**/
func (this *Tick) GetLastSubTree() *SubTree {
	ulen := len(this._openSubtreeNodes)
	if ulen > 0 {
		return this._openSubtreeNodes[ulen-1]
	}
	return nil
}

/**
 * Callback when exiting a node (called by BaseNode).
 * @method _exitNode
 * @param {Object} node The node that called this method.
 * @protected
**/
func (this *Tick) _exitNode(node IBaseNode) {
	// TODO: call debug here
}

func (this *Tick) GetTarget() interface{} {
	return this.target
}

// traceTreeID returns the id of the tree that owns the currently executing
// node, for trace attribution. When a SubTree is on the stack, that subtree's
// id is used so a node's events are attributed to the subtree it actually runs
// in, not the root tree that invoked it [B5]. The subtree's loaded tree id is
// preferred (resolved via the registered loader); if it cannot be resolved the
// SubTree node's name — which is the subtree identifier — is used as a stable
// fallback.
func (this *Tick) traceTreeID() string {
	if sub := this.GetLastSubTree(); sub != nil {
		name := sub.GetName()
		if subTreeLoadFunc != nil {
			if st := subTreeLoadFunc(name); st != nil {
				return st.GetID()
			}
		}
		return name
	}
	if this.tree != nil {
		return this.tree.id
	}
	return ""
}

// nextSeq returns the next per-tick sequence number and advances the counter.
func (this *Tick) nextSeq() uint32 {
	s := this.seq
	this.seq++
	return s
}

// reportNodeStatus forwards a visited node's returned status to the debugger,
// if one is attached. Called from BaseNode._execute once the node's status is
// known. No-op when no debugger is set, so non-debug ticks pay only a nil
// interface check.
func (this *Tick) reportNodeStatus(node IBaseNode, status bt.Status) {
	if d, ok := this.debug.(Debugger); ok && d != nil {
		d.OnNodeStatus(this.tree.id, node.GetID(), status)
	}
}

// enterNodeBreakpoint gives a breakpoint-capable debugger the chance to pause
// before this node ticks. If a breakpoint is set on the node, the controller
// blocks here, freezing the tick (and the calling goroutine) until the client
// continues. No-op unless the debugger implements BreakpointController.
func (this *Tick) enterNodeBreakpoint(node IBaseNode) {
	if c, ok := this.debug.(BreakpointController); ok && c != nil {
		c.OnNodeEnter(this.tree.id, node.GetID())
	}
}
