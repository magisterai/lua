package lua

import (
	"errors"
	"strings"
	"testing"
)

func stringSource(test testing.TB, state *State, source string, bindings map[string]Value) Value {
	test.Helper()
	environment := newTestTable(test, state, 0)
	if err := state.OpenBase(environment); err != nil {
		test.Fatal(err)
	}
	if err := state.OpenString(environment); err != nil {
		test.Fatal(err)
	}
	for name, value := range bindings {
		key, _ := state.String(name)
		requireSet(test, state, environment, key, value)
	}
	program, err := Compile("strings.lua", source)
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

// matching can take time exponential in the subject, and one call can scan or build a string as
// large as the memory limit allows. both are charged to the instruction budget.
func TestStringWorkIsBudgeted(test *testing.T) {
	sources := map[string]string{
		"backtracking":    `return (("a"):rep(60)):match("(.-)(.-)(.-)(.-)(.-)(.-)(.-)x")`,
		"nested quantity": `return (("a"):rep(30) .. "c"):find("a-a-a-a-a-a-a-a-a-a-a-a-b")`,
		"gsub scanning":   `local s = ("x"):rep(100000); for i = 1, 1000 do s:gsub("y", "z") end`,
		"plain find":      `local s = ("x"):rep(100000); for i = 1, 100000 do s:find("y", 1, true) end`,
		"building":        `local s = ("x"):rep(100000); for i = 1, 100000 do local u = s:upper() end`,
		"repeating":       `for i = 1, 100000 do local s = ("x"):rep(100000) end`,
		"formatting":      `local s = ("x"):rep(100000); for i = 1, 100000 do local u = ("%s%s"):format(s, s) end`,
		"gmatch":          `local s = ("a"):rep(100000); for i = 1, 1000 do for _ in s:gmatch("a-b") do end end`,
	}
	for name, source := range sources {
		test.Run(name, func(test *testing.T) {
			state := newTestState(test)
			if err := state.SetLimits(2_000_000, 100); err != nil {
				test.Fatal(err)
			}
			_, err := state.Call(stringSource(test, state, source, nil), nil, nil)
			if !errors.Is(err, ErrInstructionLimit) {
				test.Fatalf("error %v, want the instruction limit", err)
			}
			if thread := &state.thread; len(thread.frames) != 0 || len(thread.hostRoots) != 0 || thread.hostDepth != 0 {
				test.Fatal("the interrupted call left state behind")
			}
		})
	}
}

func TestStringWorkCostsWhatItDoes(test *testing.T) {
	spent := func(source string) uint64 {
		state := newTestState(test)
		if err := state.SetLimits(1<<40, 100); err != nil {
			test.Fatal(err)
		}
		if _, err := state.Call(stringSource(test, state, source, nil), nil, nil); err != nil {
			test.Fatal(err)
		}
		return state.thread.instructionLimit - state.thread.remaining
	}
	small := spent(`local s = ("x"):rep(64); return s:upper()`)
	large := spent(`local s = ("x"):rep(64000); return s:upper()`)
	if extra := large - small; extra < 1900 || extra > 2100 {
		test.Fatalf("building 64,000 bytes twice cost %d more units than building 64; want about 2,000", extra)
	}
	kept := spent(`local s = ("x"):rep(6400); return s:gsub("y", "z")`)
	grown := spent(`local s = ("x"):rep(6400); return s:gsub("x", ("y"):rep(64))`)
	if extra := grown - kept; extra < 6400 {
		test.Fatalf("a substitution that builds 409,600 bytes cost only %d more units than one that builds none", extra)
	}
	plain, matched := spent(`return ("x"):rep(1600):len()`), spent(`return ("x"):rep(1600):find("x-y")`)
	if extra := matched - plain; extra < 100 {
		test.Fatalf("a quadratic match over 1,600 bytes cost only %d units", extra)
	}
}

func TestStringsAreBoundedByMemory(test *testing.T) {
	state := limitedState(test, 1<<20)
	run := func(source string) error {
		_, err := state.Call(stringSource(test, state, source, nil), nil, nil)
		return err
	}
	if err := run(`return ("x"):rep(4 << 20)`); !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a 4 MiB string under a 1 MiB limit", err)
	}
	collectTestState(test, state)
	err := run(`local ok, message = pcall(string.rep, "x", 1 << 40)
		assert(not ok and message == "not enough memory")`)
	if err != nil {
		test.Fatalf("a string beyond the size limit must be an ordinary error: %v", err)
	}
	if err := run(`for i = 1, 200 do local s = ("x"):rep(100000):upper():gsub("X", "y") end`); err != nil {
		test.Fatalf("discarded strings must be collected: %v", err)
	}
	if err := run(`return ("x"):rep(300000):gsub("x", "yyyyyyyy")`); !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for a substitution that grows past it", err)
	}
}

