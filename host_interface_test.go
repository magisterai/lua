package lua_test

import (
	"errors"
	"strings"
	"testing"

	"magisterai/lua"
)

// hostEnvironment is a state with the base library and the given host functions as globals.
func hostEnvironment(test *testing.T, functions map[string]lua.HostFunction) (*lua.State, lua.Value) {
	test.Helper()
	state := lua.NewState()
	test.Cleanup(func() { state.Close() })
	environment, err := state.NewTable(0)
	if err != nil {
		test.Fatal(err)
	}
	if err := state.OpenBase(environment); err != nil {
		test.Fatal(err)
	}
	for name, function := range functions {
		value, err := state.NewHostFunction(function)
		if err != nil {
			test.Fatal(err)
		}
		key, _ := state.String(name)
		if err := state.Set(environment, key, value); err != nil {
			test.Fatal(err)
		}
	}
	return state, environment
}

func runHostSource(test *testing.T, state *lua.State, environment lua.Value, source string) ([]lua.Value, error) {
	test.Helper()
	program, err := lua.Compile("host.lua", source)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(loaded.Close)
	chunk, err := loaded.Function(0)
	if err != nil {
		test.Fatal(err)
	}
	return state.Call(chunk, nil, nil)
}

func hostText(test *testing.T, state *lua.State, value lua.Value) string {
	test.Helper()
	text, err := state.Text(value)
	if err != nil {
		test.Fatalf("not a string: %v", err)
	}
	return text
}

func TestArgumentChecksWordErrorsAsTheLibrariesDo(test *testing.T) {
	state, environment := hostEnvironment(test, map[string]lua.HostFunction{
		"check": func(call lua.CallContext) (int, error) {
			count, err := call.IntegerArgument(0)
			if err != nil {
				return 0, err
			}
			text, err := call.StringArgument(1)
			if err != nil {
				return 0, err
			}
			padding, err := call.OptionalString(2, "-")
			if err != nil {
				return 0, err
			}
			scale, err := call.OptionalInteger(3, 1)
			if err != nil {
				return 0, err
			}
			if err := call.RequireArgument(1); err != nil {
				return 0, err
			}
			if count < 0 {
				return 0, call.ArgumentError(0, "must not be negative")
			}
			return call.ReturnString(strings.Repeat(text+padding, int(count*scale)))
		},
		"number": func(call lua.CallContext) (int, error) {
			number, err := call.NumberArgument(0)
			if err != nil {
				return 0, err
			}
			return call.Return(number, lua.Boolean(number.Kind() == lua.IntegerKind))
		},
	})
	results, err := runHostSource(test, state, environment, `
		local function message(...) local _, text = pcall(...) return text end
		local object = {check = check}
		return check(2, "ab"), check("3", 7, "", 1), select(2, number("0x10")), select(2, number(1.5)),
			message(function() return check({}, "x") end),
			message(function() return check(1.5, "x") end),
			message(function() return check(1) end),
			message(function() return check(1, "x", {}) end),
			message(function() return check(-1, "x") end),
			message(function() return object:check("x") end),
			message(function() return number("ten") end)`)
	if err != nil {
		test.Fatal(err)
	}
	expected := []string{
		"ab-ab-", "777", "", "",
		"host.lua:5: bad argument #1 to 'check' (number expected, got table)",
		"host.lua:6: bad argument #1 to 'check' (number has no integer representation)",
		"host.lua:7: bad argument #2 to 'check' (string expected, got no value)",
		"host.lua:8: bad argument #3 to 'check' (string expected, got table)",
		"host.lua:9: bad argument #1 to 'check' (must not be negative)",
		"host.lua:10: calling 'check' on bad self (number expected, got table)",
		"host.lua:11: bad argument #1 to 'number' (number expected, got string)",
	}
	if truth, _ := results[2].Boolean(); !truth {
		test.Fatal("a string spelling an integer must arrive as an integer")
	}
	if truth, _ := results[3].Boolean(); truth {
		test.Fatal("a float must stay a float")
	}
	for index, text := range expected {
		if text != "" && hostText(test, state, results[index]) != text {
			test.Fatalf("result %d: %q, expected %q", index, hostText(test, state, results[index]), text)
		}
	}
}

