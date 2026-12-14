package lua

import (
	"bytes"
	"errors"
	"regexp"
	"strings"
	"testing"
)

func runBaseSource(test *testing.T, state *State, source string) ([]Value, error) {
	test.Helper()
	return state.Call(compileControlSource(test, state, source, nil), nil, nil)
}

func TestPrintWritesToTheConfiguredOutput(test *testing.T) {
	state := newTestState(test)
	var output bytes.Buffer
	state.SetOutput(&output)
	_, err := runBaseSource(test, state, `print(1, nil, true, "s", 1.5, 2^53)
		print()
		print(setmetatable({}, {__tostring = function() return "custom" end}), "a\0b")
		return print("last")`)
	if err != nil {
		test.Fatal(err)
	}
	expected := "1\tnil\ttrue\ts\t1.5\t9007199254740992.0\n\ncustom\ta\x00b\nlast\n"
	if output.String() != expected {
		test.Fatalf("printed %q, want %q", output.String(), expected)
	}
	state.SetOutput(nil)
	if _, err := runBaseSource(test, state, `print("discarded")`); err != nil {
		test.Fatal(err)
	}
	_, err = runBaseSource(test, state, `print(setmetatable({}, {__tostring = function() return {} end}))`)
	if err == nil {
		test.Fatal("print accepted a __tostring result that is not a string")
	}
}

func TestObjectsPrintTheirTypeAndIdentity(test *testing.T) {
	state := newTestState(test)
	values, err := runBaseSource(test, state, `local a, b = {}, {}
		return tostring(a), tostring(b), tostring(print), tostring(setmetatable({}, {__name = "Point"})),
			tostring(a) == tostring(a), tostring(a) ~= tostring(b), tostring(setmetatable({}, {__name = 5}))`)
	if err != nil {
		test.Fatal(err)
	}
	patterns := []string{`^table: 0x[0-9a-f]{14}$`, `^table: 0x[0-9a-f]{14}$`, `^function: 0x[0-9a-f]{14}$`,
		`^Point: 0x[0-9a-f]{14}$`, "", "", `^table: 0x[0-9a-f]{14}$`}
	for index, pattern := range patterns {
		if pattern == "" {
			if !values[index].Truth() {
				test.Fatalf("result %d is false", index)
			}
			continue
		}
		text, _ := state.Text(values[index])
		if !regexp.MustCompile(pattern).MatchString(text) {
			test.Fatalf("result %d is %q, want %s", index, text, pattern)
		}
	}
}

// compiled code is charged while a function refers to it, so a script cannot hold unaccounted
// memory by loading chunks, and compiling counts against the instruction budget.
func TestLoadedCodeIsAccounted(test *testing.T) {
	state := limitedState(test, 512<<10)
	body := "local a = 1\n" + strings.Repeat("a = a + 1\n", 6000)
	environment := newTestEnvironment(test, state, Base)
	retainTestValue(test, state, environment)
	key, _ := state.String("body")
	text, _ := state.String(body)
	requireSet(test, state, environment, key, text)
	run := func(source string) ([]Value, error) {
		program, err := Compile("load.lua", source)
		if err != nil {
			test.Fatal(err)
		}
		loaded, err := state.LoadWithEnvironment(program, environment)
		if err != nil {
			test.Fatal(err)
		}
		defer loaded.Close()
		function, _ := loaded.Function(0)
		return state.Call(function, nil, nil)
	}
	collectTestState(test, state)
	before, _ := state.MemoryUsage()
	values, err := run(`kept = load(body); return type(kept)`)
	if text, _ := state.Text(values[0]); err != nil || text != "function" {
		test.Fatalf("load returned a %s: %v", text, err)
	}
	collectTestState(test, state)
	held, _ := state.MemoryUsage()
	if held-before < 30_000 {
		test.Fatalf("a loaded chunk of 6000 instructions is charged %d bytes", held-before)
	}
	if _, err := run(`kept = nil`); err != nil {
		test.Fatal(err)
	}
	collectTestState(test, state)
	// the environment keeps a few small strings and one more hash slot.
	if after, _ := state.MemoryUsage(); after > before+(held-before)/4 {
		test.Fatalf("%d bytes stay charged after the loaded function is dropped; %d before", after, before)
	}
	// discarded chunks are collected, so loading in a loop stays inside the limit.
	if _, err := run(`for index = 1, 40 do local f = load(body) end`); err != nil {
		test.Fatal(err)
	}
	_, err = run(`local all = {}; for index = 1, 40 do all[index] = load(body) end`)
	if !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for 40 chunks held at once", err)
	}
	collectTestState(test, state)
	if err := state.SetLimits(20_000, 100); err != nil {
		test.Fatal(err)
	}
	if _, err := run(`return load(body)`); !errors.Is(err, ErrInstructionLimit) {
		test.Fatalf("error %v, want the instruction limit: compiling %d bytes exceeds the budget", err, len(body))
	}
}