func TestStringLibraryUnderCollection(test *testing.T) {
	sources := []string{
		`local total = 0
			for index = 1, 300 do
				local text = ("item %d of %s"):format(index, "many")
				for word in text:gmatch("%a+") do total = total + #word end
				total = total + #text:gsub("%d+", function(digits) return "<" .. digits .. ">" end)
				total = total + select(2, text:upper():lower():gsub("%s", {[" "] = "_"}))
			end
			return total`,
		`local kept = {}
			for index = 1, 200 do
				local a, b, c = ("k" .. index .. "=v" .. index):match("(%a)(%d+)=(%a%d+)")
				kept[index % 7 + 1] = {a, b, c, ("%5.2f|%q"):format(index / 3, a .. b)}
			end
			return #kept, kept[1][3], kept[3][4]`,
		`local it = (("ab"):rep(100)):gmatch("(a)(b)")
			local count = 0
			for a, b in it do count = count + #a + #b; local junk = {a, b} end
			return count`,
	}
	for _, source := range sources {
		reference := newTestState(test)
		reference.SetAutomaticCollection(false)
		expected, err := reference.Call(stringSource(test, reference, source, nil), nil, nil)
		if err != nil {
			test.Fatal(err)
		}
		retained := make([]string, len(expected))
		for index, value := range expected {
			retained[index], _ = reference.Text(value)
		}
		state := newTestState(test)
		state.collection.stress = true
		values, err := state.Call(stringSource(test, state, source, nil), nil, nil)
		if err != nil || len(values) != len(expected) {
			test.Fatalf("%d results: %v", len(values), err)
		}
		for index, value := range values {
			if text, _ := state.Text(value); value.Kind() == StringKind && text != retained[index] {
				test.Fatalf("result %d is %q, want %q", index, text, retained[index])
			} else if value.Kind() != StringKind && value != expected[index] {
				test.Fatalf("result %d differs", index)
			}
		}
		verifyHeap(test, state)
	}
}

func TestStringsHaveNoMethodsUntilTheLibraryOpens(test *testing.T) {
	state := newTestState(test)
	if _, err := runBaseSource(test, state, `return ("x"):len()`); err == nil {
		test.Fatal("a string method worked without the string library")
	}
	// arithmetic on strings is the library's too, as in C Lua.
	values, err := runBaseSource(test, state, `return getmetatable("x"), pcall(function() return "10" + 1 end)`)
	if err != nil || len(values) != 3 || values[0].Kind() != NilKind || values[1].Truth() {
		test.Fatalf("got %v: %v", values, err)
	}
	requireText(test, state, values[2], "control.lua:1: attempt to perform arithmetic on a string value (constant '10')")
	for range 2 {
		function := stringSource(test, state, `return ("x"):rep(3), getmetatable("").__index == string`, nil)
		values, err = state.Call(function, nil, nil)
		if err != nil {
			test.Fatal(err)
		}
		requireText(test, state, values[0], "xxx")
		if !values[1].Truth() {
			test.Fatal("the string metatable does not index the library opened last")
		}
	}
}

// the matcher must terminate within its budget and never fail in any other way, whatever the
// subject and pattern.
func FuzzStringPatterns(fuzz *testing.F) {
	for _, seed := range [][2]string{
		{"hello world", "(%w+) (%w+)"}, {"f(a(b)c)", "%b()"}, {"THE fox", "%f[%a]%a+"}, {"aaa", "(a*)*b"},
		{"abab", "(a)(b)%1%2"}, {"x", "[^]"}, {"x", "%"}, {"a]b", "[]]"}, {"", ".-"}, {"abc", "()b()"},
	} {
		fuzz.Add(seed[0], seed[1], "%1%0")
	}
	fuzz.Fuzz(func(test *testing.T, subject, pattern, replacement string) {
		if len(subject) > 256 || len(pattern) > 64 || len(replacement) > 32 {
			return
		}
		state := newTestState(test)
		if err := state.SetLimits(20_000, 16); err != nil {
			test.Fatal(err)
		}
		values := map[string]Value{}
		for name, text := range map[string]string{"subject": subject, "pattern": pattern, "replacement": replacement} {
			values[name], _ = state.String(text)
		}
		function := stringSource(test, state, `pcall(string.find, subject, pattern)
			pcall(string.match, subject, pattern)
			pcall(string.gsub, subject, pattern, replacement)
			pcall(function() for a, b in subject:gmatch(pattern) do end end)
			pcall(string.format, pattern, subject, 1, 2.5)`, values)
		_, err := state.Call(function, nil, nil)
		if err != nil && !errors.Is(err, ErrInstructionLimit) {
			test.Fatalf("%q %q %q: %v", subject, pattern, replacement, err)
		}
		if thread := &state.thread; len(thread.frames) != 0 || len(thread.hostRoots) != 0 || thread.hostDepth != 0 {
			test.Fatal("execution did not unwind")
		}
		if strings.Contains(pattern, "\x00") {
			return
		}
	})
}

// a library function that produces a string already interned returns that string. if the
// collector has finished marking and not yet swept it, it must be kept.
func TestRebuiltStringsSurviveTheSweep(test *testing.T) {
	state := newTestState(test)
	if err := state.SetAutomaticCollection(false); err != nil {
		test.Fatal(err)
	}
	holder := newTestTable(test, state, 0)
	retainTestValue(test, state, holder)
	run := func(source string) {
		function := stringSource(test, state, source, map[string]Value{"holder": holder})
		if _, err := state.Call(function, nil, nil); err != nil {
			test.Fatal(err)
		}
	}
	run(`local built = ("rebuilt text"):upper(); built = ("x %d"):format(7); built = ("abc"):gsub("b", "Q")`)
	// the three strings built above are garbage, marked by nothing, and not yet swept.
	state.beginCycle()
	state.collection.tracer.drain(1 << 30)
	state.finishMarking(false)
	run(`holder[1] = ("rebuilt text"):upper(); holder[2] = ("x %d"):format(7); holder[3] = ("abc"):gsub("b", "Q")`)
	for !state.sweepStep(1 << 30) {
	}
	verifyHeap(test, state)
	for index, expected := range []string{"REBUILT TEXT", "x 7", "aQc"} {
		value, err := state.Get(holder, Integer(int64(index+1)))
		if err != nil {
			test.Fatal(err)
		}
		requireText(test, state, value, expected)
	}
}