func TestHostFunctionsReachValuesThroughMetamethods(test *testing.T) {
	state, environment := hostEnvironment(test, map[string]lua.HostFunction{
		"probe": func(call lua.CallContext) (int, error) {
			object, key := call.Argument(0), call.Argument(1)
			read, err := call.Index(object, key)
			if err != nil {
				return 0, err
			}
			if err := call.Assign(object, key, lua.Integer(7)); err != nil {
				return 0, err
			}
			less, err := call.LessThan(object, object)
			if err != nil {
				return 0, err
			}
			length, err := call.Length(object)
			if err != nil {
				return 0, err
			}
			text, err := call.ToString(object)
			if err != nil {
				return 0, err
			}
			described, err := call.State().String(text)
			if err != nil {
				return 0, err
			}
			return call.Return(read, lua.Boolean(less), lua.Integer(length), described)
		},
		"raise": func(call lua.CallContext) (int, error) { return 0, call.RaiseString("no good") },
	})
	results, err := runHostSource(test, state, environment, `
		local written = {}
		local object = setmetatable({}, {
			__index = function(_, key) return key .. "!" end,
			__newindex = function(_, key, value) written[key] = value end,
			__lt = function() return true end, __len = function() return 42 end,
			__tostring = function() return "an object" end,
		})
		local read, less, length, text = probe(object, "field")
		local plain = {1, 2, 3}
		local plainRead, _, plainLength = probe(setmetatable(plain, {__lt = function() return false end}), 2)
		return read, less, length, text, written.field, plainRead, plainLength, plain[2],
			select(2, pcall(probe, 5, 1)), select(2, pcall(function() raise() end))`)
	if err != nil {
		test.Fatal(err)
	}
	if hostText(test, state, results[0]) != "field!" || hostText(test, state, results[3]) != "an object" {
		test.Fatal("__index or __tostring was not consulted")
	}
	for index, expected := range map[int]int64{2: 42, 4: 7, 5: 2, 6: 3, 7: 7} {
		if integer, _ := results[index].Integer(); integer != expected {
			test.Fatalf("result %d: %d, expected %d", index, integer, expected)
		}
	}
	if less, _ := results[1].Boolean(); !less {
		test.Fatal("__lt was not consulted")
	}
	if text := hostText(test, state, results[8]); text != "attempt to index a number value" {
		test.Fatalf("indexing a number: %q", text)
	}
	if text := hostText(test, state, results[9]); text != "host.lua:13: no good" {
		test.Fatalf("a raised string: %q", text)
	}
}

func TestHostFunctionsChargeAndHold(test *testing.T) {
	var kept lua.CallContext
	state, environment := hostEnvironment(test, map[string]lua.HostFunction{
		"work": func(call lua.CallContext) (int, error) {
			kept = call
			before := call.Budget()
			if err := call.Spend(10); err != nil {
				return 0, err
			}
			mark := call.Mark()
			table, err := call.State().NewTable(0)
			if err != nil {
				return 0, err
			}
			if err := call.Hold(table); err != nil {
				return 0, err
			}
			held := call.Mark() - mark
			call.Release(mark)
			return call.Return(lua.Integer(int64(before-call.Budget())), lua.Integer(int64(held)),
				lua.Integer(int64(call.Mark()-mark)))
		},
		"exhaust": func(call lua.CallContext) (int, error) { return 0, call.Spend(call.Budget() + 1) },
		"reserve": func(call lua.CallContext) (int, error) { return 0, call.Reserve(1 << 40) },
	})
	results, err := runHostSource(test, state, environment, `return work()`)
	if err != nil {
		test.Fatal(err)
	}
	if spent, _ := results[0].Integer(); spent != 10 {
		test.Fatalf("ten instructions were charged as %d", spent)
	}
	if held, _ := results[1].Integer(); held < 1 {
		test.Fatal("a held value was not counted")
	}
	if left, _ := results[2].Integer(); left != 0 {
		test.Fatal("release kept values held after the mark")
	}
	_, err = runHostSource(test, state, environment, `return pcall(exhaust)`)
	if !errors.Is(err, lua.ErrInstructionLimit) {
		test.Fatalf("spending past the budget must end the call: %v", err)
	}
	if err := state.SetMemoryLimit(1 << 20); err != nil {
		test.Fatal(err)
	}
	if _, err := runHostSource(test, state, environment, `return reserve()`); !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatalf("a reservation beyond the limit must be refused: %v", err)
	}
	// a context kept past its call is refused, not obeyed.
	if kept.Budget() != 0 || kept.Mark() != 0 || kept.ArgumentCount() != 0 {
		test.Fatal("a returned context still reports the call")
	}
	for name, err := range map[string]error{
		"Spend": kept.Spend(1), "Reserve": kept.Reserve(1), "Hold": kept.Hold(lua.Nil()),
		"ArgumentError": kept.ArgumentError(0, "x"), "Assign": kept.Assign(lua.Nil(), lua.Nil(), lua.Nil()),
	} {
		if !errors.Is(err, lua.ErrInactiveCallContext) {
			test.Fatalf("%s on a returned context: %v", name, err)
		}
	}
	if _, err := kept.Return(lua.Integer(1)); !errors.Is(err, lua.ErrInactiveCallContext) {
		test.Fatalf("Return on a returned context: %v", err)
	}
	if _, err := kept.IntegerArgument(0); !errors.Is(err, lua.ErrInactiveCallContext) {
		test.Fatalf("IntegerArgument on a returned context: %v", err)
	}
}

