package debug

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	bt "github.com/henrytien/behavior-tree"
)

// newTestServer starts a WSServer behind httptest with a fast flush interval so
// tests don't wait 100ms per frame. Returns the server, the ws:// URL, and a
// cleanup func.
func newTestServer(t *testing.T) (*WSServer, string, func()) {
	t.Helper()
	s := newServer(5 * time.Millisecond)
	go s.flushLoop()

	mux := http.NewServeMux()
	mux.HandleFunc("/debug", s.handleWS)
	hs := httptest.NewServer(mux)

	url := "ws" + strings.TrimPrefix(hs.URL, "http") + "/debug"
	cleanup := func() {
		_ = s.Close()
		hs.Close()
	}
	return s, url, cleanup
}

// readJSON reads one message and unmarshals it into a generic map, failing the
// test on timeout or error.
func readJSON(t *testing.T, c *websocket.Conn) map[string]any {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	_, data, err := c.ReadMessage()
	if err != nil {
		t.Fatalf("read message: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal %q: %v", data, err)
	}
	return m
}

func TestWSServer_HelloOnConnect(t *testing.T) {
	s, url, cleanup := newTestServer(t)
	defer cleanup()

	// Establish a tree id before connecting.
	s.OnTickStart("tree-1")

	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	msg := readJSON(t, c)
	if msg["type"] != "hello" {
		t.Fatalf("first message type = %v, want hello", msg["type"])
	}
	if msg["treeId"] != "tree-1" {
		t.Fatalf("hello treeId = %v, want tree-1", msg["treeId"])
	}
}

func TestWSServer_RejectsCrossSiteBrowserOrigins(t *testing.T) {
	s := newServer(5 * time.Millisecond)
	tests := []struct {
		name   string
		origin string
		host   string
		want   bool
	}{
		{name: "no browser origin", host: "127.0.0.1:6112", want: true},
		{name: "sandboxed null origin", origin: "null", host: "127.0.0.1:6112", want: false},
		{name: "localhost editor", origin: "http://localhost:8001", host: "localhost:6112", want: true},
		{name: "loopback editor", origin: "http://127.0.0.1:8001", host: "127.0.0.1:6112", want: true},
		{name: "same non-loopback host", origin: "https://debug.internal:8001", host: "debug.internal:6112", want: false},
		{name: "loopback origin to non-loopback host", origin: "http://127.0.0.1:8001", host: "debug.internal:6112", want: false},
		{name: "unrelated website", origin: "https://evil.example", host: "127.0.0.1:6112", want: false},
		{name: "malformed origin", origin: "://broken", host: "127.0.0.1:6112", want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "http://"+test.host+"/debug", nil)
			request.Host = test.host
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			if got := s.upgrader.CheckOrigin(request); got != test.want {
				t.Fatalf("CheckOrigin(%q, host %q) = %v, want %v", test.origin, test.host, got, test.want)
			}
		})
	}
}

func TestPackagedEditorOriginsRequireLoopbackListener(t *testing.T) {
	tests := []struct {
		name       string
		listenAddr string
		want       bool
	}{
		{name: "IPv4 loopback", listenAddr: "127.0.0.1:6112", want: true},
		{name: "IPv6 loopback", listenAddr: "[::1]:6112", want: true},
		{name: "localhost", listenAddr: "localhost:6112", want: true},
		{name: "IPv4 wildcard", listenAddr: "0.0.0.0:6112", want: false},
		{name: "empty wildcard", listenAddr: ":6112", want: false},
		{name: "non-loopback host", listenAddr: "debug.internal:6112", want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:6112/debug", nil)
			request.Host = "127.0.0.1:6112"
			request.Header.Set("Origin", "null")
			if got := debugOriginAllowedForListener(test.listenAddr)(request); got != test.want {
				t.Fatalf("CheckOrigin on listener %q = %v, want %v", test.listenAddr, got, test.want)
			}
		})
	}
}

