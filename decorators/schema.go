package decorators

import "github.com/henrytien/behavior-tree/schema"

// Schema methods opt each built-in decorator into the node-schema contract.
// Decorators take exactly one child.

// Schema describes the Inverter node.
func (this *Inverter) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Inverter",
		Category:    schema.CategoryDecorator,
		Description: "Inverts the child result: SUCCESS<->FAILURE.",
		ChildCount:  schema.Single(),
	}
}

// Schema describes the Limiter node.
func (this *Limiter) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Limiter",
		Category:    schema.CategoryDecorator,
		Description: "Allows its child to run at most maxLoop times, then returns FAILURE.",
		ChildCount:  schema.Single(),
		Params: []*schema.ParamSchema{
			schema.IntParam("maxLoop", 1, true, "Max number of child executions"),
		},
	}
}

// Schema describes the MaxTime node.
func (this *MaxTime) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Max Time",
		Category:    schema.CategoryDecorator,
		Description: "Returns FAILURE if its child runs longer than maxTime milliseconds.",
		ChildCount:  schema.Single(),
		Params: []*schema.ParamSchema{
			schema.IntParam("maxTime", 1000, true, "Max child execution time in ms"),
		},
	}
}

// Schema describes the Repeater node.
func (this *Repeater) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Repeater",
		Category:    schema.CategoryDecorator,
		Description: "Repeats its child until it returns RUNNING or ERROR, up to maxLoop times.",
		ChildCount:  schema.Single(),
		Params: []*schema.ParamSchema{
			schema.IntParam("maxLoop", 1, true, "Max repetitions; -1 for unlimited"),
		},
	}
}

// Schema describes the RepeatUntilFailure node.
func (this *RepeatUntilFailure) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Repeat Until Failure",
		Category:    schema.CategoryDecorator,
		Description: "Repeats its child while it returns SUCCESS, up to maxLoop times.",
		ChildCount:  schema.Single(),
		Params: []*schema.ParamSchema{
			schema.IntParam("maxLoop", 1, true, "Max repetitions; -1 for unlimited"),
		},
	}
}

// Schema describes the RepeatUntilSuccess node.
func (this *RepeatUntilSuccess) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Repeat Until Success",
		Category:    schema.CategoryDecorator,
		Description: "Repeats its child while it returns FAILURE, up to maxLoop times.",
		ChildCount:  schema.Single(),
		Params: []*schema.ParamSchema{
			schema.IntParam("maxLoop", 1, true, "Max repetitions; -1 for unlimited"),
		},
	}
}

// Schema describes the Probability node.
func (this *Probability) Schema() *schema.NodeSchema {
	return &schema.NodeSchema{
		Title:       "Probability",
		Category:    schema.CategoryDecorator,
		Description: "Runs its child with the configured probability, else returns skip_status.",
		ChildCount:  schema.Single(),
		Params: []*schema.ParamSchema{
			schema.FloatParam("probability", 0.5, false, "0.0-1.0; aliased by rate/percent"),
			schema.EnumParam("skip_status", 0, false, "Status returned when the child is skipped",
				&schema.EnumDef{
					Options: []schema.EnumOption{
						{Value: 0, Label: "success"},
						{Value: 1, Label: "failure"},
						{Value: 2, Label: "error"},
					},
				}),
		},
	}
}
