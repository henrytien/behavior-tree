package validate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henrytien/behavior-tree/schema"
)

// testSchema is a small hand-built schema covering the param types and a
// decorator/composite/action mix the tests need.
func testSchema() *schema.File {
	f := &schema.File{SchemaVersion: 1, Nodes: map[string]*schema.NodeSchema{
		"Sequence": {Name: "Sequence", Title: "Sequence", Category: schema.CategoryComposite, ChildCount: schema.Many()},
		"Priority": {Name: "Priority", Title: "Priority", Category: schema.CategoryComposite, ChildCount: schema.Many()},
		"Inverter": {Name: "Inverter", Title: "Inverter", Category: schema.CategoryDecorator, ChildCount: schema.Single()},
		"Wait": {Name: "Wait", Title: "Wait", Category: schema.CategoryAction, ChildCount: schema.Leaf(),
			Params: []*schema.ParamSchema{schema.IntParam("milliseconds", 1000, true, "")}},
		"Probability": {Name: "Probability", Title: "Probability", Category: schema.CategoryDecorator, ChildCount: schema.Single(),
			Params: []*schema.ParamSchema{
				schema.FloatParam("probability", 0.5, false, ""),
				schema.EnumParam("skip_status", 0, false, "", &schema.EnumDef{Options: []schema.EnumOption{
					{Value: 0, Label: "success"}, {Value: 1, Label: "failure"}, {Value: 2, Label: "error"},
				}}),
			}},
		"Log": {Name: "Log", Title: "Log", Category: schema.CategoryAction, ChildCount: schema.Leaf(),
			Params: []*schema.ParamSchema{schema.StringParam("info", "", false, "")}},
	}}
	return f
}

// findingsContaining returns findings whose String() contains sub.
func findingsContaining(r *Report, sub string) []Finding {
	var out []Finding
	for _, f := range r.Findings {
		if strings.Contains(f.String(), sub) {
			out = append(out, f)
		}
	}
	return out
}

func mustParse(t *testing.T, raw string) *Project {
	t.Helper()
	p, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return p
}

func TestParse_UnwrapsWrapper(t *testing.T) {
	wrapped := `{"name":"proj","path":"x.b3","data":{"trees":[{"id":"t1","root":"r","nodes":{"r":{"id":"r","name":"Sequence","category":"composite","children":[]}}}]}}`
	p := mustParse(t, wrapped)
	if p.Name != "proj" {
		t.Errorf("Name = %q", p.Name)
	}
	if p.Data == nil || len(p.Data.Trees) != 1 {
		t.Fatalf("data not unwrapped: %+v", p.Data)
	}
}

func TestParse_BareData(t *testing.T) {
	bare := `{"trees":[{"id":"t1","root":"r","nodes":{}}]}`
	p := mustParse(t, bare)
	if p.Data == nil || len(p.Data.Trees) != 1 {
		t.Fatalf("bare data not parsed: %+v", p.Data)
	}
}

func TestValidate_CleanProjectNoErrors(t *testing.T) {
	raw := `{"name":"ok","data":{"selectedTree":"t1","trees":[{"id":"t1","title":"main","root":"root","nodes":{
		"root":{"id":"root","name":"Sequence","category":"composite","children":["w","inv"]},
		"w":{"id":"w","name":"Wait","category":"action","properties":{"milliseconds":500}},
		"inv":{"id":"inv","name":"Inverter","category":"decorator","child":"w2"},
		"w2":{"id":"w2","name":"Wait","category":"action","properties":{"milliseconds":100}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if r.HasErrors() {
		t.Fatalf("expected no errors, got:\n%s", reportString(r))
	}
}

func TestValidate_UnresolvedChildRoot(t *testing.T) {
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"nope","nodes":{
		"root":{"id":"root","name":"Sequence","category":"composite","children":["ghost"]}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "root nope does not resolve")) == 0 {
		t.Errorf("expected unresolved root finding\n%s", reportString(r))
	}
	if len(findingsContaining(r, "ghost does not resolve")) == 0 {
		t.Errorf("expected unresolved child finding\n%s", reportString(r))
	}
}

func TestValidate_SubtreeResolution(t *testing.T) {
	raw := `{"name":"x","data":{"trees":[
		{"id":"main","title":"main","root":"r","nodes":{
			"r":{"id":"r","name":"Sequence","category":"composite","children":["sub","bad"]},
			"sub":{"id":"sub","name":"sub-id","title":"Sub","category":"tree"},
			"bad":{"id":"bad","name":"missing-id","title":"Bad","category":"tree"}
		}},
		{"id":"sub-id","title":"sub","root":"sr","nodes":{"sr":{"id":"sr","name":"Wait","category":"action","properties":{"milliseconds":1}}}}
	]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "missing-id does not resolve to any tree")) == 0 {
		t.Errorf("expected unresolved subtree finding\n%s", reportString(r))
	}
	// The valid subtree reference must NOT be flagged.
	if len(findingsContaining(r, "sub-id does not resolve")) != 0 {
		t.Errorf("valid subtree wrongly flagged\n%s", reportString(r))
	}
}

