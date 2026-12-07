package library

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/magisterai/lua"
)

// fuzzState is a state that a script cannot keep busy or fill.
func fuzzState(test *testing.T) *lua.State {
	test.Helper()
	state := newState(test)
	if err := state.SetLimits(200_000, 100); err != nil {
		test.Fatal(err)
	}
	if err := state.SetMemoryLimit(16 << 20); err != nil {
		test.Fatal(err)
	}
	return state
}

// same reports whether two numbers are one value of one type. two nans are.
func same(first, second lua.Value) bool {
	if first == second {
		return true
	}
	x, firstFloat := first.Float()
	y, secondFloat := second.Float()
	return firstFloat && secondFloat && x != x && y != y
}

// asInteger is a float as the integer math.floor and math.ceil give when it has one.
func asInteger(number float64) lua.Value {
	if number >= -9223372036854775808.0 && number < 9223372036854775808.0 {
		return lua.Integer(int64(number))
	}
	return lua.Float(number)
}

const mathChunk = `local a, b, x, y = ...
	local function try(f, ...)
		local ok, result = pcall(f, ...)
		if ok then return result end
		return "error"
	end
	return math.abs(a), math.abs(x), math.floor(x), math.ceil(x), math.tointeger(x), math.tointeger(a),
		math.ult(a, b), math.max(a, b), math.min(a, b), math.max(x, y), math.min(x, y),
		try(math.fmod, a, b), try(math.fmod, x, y), math.type(a), math.type(x), math.type("1"),
		try(function() return a // b end), try(function() return a % b end), math.sqrt(x), math.floor(a),
		math.modf(x)`

// the math functions whose results the manual fixes are computed here a second time, in go, from
// what the manual says, and the two must agree for any integers and floats: in the value, in
// whether it is an integer or a float, and in the sign of a zero.
func FuzzMathFunctions(fuzz *testing.F) {
	for _, seed := range []struct {
		a, b int64
		x, y float64
	}{
		{0, 0, 0, 0}, {1, 2, 1.5, -2.5}, {-7, 3, -7.25, 3}, {7, -3, 7.25, -3}, {math.MinInt64, -1, math.Inf(1), 1},
		{math.MaxInt64, 1, math.Inf(-1), 0}, {math.MinInt64, 0, math.NaN(), math.NaN()}, {5, -1, 9.223372036854775807e18, 2},
		{-1, math.MinInt64, -9.223372036854775808e18, -0.0}, {3, 3, math.Copysign(0, -1), 0}, {1, -1, 2.5, math.Inf(1)},
		{0, 1, 1e308, 1e-308}, {9007199254740993, 2, 9007199254740992, 3}, {-5, 5, -0.5, 0.25},
	} {
		fuzz.Add(seed.a, seed.b, seed.x, seed.y)
	}
	fuzz.Fuzz(func(test *testing.T, a, b int64, x, y float64) {
		state := fuzzState(test)
		function := chunk(test, state, mathChunk)
		results, err := state.Call(function, []lua.Value{lua.Integer(a), lua.Integer(b), lua.Float(x), lua.Float(y)}, nil)
		if err != nil {
			test.Fatalf("%d %d %v %v: %v", a, b, x, y, err)
		}
		text := func(value string) lua.Value {
			made, err := state.String(value)
			if err != nil {
				test.Fatal(err)
			}
			return made
		}
		failed := text("error")
		magnitude := a
		if a < 0 {
			magnitude = -a
		}
		whole := lua.Nil()
		if x == math.Floor(x) && x >= -9223372036854775808.0 && x < 9223372036854775808.0 {
			whole = lua.Integer(int64(x))
		}
		larger, smaller := x, x
		if x < y {
			larger = y
		}
		if y < x {
			smaller = y
		}
		remainder, quotient, modulo := failed, failed, failed
		switch b {
		case 0:
		case -1:
			// the one division that overflows: the reference gives zero and the wrapped quotient.
			remainder, quotient, modulo = lua.Integer(0), lua.Integer(-a), lua.Integer(0)
		default:
			remainder = lua.Integer(a % b)
			floored, rest := a/b, a%b
			if rest != 0 && (rest^b) < 0 {
				floored, rest = floored-1, rest+b
			}
			quotient, modulo = lua.Integer(floored), lua.Integer(rest)
		}
		integral := math.Floor(x)
		if x < 0 {
			integral = math.Ceil(x)
		}
		fraction := 0.0
		if x != integral {
			fraction = x - integral
		}
		expected := []lua.Value{
			lua.Integer(magnitude), lua.Float(math.Abs(x)), asInteger(math.Floor(x)), asInteger(math.Ceil(x)), whole,
			lua.Integer(a), lua.Boolean(uint64(a) < uint64(b)), lua.Integer(max(a, b)), lua.Integer(min(a, b)),
			lua.Float(larger), lua.Float(smaller), remainder, lua.Float(math.Mod(x, y)), text("integer"), text("float"),
			lua.Nil(), quotient, modulo, lua.Float(math.Sqrt(x)), lua.Integer(a), asInteger(integral), lua.Float(fraction),
		}
		if len(results) != len(expected) {
			test.Fatalf("%d results, expected %d", len(results), len(expected))
		}
		for index := range expected {
			if !same(results[index], expected[index]) {
				test.Errorf("math(%d, %d, %v, %v): result %d is %v, expected %v", a, b, x, y, index+1,
					describe(state, results[index]), describe(state, expected[index]))
			}
		}
	})
}

