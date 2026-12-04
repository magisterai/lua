package lua

import (
	"errors"
	"testing"
)

func librarySource(test testing.TB, state *State, source string) Value {
	test.Helper()
	environment := newTestTable(test, state, 0)
	for _, open := range []func(Value) error{
		state.OpenBase, state.OpenString, state.OpenMath, state.OpenTable, state.OpenUTF8, state.OpenCoroutine,
	} {
		if err := open(environment); err != nil {
			test.Fatal(err)
		}
	}
	program, err := Compile("library.lua", source)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(loaded.Close)
	function, _ := loaded.Function(0)
	return function
}

// the table functions loop over as many elements as a script asks for, so each element handled
// is charged to the instruction budget.
func TestTableWorkIsBudgeted(test *testing.T) {
	sources := map[string]string{
		"sorting": `local t = {}; for i = 1, 60000 do t[i] = (i * 7919) % 60013 end; for _ = 1, 100 do table.sort(t) end`,
		"inserting": `local t = {}; for i = 1, 20000 do t[i] = i end
			for _ = 1, 2000 do table.insert(t, 1, 0); table.remove(t, 1) end`,
		"moving":    `local t = {}; for i = 1, 60000 do t[i] = i end; for _ = 1, 2000 do table.move(t, 1, 60000, 2) end`,
		"joining":   `local t = {}; for i = 1, 60000 do t[i] = "x" end; for _ = 1, 2000 do table.concat(t) end`,
		"unpacking": `local t = {}; for i = 1, 60000 do t[i] = i end; for _ = 1, 2000 do local a = table.unpack(t) end`,
		"a sparse range": `local t = setmetatable({}, {__index = function() return "x" end})
			return #table.concat(t, "", 1, 1 << 40)`,
	}
	for name, source := range sources {
		test.Run(name, func(test *testing.T) {
			state := newTestState(test)
			if err := state.SetLimits(3_000_000, 100); err != nil {
				test.Fatal(err)
			}
			if _, err := state.Call(librarySource(test, state, source),
				nil, nil); !errors.Is(err, ErrInstructionLimit) {
				test.Fatalf("error %v, want the instruction limit", err)
			}
			if thread := &state.thread; len(thread.frames) != 0 || len(thread.hostRoots) != 0 || thread.hostDepth != 0 {
				test.Fatal("the interrupted call left state behind")
			}
		})
	}
}

func TestLibrariesUnderCollection(test *testing.T) {
	sources := []string{
		`local t = {}; for i = 1, 200 do t[i] = {key = (i * 7) % 13, text = "item" .. i} end
			table.sort(t, function(a, b) local junk = {a, b}; return a.key < b.key end)
			local out = {}; for i = 1, 200 do out[i] = t[i].text end; return table.concat(out, ","), #t`,
		`local total = 0
			for round = 1, 60 do
				local t = table.pack(table.unpack({round, {round}, "s" .. round}))
				table.insert(t, 1, {round}); local removed = table.remove(t, 2)
				total = total + t[1][1] + removed + #t[3] + t.n + #table.move(t, 1, 3, 2, {})
			end
			return total`,
		// every write through this proxy runs a full collection, so one happens between the two
		// writes of a swap and between a removal and the shifts that follow it.
		`local store = {}
			local proxy = setmetatable({}, {__index = store, __len = function() return #store end,
				__newindex = function(_, k, v) collectgarbage(); store[k] = v end})
			for i = 1, 24 do table.insert(proxy, {(i * 7) % 25, "v" .. i}) end
			table.sort(proxy, function(a, b) return a[1] > b[1] end)
			local total = 0
			for _ = 1, 4 do local removed = table.remove(proxy, 1); total = total + removed[1] + #removed[2] end
			for i = 1, #store do total = total + store[i][1] end
			return #store, store[1][2], total, table.concat({table.unpack({1, 2, 3})}, "+")`,
		// the table being unpacked is held by nothing but its argument slot, which the results
		// overwrite.
		`local function numbered(_, i) collectgarbage(); return "n" .. i end
			local function make() return setmetatable({}, {__index = numbered, __len = function() return 30 end}) end
			local t = {table.unpack(make())}
			return #t, t[1], t[30], select("#", table.unpack(make(), 1, 25))`,
		`math.randomseed(11); local t = {}
			for i = 1, 300 do t[i] = math.random(1000) + math.floor(math.sqrt(i)) end
			table.sort(t); return t[1], t[150], t[300], math.max(table.unpack(t)), math.min(table.unpack(t))`,
	}
	for _, source := range sources {
		reference := newTestState(test)
		reference.SetAutomaticCollection(false)
		expected, err := reference.Call(librarySource(test, reference, source), nil, nil)
		if err != nil {
			test.Fatal(err)
		}
		texts := make([]string, len(expected))
		for index, value := range expected {
			texts[index], _ = reference.Text(value)
		}
		state := newTestState(test)
		state.collection.stress = true
		values, err := state.Call(librarySource(test, state, source), nil, nil)
		if err != nil || len(values) != len(expected) {
			test.Fatalf("%d results: %v", len(values), err)
		}
		for index, value := range values {
			if text, _ := state.Text(value); value.Kind() == StringKind && text != texts[index] {
				test.Fatalf("result %d is %q, want %q", index, text, texts[index])
			} else if value.Kind() != StringKind && value != expected[index] {
				test.Fatalf("result %d differs", index)
			}
		}
		verifyHeap(test, state)
		if len(state.thread.hostRoots) != 0 {
			test.Fatal("callback roots remain")
		}
	}
}