func TestValidate_DecoratorChildCount(t *testing.T) {
	// Decorator with two children (children[]) and one with zero children.
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"r","nodes":{
		"r":{"id":"r","name":"Sequence","category":"composite","children":["d1","d2"]},
		"d1":{"id":"d1","name":"Inverter","category":"decorator","children":["a","b"]},
		"d2":{"id":"d2","name":"Inverter","category":"decorator"},
		"a":{"id":"a","name":"Wait","category":"action","properties":{"milliseconds":1}},
		"b":{"id":"b","name":"Wait","category":"action","properties":{"milliseconds":1}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "decorators take a single child")) == 0 {
		t.Errorf("expected decorator-with-children finding\n%s", reportString(r))
	}
	if len(findingsContaining(r, "decorator must have exactly one child")) == 0 {
		t.Errorf("expected decorator-no-child finding\n%s", reportString(r))
	}
}

func TestValidate_CompositeAndLeafChildCount(t *testing.T) {
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"r","nodes":{
		"r":{"id":"r","name":"Sequence","category":"composite","children":[]},
		"leaf":{"id":"leaf","name":"Wait","category":"action","children":["r"],"properties":{"milliseconds":1}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "composite must have at least one child")) == 0 {
		t.Errorf("expected empty-composite finding\n%s", reportString(r))
	}
	if len(findingsContaining(r, "leaf) must not have children")) == 0 {
		t.Errorf("expected leaf-with-children finding\n%s", reportString(r))
	}
}

func TestValidate_CategoryMismatch(t *testing.T) {
	// Wait is an action in schema; declared as decorator here.
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"r","nodes":{
		"r":{"id":"r","name":"Sequence","category":"composite","children":["w"]},
		"w":{"id":"w","name":"Wait","category":"decorator","child":"r","properties":{"milliseconds":1}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "disagrees with the node's declared category")) == 0 {
		t.Errorf("expected category-mismatch finding\n%s", reportString(r))
	}
}

func TestValidate_IllegalCategory(t *testing.T) {
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"r","nodes":{
		"r":{"id":"r","name":"Sequence","category":"weird","children":["w"]},
		"w":{"id":"w","name":"Wait","category":"action","properties":{"milliseconds":1}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "illegal category")) == 0 {
		t.Errorf("expected illegal-category finding\n%s", reportString(r))
	}
}