func describe(state *lua.State, value lua.Value) string {
	if integer, ok := value.Integer(); ok {
		return "integer " + strconv.FormatInt(integer, 10)
	}
	if number, ok := value.Float(); ok {
		return "float " + strconv.FormatFloat(number, 'g', -1, 64)
	}
	if text, err := state.Text(value); err == nil {
		return strconv.Quote(text)
	}
	return value.TypeName()
}

const tableChunk = `local t = {}
	return function(operation, a, b, c)
		if operation == 0 then table.insert(t, a) return #t
		elseif operation == 1 then return pcall(table.insert, t, a, b)
		elseif operation == 2 then return pcall(table.remove, t)
		elseif operation == 3 then return pcall(table.remove, t, a)
		elseif operation == 4 then table.sort(t) return #t
		elseif operation == 5 then table.sort(t, function(x, y) return x > y end) return #t
		elseif operation == 6 then return pcall(table.concat, t, ",", a, b)
		elseif operation == 7 then return pcall(table.move, t, a, b, c)
		elseif operation == 8 then return table.unpack(t, a, b)
		end
		return #t, table.unpack(t)
	end`

// a list is worked on with the functions of the table library, as a script of bytes says, and
// with the same steps on a go slice. after every step the function's results, and at the end
// the whole list, are what the slice says: whether a position is out of bounds included.
func FuzzTableOperations(fuzz *testing.F) {
	for _, seed := range []string{
		"", "\x00\x05\x00\x03\x00\x09", "\x00\x01\x00\x02\x01\x00\x07\x01\x05\x08\x03\x01\x03\x00\x02\x02",
		"\x00\x03\x00\x01\x00\x02\x04\x05\x06\x01\x03\x06\x00\x09\x08\x01\x02",
		"\x00\x01\x00\x02\x00\x03\x00\x04\x07\x02\x03\x01\x07\x01\x02\x04\x07\x03\x02\x01\x08\x02\x04",
		"\x03\x00\x03\x01\x03\x02\x02\x02\x01\x00\x09\x01\x09\x09\x06\x00\x00\x06\x02\x01",
	} {
		fuzz.Add([]byte(seed))
	}
	fuzz.Fuzz(func(test *testing.T, script []byte) {
		if len(script) > 256 {
			return
		}
		state := fuzzState(test)
		made, err := state.Call(chunk(test, state, tableChunk), nil, nil)
		if err != nil {
			test.Fatal(err)
		}
		apply := made[0]
		kept, _ := state.Retain(apply)
		defer kept.Close()
		var list []int64
		run := func(arguments ...int64) []lua.Value {
			values := make([]lua.Value, len(arguments))
			for index, argument := range arguments {
				values[index] = lua.Integer(argument)
			}
			results, err := state.Call(apply, values, nil)
			if err != nil {
				test.Fatalf("%v with %v: %v", arguments, list, err)
			}
			return results
		}
		// expect compares what a step returned with what the slice says it returns.
		expect := func(step string, results []lua.Value, expected ...lua.Value) {
			if len(results) < len(expected) {
				test.Fatalf("%s with %v returned %d values, expected %d", step, list, len(results), len(expected))
			}
			for index, value := range expected {
				if !same(results[index], value) {
					test.Fatalf("%s with %v: result %d is %s, expected %s", step, list, index+1,
						describe(state, results[index]), describe(state, value))
				}
			}
		}
		integers := func(values []int64) []lua.Value {
			made := make([]lua.Value, len(values))
			for index, value := range values {
				made[index] = lua.Integer(value)
			}
			return made
		}
		next := func() int64 {
			if len(script) == 0 {
				return 0
			}
			value := script[0]
			script = script[1:]
			return int64(value)
		}
		for len(script) != 0 {
			count := int64(len(list))
			// a position is taken from a little outside the list to a little past its end.
			position := func() int64 { return next()%(count+4) - 1 }
			switch operation := next() % 9; operation {
			case 0:
				if count >= 64 {
					continue
				}
				value := int64(int8(next()))
				list = append(list, value)
				expect("insert", run(0, value), lua.Integer(count+1))
			case 1:
				at, value := position(), int64(int8(next()))
				valid := at >= 1 && at <= count+1 && count < 64
				if count >= 64 {
					continue
				}
				expect("insert at", run(1, at, value), lua.Boolean(valid))
				if valid {
					list = slices.Insert(list, int(at-1), value)
				}
			case 2:
				if count == 0 {
					expect("remove", run(2), lua.Boolean(true), lua.Nil())
					continue
				}
				expect("remove", run(2), lua.Boolean(true), lua.Integer(list[count-1]))
				list = list[:count-1]
			case 3:
				at := position()
				switch {
				case at >= 1 && at <= count:
					expect("remove at", run(3, at), lua.Boolean(true), lua.Integer(list[at-1]))
					list = slices.Delete(list, int(at-1), int(at))
				case at == count || at == count+1:
					// the position after the last element, and zero in an empty list, hold nothing.
					expect("remove past", run(3, at), lua.Boolean(true), lua.Nil())
				default:
					expect("remove outside", run(3, at), lua.Boolean(false))
				}
			case 4:
				slices.Sort(list)
				expect("sort", run(4), lua.Integer(count))
			case 5:
				slices.SortFunc(list, func(first, second int64) int { return int(second - first) })
				expect("sort down", run(5), lua.Integer(count))
			case 6:
				from, to := position(), position()
				valid := from > to || from >= 1 && to <= count
				results := run(6, from, to)
				expect("concat", results, lua.Boolean(valid))
				if valid {
					var pieces []string
					for index := from; index <= to; index++ {
						pieces = append(pieces, strconv.FormatInt(list[index-1], 10))
					}
					if text, _ := state.Text(results[1]); text != strings.Join(pieces, ",") {
						test.Fatalf("concat %d to %d of %v is %q", from, to, list, text)
					}
				}
			case 7:
				// only moves that leave a list with no hole: from inside it to inside or just past it.
				if count == 0 {
					continue
				}
				from := next()%count + 1
				to := from - 1 + next()%(count-from+2)
				target := next()%(count+1) + 1
				moved := slices.Clone(list[from-1 : to])
				if grown := int(target-1) + len(moved); grown > 64 {
					continue
				} else if grown > len(list) {
					list = append(list, make([]int64, grown-len(list))...)
				}
				copy(list[target-1:], moved)
				expect("move", run(7, from, to, target), lua.Boolean(true))
			case 8:
				if count == 0 {
					continue
				}
				from := next()%count + 1
				to := from - 1 + next()%(count-from+2)
				expect("unpack", run(8, from, to), integers(list[from-1:to])...)
				if results := run(8, from, to); len(results) != int(to-from+1) {
					test.Fatalf("unpack %d to %d of %v gave %d values", from, to, list, len(results))
				}
			}
		}
		expect("the list at the end", run(9), append([]lua.Value{lua.Integer(int64(len(list)))}, integers(list)...)...)
	})
}

