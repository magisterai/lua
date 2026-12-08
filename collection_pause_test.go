package lua

import (
	"slices"
	"testing"
	"time"
)

// buildPauseHeap retains count tables. grouped, they hang from a two-level tree of small tables;
// otherwise they sit in one array, which the collector has to traverse in a single step.
func buildPauseHeap(benchmark *testing.B, state *State, count int, grouped bool) {
	root := newTestTable(benchmark, state, 0)
	retainTestValue(benchmark, state, root)
	group := root
	for index := 0; index < count; index++ {
		if grouped && index%100 == 0 {
			group = newTestTable(benchmark, state, 0)
			requireSet(benchmark, state, root, Integer(int64(index/100+1)), group)
		}
		leaf := newTestTable(benchmark, state, 2)
		requireSet(benchmark, state, leaf, Integer(1), Integer(int64(index)))
		position := int64(index + 1)
		if grouped {
			position = int64(index%100 + 1)
		}
		requireSet(benchmark, state, group, Integer(position), leaf)
	}
}

// the time per operation is one complete cycle run step by step. a step is the pause a running
// program sees: step-ns is the longest step of the median cycle and worst-step-ns the longest of
// any cycle, which on a busy machine includes the scheduler. full-ns is the same collection done
// at once by Collect.
func BenchmarkCollectionPause(benchmark *testing.B) {
	shapes := []struct {
		name    string
		count   int
		grouped bool
	}{
		{"Grouped10K", 10_000, true}, {"Grouped100K", 100_000, true}, {"Grouped1M", 1_000_000, true},
		{"OneArray1M", 1_000_000, false},
	}
	for _, shape := range shapes {
		benchmark.Run(shape.name, func(benchmark *testing.B) {
			state := newTestState(benchmark)
			buildPauseHeap(benchmark, state, shape.count, shape.grouped)
			collectTestState(benchmark, state)
			live := state.Objects().Tables
			longest := make([]time.Duration, benchmark.N)
			steps := 0
			benchmark.ResetTimer()
			for iteration := range longest {
				for {
					start := time.Now()
					state.step()
					longest[iteration] = max(longest[iteration], time.Since(start))
					steps++
					if state.collection.phase == collectionPaused {
						break
					}
				}
			}
			benchmark.StopTimer()
			full := time.Duration(1 << 62)
			for range 5 {
				start := time.Now()
				collectTestState(benchmark, state)
				full = min(full, time.Since(start))
			}
			if state.Objects().Tables != live {
				benchmark.Fatal("stepping released live tables")
			}
			slices.Sort(longest)
			benchmark.ReportMetric(float64(longest[len(longest)/2].Nanoseconds()), "step-ns")
			benchmark.ReportMetric(float64(longest[len(longest)-1].Nanoseconds()), "worst-step-ns")
			benchmark.ReportMetric(float64(full.Nanoseconds()), "full-ns")
			benchmark.ReportMetric(float64(steps)/float64(benchmark.N), "steps/cycle")
		})
	}
}

func markedTables(state *State, values []Value) int {
	count := 0
	for _, value := range values {
		if state.isMarked(value) {
			count++
		}
	}
	return count
}

// a step marks a bounded part of a large table and the next step continues it, both when the
// collector is driven directly and through the steps a running program takes.
func TestLargeTablesAreTraversedInSteps(test *testing.T) {
	drivers := map[string]struct {
		budget int
		step   func(state *State) bool
	}{
		"drain": {100, func(state *State) bool {
			state.collection.tracer.drain(100)
			return !state.collection.tracer.idle()
		}},
		"step": {defaultStepWork, func(state *State) bool {
			state.step()
			return state.collection.phase == collectionMarking
		}},
	}
	for name, driver := range drivers {
		// a table of scalars queues nothing behind itself, so marking must not be taken for
		// finished while the table is only partly traversed.
		for _, scalars := range []bool{false, true} {
			runLargeTableSteps(test, name, driver.budget, driver.step, scalars)
		}
	}
}

func runLargeTableSteps(test *testing.T, name string, budget int, advance func(*State) bool, scalars bool) {
	test.Run(name, func(test *testing.T) {
		{
			state := newTestState(test)
			large := newTestTable(test, state, 0)
			retainTestValue(test, state, large)
			count, children := 4*defaultStepWork, []Value{}
			for index := range count {
				key, value := Integer(int64(index+1)), Integer(int64(index))
				if index%2 == 1 {
					key = Float(float64(index) + 0.5)
				}
				if !scalars {
					value = newTestTable(test, state, 0)
					children = append(children, value)
				}
				requireSet(test, state, large, key, value)
			}
			state.beginCycle()
			previous := 0
			steps := 0
			for marking := true; marking; steps++ {
				marking = advance(state)
				marked := markedTables(state, children)
				if marked-previous > budget+traversalChunk {
					test.Fatalf("one step marked %d tables of a large table", marked-previous)
				}
				if steps > count {
					test.Fatal("traversal does not finish")
				}
				previous = marked
			}
			if previous != len(children) {
				test.Fatalf("%d of %d children were marked", previous, len(children))
			}
			if least := count / (budget + traversalChunk); steps < least {
				test.Fatalf("marking took %d steps; a bounded step needs at least %d", steps, least)
			}
			finishCycle(state)
			verifyHeap(test, state)
		}
	})
}