func TestHostFunctionsRefuseAnotherStatesValues(test *testing.T) {
	other := lua.NewState()
	defer other.Close()
	foreign, err := other.NewTable(0)
	if err != nil {
		test.Fatal(err)
	}
	failures := map[string]error{}
	state, environment := hostEnvironment(test, map[string]lua.HostFunction{
		"misuse": func(call lua.CallContext) (int, error) {
			_, failures["Index"] = call.Index(foreign, lua.Integer(1))
			failures["Assign"] = call.Assign(call.Argument(0), lua.Integer(1), foreign)
			_, failures["LessThan"] = call.LessThan(foreign, foreign)
			_, failures["Length"] = call.Length(foreign)
			_, failures["ToString"] = call.ToString(foreign)
			failures["Hold"] = call.Hold(foreign)
			_, failures["Return"] = call.Return(foreign)
			return 0, nil
		},
	})
	if _, err := runHostSource(test, state, environment, `misuse({})`); err != nil {
		test.Fatal(err)
	}
	for name, err := range failures {
		if !errors.Is(err, lua.ErrInvalidValue) {
			test.Fatalf("%s accepted a value of another state: %v", name, err)
		}
	}
	if len(failures) != 7 {
		test.Fatal("the host function did not run")
	}
	if _, numeric := state.ToNumber(foreign); numeric {
		test.Fatal("ToNumber accepted a value of another state")
	}
	if state.Metamethod(foreign, "__index").Kind() != lua.NilKind {
		test.Fatal("Metamethod accepted a value of another state")
	}
}

func TestOpenLibraryNamesItsFunctions(test *testing.T) {
	state, environment := hostEnvironment(test, nil)
	library, err := state.OpenLibrary(environment, "shapes", map[string]lua.HostFunction{
		"area": func(call lua.CallContext) (int, error) {
			side, err := call.IntegerArgument(0)
			return 1, errors.Join(err, call.SetResult(0, lua.Integer(side*side)))
		},
	})
	if err != nil {
		test.Fatal(err)
	}
	if err := state.SetStringMethods(library); err != nil {
		test.Fatal(err)
	}
	results, err := runHostSource(test, state, environment, `
		return shapes.area(4), select(2, pcall(shapes.area, {})), ("5"):area(), "10" + 1, -"2"`)
	if err != nil {
		test.Fatal(err)
	}
	if text := hostText(test, state, results[1]); text != "bad argument #1 to 'shapes.area' (number expected, got table)" {
		test.Fatalf("a library function called from a host function is named %q", text)
	}
	for index, expected := range map[int]int64{0: 16, 2: 25, 3: 11, 4: -2} {
		if integer, _ := results[index].Integer(); integer != expected {
			test.Fatalf("result %d: %d, expected %d", index, integer, expected)
		}
	}
	metatable, _ := state.Metatable(results[1])
	if metatable.Kind() != lua.TableKind || state.Metamethod(results[1], "__index") != library {
		test.Fatal("a string's metatable does not lead to the methods given")
	}
	if state.Metamethod(results[1], "__never") != lua.Nil() || state.Metamethod(library, "__index") != lua.Nil() {
		test.Fatal("a metamethod was reported where there is none")
	}
}