// the arguments a script may hand the table, math and utf8 functions: every type, the numbers
// at the edges, tables with and without metamethods, and functions that fail.
var fuzzArguments = []string{
	"nil", "0", "1", "-1", "2", "255", "2^31", "2^53", "math.maxinteger", "math.mininteger", "0.5", "-0.0", "1e308",
	"0/0", "1/0", "-1/0", `"x"`, `"10"`, `""`, `"\xff\xfe"`, `"h\xc3\xa9llo"`, "{}", "list", "big", "proxy", "print",
	"true", "function(a, b) return a < b end", "function() return true end", `function() error("x") end`,
}

var fuzzFunctions = []string{
	"table.concat", "table.insert", "table.remove", "table.move", "table.pack", "table.unpack", "table.sort",
	"table.create", "math.abs", "math.ceil", "math.floor", "math.fmod", "math.max", "math.min", "math.modf", "math.sqrt",
	"math.tointeger", "math.type", "math.ult", "math.random", "math.randomseed", "math.exp", "math.log", "math.sin",
	"math.cos", "math.tan", "math.asin", "math.acos", "math.atan", "math.deg", "math.rad", "utf8.char", "utf8.codepoint",
	"utf8.len", "utf8.offset", "utf8.codes", "select", "ipairs", "next",
}

