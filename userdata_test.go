package lua_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/library"
)

// a counter is what the tests wrap: a value of the host's with a method or two.
type counter struct{ count int }

func counterOf(call lua.CallContext, index int) (*counter, error) {
	held, _ := call.State().Userdata(call.Argument(index))
	wrapped, isCounter := held.(*counter)
	if !isCounter {
		return nil, call.ArgumentTypeError(index, "Counter")
	}
	return wrapped, nil
}

// userdataEnvironment has a constructor of counters whose metatable gives them methods.
func userdataEnvironment(test *testing.T, state *lua.State) lua.Value {
	test.Helper()
	metatable, err := state.NewTable(0)
	if err != nil {
		test.Fatal(err)
	}
	if _, err := state.Retain(metatable); err != nil {
		test.Fatal(err)
	}
	host := lua.NewLibrary("", func(state *lua.State, members lua.Value) error {
		methods, err := state.NewTable(0)
		if err != nil {
			return err
		}
		if err := state.SetFunctions(methods, map[string]lua.HostFunction{
			"add": func(call lua.CallContext) (int, error) {
				wrapped, err := counterOf(call, 0)
				if err != nil {
					return 0, err
				}
				amount, err := call.IntegerArgument(1)
				wrapped.count += int(amount)
				return call.Return(lua.Integer(int64(wrapped.count)))
			},
		}); err != nil {
			return err
		}
		if err := state.SetFunctions(metatable, map[string]lua.HostFunction{
			"__len": func(call lua.CallContext) (int, error) {
				wrapped, err := counterOf(call, 0)
				if err != nil {
					return 0, err
				}
				return call.Return(lua.Integer(int64(wrapped.count)))
			},
			"__eq": func(call lua.CallContext) (int, error) {
				left, _ := counterOf(call, 0)
				right, _ := counterOf(call, 1)
				return call.Return(lua.Boolean(left != nil && right != nil && left.count == right.count))
			},
		}); err != nil {
			return err
		}
		for name, value := range map[string]lua.Value{"__index": methods} {
			key, _ := state.String(name)
			if err := state.Set(metatable, key, value); err != nil {
				return err
			}
		}
		name, _ := state.String("__name")
		named, _ := state.String("Counter")
		if err := state.Set(metatable, name, named); err != nil {
			return err
		}
		return state.SetFunctions(members, map[string]lua.HostFunction{
			"counter": func(call lua.CallContext) (int, error) {
				start, err := call.OptionalInteger(0, 0)
				if err != nil {
					return 0, err
				}
				userdata, err := call.State().NewUserdata(&counter{count: int(start)}, 64, 1)
				if err != nil {
					return 0, err
				}
				if err := call.State().SetMetatable(userdata, metatable); err != nil {
					return 0, err
				}
				return call.Return(userdata)
			},
			"light": func(call lua.CallContext) (int, error) {
				number, err := call.IntegerArgument(0)
				return 1, errors.Join(err, call.SetResult(0, lua.LightUserdata(uint64(number))))
			},
		})
	})
	environment, err := state.NewEnvironment(lua.Base, lua.Debug, library.String, library.Math, host)
	if err != nil {
		test.Fatal(err)
	}
	return environment
}

func runUserdataSource(test *testing.T, state *lua.State, source string) []lua.Value {
	test.Helper()
	results, err := runHostSource(test, state, userdataEnvironment(test, state), source)
	if err != nil {
		test.Fatal(err)
	}
	return results
}

func TestAUserdataIsAValueOfTheHosts(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	results := runUserdataSource(test, state, `local c, d = counter(5), counter(5)
		local key = {[c] = "found"}
		return type(c), c:add(2), #c, c == d, d:add(2) and c == d, c == c, rawequal(c, d), key[c], key[d],
			tostring(c):match("^Counter: 0x%x+$") ~= nil, getmetatable(c).__name, c, math.type(c)`)
	for index, expected := range map[int]lua.Value{1: lua.Integer(7), 2: lua.Integer(7), 3: lua.Boolean(false),
		4: lua.Boolean(true), 5: lua.Boolean(true), 6: lua.Boolean(false), 8: lua.Nil(), 9: lua.Boolean(true),
		12: lua.Nil()} {
		if results[index] != expected {
			test.Fatalf("result %d is %v, expected %v", index, results[index], expected)
		}
	}
	if hostText(test, state, results[0]) != "userdata" || hostText(test, state, results[7]) != "found" ||
		hostText(test, state, results[10]) != "Counter" {
		test.Fatal("a userdata's type, use as a key or metatable is wrong")
	}
	held, isUserdata := state.Userdata(results[11])
	if wrapped, isCounter := held.(*counter); !isUserdata || !isCounter || wrapped.count != 7 ||
		results[11].Kind() != lua.UserdataKind {
		test.Fatalf("the host did not get its value back: %v", held)
	}
	if _, isUserdata := state.Userdata(lua.Integer(1)); isUserdata {
		test.Fatal("a number was taken for a userdata")
	}
	other := lua.NewState()
	defer other.Close()
	if _, isUserdata := other.Userdata(results[11]); isUserdata {
		test.Fatal("a userdata of another state was accepted")
	}
}