func TestValueConversions(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	text, _ := state.String(" 0x10 ")
	if number, numeric := state.ToNumber(text); !numeric || number != lua.Integer(16) {
		test.Fatal("a string spelling a number was not converted")
	}
	if spelled, valid := state.ToText(lua.Float(2)); !valid || spelled != "2.0" {
		test.Fatalf("a float as text: %q", spelled)
	}
	if _, valid := state.ToText(lua.Boolean(true)); valid {
		test.Fatal("a boolean has no text")
	}
	if integer, exact := lua.Float(3).ToInteger(); !exact || integer != 3 {
		test.Fatal("a float with an integer value was not converted")
	}
	if _, exact := lua.Float(3.5).ToInteger(); exact {
		test.Fatal("a float with a fraction was converted")
	}
	if _, exact := text.ToInteger(); exact {
		test.Fatal("a string is not an integer")
	}
	table, _ := state.NewTableWithCapacity(4, 100)
	names := map[string]lua.Value{
		"nil": lua.Nil(), "boolean": lua.Boolean(false), "number": lua.Integer(1), "string": text, "table": table,
	}
	for name, value := range names {
		if value.TypeName() != name {
			test.Fatalf("%s is called %s", name, value.TypeName())
		}
	}
	second, _ := state.NewTable(0)
	if lua.Integer(5).Identity() != 0 || table.Identity() == 0 || table.Identity() == second.Identity() {
		test.Fatal("identities do not tell objects apart")
	}
	if _, err := state.NewTableWithCapacity(0, 1<<31); !errors.Is(err, lua.ErrTooLarge) {
		test.Fatalf("a table too large for any state: %v", err)
	}
	// two fresh states give their first string the same handle bits; only the owner differs.
	first, other := lua.NewState(), lua.NewState()
	defer first.Close()
	defer other.Close()
	own, _ := first.String("7")
	foreign, _ := other.String("12")
	if _, numeric := first.ToNumber(foreign); numeric {
		test.Fatal("ToNumber read a string of another state")
	}
	if _, valid := first.ToText(foreign); valid {
		test.Fatal("ToText read a string of another state")
	}
	if number, numeric := first.ToNumber(own); !numeric || number != lua.Integer(7) {
		test.Fatal("ToNumber refused a string of its own state")
	}
	if _, isFloat := lua.CanonicalFloat(1.5).Float(); !isFloat {
		test.Fatal("a canonical float is a float")
	}
}

func TestAHostFunctionKeepsWhatItCaptured(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	text, _ := state.String(strings.Repeat("kept ", 3))
	table, _ := state.NewTable(0)
	if err := state.Set(table, lua.Integer(1), text); err != nil {
		test.Fatal(err)
	}
	created, err := state.NewHostFunction(func(call lua.CallContext) (int, error) {
		first, err := call.Index(call.Captured(0), lua.Integer(1))
		if err != nil {
			return 0, err
		}
		return call.Return(first, call.Captured(1), call.Captured(2), call.Captured(-1))
	}, table, lua.Integer(5))
	if err != nil {
		test.Fatal(err)
	}
	function, err := state.Retain(created)
	if err != nil {
		test.Fatal(err)
	}
	defer function.Close()
	// churn the heap, so that a table and a string nothing kept would have their slots reused.
	for range 3 {
		if _, err := state.Collect(); err != nil {
			test.Fatal(err)
		}
		for range 64 {
			state.NewTable(0)
		}
	}
	results, err := state.Call(created, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	if hostText(test, state, results[0]) != "kept kept kept " || results[1] != lua.Integer(5) ||
		results[2] != lua.Nil() || results[3] != lua.Nil() {
		test.Fatal("a host function lost what it captured")
	}
	other := lua.NewState()
	defer other.Close()
	foreign, _ := other.NewTable(0)
	if _, err := state.NewHostFunction(func(lua.CallContext) (int, error) { return 0, nil }, foreign); err == nil {
		test.Fatal("a host function captured a value of another state")
	}
}
