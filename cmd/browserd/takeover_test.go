package main

import (
	"net"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/browser"
)

func TestValidateInputEvents(t *testing.T) {
	valid := [][]browser.InputEvent{
		{{Type: "click", X: 10, Y: 20}},
		{{Type: "move", X: 0, Y: 0}},
		{{Type: "scroll", X: 100, Y: 100, DeltaY: -240}},
		{{Type: "text", Text: "user@example.com"}},
		{{Type: "key", Key: "Enter"}},
	}
	for _, events := range valid {
		if err := validateInputEvents(events); err != nil {
			t.Fatalf("valid batch rejected: %v (%+v)", err, events)
		}
	}

	invalid := [][]browser.InputEvent{
		{},
		make([]browser.InputEvent, 33),
		{{Type: "click", X: -1, Y: 10}},
		{{Type: "click", X: 10, Y: 999999}},
		{{Type: "text"}},
		{{Type: "text", Text: string(make([]byte, 4097))}},
		{{Type: "key"}},
		{{Type: "eval", Text: "alert(1)"}},
	}
	for _, events := range invalid {
		if err := validateInputEvents(events); err == nil {
			t.Fatalf("invalid batch accepted: %+v", events)
		}
	}
}

// A taken-over session must not be reaped by the idle sweep: the operator may be
// reading a page for minutes, and closing the session would drop their login.
func TestIdleSweepSparesTakenOverSession(t *testing.T) {
	session := testSession(t, "task:profile")
	session.takeover = true
	session.takeoverUntil = nowPlusMinutes(5)
	sessions = map[string]*browserSession{session.key: session}
	defer func() { sessions = map[string]*browserSession{} }()
	closeIdleSessions()
	if _, ok := sessions[session.key]; !ok {
		t.Fatal("taken-over session was closed by the idle sweep")
	}

	session.takeover = false
	closeIdleSessions()
	if _, ok := sessions[session.key]; ok {
		t.Fatal("idle session should be closed once takeover ends")
	}
}

// testSession builds the minimum a session needs to be closable without a
// browser: a proxy listener and a state object.
func testSession(t *testing.T, key string) *browserSession {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return &browserSession{
		key:      key,
		proxy:    listener,
		state:    &proxyState{},
		stopPage: func() {}, stopAllocator: func() {},
	}
}

func TestHoldingExpiresOnItsOwn(t *testing.T) {
	session := &browserSession{takeover: true, takeoverUntil: nowPlusMinutes(-1)}
	if session.holding() {
		t.Fatal("an expired takeover must not keep holding the session")
	}
	session.takeoverUntil = nowPlusMinutes(1)
	if !session.holding() {
		t.Fatal("an active takeover must hold the session")
	}
}

func nowPlusMinutes(minutes int) time.Time {
	return time.Now().Add(time.Duration(minutes) * time.Minute)
}
