package actions

import "github.com/henrytien/behavior-tree/schema"

// Schema methods opt each built-in action into the node-schema contract. The
// btschema generator calls these to emit nodes.schema.json. Title/Category/
// ChildCount/params here are the single source of truth the editor renders and
// the validator checks against. Default values are EDITOR PLACEHOLDERS ONLY,
// not runtime defaults [B1].

// Schema describes the Error node.
func (this *Error) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Error",
		Category:    schema.CategoryAction,
		Description: "Always returns ERROR.",
		ChildCount:  schema.Leaf(),
	}
}

// Schema describes the Failer node.
func (this *Failer) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Failer",
		Category:    schema.CategoryAction,
		Description: "Always returns FAILURE.",
		ChildCount:  schema.Leaf(),
	}
}

// Schema describes the Runner node.
func (this *Runner) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Runner",
		Category:    schema.CategoryAction,
		Description: "Always returns RUNNING.",
		ChildCount:  schema.Leaf(),
	}
}

// Schema describes the Succeeder node.
func (this *Succeeder) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Succeeder",
		Category:    schema.CategoryAction,
		Description: "Always returns SUCCESS.",
		ChildCount:  schema.Leaf(),
	}
}

// Schema describes the Wait node.
func (this *Wait) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Wait",
		Category:    schema.CategoryAction,
		Description: "Suspends execution until the given number of milliseconds has elapsed.",
		ChildCount:  schema.Leaf(),
		Params: []*schema.ParamSchema{
			schema.IntParam("milliseconds", 1000, true, "Max wait time in ms"),
		},
		Inputs: []*schema.PinSchema{
			{Pin: "milliseconds", Type: schema.TypeInt},
		},
	}
}

// Schema describes the RandWait node. RandomSleep is a registry alias of the
// same type and therefore reports the same schema.
func (this *RandWait) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Random Wait",
		Category:    schema.CategoryAction,
		Description: "Waits a random duration in [min_ms, max_ms] (chosen once on open).",
		ChildCount:  schema.Leaf(),
		Params: []*schema.ParamSchema{
			schema.IntParam("min_ms", 0, false, "Lower bound in ms (alias: timemini)"),
			schema.IntParam("max_ms", 0, false, "Upper bound in ms (alias: timemax)"),
			schema.IntParam("milliseconds", 0, false, "Fixed wait fallback when no range is given"),
		},
	}
}

// Schema describes the Log node.
func (this *Log) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Log",
		Category:    schema.CategoryAction,
		Description: "Prints an info string to the runtime log; always succeeds.",
		ChildCount:  schema.Leaf(),
		Params: []*schema.ParamSchema{
			schema.StringParam("info", "", false, "Text to print"),
		},
	}
}
