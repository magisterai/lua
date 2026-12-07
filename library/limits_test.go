package library

import (
	"errors"
	"runtime"
	"testing"

	"github.com/magisterai/lua"
)

func TestPackIsBounded(test *testing.T) {
	state := limitedState(test, 1<<20)
	run := func(source string) error {
		_, err := state.Call(chunk(test, state, source), nil, nil)
		return err
	}
	// a size is refused before go is asked for the bytes, whether it is past the limit on any
	// string or only past this state's memory limit.
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	err := run(`local ok, message = pcall(string.pack, "c2000000000", "")
		assert(not ok and message == "not enough memory", message)`)
	if err != nil {
		test.Fatalf("a result beyond the string limit must be an ordinary error: %v", err)
	}
	if err := run(`return string.pack("c999999999 c999999999", "", "")`); !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit", err)
	}
	if runtime.ReadMemStats(&after); after.TotalAlloc-before.TotalAlloc > 1<<28 {
		test.Fatalf("%d bytes allocated for a result that was refused", after.TotalAlloc-before.TotalAlloc)
	}
	if err := run(`return string.pack("c4000000", "")`); !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit", err)
	}
}

// each source does little in lua and much in the library, so only the library's own charges
// can exhaust the budget.
func TestPackWorkIsBudgeted(test *testing.T) {
	sources := map[string]string{
		"packing":        `local format = ("x"):rep(1000000); for _ = 1, 3 do string.pack(format) end`,
		"unpacking":      `local format = ("x"):rep(1000000); for _ = 1, 3 do string.unpack(format, format) end`,
		"a long string":  `local data = ("a"):rep(10000000) .. "\0"; for _ = 1, 20 do string.unpack("z", data) end`,
		"measuring":      `local format = ("b"):rep(1000000); for _ = 1, 200 do string.packsize(format) end`,
		"a counted text": `local data = string.pack("s", ("a"):rep(10000000)); for _ = 1, 20 do string.unpack("s", data) end`,
	}
	for name, source := range sources {
		test.Run(name, func(test *testing.T) {
			state := newState(test)
			if err := state.SetLimits(2_000_000, 100); err != nil {
				test.Fatal(err)
			}
			if _, err := state.Call(chunk(test, state, source), nil, nil); !errors.Is(err, lua.ErrInstructionLimit) {
				test.Fatalf("error %v, want the instruction limit", err)
			}
		})
	}
}

func TestStringsAreBoundedByMemory(test *testing.T) {
	state := limitedState(test, 1<<20)
	run := func(source string) error {
		_, err := state.Call(chunk(test, state, source), nil, nil)
		return err
	}
	if err := run(`return ("x"):rep(4 << 20)`); !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a 4 MiB string under a 1 MiB limit", err)
	}
	collect(test, state)
	err := run(`local ok, message = pcall(string.rep, "x", 1 << 40)
		assert(not ok and message == "not enough memory")`)
	if err != nil {
		test.Fatalf("a string beyond the size limit must be an ordinary error: %v", err)
	}
	if err := run(`for i = 1, 200 do local s = ("x"):rep(100000):upper():gsub("X", "y") end`); err != nil {
		test.Fatalf("discarded strings must be collected: %v", err)
	}
	if err := run(`return ("x"):rep(300000):gsub("x", "yyyyyyyy")`); !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a substitution that grows past it", err)
	}
}

func TestTableLibraryIsBoundedByMemory(test *testing.T) {
	state := limitedState(test, 1<<20)
	run := func(source string) error {
		_, err := state.Call(chunk(test, state, source), nil, nil)
		return err
	}
	if err := run(`return table.create(1 << 20)`); !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a table of a million slots", err)
	}
	collect(test, state)
	err := run(`local ok, message = pcall(table.create, 1 << 30)
		assert(not ok and message == "not enough memory")
		ok, message = pcall(table.create, 0, 1 << 30)
		assert(not ok and message == "not enough memory")`)
	if err != nil {
		test.Fatalf("a table beyond the size limit must be an ordinary error: %v", err)
	}
	err = run(`for i = 1, 300 do local t = table.create(2000); local p = table.pack(table.unpack(t, 1, 200)) end`)
	if err != nil {
		test.Fatalf("discarded tables must be collected: %v", err)
	}
	err = run(`local t = {}; for i = 1, 50000 do t[i] = "0123456789" end; return table.concat(t)`)
	if !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a joined string past it", err)
	}
}

// values a metamethod returns are rooted only until the library has used them. kept for the
// whole call, the elements of a long sequence would all count against the limit at once.
func TestSequenceElementsAreReleasedAsTheyAreUsed(test *testing.T) {
	state := limitedState(test, 2<<20)
	function := chunk(test, state, `local function element(_, i) return "value" .. i end
		local proxy = setmetatable({}, {__index = element, __len = function() return 60000 end})
		return #table.concat(proxy)`)
	values, err := state.Call(function, nil, nil)
	if expected := lua.Integer(60000*5 + 9 + 90*2 + 900*3 + 9000*4 + 50001*5); err != nil || values[0] != expected {
		test.Fatalf("results %v: %v", values, err)
	}
}

// a state without an explicit seed must not produce the same sequence as another.
func TestRandomSequencesDifferBetweenStates(test *testing.T) {
	first, second := newState(test), newState(test)
	source := `return math.random(0), math.random(0)`
	one, err := first.Call(chunk(test, first, source), nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	two, err := second.Call(chunk(test, second, source), nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	if one[0] == two[0] && one[1] == two[1] {
		test.Fatal("two states produced the same unseeded sequence")
	}
}

// one call may pass or return as many values as C Lua's stack holds, and no more. the stack
// such a call needs is charged like any other.
func TestCallsCarryAMillionValues(test *testing.T) {
	state := newState(test)
	if err := state.SetLimits(1<<40, 100); err != nil {
		test.Fatal(err)
	}
	function := chunk(test, state, `local t = table.create(999000)
		for i = 1, 999000 do t[i] = i end
		local function last(...) return (select(-1, ...)), select("#", ...) end
		local value, count = last(table.unpack(t))
		return value, count, pcall(table.unpack, t, 1, 1000001)`)
	values, err := state.Call(function, nil, nil)
	if err != nil || len(values) != 4 || values[0] != lua.Integer(999000) || values[1] != lua.Integer(999000) ||
		values[2].Truth() {
		test.Fatalf("results %v: %v", values, err)
	}
	limited := limitedState(test, 4<<20)
	_, err = limited.Call(chunk(test, limited, `local t = table.create(100000)
		return select("#", table.unpack(t, 1, 900000))`), nil, nil)
	if !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a stack of 900,000 values", err)
	}
}

func TestUTF8WorkIsBudgeted(test *testing.T) {
	sources := map[string]string{
		"counting": `local text = ("é"):rep(1000000); for _ = 1, 200 do utf8.len(text) end`,
		"seeking":  `local text = ("é"):rep(1000000); for _ = 1, 200 do utf8.offset(text, -1) end`,
		"decoding": `local text = ("é"):rep(400000); for _ = 1, 30 do utf8.codepoint(text, 1, -1) end`,
	}
	for name, source := range sources {
		test.Run(name, func(test *testing.T) {
			state := newState(test)
			if err := state.SetLimits(2_000_000, 100); err != nil {
				test.Fatal(err)
			}
			if _, err := state.Call(chunk(test, state, source), nil, nil); !errors.Is(err, lua.ErrInstructionLimit) {
				test.Fatalf("error %v, want the instruction limit", err)
			}
		})
	}
}
