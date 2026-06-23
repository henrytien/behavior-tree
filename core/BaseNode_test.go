package core

import (
	. "github.com/henrytien/behavior-tree/config"
	"testing"
)

// TestBaseNode_SetTitle_DoesNotClobberName guards the [E] fix: SetTitle used to
// assign this.name, so setting a title silently renamed the node (breaking the
// registry lookup that keys on name). Title and name must be independent.
func TestBaseNode_SetTitle_DoesNotClobberName(t *testing.T) {
	n := &BaseNode{}
	n.Initialize(&BTNodeCfg{Id: "id1", Name: "Wait", Title: "Initial"})

	n.SetTitle("Wait 1000ms")

	if got := n.GetName(); got != "Wait" {
		t.Fatalf("GetName() = %q after SetTitle, want unchanged %q", got, "Wait")
	}
	if got := n.GetTitle(); got != "Wait 1000ms" {
		t.Fatalf("GetTitle() = %q, want %q", got, "Wait 1000ms")
	}

	n.SetName("Renamed")
	if got := n.GetTitle(); got != "Wait 1000ms" {
		t.Fatalf("SetName clobbered title: GetTitle() = %q", got)
	}
	if got := n.GetName(); got != "Renamed" {
		t.Fatalf("GetName() = %q, want Renamed", got)
	}
}
