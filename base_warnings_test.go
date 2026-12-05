package lua

import (
	"errors"
	"slices"
	"testing"
)

func TestWarnDeliversToTheHostHandler(test *testing.T) {
	state := newTestState(test)
	source := `warn("first"); warn("two ", "pieces ", 3, " ", 2.5)
		warn("@off"); warn("lost"); warn("@bogus"); warn("@on"); warn("back")
		warn("@", "on"); warn("a", "@off"); warn(""); warn("@unknown")
		return select("#", warn("x")), (select(2, pcall(warn))), (select(2, pcall(warn, "a", {}))),
			select(2, pcall(warn, nil))`
	// without a handler nothing is delivered, and the arguments are still checked.
	values, err := runBaseSource(test, state, source)
	if err != nil || len(values) != 4 || values[0] != Integer(0) {
		test.Fatalf("got %v: %v", values, err)
	}
	requireText(test, state, values[1], "bad argument #1 to 'warn' (string expected, got no value)")
	requireText(test, state, values[2], "bad argument #2 to 'warn' (string expected, got table)")
	requireText(test, state, values[3], "bad argument #1 to 'warn' (string expected, got nil)")
	var received []string
	state.SetWarningHandler(func(message string) { received = append(received, message) })
	if _, err := runBaseSource(test, state, source); err != nil {
		test.Fatal(err)
	}
	expected := []string{"first", "two pieces 3 2.5", "back", "@on", "a@off", "", "x"}
	if !slices.Equal(received, expected) {
		test.Fatalf("received %q, want %q", received, expected)
	}
	// a script that turned warnings off leaves them off for the next call; the host turns
	// them back on by setting the handler.
	received = nil
	if _, err := runBaseSource(test, state, `warn("@off")`); err != nil {
		test.Fatal(err)
	}
	if _, err := runBaseSource(test, state, `warn("still off")`); err != nil || len(received) != 0 {
		test.Fatalf("received %q after @off: %v", received, err)
	}
	state.SetWarningHandler(nil)
	if _, err := runBaseSource(test, state, `warn("@on"); warn("nobody listens")`); err != nil {
		test.Fatal(err)
	}
}

// a warning is built in the host's memory, so its size counts against both limits.
func TestWarnIsBounded(test *testing.T) {
	state := limitedState(test, 1<<20)
	delivered := 0
	state.SetWarningHandler(func(message string) { delivered += len(message) })
	function := librarySource(test, state, `local piece = string.rep("x", 100000)
		warn(piece, piece)
		warn(piece, piece, piece, piece, piece, piece, piece, piece, piece, piece, piece, piece)`)
	if _, err := state.Call(function, nil, nil); !errors.Is(err, ErrMemoryLimit) || delivered != 200000 {
		test.Fatalf("error %v after %d bytes delivered, want the memory limit after 200000", err, delivered)
	}
	state = newTestState(test)
	if err := state.SetLimits(10_000, 100); err != nil {
		test.Fatal(err)
	}
	delivered = 0
	state.SetWarningHandler(func(message string) { delivered += len(message) })
	function = librarySource(test, state, `local piece = string.rep("x", 1000)
		while true do warn(piece, piece, piece, piece, piece, piece, piece, piece) end`)
	if _, err := state.Call(function, nil, nil); !errors.Is(err, ErrInstructionLimit) {
		test.Fatalf("error %v, want the instruction limit", err)
	}
	if delivered == 0 || delivered > 1_000_000 {
		test.Fatalf("%d bytes of warnings for a budget of 10,000 instructions", delivered)
	}
}

// an error in a finalizer is a warning, in the words of the reference, whether the collection
// was asked for or came of itself. a host that reads CollectionStats still finds it there.
func TestAnErrorInAFinalizerIsAWarning(test *testing.T) {
	state := newTestState(test)
	var received []string
	state.SetWarningHandler(func(message string) { received = append(received, message) })
	if _, err := runBaseSource(test, state, `setmetatable({}, {__gc = function() error("boom") end})
		collectgarbage()
		setmetatable({}, {__gc = function() error({}) end})
		collectgarbage()
		setmetatable({}, {__gc = function() error("plain", 0) end})
		collectgarbage()
		setmetatable({}, {__gc = function() error(42) end})
		collectgarbage()
		warn("@off")
		setmetatable({}, {__gc = function() error("quiet") end})
		collectgarbage()
		warn("@on")
		-- garbage enough for a cycle of the collector's own.
		setmetatable({}, {__gc = function() error("automatic", 0) end})
		for round = 1, 20000 do local garbage = {round} end`); err != nil {
		test.Fatal(err)
	}
	expected := []string{
		"error in __gc (control.lua:1: boom)", "error in __gc (error object is not a string)", "error in __gc (plain)",
		"error in __gc (error object is not a string)", "error in __gc (automatic)",
	}
	if !slices.Equal(received, expected) {
		test.Fatalf("received %q, want %q", received, expected)
	}
}