func TestValidate_UnknownAndMistypedParams(t *testing.T) {
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"r","nodes":{
		"r":{"id":"r","name":"Sequence","category":"composite","children":["w","p","l"]},
		"w":{"id":"w","name":"Wait","category":"action","properties":{"milliseconds":"soon","bogus":1}},
		"p":{"id":"p","name":"Probability","category":"decorator","child":"w","properties":{"probability":1.5,"skip_status":9}},
		"l":{"id":"l","name":"Log","category":"action","properties":{"info":123}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	wantSubs := []string{
		"milliseconds: expected an int",
		"bogus: unknown property",
		"skip_status: enum value 9 is not one of",
		"info: expected a string",
	}
	for _, sub := range wantSubs {
		if len(findingsContaining(r, sub)) == 0 {
			t.Errorf("missing finding %q\n%s", sub, reportString(r))
		}
	}
	// probability 1.5 is type-valid (float); range is not enforced by phase-0.
	if len(findingsContaining(r, "probability:")) != 0 {
		t.Errorf("probability should not be flagged (range not enforced)\n%s", reportString(r))
	}
}

func TestValidate_EnumAcceptsLabelAndStringNumber(t *testing.T) {
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"r","nodes":{
		"r":{"id":"r","name":"Sequence","category":"composite","children":["p1","p2","w"]},
		"p1":{"id":"p1","name":"Probability","category":"decorator","child":"w","properties":{"skip_status":"success"}},
		"p2":{"id":"p2","name":"Probability","category":"decorator","child":"w","properties":{"skip_status":"1"}},
		"w":{"id":"w","name":"Wait","category":"action","properties":{"milliseconds":1}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "skip_status")) != 0 {
		t.Errorf("enum label/string-number should be accepted\n%s", reportString(r))
	}
}

func TestValidate_MissingRequiredParam(t *testing.T) {
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"r","nodes":{
		"r":{"id":"r","name":"Sequence","category":"composite","children":["w"]},
		"w":{"id":"w","name":"Wait","category":"action","properties":{}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "milliseconds: required property is missing")) == 0 {
		t.Errorf("expected missing-required finding\n%s", reportString(r))
	}
}

func TestValidate_CustomNodeContract(t *testing.T) {
	// MailPull is not in the schema; custom_nodes declares it (action, with
	// known property keys). An unknown key on it must be flagged; a declared
	// key must not.
	raw := `{"name":"x","data":{
		"custom_nodes":[{"name":"MailPull","category":"action","properties":{"limit":50,"log_detail":true}}],
		"trees":[{"id":"t1","title":"main","root":"r","nodes":{
			"r":{"id":"r","name":"Sequence","category":"composite","children":["m1","m2"]},
			"m1":{"id":"m1","name":"MailPull","category":"action","properties":{"limit":10}},
			"m2":{"id":"m2","name":"MailPull","category":"action","properties":{"limit":10,"typo":1}}
		}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "typo: unknown property")) == 0 {
		t.Errorf("expected unknown-custom-property finding\n%s", reportString(r))
	}
	if len(findingsContaining(r, "m1")) != 0 {
		t.Errorf("valid custom node wrongly flagged\n%s", reportString(r))
	}
}

func TestValidate_UnknownNodeTypeIsWarning(t *testing.T) {
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"r","nodes":{
		"r":{"id":"r","name":"Sequence","category":"composite","children":["u"]},
		"u":{"id":"u","name":"TotallyUnknown","category":"action","properties":{"x":1}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	w := findingsContaining(r, "unknown node type")
	if len(w) == 0 {
		t.Fatalf("expected unknown-node warning\n%s", reportString(r))
	}
	if w[0].Severity != Warning {
		t.Errorf("unknown node type should be a warning, got %s", w[0].Severity)
	}
}

func TestValidate_OrphanNode(t *testing.T) {
	// "lonely" is reachable from neither root nor any other node; "reached" is.
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"r","nodes":{
		"r":{"id":"r","name":"Sequence","category":"composite","children":["reached"]},
		"reached":{"id":"reached","name":"Wait","category":"action","properties":{"milliseconds":1}},
		"lonely":{"id":"lonely","name":"Wait","category":"action","properties":{"milliseconds":1}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "lonely")) == 0 || len(findingsContaining(r, "orphan node")) == 0 {
		t.Errorf("expected orphan finding for 'lonely'\n%s", reportString(r))
	}
	// A reachable node must not be flagged as an orphan.
	for _, f := range findingsContaining(r, "orphan node") {
		if f.Node == "reached" || f.Node == "r" {
			t.Errorf("reachable node %q wrongly flagged orphan\n%s", f.Node, reportString(r))
		}
	}
}

func TestValidate_OrphanSkippedWhenRootUnresolved(t *testing.T) {
	// With an unresolved root there is no anchor to walk from, so orphan
	// detection must stay quiet (the unresolved root is reported on its own).
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"ghost","nodes":{
		"a":{"id":"a","name":"Wait","category":"action","properties":{"milliseconds":1}}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "orphan node")) != 0 {
		t.Errorf("orphan check should be skipped when root is unresolved\n%s", reportString(r))
	}
}

func TestValidate_MapKeyVsIDMismatch(t *testing.T) {
	raw := `{"name":"x","data":{"trees":[{"id":"t1","title":"main","root":"r","nodes":{
		"r":{"id":"different","name":"Sequence","category":"composite","children":[]}
	}}]}}`
	r := Validate(mustParse(t, raw), testSchema())
	if len(findingsContaining(r, "!= node.id")) == 0 {
		t.Errorf("expected map-key/id mismatch finding\n%s", reportString(r))
	}
}

func TestReport_JSONRoundTrip(t *testing.T) {
	r := &Report{Project: "p", Findings: []Finding{{Severity: Error, Message: "boom"}}}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var back Report
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !back.HasErrors() {
		t.Error("round-trip lost error")
	}
}

func reportString(r *Report) string {
	var b strings.Builder
	for _, f := range r.Findings {
		b.WriteString(f.String())
		b.WriteString("\n")
	}
	return b.String()
}