func TestBaseLibraryUnderCollection(test *testing.T) {
	sources := []string{
		`local total = 0
			for index = 1, 300 do
				local ok, value = xpcall(function() error({index}) end, function(e) return {e[1] * 2} end)
				total = total + value[1]
			end
			return total`,
		`local total = 0
			for index = 1, 200 do
				local f = load("local a = ...; return {a, a + 1}")
				total = total + f(index)[2] + #tostring(index) + tonumber(tostring(index) .. "0")
			end
			return total`,
		`local kept = {}
			for index = 1, 300 do
				kept[index % 7 + 1] = select(2, assert(true, {index}, tostring({})))
			end
			return #kept`,
	}
	for _, source := range sources {
		reference := newTestState(test)
		reference.SetAutomaticCollection(false)
		expected, err := runBaseSource(test, reference, source)
		if err != nil {
			test.Fatal(err)
		}
		state := newTestState(test)
		state.collection.stress = true
		values, err := runBaseSource(test, state, source)
		requireResults(test, values, expected, err)
		verifyHeap(test, state)
	}
}

func TestCollectGarbageControlsTheCollector(test *testing.T) {
	state := newTestState(test)
	values, err := runBaseSource(test, state, `local before = collectgarbage("count")
		local function churn() local garbage = {}; for index = 1, 2000 do garbage[index] = {index} end end
		churn()
		local grown = collectgarbage("count")
		collectgarbage()
		local after = collectgarbage("count")
		collectgarbage("stop")
		return grown > before + 100, after < before + 50, collectgarbage("isrunning")`)
	requireResults(test, values, []Value{Boolean(true), Boolean(true), Boolean(false)}, err)
	if state.collection.automatic {
		test.Fatal("collectgarbage('stop') left automatic collection on")
	}
	values, err = runBaseSource(test, state, `collectgarbage("restart")
		local finished = false
		for attempt = 1, 100000 do if collectgarbage("step") then finished = true; break end end
		return finished, collectgarbage("isrunning")`)
	requireResults(test, values, []Value{Boolean(true), Boolean(true)}, err)
}

// a host compiles a chunk as large as it chooses to, and a script loads one megabyte at most:
// the host knows what it hands the compiler, and a script must not choose that for it.
func TestTheHostCompilesMoreSourceThanAScriptLoads(test *testing.T) {
	state := newTestState(test)
	if err := state.SetLimits(1<<40, 200); err != nil {
		test.Fatal(err)
	}
	// two megabytes of source, most of it a comment.
	large := "local total = 0\n--" + strings.Repeat("x", 2<<20) + "\nreturn total + 7"
	results, err := runBaseSource(test, state, large)
	if err != nil {
		test.Fatalf("a chunk of %d bytes was refused: %v", len(large), err)
	}
	if number, _ := results[0].Integer(); number != 7 {
		test.Fatalf("the chunk returned %v", results[0])
	}

	chunk := compileControlSource(test, state, `
		local source, piece, small = ...
		local whole = load(source)
		local given = 0
		local pieces = load(function()
			given = given + 1
			return given <= 17 and piece or nil
		end)
		return whole, select(2, load(source)), pieces, load(small)()`, nil)
	arguments := make([]Value, 0, 3)
	for _, text := range []string{
		"return 1 --" + strings.Repeat("x", 1<<20), strings.Repeat("-", 64<<10), "return 1 --" + strings.Repeat("x", 1000),
	} {
		value, err := state.String(text)
		if err != nil {
			test.Fatal(err)
		}
		arguments = append(arguments, value)
	}
	if results, err = state.Call(chunk, arguments, nil); err != nil {
		test.Fatal(err)
	}
	message, _ := state.ToText(results[1])
	if results[0].Kind() != NilKind || message != "chunk exceeds the source size limit" {
		test.Fatalf("load of more than a megabyte gave %v and %q", results[0].TypeName(), message)
	}
	if results[2].Kind() != NilKind {
		test.Fatal("load took more than a megabyte from a reader function")
	}
	if number, _ := results[3].Integer(); number != 1 {
		test.Fatal("load refused a small chunk")
	}
}
