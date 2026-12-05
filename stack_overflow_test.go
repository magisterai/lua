package lua

import (
	"errors"
	"testing"
)

// an overflow nothing catches still reaches the host as the frame limit, and leaves neither
// frames nor the storage of the deep stack behind.
func TestUncaughtOverflowReachesTheHost(test *testing.T) {
	state := newTestState(test)
	function := compileControlSource(test, state, `local function f() return 1 + f() end; return f()`, nil)
	collectTestState(test, state)
	before, _ := state.MemoryUsage()
	for range 3 {
		_, err := state.Call(function, nil, nil)
		var failure *Error
		if !errors.Is(err, ErrFrameLimit) || !errors.As(err, &failure) {
			test.Fatalf("error %v, want the frame limit as a lua error", err)
		}
		value, _ := failure.Value()
		if message, _ := state.Text(value); message != "control.lua:1: stack overflow" {
			test.Fatalf("message %q", message)
		}
		failure.Close()
		thread := &state.thread
		if len(thread.frames) != 0 || thread.overflowing || thread.swollen || thread.protectedDepth != 0 ||
			thread.frameLimit != 200_000 || cap(thread.stack) != 0 {
			test.Fatalf("state after overflow: %d frames, limit %d, stack %d", len(thread.frames),
				thread.frameLimit, cap(thread.stack))
		}
		collectTestState(test, state)
		if used, _ := state.MemoryUsage(); used != before {
			test.Fatalf("%d bytes charged after an overflow; %d before", used, before)
		}
	}
}

