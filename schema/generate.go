package schema

import (
	"bytes"
	"encoding/json"
	"reflect"
	"sort"
)

// EachFunc matches RegisterStructMaps.Each: it invokes fn for every registered
// node name and its concrete (element) type. Taking it as a parameter keeps the
// schema package free of any dependency on the runtime/loader packages, so node
// packages can import schema without an import cycle.
type EachFunc func(fn func(name string, t reflect.Type))

// Build walks a registry via each, instantiates each registered type, and — for
// every type that implements Schemaer — collects its NodeSchema keyed by the
// registered name. Types that do not implement Schemaer are skipped. The
// returned File is ready to marshal.
//
// The registered name (the map key the editor and loader use) wins over any
// Title-derived name: NodeSchema.Name is set to the registry name. This is what
// makes a registry alias (e.g. RandomSleep -> *RandWait) emit its own entry.
func Build(version int, each EachFunc) (*File, error) {
	file := &File{SchemaVersion: version, Nodes: map[string]*NodeSchema{}}
	var buildErr error
	each(func(name string, t reflect.Type) {
		if buildErr != nil {
			return
		}
		// reflect.New gives a *T; Schemaer is implemented on the pointer.
		v := reflect.New(t).Interface()
		s, ok := v.(Schemaer)
		if !ok {
			return
		}
		ns := s.Schema()
		if ns == nil {
			return
		}
		ns.Name = name
		if ns.Params == nil {
			ns.Params = []*ParamSchema{}
		}
		if ns.Inputs == nil {
			ns.Inputs = []*PinSchema{}
		}
		if ns.Outputs == nil {
			ns.Outputs = []*PinSchema{}
		}
		if err := ns.Validate(); err != nil {
			buildErr = err
			return
		}
		file.Nodes[name] = ns
	})
	if buildErr != nil {
		return nil, buildErr
	}
	return file, nil
}

// Marshal renders a File as indented, deterministic JSON. Map keys are sorted by
// encoding/json, so the output is stable across runs and diff-friendly.
func (f *File) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(f); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SortedNames returns the node names in the file, sorted. Useful for tests and
// reporting.
func (f *File) SortedNames() []string {
	out := make([]string, 0, len(f.Nodes))
	for name := range f.Nodes {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