func TestWSServer_StreamsStatusChanges(t *testing.T) {
	s, url, cleanup := newTestServer(t)
	defer cleanup()
	s.OnTickStart("tree-1")

	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	// Consume the hello frame.
	if msg := readJSON(t, c); msg["type"] != "hello" {
		t.Fatalf("expected hello, got %v", msg["type"])
	}

	// Report a status change; it should arrive as a coalesced tick frame.
	s.OnNodeStatus("tree-1", "node-a", bt.RUNNING)

	msg := readJSON(t, c)
	if msg["type"] != "tick" {
		t.Fatalf("message type = %v, want tick", msg["type"])
	}
	nodes, ok := msg["nodes"].(map[string]any)
	if !ok {
		t.Fatalf("nodes field missing or wrong type: %v", msg["nodes"])
	}
	if nodes["node-a"] != "running" {
		t.Fatalf("node-a = %v, want running", nodes["node-a"])
	}
}

func TestWSServer_OnlySendsChangedNodes(t *testing.T) {
	s, url, cleanup := newTestServer(t)
	defer cleanup()
	s.OnTickStart("tree-1")

	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	readJSON(t, c) // hello

	// First change for node-a.
	s.OnNodeStatus("tree-1", "node-a", bt.RUNNING)
	if nodes := readJSON(t, c)["nodes"].(map[string]any); nodes["node-a"] != "running" {
		t.Fatalf("first frame node-a = %v, want running", nodes["node-a"])
	}

	// Reporting the SAME status must not produce a frame; a new status for a
	// different node must. We report node-a=running again (no change) and
	// node-b=success (change) — the next frame should contain only node-b.
	s.OnNodeStatus("tree-1", "node-a", bt.RUNNING)
	s.OnNodeStatus("tree-1", "node-b", bt.SUCCESS)

	nodes := readJSON(t, c)["nodes"].(map[string]any)
	if _, present := nodes["node-a"]; present {
		t.Fatalf("unchanged node-a should not be resent, got %v", nodes)
	}
	if nodes["node-b"] != "success" {
		t.Fatalf("node-b = %v, want success", nodes["node-b"])
	}
}

func TestWSServer_SeqIncreases(t *testing.T) {
	s, url, cleanup := newTestServer(t)
	defer cleanup()
	s.OnTickStart("tree-1")

	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	readJSON(t, c) // hello

	s.OnNodeStatus("tree-1", "n", bt.RUNNING)
	first := readJSON(t, c)
	s.OnNodeStatus("tree-1", "n", bt.SUCCESS)
	second := readJSON(t, c)

	seq1 := first["seq"].(float64)
	seq2 := second["seq"].(float64)
	if seq2 <= seq1 {
		t.Fatalf("seq did not increase: %v then %v", seq1, seq2)
	}
}

func TestWSServer_PublishBlackboard(t *testing.T) {
	s, url, cleanup := newTestServer(t)
	defer cleanup()
	s.OnTickStart("tree-1")

	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	readJSON(t, c) // hello

	s.PublishBlackboard(map[string]interface{}{"ticks": 7, "phase": "B"})

	msg := readJSON(t, c)
	if msg["type"] != "blackboard" {
		t.Fatalf("message type = %v, want blackboard", msg["type"])
	}
	data, ok := msg["data"].(map[string]any)
	if !ok {
		t.Fatalf("data field missing or wrong type: %v", msg["data"])
	}
	if data["phase"] != "B" {
		t.Fatalf("phase = %v, want B", data["phase"])
	}
	if data["ticks"].(float64) != 7 {
		t.Fatalf("ticks = %v, want 7", data["ticks"])
	}
}

