package composites

import "github.com/henrytien/behavior-tree/schema"

// Schema methods opt each built-in composite into the node-schema contract.
// Composites take one or more children and have no editable parameters.

// Schema describes the Priority node.
func (this *Priority) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Priority",
		Category:    schema.CategoryComposite,
		Description: "Ticks children in order, returning the first non-FAILURE status.",
		ChildCount:  schema.Many(),
	}
}

// Schema describes the Sequence node.
func (this *Sequence) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Sequence",
		Category:    schema.CategoryComposite,
		Description: "Ticks children in order, returning the first non-SUCCESS status.",
		ChildCount:  schema.Many(),
	}
}

// Schema describes the MemPriority node.
func (this *MemPriority) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Memory Priority",
		Category:    schema.CategoryComposite,
		Description: "Like Priority, but resumes at the last RUNNING child across ticks.",
		ChildCount:  schema.Many(),
	}
}

// Schema describes the MemSequence node.
func (this *MemSequence) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Memory Sequence",
		Category:    schema.CategoryComposite,
		Description: "Like Sequence, but resumes at the last RUNNING child across ticks.",
		ChildCount:  schema.Many(),
	}
}
