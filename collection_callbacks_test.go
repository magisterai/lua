package lua

import (
	"errors"
	"fmt"
	"testing"
)

func TestCallbackRootsAreCharged(test *testing.T) {
	state := limitedState(test, 256<<10)
	_, inner := compileTestSource(test, state, `return "text", 1, "more", 2.5`)
	retainTestValue(test, state, inner)
	var growth, failure error
	loops := 3
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		before, _ := call.State().MemoryUsage()
		roots := len(call.thread.hostRoots)
		for range loops {
			if _, err := call.Call(inner, nil, nil); err != nil {
				failure = err
				return 0, err
			}
		}
		after, _ := call.State().MemoryUsage()
		rooted := len(call.thread.hostRoots) - roots
		if rooted != 2*loops || after-before < uint64(rooted*valueBytes) {
			growth = fmt.Errorf("%d roots charged %d bytes", rooted, after-before)
		}
		return 0, nil
	})
	if err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, `work()`, map[string]Value{"work": host})
	if _, err := state.Call(function, nil, nil); err != nil || growth != nil {
		test.Fatal(err, growth)
	}
	collectTestState(test, state)
	settled, _ := state.MemoryUsage()
	if _, err := state.Call(function, nil, nil); err != nil {
		test.Fatal(err)
	}
	collectTestState(test, state)
	if used, _ := state.MemoryUsage(); used != settled {
		test.Fatalf("%d bytes charged after the callback returned, want %d", used, settled)
	}
	// every result is held until the callback returns, so enough of them reach the limit.
	loops = 1 << 20
	_, err = state.Call(function, nil, nil)
	if !errors.Is(err, ErrMemoryLimit) || !errors.Is(failure, ErrMemoryLimit) {
		test.Fatalf("errors %v and %v, want the memory limit", err, failure)
	}
	collectTestState(test, state)
	if used, _ := state.MemoryUsage(); used != settled {
		test.Fatalf("%d bytes charged after the failed callback, want %d", used, settled)
	}
}

func TestCallbackRootsAreReleasedOnReturn(test *testing.T) {
	state := newTestState(test)
	_, inner := compileTestSource(test, state, `return {}, "text"`)
	retainTestValue(test, state, inner)
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		for range 50 {
			if _, err := call.State().NewTable(0); err != nil {
				return 0, err
			}
			if _, err := call.Call(inner, nil, nil); err != nil {
				return 0, err
			}
		}
		if len(call.thread.hostRoots) < 150 {
			return 0, errors.New("values the callback holds are not rooted")
		}
		return 0, errors.New("failed on purpose")
	})
	if err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, `local caught = 0
		for index = 1, 10 do if not pcall(work) then caught = caught + 1 end end
		return caught`, map[string]Value{"work": host})
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(10)}, err)
	if len(state.thread.hostRoots) != 0 {
		test.Fatalf("%d callback roots outlived their callbacks", len(state.thread.hostRoots))
	}
	before := state.Objects().Tables
	collectTestState(test, state)
	if released := before - state.Objects().Tables; released < 500 {
		test.Fatalf("released %d tables, want the 1000 the callbacks discarded", released)
	}
}

// an explicit collection inside a callback replaces whatever automatic cycle was under way and
// must keep everything the interrupted lua frames and the callback still use.
func TestExplicitCollectionInsideACallback(test *testing.T) {
	state := newTestState(test)
	state.collection.stress = true
	collections := 0
	host, err := state.NewHostFunction(func(call CallContext) (int, error) {
		held, err := call.State().NewTable(0)
		if err != nil {
			return 0, err
		}
		if _, err := call.State().Collect(); err != nil {
			return 0, err
		}
		collections++
		if call.State().collection.phase != collectionPaused {
			return 0, errors.New("an explicit collection left a cycle in progress")
		}
		return 1, call.SetResult(0, held)
	})
	if err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, `local kept, total = {}, 0
		for index = 1, 200 do
			local item = {value = index, name = "n" .. index}
			local fresh = collect()
			fresh.item = item
			kept[index % 10 + 1] = fresh
			total = total + #kept[index % 10 + 1].item.name
		end
		for _, entry in ipairs(kept) do total = total + entry.item.value end
		return total`, map[string]Value{"collect": host})
	values, err := state.Call(function, nil, nil)
	names := 9*2 + 90*3 + 101*4
	requireResults(test, values, []Value{Integer(int64(names + (191+200)*10/2))}, err)
	if collections != 200 {
		test.Fatalf("%d collections, want 200", collections)
	}
	verifyHeap(test, state)
}