func TestWSServer_BreakpointPausesAndContinues(t *testing.T) {
	s, url, cleanup := newTestServer(t)
	defer cleanup()
	s.OnTickStart("tree-1")

	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	readJSON(t, c) // hello

	// Set a breakpoint on node-a via the control channel.
	if err := c.WriteJSON(map[string]string{"type": "setBreakpoint", "nodeId": "node-a"}); err != nil {
		t.Fatalf("write setBreakpoint: %v", err)
	}
	// Give the server a moment to register it before the tick enters the node.
	waitFor(t, func() bool {
		s.bpMu.Lock()
		defer s.bpMu.Unlock()
		return s.breakpoints["node-a"]
	})

	// Simulate the tick goroutine entering node-a — this must block.
	entered := make(chan struct{})
	returned := make(chan struct{})
	go func() {
		close(entered)
		s.OnNodeEnter("tree-1", "node-a")
		close(returned)
	}()
	<-entered

	// The editor should receive a 'paused' message naming the node.
	msg := readUntilType(t, c, "paused")
	if msg["nodeId"] != "node-a" {
		t.Fatalf("paused nodeId = %v, want node-a", msg["nodeId"])
	}

	// OnNodeEnter must still be blocked.
	select {
	case <-returned:
		t.Fatal("OnNodeEnter returned before continue")
	default:
	}

	// Continue — the tick goroutine should unblock and the editor see 'resumed'.
	if err := c.WriteJSON(map[string]string{"type": "continue"}); err != nil {
		t.Fatalf("write continue: %v", err)
	}
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("OnNodeEnter did not return after continue")
	}
	readUntilType(t, c, "resumed")
}

func TestWSServer_StepWhileRunningPausesNextNode(t *testing.T) {
	s, url, cleanup := newTestServer(t)
	defer cleanup()
	s.OnTickStart("tree-1")

	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	readJSON(t, c) // hello

	// No breakpoint set. Issuing "step" while running must arm stepping so the
	// next node entered pauses.
	if err := c.WriteJSON(map[string]string{"type": "step"}); err != nil {
		t.Fatalf("write step: %v", err)
	}
	waitFor(t, func() bool {
		s.bpMu.Lock()
		defer s.bpMu.Unlock()
		return s.stepping
	})

	returned := make(chan struct{})
	go func() {
		s.OnNodeEnter("tree-1", "next-node")
		close(returned)
	}()

	msg := readUntilType(t, c, "paused")
	if msg["nodeId"] != "next-node" {
		t.Fatalf("paused nodeId = %v, want next-node", msg["nodeId"])
	}
	select {
	case <-returned:
		t.Fatal("OnNodeEnter returned before continue")
	default:
	}

	if err := c.WriteJSON(map[string]string{"type": "continue"}); err != nil {
		t.Fatalf("write continue: %v", err)
	}
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("OnNodeEnter did not return after continue")
	}
}

func TestWSServer_NoBreakpointDoesNotBlock(t *testing.T) {
	s, _, cleanup := newTestServer(t)
	defer cleanup()
	s.OnTickStart("tree-1")

	// With no breakpoint set, OnNodeEnter must return immediately.
	done := make(chan struct{})
	go func() {
		s.OnNodeEnter("tree-1", "anything")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("OnNodeEnter blocked with no breakpoint set")
	}
}

// waitFor polls cond up to ~1s, failing the test if it never becomes true.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

// readUntilType reads frames until one of the given type arrives.
func readUntilType(t *testing.T, c *websocket.Conn, typ string) map[string]any {
	t.Helper()
	for i := 0; i < 20; i++ {
		m := readJSON(t, c)
		if m["type"] == typ {
			return m
		}
	}
	t.Fatalf("did not receive a %q frame", typ)
	return nil
}

