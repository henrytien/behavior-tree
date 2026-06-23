package validate

import (
	"os"
	"testing"

	"github.com/henrytien/behavior-tree/schema"
)

// loadRealSchema loads the committed nodes.schema.json (one level up from this
// package). Returns nil if it is absent so the test can skip gracefully.
func loadRealSchema(t *testing.T) *schema.File {
	t.Helper()
	raw, err := os.ReadFile("../nodes.schema.json")
	if err != nil {
		t.Skipf("nodes.schema.json not present: %v", err)
	}
	sch, err := LoadSchema(raw)
	if err != nil {
		t.Fatalf("LoadSchema: %v", err)
	}
	return sch
}

func TestKnownBadFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/known_bad.b3")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	r := Validate(p, loadRealSchema(t))

	if !r.HasErrors() {
		t.Fatalf("known-bad fixture should produce errors, got none:\n%s", reportString(r))
	}

	// Every planted defect must be caught.
	wantSubs := []string{
		"selectedTree no-such-tree does not resolve",
		"root missing-root does not resolve",
		"ghost-child does not resolve",
		"decorators take a single child",
		"leaf) must not have children",
		"milliseconds: expected an int",
		"bogus_param: unknown property",
		"!= node.id",
		"illegal category \"weird-category\"",
		"does-not-exist-tree-id does not resolve to any tree",
	}
	for _, sub := range wantSubs {
		if len(findingsContaining(r, sub)) == 0 {
			t.Errorf("known-bad fixture: missing expected finding %q\n%s", sub, reportString(r))
		}
	}
}