func TestErrorsNameAUserdataByItsMetatable(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	results := runUserdataSource(test, state, `local c = counter()
		local function message(f, ...) return select(2, pcall(f, ...)) end
		return message(function() return c + 1 end), message(function() return c() end),
			message(function() return c.missing.field end), message(math.floor, c), message(c.add, 1, 2),
			message(setmetatable, c, {}), message(function() return c < c end), message(string.rep, c)`)
	for index, expected := range []string{
		"attempt to perform arithmetic on a Counter value (upvalue 'c')",
		"attempt to call a Counter value (upvalue 'c')",
		"attempt to index a nil value (field 'missing')",
		"bad argument #1 to 'math.floor' (number expected, got Counter)",
		"bad argument #1 to '?' (Counter expected, got number)",
		"bad argument #1 to 'setmetatable' (table expected, got Counter)",
		"attempt to compare two Counter values",
		"bad argument #1 to 'string.rep' (string expected, got Counter)",
	} {
		if text := hostText(test, state, results[index]); !strings.HasSuffix(text, expected) {
			test.Errorf("message %d is %q, expected to end %q", index, text, expected)
		}
	}
}

// a userdata lives while something reaches it, keeps its metatable and user value alive, and is
// finalized and collected like a table. what it stands for is charged until then.
func TestAUserdataIsCollected(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	before, _ := state.MemoryUsage()
	userdata, err := state.NewUserdata(&counter{count: 1}, 1<<20, 2)
	if err != nil {
		test.Fatal(err)
	}
	charged, _ := state.MemoryUsage()
	if charged-before < 1<<20 {
		test.Fatalf("a userdata that stands for a megabyte is charged %d bytes", charged-before)
	}
	kept, err := state.Retain(userdata)
	if err != nil {
		test.Fatal(err)
	}
	metatable, _ := state.NewTable(0)
	attached, _ := state.NewTable(0)
	if err := errors.Join(state.SetMetatable(userdata, metatable), state.SetUserValue(userdata, 1, attached)); err != nil {
		test.Fatal(err)
	}
	finalized := 0
	if err := state.SetFinalizer(userdata, func(state *lua.State, value lua.Value) error {
		if held, _ := state.Userdata(value); held.(*counter).count == 1 {
			finalized++
		}
		return nil
	}); err != nil {
		test.Fatal(err)
	}
	if _, err := state.Collect(); err != nil {
		test.Fatal(err)
	}
	found, _ := state.Metatable(userdata)
	value, _ := state.UserValue(userdata, 1)
	if _, alive := state.Userdata(userdata); !alive || found != metatable || value != attached || finalized != 0 {
		test.Fatal("a userdata that is held lost something")
	}
	if _, err := state.Get(metatable, lua.Integer(1)); err != nil {
		test.Fatalf("a userdata did not keep its metatable alive: %v", err)
	}
	if _, err := state.Get(attached, lua.Integer(1)); err != nil {
		test.Fatalf("a userdata did not keep its user value alive: %v", err)
	}
	kept.Close()
	for range 2 {
		if _, err := state.Collect(); err != nil {
			test.Fatal(err)
		}
	}
	if _, alive := state.Userdata(userdata); alive || finalized != 1 {
		test.Fatalf("a userdata nothing reaches is alive, or was finalized %d times", finalized)
	}
	// the names of the metamethods stay, which the first metatable had the state intern.
	if after, _ := state.MemoryUsage(); after-before > 4096 {
		test.Fatalf("%d bytes are charged after the userdata is gone; %d with it", after, charged)
	}
	if err := state.SetMemoryLimit(1 << 20); err != nil {
		test.Fatal(err)
	}
	if _, err := state.NewUserdata(nil, 2<<20, 0); !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatalf("a userdata larger than the limit: %v", err)
	}
}

func TestScriptsFinalizeAndCloseUserdata(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	results := runUserdataSource(test, state, `local log = {}
		do
			local c = counter(3)
			local metatable = getmetatable(c)
			metatable.__close = function(value) log[#log + 1] = "closed " .. #value end
			metatable.__gc = function(value) log[#log + 1] = "collected " .. #value end
			-- a metatable that has __gc when it is given registers the userdata.
			debug.setmetatable(c, metatable)
			do local scoped <close> = c end
		end
		collectgarbage(); collectgarbage()
		local weak = setmetatable({}, {__mode = "v"})
		weak[1] = counter()
		collectgarbage()
		return log[1], log[2], weak[1]`)
	if hostText(test, state, results[0]) != "closed 3" || hostText(test, state, results[1]) != "collected 3" ||
		results[2] != lua.Nil() {
		test.Fatalf("a userdata was not closed, finalized and cleared from a weak table: %v", results)
	}
}

func TestUserValuesAndLightUserdata(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	results := runUserdataSource(test, state, `local c, t = counter(), {}
		local before, had = debug.getuservalue(c)
		local returned = debug.setuservalue(c, t)
		local value, has = debug.getuservalue(c, 1)
		return before, had, returned == c, value == t, has, debug.getuservalue(c, 2), debug.setuservalue(c, 1, 2),
			light(7) == light(7), light(7) == light(8), type(light(7)), ({[light(7)] = "key"})[light(7)], light(9)`)
	for index, expected := range map[int]lua.Value{0: lua.Nil(), 1: lua.Boolean(true), 2: lua.Boolean(true),
		3: lua.Boolean(true), 4: lua.Boolean(true), 5: lua.Nil(), 6: lua.Nil(), 7: lua.Boolean(true),
		8: lua.Boolean(false), 11: lua.LightUserdata(9)} {
		if results[index] != expected {
			test.Fatalf("result %d is %v, expected %v", index, results[index], expected)
		}
	}
	number, isLight := results[11].LightUserdata()
	if !isLight || number != 9 || results[11].Kind() != lua.LightUserdataKind {
		test.Fatal("a light userdata did not come back as its number")
	}
	if hostText(test, state, results[9]) != "userdata" || hostText(test, state, results[10]) != "key" {
		test.Fatal("a light userdata's type or use as a key is wrong")
	}
	if _, isUserdata := state.Userdata(results[11]); isUserdata {
		test.Fatal("a light userdata was taken for a full one")
	}
}