// each change happens while the table is partly traversed. rebuilding the hash part moves
// entries between slots without a write barrier, so the traversal has to notice and start over.
func TestInterruptedTraversalSurvivesTableChanges(test *testing.T) {
	hashed := func(index int64) Value { return Float(float64(index) + 0.25) }
	changes := map[string]func(test *testing.T, state *State, large Value){
		"the hash part is rebuilt": func(test *testing.T, state *State, large Value) {
			for index := int64(1); index <= 3000; index++ {
				requireSet(test, state, large, Float(float64(index)+0.5), Integer(index))
			}
		},
		"the hash part shrinks": func(test *testing.T, state *State, large Value) {
			table := &state.tables.at(large.index()).value
			before := len(table.entries.slots)
			// removal leaves tombstones, so the next insertion into an unused slot rebuilds the
			// hash part for the hundred entries that are left.
			for index := int64(101); index <= 3070; index++ {
				requireSet(test, state, large, hashed(index), Nil())
			}
			for index := int64(1); len(table.entries.slots) == before; index++ {
				if index > 5000 {
					test.Fatal("the fixture never rebuilt the hash part")
				}
				requireSet(test, state, large, Float(float64(index)+0.75), Integer(index))
			}
			if len(table.entries.slots) >= before {
				test.Fatal("the fixture grew the hash part instead of shrinking it")
			}
		},
		"an array part appears": func(test *testing.T, state *State, large Value) {
			for index := int64(1); index <= 6000; index++ {
				requireSet(test, state, large, Integer(index), Integer(index))
			}
		},
		"entries are removed": func(test *testing.T, state *State, large Value) {
			for index := int64(1); index <= 2000; index += 2 {
				requireSet(test, state, large, hashed(index), Nil())
			}
		},
		"entries are replaced": func(test *testing.T, state *State, large Value) {
			for index := int64(1); index <= 2000; index += 2 {
				requireSet(test, state, large, hashed(index), newTestTable(test, state, 0))
			}
		},
		"a collection is abandoned": func(test *testing.T, state *State, large Value) {
			state.abandonCycle()
			state.beginCycle()
			state.collection.tracer.drain(700)
		},
		"nothing": func(*testing.T, *State, Value) {},
	}
	for name, change := range changes {
		for _, progress := range []int{1, 300, 1100, 1900, 3500} {
			test.Run(name, func(test *testing.T) {
				state := newTestState(test)
				large := newTestTable(test, state, 0)
				retainTestValue(test, state, large)
				// one entry short of the load at which the hash part is rebuilt.
				for index := int64(1); index <= 3070; index++ {
					requireSet(test, state, large, hashed(index), newTestTable(test, state, 0))
				}
				if table := &state.tables.at(large.index()).value; len(table.array) != 0 {
					test.Fatal("the fixture's entries must all be hashed")
				}
				state.beginCycle()
				state.collection.tracer.drain(progress)
				if state.collection.tracer.partial.table != large {
					test.Fatal("the fixture did not interrupt the large table's traversal")
				}
				change(test, state, large)
				for !state.collection.tracer.idle() {
					state.collection.tracer.drain(50)
				}
				finishCycle(state)
				verifyHeap(test, state)
				if state.collection.tracer.partial.table.Kind() != NilKind {
					test.Fatal("a finished cycle kept a partial traversal")
				}
			})
		}
	}
}

// these programs discard nearly everything they allocate. without automatic collection their
// charge grows with every iteration; with it the benchmark measures allocation plus collection.
func BenchmarkCollectionAutomatic(benchmark *testing.B) {
	benchmarkChurn(benchmark, "")
}

// a state that held 100,000 tables, strings and closures once runs the same programs. its
// cycles are for the objects there are, and not for the most there have been.
func BenchmarkCollectionAfterPeak(benchmark *testing.B) {
	benchmarkChurn(benchmark, `local kept = {}
		for index = 1, 100000 do
			kept[index] = {index, name = "peak " .. index, read = function() return index end}
		end
		return #kept`)
}

// benchmarkChurn times the programs that discard what they allocate, in a state that has run
// peak first, if there is one, and collected what it left.
func benchmarkChurn(benchmark *testing.B, peak string) {
	for _, name := range []string{"string churn", "table churn", "closure churn"} {
		benchmark.Run(name, func(benchmark *testing.B) {
			state := newTestState(benchmark)
			if err := state.SetLimits(1<<40, 10_000); err != nil {
				benchmark.Fatal(err)
			}
			if peak != "" {
				if _, err := state.Call(compileControlSource(benchmark, state, peak, nil), nil, nil); err != nil {
					benchmark.Fatal(err)
				}
				collectTestState(benchmark, state)
			}
			function := compileControlSource(benchmark, state, collectionWorkloads[name], nil)
			if _, err := state.Call(function, nil, nil); err != nil {
				benchmark.Fatal(err)
			}
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				if _, err := state.Call(function, nil, nil); err != nil {
					benchmark.Fatal(err)
				}
			}
			benchmark.StopTimer()
			if used, _ := state.MemoryUsage(); used > 4<<20 {
				benchmark.Fatalf("%d bytes remain charged", used)
			}
		})
	}
}

// defaultStepWork is the slots one step handles with the default parameters.
const defaultStepWork = 2 * 9600 / 8