// whatever a script hands the functions of the table, math and utf8 libraries, a call ends: with
// a result, with an error of lua's, or with the limit on instructions or memory. nothing else
// comes back to the host, and the state runs the next script.
func FuzzLibraryArguments(fuzz *testing.F) {
	for _, seed := range []string{
		"", "\x00\x18\x10\x01\x08", "\x03\x18\x01\x08\x02", "\x05\x18\x01\x07\x00", "\x06\x17\x1b\x00\x00",
		"\x06\x16\x1d\x00\x00", "\x01\x18\x01\x16\x00", "\x13\x09\x08\x00\x00", "\x1f\x08\x07\x06\x05",
		"\x23\x14\x01\x00\x00\x21\x13\x09\x08\x00", "\x07\x08\x08\x00\x00\x00\x17\x10\x01\x07",
	} {
		fuzz.Add([]byte(seed))
	}
	fuzz.Fuzz(func(test *testing.T, calls []byte) {
		if len(calls) > 100 {
			return
		}
		var source strings.Builder
		source.WriteString(`local list, big = {1, 2, 3, "a"}, {}
			for index = 1, 1000 do big[index] = index end
			local proxy = setmetatable({}, {__index = function(_, key) return key end, __newindex = function() end,
				__len = function() return 5 end})
			`)
		for ; len(calls) >= 5; calls = calls[5:] {
			function := fuzzFunctions[int(calls[0])%len(fuzzFunctions)]
			fmt.Fprintf(&source, "pcall(%s", function)
			if function == "utf8.codes" {
				// the iterator it returns is what there is to run.
				source.WriteString(", nil) pcall(function(...) for _ in utf8.codes(...) do end end")
			}
			for _, choice := range calls[1 : 1+int(calls[0])/len(fuzzFunctions)%5] {
				source.WriteString(", " + fuzzArguments[int(choice)%len(fuzzArguments)])
			}
			source.WriteString(")\n")
		}
		source.WriteString("return 1")
		state := fuzzState(test)
		_, err := state.Call(chunk(test, state, source.String()), nil, nil)
		if err != nil && !errors.Is(err, lua.ErrInstructionLimit) && !errors.Is(err, lua.ErrMemoryLimit) {
			test.Fatalf("%v\n%s", err, source.String())
		}
		results, err := state.Call(chunk(test, state, "return 1 + 1"), nil, nil)
		if err != nil || len(results) != 1 || results[0] != lua.Integer(2) {
			test.Fatalf("the state did not run the next script: %v %v\n%s", results, err, source.String())
		}
	})
}