func TestTableLibraryIsBoundedByMemory(test *testing.T) {
	state := limitedState(test, 1<<20)
	run := func(source string) error {
		_, err := state.Call(librarySource(test, state, source), nil, nil)
		return err
	}
	if err := run(`return table.create(1 << 20)`); !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a table of a million slots", err)
	}
	collectTestState(test, state)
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
	if !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a joined string past it", err)
	}
}

// values a metamethod returns are rooted only until the library has used them. kept for the
// whole call, the elements of a long sequence would all count against the limit at once.
func TestSequenceElementsAreReleasedAsTheyAreUsed(test *testing.T) {
	state := limitedState(test, 2<<20)
	function := librarySource(test, state, `local function element(_, i) return "value" .. i end
		local proxy = setmetatable({}, {__index = element, __len = function() return 60000 end})
		return #table.concat(proxy)`)
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(60000*5 + 9 + 90*2 + 900*3 + 9000*4 + 50001*5)}, err)
}

// a state without an explicit seed must not produce the same sequence as another.
func TestRandomSequencesDifferBetweenStates(test *testing.T) {
	first, second := newTestState(test), newTestState(test)
	source := `return math.random(0), math.random(0)`
	one, err := first.Call(librarySource(test, first, source), nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	two, err := second.Call(librarySource(test, second, source), nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	if one[0] == two[0] && one[1] == two[1] {
		test.Fatal("two states produced the same unseeded sequence")
	}
}

// table.create with a hash size makes room for that many entries: filling it rebuilds nothing,
// and the room is charged from the start.
func TestCreatedTablesHaveRoomForTheirEntries(test *testing.T) {
	state := newTestState(test)
	function := librarySource(test, state, `local t = table.create(0, 100)
		local before = collectgarbage("count")
		for i = 1, 100 do t[i * 1000] = true end
		return t, collectgarbage("count") - before`)
	values, err := state.Call(function, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	object := &state.tables.at(values[0].index()).value
	if growth, _ := values[1].Float(); growth != 0 || len(object.entries.slots) != hashCapacity(100) ||
		object.entries.live != 100 {
		test.Fatalf("filling a table created for 100 entries grew it by %v KiB to %d slots", growth,
			len(object.entries.slots))
	}
	// what was charged for the room is given back with the table.
	discard := librarySource(test, state, `local t = table.create(0, 5000)`)
	var settled uint64
	for round := range 3 {
		if _, err := state.Call(discard, nil, nil); err != nil {
			test.Fatal(err)
		}
		collectTestState(test, state)
		used, _ := state.MemoryUsage()
		if round != 0 && used != settled {
			test.Fatalf("%d bytes charged after a created table was collected; %d the round before", used, settled)
		}
		settled = used
	}
	limited := limitedState(test, 1<<20)
	_, err = limited.Call(librarySource(test, limited, `return table.create(0, 1 << 20)`), nil, nil)
	if !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a million hash slots", err)
	}
}

// one call may pass or return as many values as C Lua's stack holds, and no more. the stack
// such a call needs is charged like any other.
func TestCallsCarryAMillionValues(test *testing.T) {
	state := newTestState(test)
	if err := state.SetLimits(1<<40, 100); err != nil {
		test.Fatal(err)
	}
	function := librarySource(test, state, `local t = table.create(999000)
		for i = 1, 999000 do t[i] = i end
		local function last(...) return (select(-1, ...)), select("#", ...) end
		local value, count = last(table.unpack(t))
		return value, count, pcall(table.unpack, t, 1, 1000001)`)
	values, err := state.Call(function, nil, nil)
	if err != nil || len(values) != 4 || values[0] != Integer(999000) || values[1] != Integer(999000) ||
		values[2].Truth() {
		test.Fatalf("results %v: %v", values, err)
	}
	limited := limitedState(test, 4<<20)
	_, err = limited.Call(librarySource(test, limited, `local t = table.create(100000)
		return select("#", table.unpack(t, 1, 900000))`), nil, nil)
	if !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a stack of 900,000 values", err)
	}
}

// a table whose keys are the powers of two has a border at each of them. the length must not
// be the one near 2^62, which a loop up to the length would never finish.
func TestLengthOfSparseTableIsSmall(test *testing.T) {
	state := newTestState(test)
	function := librarySource(test, state, `local t = {}; for i = 61, 0, -1 do t[2 ^ i] = true end
		local length = #t; return length, t[length], t[length + 1]`)
	for range 20 {
		values, err := state.Call(function, nil, nil)
		if err != nil {
			test.Fatal(err)
		}
		if length, _ := values[0].Integer(); length > 1<<40 || !values[1].Truth() || values[2].Kind() != NilKind {
			test.Fatalf("length %d is not a small border", length)
		}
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
			state := newTestState(test)
			if err := state.SetLimits(2_000_000, 100); err != nil {
				test.Fatal(err)
			}
			if _, err := state.Call(librarySource(test, state, source), nil, nil); !errors.Is(err, ErrInstructionLimit) {
				test.Fatalf("error %v, want the instruction limit", err)
			}
		})
	}
}

// the iterators of utf8.codes belong to the state, not to the library table a program can clear.
func TestUTF8IteratorsSurviveCollection(test *testing.T) {
	state := newTestState(test)
	state.collection.stress = true
	function := librarySource(test, state, `local codes = utf8.codes; utf8 = nil; collectgarbage()
		local total = 0
		for round = 1, 50 do for _, code in codes("häß€" .. round) do total = total + code end end
		return total`)
	values, err := state.Call(function, nil, nil)
	if err != nil || values[0].Kind() != IntegerKind {
		test.Fatalf("%v: %v", values, err)
	}
	verifyHeap(test, state)
}
