package schema

import "fmt"

// Leaf is the child-count contract for an action/condition (no children).
func Leaf() ChildCount { return ChildCount{Min: 0, Max: 0} }

// Single is the child-count contract for a decorator (exactly one child).
func Single() ChildCount { return ChildCount{Min: 1, Max: 1} }

// Many is the child-count contract for a composite (one or more children).
func Many() ChildCount { return ChildCount{Min: 1, Max: -1} }

// IntParam builds an int parameter.
func IntParam(name string, def int, required bool, desc string) *ParamSchema {
	return &ParamSchema{Name: name, Type: TypeInt, Default: def, Required: required, Description: desc}
}

// FloatParam builds a float parameter.
func FloatParam(name string, def float64, required bool, desc string) *ParamSchema {
	return &ParamSchema{Name: name, Type: TypeFloat, Default: def, Required: required, Description: desc}
}

// StringParam builds a string parameter.
func StringParam(name, def string, required bool, desc string) *ParamSchema {
	return &ParamSchema{Name: name, Type: TypeString, Default: def, Required: required, Description: desc}
}

// BoolParam builds a bool parameter.
func BoolParam(name string, def, required bool, desc string) *ParamSchema {
	return &ParamSchema{Name: name, Type: TypeBool, Default: def, Required: required, Description: desc}
}

// EnumParam builds an enum parameter. The numeric value is stored; labels are
// for display only.
func EnumParam(name string, def int, required bool, desc string, e *EnumDef) *ParamSchema {
	return &ParamSchema{Name: name, Type: TypeEnum, Default: def, Required: required, Description: desc, Enum: e}
}

// UInt64ListParam builds a uint64list parameter.
func UInt64ListParam(name string, required bool, desc string) *ParamSchema {
	return &ParamSchema{Name: name, Type: TypeUInt64List, Default: nil, Required: required, Description: desc}
}

// Validate checks a NodeSchema for internal consistency. It is used by tests
// (and may be used by the generator) to catch authoring mistakes early. It does
// NOT validate a tree against the schema (that is the validator's job).
func (n *NodeSchema) Validate() error {
	if n.Name == "" {
		return fmt.Errorf("schema: node has empty Name")
	}
	switch n.Category {
	case CategoryComposite, CategoryDecorator, CategoryAction, CategoryCondition:
	default:
		return fmt.Errorf("schema: node %q has invalid category %q", n.Name, n.Category)
	}
	if n.ChildCount.Max != -1 && n.ChildCount.Max < n.ChildCount.Min {
		return fmt.Errorf("schema: node %q childCount max %d < min %d", n.Name, n.ChildCount.Max, n.ChildCount.Min)
	}
	seen := make(map[string]bool, len(n.Params))
	for _, p := range n.Params {
		if p == nil {
			return fmt.Errorf("schema: node %q has a nil param", n.Name)
		}
		if p.Name == "" {
			return fmt.Errorf("schema: node %q has a param with empty name", n.Name)
		}
		if seen[p.Name] {
			return fmt.Errorf("schema: node %q has duplicate param %q", n.Name, p.Name)
		}
		seen[p.Name] = true
		switch p.Type {
		case TypeInt, TypeFloat, TypeBool, TypeString, TypeEnum, TypeUInt64List:
		default:
			return fmt.Errorf("schema: node %q param %q has invalid type %q", n.Name, p.Name, p.Type)
		}
		if p.Type == TypeEnum {
			if p.Enum == nil || len(p.Enum.Options) == 0 {
				return fmt.Errorf("schema: node %q enum param %q has no options", n.Name, p.Name)
			}
		} else if p.Enum != nil {
			return fmt.Errorf("schema: node %q non-enum param %q has enum options", n.Name, p.Name)
		}
	}
	for _, in := range n.Inputs {
		if in == nil || in.Pin == "" {
			return fmt.Errorf("schema: node %q has an input pin with empty name", n.Name)
		}
	}
	for _, out := range n.Outputs {
		if out == nil || out.Pin == "" {
			return fmt.Errorf("schema: node %q has an output pin with empty name", n.Name)
		}
		if out.Scope != "" && out.Scope != ScopeGlobal && out.Scope != ScopeTree {
			return fmt.Errorf("schema: node %q output pin %q has invalid scope %q", n.Name, out.Pin, out.Scope)
		}
	}
	return nil
}
