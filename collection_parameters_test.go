package lua

import (
	"strconv"
	"testing"
)

// the three parameters of the incremental collector are not only stored: they pace it.
func TestCollectionParametersPaceTheCollector(test *testing.T) {
	state := newTestState(test)
	if cycle := &state.collection; cycle.stepBytes != 9600 || cycle.stepWork != defaultStepWork || cycle.generational {
		test.Fatalf("defaults: a step every %d bytes doing %d slots", cycle.stepBytes, cycle.stepWork)
	}
	collectTestState(test, state)
	if state.collection.threshold != minimumThreshold {
		test.Fatalf("threshold %d for a nearly empty heap, want the floor", state.collection.threshold)
	}
	// enough live data that the floor on the threshold does not hide the pause.
	held := newTestTable(test, state, 0)
	retainTestValue(test, state, held)
	bindings := map[string]Value{"held": held}
	fill := compileControlSource(test, state, `for index = 1, 20000 do held[index] = {index} end`, bindings)
	if _, err := state.Call(fill, nil, nil); err != nil {
		test.Fatal(err)
	}
	for _, pause := range []int64{100, 200, 400} {
		source := `collectgarbage("param", "pause", ` + strconv.FormatInt(pause, 10) + `); collectgarbage()`
		if _, err := state.Call(compileControlSource(test, state, source, bindings), nil, nil); err != nil {
			test.Fatal(err)
		}
		collectTestState(test, state)
		used, _ := state.MemoryUsage()
		want := used * uint64(pause) / 100
		if state.collection.threshold != want || used < minimumThreshold {
			test.Fatalf("pause %d: threshold %d with %d bytes live, want %d", pause, state.collection.threshold, used, want)
		}
	}
	steps := compileControlSource(test, state, `collectgarbage("param", "stepsize", 30000)
		collectgarbage("param", "stepmul", 400)`, bindings)
	if _, err := state.Call(steps, nil, nil); err != nil {
		test.Fatal(err)
	}
	// 30000 is kept as 28800, the nearest value the reference's encoding holds.
	if cycle := &state.collection; cycle.stepBytes != 28800 || cycle.stepWork != 4*28800/8 {
		test.Fatalf("a step every %d bytes doing %d slots", cycle.stepBytes, cycle.stepWork)
	}
	collectTestState(test, state)
	state.step()
	state.step()
	used, _ := state.MemoryUsage()
	if state.collection.phase == collectionPaused || state.collection.threshold != used+28800 {
		test.Fatalf("after a step the next is due at %d with %d bytes charged", state.collection.threshold, used)
	}
	// with a multiplier of zero one step is a whole cycle, from wherever the collector stood.
	whole := compileControlSource(test, state, `collectgarbage("stop"); collectgarbage()
		collectgarbage("step"); collectgarbage("step")
		collectgarbage("param", "stepmul", 0)
		return collectgarbage("step"), collectgarbage("step")`, bindings)
	values, err := state.Call(whole, nil, nil)
	if err != nil || len(values) != 2 || !values[0].Truth() || !values[1].Truth() {
		test.Fatalf("got %v: %v", values, err)
	}
	if state.collection.phase != collectionPaused || state.collection.stepWork != 0 {
		test.Fatalf("phase %d after whole-cycle steps", state.collection.phase)
	}
	verifyHeap(test, state)
}

// a script cannot use the parameters to get past the memory limit: a cycle still starts in
// time however long the pause it asks for.
func TestCollectionParametersRespectTheMemoryLimit(test *testing.T) {
	for _, settings := range []string{
		`collectgarbage("param", "pause", 0x7ffffffe)`,
		`collectgarbage("param", "stepsize", 0x7ffffffe)`,
		`collectgarbage("param", "stepmul", 1)`,
		`collectgarbage("param", "pause", 0); collectgarbage("param", "stepsize", 0)`,
		`collectgarbage("generational")`,
	} {
		state := limitedState(test, 1<<20)
		if err := state.SetLimits(100_000_000, 1000); err != nil {
			test.Fatal(err)
		}
		function := librarySource(test, state, settings+`
			local kept
			for index = 1, 20000 do kept = {index, {}, "garbage " .. index} end
			return kept[1]`)
		values, err := state.Call(function, nil, nil)
		if err != nil || len(values) != 1 || values[0] != Integer(20000) {
			test.Fatalf("%s: got %v: %v", settings, values, err)
		}
		verifyHeap(test, state)
	}
}

// the mode is a name over one collector. a generational step is a whole collection, which is
// what a program can observe of a young one.
func TestGenerationalModeIsAName(test *testing.T) {
	state := newTestState(test)
	function := librarySource(test, state, `local weak = setmetatable({}, {__mode = "v"})
		local finalized = 0
		local function garbage()
			weak[1] = setmetatable({}, {__gc = function() finalized = finalized + 1 end})
		end
		local before = collectgarbage("generational")
		garbage(); local first = collectgarbage("step")
		local cleared = weak[1] == nil
		garbage(); collectgarbage("step", 1)
		return before, first, cleared, finalized, collectgarbage("incremental"), collectgarbage("incremental")`)
	values, err := state.Call(function, nil, nil)
	if err != nil || len(values) != 6 {
		test.Fatalf("got %v: %v", values, err)
	}
	requireText(test, state, values[0], "incremental")
	requireText(test, state, values[4], "generational")
	requireText(test, state, values[5], "incremental")
	if values[1].Truth() || !values[2].Truth() || values[3] != Integer(2) || state.collection.generational {
		test.Fatalf("step %v, cleared %v, finalized %v", values[1].Truth(), values[2].Truth(), values[3])
	}
}

func TestCollectionParameterEncoding(test *testing.T) {
	for percent, expected := range map[uint32]int64{
		0: 0, 1: 1, 20: 20, 50: 50, 70: 68, 100: 100, 250: 250, 200: 200, 9600: 9600, 8192: 8000, 396799: 384000,
		396800: 396800, 1 << 31: 396800,
	} {
		if applied := applyParameter(encodeParameter(percent), 100); applied != expected {
			test.Fatalf("%d%% reads back as %d, want %d", percent, applied, expected)
		}
	}
	if applyParameter(0xFF, 1<<62) != 1<<63-1 || applyParameter(encodeParameter(50), 1<<62) != 1<<61 {
		test.Fatal("a large value must saturate, and a small share of it must not")
	}
}
