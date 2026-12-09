package lua

import (
	"errors"
	"strings"
	"testing"
	"unsafe"
)

func TestAccountingSizesCoverStorage(test *testing.T) {
	if valueBytes != unsafe.Sizeof(Value{}) || tableEntryBytes != unsafe.Sizeof(tableEntry{}) {
		test.Fatal("value or table entry size changed")
	}
	if stringOverheadBytes < unsafe.Sizeof(arenaSlot[stringObject]{})+unsafe.Sizeof(Value{})+unsafe.Sizeof("") ||
		tableOverheadBytes < unsafe.Sizeof(arenaSlot[tableObject]{}) ||
		userdataOverheadBytes < unsafe.Sizeof(arenaSlot[userdataObject]{}) ||
		functionBytes < unsafe.Sizeof(arenaSlot[functionObject]{}) || frameBytes < unsafe.Sizeof(callFrame{}) ||
		captureBytes < unsafe.Sizeof(upvalue{})+unsafe.Sizeof(&upvalue{}) ||
		threadBytes < unsafe.Sizeof(executionThread{}) {
		test.Fatal("an accounting size is smaller than the storage it stands for")
	}
}

var memoryExhaustion = map[string]string{
	"string doubling": `local text = "x"; while true do text = text .. text end`,
	"array growth":    `local items, index = {}, 0; while true do index = index + 1; items[index] = index end`,
	"hash growth":     `local items, index = {}, 0; while true do index = index + 1; items[index + 0.5] = index end`,
	"table creation":  `local keep, index = {}, 0; while true do index = index + 1; keep[index] = {} end`,
	"closure creation": `local keep, index = {}, 0
		while true do index = index + 1; keep[index] = function() return index end end`,
	"distinct strings":   `local keep, index = {}, 0; while true do index = index + 1; keep[index] = "key" .. index end`,
	"call depth":         `local function descend(depth) return descend(depth + 1) + 1 end; return descend(0)`,
	"variable arguments": `local function widen(...) return widen(1, 2, 3, 4, 5, 6, 7, 8, ...) end; return widen()`,
	"protected growth": `local text = "x"
		while true do pcall(function() while true do text = text .. text end end) end`,
}

func TestMemoryLimitStopsEveryGrowthPath(test *testing.T) {
	const limit = 1 << 20
	for name, source := range memoryExhaustion {
		test.Run(name, func(test *testing.T) {
			state := newTestState(test)
			function := compileControlSource(test, state, source, nil)
			if err := state.SetLimits(1<<40, 1<<30); err != nil {
				test.Fatal(err)
			}
			if err := state.SetMemoryLimit(limit); err != nil {
				test.Fatal(err)
			}
			_, err := state.Call(function, nil, nil)
			if !errors.Is(err, ErrMemoryLimit) {
				test.Fatalf("expected the memory limit, got %v", err)
			}
			// growth is charged after it happens: a doubling may pass the limit once.
			if used, _ := state.MemoryUsage(); used > 3*limit {
				test.Fatalf("charged %d bytes under a %d byte limit", used, limit)
			}
			collectTestState(test, state)
			used, _ := state.MemoryUsage()
			stack := uint64(cap(state.thread.stack)*valueBytes + cap(state.thread.frames)*frameBytes)
			if used > stack+limit/4 {
				test.Fatalf("%d bytes remain charged after collection, with a %d byte stack", used, stack)
			}
			if thread := &state.thread; len(thread.frames) != 0 || thread.stackTop != 0 || thread.executing {
				test.Fatal("execution state survived the memory limit")
			}
		})
	}
}

func TestMemoryAccountingReturnsAfterCollection(test *testing.T) {
	state := newTestState(test)
	function := compileControlSource(test, state, `return function(limit)
		local tables, index = {}, 0
		while index < limit do
			index = index + 1
			tables[index] = {name = "entry" .. index, read = function() return tables[index] end}
			tables[index + 0.5] = tables[index]
		end
		return index
	end`, nil)
	created, err := state.Call(function, nil, nil)
	if err != nil || len(created) != 1 {
		test.Fatalf("factory: %v", err)
	}
	run := retainTestValue(test, state, created[0])
	measure := func() uint64 {
		callee, _ := run.Value()
		values, err := state.Call(callee, []Value{Integer(500)}, nil)
		requireResults(test, values, []Value{Integer(500)}, err)
		peak, _ := state.MemoryUsage()
		collectTestState(test, state)
		used, _ := state.MemoryUsage()
		if peak <= used {
			test.Fatal("the workload charged nothing")
		}
		return used
	}
	baseline := measure()
	for round := 0; round < 3; round++ {
		if used := measure(); used != baseline {
			test.Fatalf("round %d left %d bytes charged, want %d", round, used, baseline)
		}
	}
}

func TestMemoryLimitAppliesToHostAllocation(test *testing.T) {
	state := newTestState(test)
	if err := state.SetMemoryLimit(1 << 16); err != nil {
		test.Fatal(err)
	}
	if _, err := state.NewTable(1 << 16); !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("large table: %v", err)
	}
	if _, err := state.String(strings.Repeat("x", 1<<17)); !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("large string: %v", err)
	}
	if used, _ := state.MemoryUsage(); used != 0 {
		test.Fatalf("refused allocations charged %d bytes", used)
	}
	table := newTestTable(test, state, 0)
	var err error
	for index := int64(1); err == nil && index < 1<<20; index++ {
		err = state.Set(table, Integer(index), Integer(index))
	}
	if !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("table growth through Set: %v", err)
	}
	if err := state.SetMemoryLimit(0); err != nil {
		test.Fatal(err)
	}
	requireSet(test, state, table, Integer(1<<21), Integer(1))
}