func TestWSServer_WaitForClient(t *testing.T) {
	s, url, cleanup := newTestServer(t)
	defer cleanup()

	// Times out when no client connects.
	if s.WaitForClient(50 * time.Millisecond) {
		t.Fatal("WaitForClient returned true with no client connected")
	}

	// Returns true once a client connects.
	done := make(chan bool, 1)
	go func() { done <- s.WaitForClient(2 * time.Second) }()

	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	select {
	case ok := <-done:
		if !ok {
			t.Fatal("WaitForClient returned false after a client connected")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("WaitForClient did not return after a client connected")
	}
}

func TestNewWSServerCheckedReturnsPortBindingError(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy port: %v", err)
	}
	defer occupied.Close()

	server, err := NewWSServerChecked(occupied.Addr().String())
	if err == nil {
		if server != nil {
			_ = server.Close()
		}
		t.Fatal("NewWSServerChecked succeeded on an occupied port")
	}
	if server != nil {
		t.Fatalf("server = %#v, want nil after binding failure", server)
	}
}

func TestNewWSServerCheckedListensBeforeReturning(t *testing.T) {
	server, err := NewWSServerChecked("127.0.0.1:0")
	if err != nil {
		t.Fatalf("NewWSServerChecked: %v", err)
	}
	defer server.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws://"+server.Addr()+"/debug", nil)
	if err != nil {
		t.Fatalf("dial checked server: %v", err)
	}
	defer conn.Close()
	if got := readJSON(t, conn)["type"]; got != "hello" {
		t.Fatalf("first message type = %v, want hello", got)
	}
}

func TestNewWSServerCheckedAllowsPackagedEditorOriginsOnLoopback(t *testing.T) {
	server, err := NewWSServerChecked("127.0.0.1:0")
	if err != nil {
		t.Fatalf("NewWSServerChecked: %v", err)
	}
	defer server.Close()

	for _, origin := range []string{"null", "file://"} {
		t.Run(origin, func(t *testing.T) {
			header := http.Header{}
			header.Set("Origin", origin)
			conn, response, err := websocket.DefaultDialer.Dial("ws://"+server.Addr()+"/debug", header)
			if err != nil {
				if response != nil && response.Body != nil {
					_ = response.Body.Close()
				}
				t.Fatalf("dial packaged editor origin %q: %v", origin, err)
			}
			defer conn.Close()
			if got := readJSON(t, conn)["type"]; got != "hello" {
				t.Fatalf("first message type = %v, want hello", got)
			}
		})
	}
}

func TestNewWSServerCheckedRejectsNonLoopbackBrowserOrigin(t *testing.T) {
	server, err := NewWSServerChecked("127.0.0.1:0")
	if err != nil {
		t.Fatalf("NewWSServerChecked: %v", err)
	}
	defer server.Close()

	header := http.Header{}
	header.Set("Origin", "https://evil.example")
	conn, response, err := websocket.DefaultDialer.Dial("ws://"+server.Addr()+"/debug", header)
	if conn != nil {
		_ = conn.Close()
	}
	if response != nil && response.Body != nil {
		defer response.Body.Close()
	}
	if err == nil {
		t.Fatal("non-loopback browser origin unexpectedly connected")
	}
	if response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("handshake response = %#v, want HTTP %d", response, http.StatusForbidden)
	}
}

func TestWSServer_WaitForClientContextReturnsOnCancellation(t *testing.T) {
	server := newServer(time.Hour)
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool, 1)
	go func() { done <- server.WaitForClientContext(ctx) }()

	cancel()
	select {
	case connected := <-done:
		if connected {
			t.Fatal("WaitForClientContext returned true after cancellation")
		}
		if ctx.Err() != context.Canceled {
			t.Fatalf("context error = %v, want context.Canceled", ctx.Err())
		}
	case <-time.After(time.Second):
		t.Fatal("WaitForClientContext did not return after cancellation")
	}
}

func TestStatusString(t *testing.T) {
	cases := map[bt.Status]string{
		bt.SUCCESS: "success",
		bt.FAILURE: "failure",
		bt.RUNNING: "running",
		bt.ERROR:   "error",
	}
	for status, want := range cases {
		if got := statusString(status); got != want {
			t.Fatalf("statusString(%v) = %q, want %q", status, got, want)
		}
	}
}