// the limit a host sets is the depth a program reaches, and catching the overflow gives the
// whole depth back.
func TestOverflowHonoursTheFrameLimit(test *testing.T) {
	state := newTestState(test)
	if err := state.SetLimits(10_000_000, 500); err != nil {
		test.Fatal(err)
	}
	function := librarySource(test, state, `local depth, deepest = 0, {}
		local function f() depth = depth + 1; return 1 + f() end
		for round = 1, 3 do depth = 0; local ok, message = pcall(f); deepest[round] = depth end
		local inside
		local ok = xpcall(f, function()
			depth = 0; pcall(f); inside = depth
			return coroutine.wrap(function() depth = 0; pcall(f); return depth end)()
		end)
		xpcall(f, function(message) return message end)
		depth = 0; pcall(f)
		local after = depth
		return deepest[1], deepest[2], deepest[3], inside, select(2, xpcall(f, function()
			return coroutine.wrap(function() depth = 0; pcall(f); return depth end)() end)), after`)
	values, err := state.Call(function, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	// the chunk and pcall hold two frames, and a host call is refused one frame early.
	if values[0] != Integer(498) || values[1] != values[0] || values[2] != values[0] {
		test.Fatalf("depths %v, want 498 each time", values[:3])
	}
	// a handler runs where the overflow happened, on top of the full stack, so the headroom is
	// all it has: the handler and pcall hold two frames of it. a coroutine made there gets the
	// configured limit.
	if values[3] != Integer(overflowFrames-2) || values[4] != values[0] {
		test.Fatalf("depth %v inside a handler and %v in a coroutine made by one", values[3], values[4])
	}
	if values[5] != values[0] {
		test.Fatalf("depth %v after a handler returned, want %v", values[5], values[0])
	}
	if state.thread.frameLimit != 500 {
		test.Fatalf("frame limit left at %d", state.thread.frameLimit)
	}
}

// nested host callbacks nest go calls. running out of them is an error a program can catch.
func TestHostCallLimitIsCatchable(test *testing.T) {
	state := newTestState(test)
	function := librarySource(test, state, `local depth = 0
		local function f() depth = depth + 1; return (string.gsub("a", ".", f)) end
		local ok, message = pcall(f)
		local again = pcall(f)
		return ok, message, depth, again, pcall(string.rep, "x", 3)`)
	values, err := state.Call(function, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	message, _ := state.Text(values[1])
	if values[0].Truth() || message != "C stack overflow" || values[3].Truth() || !values[4].Truth() {
		test.Fatalf("got %v %q, then %v %v", values[0].Truth(), message, values[3].Truth(), values[4].Truth())
	}
	if values[2] != Integer(2*(maximumHostCalls+1)) || state.thread.hostDepth != 0 {
		test.Fatalf("depth %v, host depth left at %d", values[2], state.thread.hostDepth)
	}
	// finalizers nest the same way, and one that cannot run is a warning. a __close handler that
	// runs while an error unwinds is a frame, not a call from go: handlers that nest without end
	// run out of frames, as in the reference. neither stops the call.
	nested := librarySource(test, state, `local function nest(depth)
			local guard <close> = setmetatable({}, {__close = function() nest(depth + 1) end})
			error("unwind", 0)
		end
		local ok, message = pcall(nest, 1)
		local finalized = 0
		local function f()
			setmetatable({}, {__gc = function() finalized = finalized + 1 end})
			collectgarbage()
			return (string.gsub("a", ".", f))
		end
		return ok, message, pcall(f), finalized`)
	values, err = state.Call(nested, nil, nil)
	if err != nil {
		test.Fatalf("a handler that could not nest stopped the call: %v", err)
	}
	message, _ = state.Text(values[1])
	if values[0].Truth() || message != "stack overflow" || values[2].Truth() {
		test.Fatalf("got %v %q, then %v", values[0].Truth(), message, values[2].Truth())
	}
	if finalized := int64(values[3].payload); finalized < maximumHostCalls-1 || state.thread.hostDepth != 0 {
		test.Fatalf("%d finalizers ran; host depth left at %d", finalized, state.thread.hostDepth)
	}
}

// handlers that run while the stack is full have the headroom and no more. running out of it
// is an error like any other, wherever it happens: in a handler, in entering one, in closing.
func TestOverflowInsideTheHeadroom(test *testing.T) {
	state := newTestState(test)
	if err := state.SetLimits(100_000_000, 500); err != nil {
		test.Fatal(err)
	}
	// the frame that fills the headroom is xpcall's own in one of the two, and then there is no
	// room for its message handler either.
	function := librarySource(test, state, `local protected, shifted, closing
		local function r() return xpcall(r, function(message) return message end) end
		local function d() local guard <close> = setmetatable({}, {__close = function() end})
			return 1 + d() end
		local function f(n)
			local guard <close> = setmetatable({}, {__close = function()
				if protected then return end
				protected = select(-1, r())
				shifted = (function() return (select(-1, r())) end)()
				closing = select(2, pcall(d))
			end})
			return 1 + f(n + 1)
		end
		local ok, message = pcall(f, 1)
		return ok, message, protected, shifted, closing`)
	values, err := state.Call(function, nil, nil)
	if err != nil {
		test.Fatalf("running out of headroom stopped the call: %v", err)
	}
	var texts [4]string
	for index := range texts {
		texts[index], _ = state.Text(values[index+1])
	}
	if values[0].Truth() || texts[0] != "library.lua:6: stack overflow" || texts[1] != "error in error handling" ||
		texts[2] != texts[1] || texts[3] != texts[1] {
		test.Fatalf("got %v %q, in the headroom %q, %q and %q", values[0].Truth(), texts[0], texts[1], texts[2],
			texts[3])
	}
	if thread := &state.thread; thread.frameLimit != 500 || thread.protectedDepth != 0 || thread.hostDepth != 0 {
		test.Fatalf("limit %d, protected %d, host %d left behind", thread.frameLimit, thread.protectedDepth,
			thread.hostDepth)
	}
}

// the count of protected calls has to come back exactly however a call ends.
func TestProtectedDepthIsRestored(test *testing.T) {
	state := newTestState(test)
	function := librarySource(test, state, `local function fail() error("x") end
		local function nest(n) if n == 0 then return 1 end return select(2, pcall(nest, n - 1)) end
		for round = 1, 300 do
			pcall(fail); xpcall(fail, function(m) return m end); xpcall(fail, fail); pcall(pcall, fail)
			pcall(nest, 50); pcall(1); xpcall(1, type)
			pcall(string.gsub, "a", ".", function() pcall(fail); error("y") end)
			local co = coroutine.wrap(function() pcall(coroutine.yield); xpcall(fail, fail); pcall(error) end)
			co(); co()
			coroutine.wrap(function() pcall(pcall, coroutine.yield) end)()
			coroutine.close(coroutine.create(function() pcall(coroutine.yield) end))
		end
		return nest(190)`)
	values, err := state.Call(function, nil, nil)
	if err != nil || len(values) != 1 || values[0] != Integer(1) {
		test.Fatalf("got %v: %v", values, err)
	}
	if state.thread.protectedDepth != 0 {
		test.Fatalf("protected depth left at %d", state.thread.protectedDepth)
	}
	interrupted := librarySource(test, state, `local function nest(n)
			if n == 0 then while true do end end; return pcall(nest, n - 1) end
		return nest(100)`)
	if _, err := state.Call(interrupted, nil, nil); !errors.Is(err, ErrInstructionLimit) {
		test.Fatalf("error %v, want the instruction limit", err)
	}
	if state.thread.protectedDepth != 0 {
		test.Fatalf("protected depth left at %d by an interrupted call", state.thread.protectedDepth)
	}
}

// frames with many registers reach the limit on the stack's size long before the frame limit.
func TestOverflowBoundsTheStackOfLargeFrames(test *testing.T) {
	state := newTestState(test)
	if err := state.SetLimits(1<<40, 50_000_000); err != nil {
		test.Fatal(err)
	}
	locals := "local a1"
	for index := 2; index <= 150; index++ {
		locals += ", a" + string(rune('0'+index/100)) + string(rune('0'+index/10%10)) + string(rune('0'+index%10))
	}
	function := librarySource(test, state, `local depth = 0
		local function f() depth = depth + 1; `+locals+`; return 1 + f() end
		local ok, message = pcall(f)
		local first = depth
		local handled = select(2, xpcall(f, function(message) return (pcall(f)) end))
		local closed = 0
		local function g() local guard <close> = setmetatable({}, {__close = function()
				pcall(error); closed = closed + 1 end})
			`+locals+`; return 1 + g() end
		depth = 0
		local guarded, guardedMessage = pcall(function() depth = 1; return g() end)
		local t = table.create(300000, 0)
		for index = 1, 300000 do t[index] = index end
		local function h(n) `+locals+`; if n == 0 then return select("#", table.unpack(t)) end; return (h(n - 1)) end
		local unpacked, unpackedMessage = pcall(h, first - 1500)
		return ok, message, first, handled, pcall(f), guardedMessage, closed, unpacked, unpackedMessage`)
	values, err := state.Call(function, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	message, _ := state.Text(values[1])
	if values[0].Truth() || message != "library.lua:2: stack overflow" || values[3].Truth() || values[4].Truth() {
		test.Fatalf("got %v %q, then %v %v", values[0].Truth(), message, values[3].Truth(), values[4].Truth())
	}
	if depth := int64(values[2].payload); depth < 10_000 || depth*150 > 2*maximumStackValues {
		test.Fatalf("overflow at depth %d", depth)
	}
	guarded, _ := state.Text(values[5])
	if guarded != "library.lua:9: stack overflow" || int64(values[6].payload) < 10_000 {
		test.Fatalf("with a variable to close in each frame: %q after %v handlers", guarded, values[6])
	}
	// a library function whose own results do not fit reports it too.
	if unpacked, _ := state.Text(values[8]); values[7].Truth() || unpacked != "stack overflow" {
		test.Fatalf("unpacking past the limit: %v %q", values[7].Truth(), unpacked)
	}
	if state.thread.overflowing || cap(state.thread.stack) != 0 {
		test.Fatalf("stack of %d values kept after the overflow", cap(state.thread.stack))
	}
}
