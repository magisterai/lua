package lua_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/library"
)

// an operator applied to numeric constants is the constant: the program is the one that was
// written with the result.
func TestConstantExpressionsCompileToConstants(test *testing.T) {
	for expression, constant := range map[string]string{
		"2 * 3 + 1": "7", "-5": "-5", "- - 5": "5", "2 ^ 10": "1024.0", "7 // 2": "3", "7 / 2": "3.5",
		"(1 + 2) * (3 + 4)": "21", "1 << 4 | 1": "17", "~0": "-1", "3.0 | 0": "3", "5.5 % -2": "-0.5",
		"not nil": "true", "not 0": "false", "not (not false)": "false", "9223372036854775807 + 1": "math.mininteger",
		"t[1 + 1]": "t[2]", "t[2 * 100]": "t[200]", "{[1 + 1] = 2 + 2}": "{[2] = 4}", "f(1 + 1, 2 ^ 2)": "f(2, 4.0)",
		"x + (2 * 3)": "x + 6", "x == 1 + 1": "x == 2",
	} {
		if constant == "math.mininteger" {
			constant = "-9223372036854775807 - 1"
		}
		folded, err := lua.Compile("folded.lua", "local t, f, x = ... return "+expression)
		if err != nil {
			test.Fatal(err)
		}
		written, err := lua.Compile("folded.lua", "local t, f, x = ... return "+constant)
		if err != nil {
			test.Fatal(err)
		}
		if folded.Listing() != written.Listing() {
			test.Errorf("%s is not compiled as %s:\n%s\n%s", expression, constant, folded.Listing(), written.Listing())
		}
	}
	// a const local whose value is known is that value wherever it is named, and nothing else.
	named, _ := lua.Compile("folded.lua", "local t = ...\nlocal A <const> = 1 + 1\nlocal S <const> = 'name'\n"+
		"local B <const> = A * 100\nreturn t[A], t[S], B + 1, function() return A, S end")
	written, _ := lua.Compile("folded.lua", "local t = ...\n\n\n\n"+
		"return t[2], t.name, 201, function() return 2, 'name' end")
	if named.Listing() != written.Listing() {
		test.Errorf("constants by name:\n%s\n%s", named.Listing(), written.Listing())
	}
	// a condition that is a constant is a jump or nothing, whatever it is made of.
	whole, _ := lua.Compile("folded.lua", "if 1 + 1 then return 1 end while not true do end return 2")
	plain, _ := lua.Compile("folded.lua", "if 2 then return 1 end while false do end return 2")
	if whole.Listing() != plain.Listing() {
		test.Errorf("a constant condition:\n%s\n%s", whole.Listing(), plain.Listing())
	}
}

// what the compiler computes is what the program would have computed: every operator, on
// operands of each kind and at the edges, gives the same value, of the same type and sign, or
// the same error, written with constants and with variables. the compiler leaves some of these
// to the program, and then the two are one computation.
func TestFoldedAndComputedAgree(test *testing.T) {
	operands := []string{
		"0", "1", "-1", "2", "3", "7", "63", "64", "65", "-64", "255", "0.0", "-0.0", "0.5", "1.0", "-1.5", "2.0",
		"3.75", "1e15", "1e300", "-1e300", "2^53", "2^63", "-2^63", "9223372036854775807", "-9223372036854775807 - 1",
		"9007199254740993", "1/0", "-1/0",
	}
	operators := []string{"+", "-", "*", "/", "//", "%", "^", "&", "|", "~", "<<", ">>"}
	state := lua.NewState()
	defer state.Close()
	if err := state.SetLimits(1<<40, 200); err != nil {
		test.Fatal(err)
	}
	environment, err := state.NewEnvironment(lua.Base, library.String)
	if err != nil {
		test.Fatal(err)
	}
	const compare = "local differences = {}\n" +
		"local function compare(what, constant, computed)\n" +
		"  local first, second = {pcall(constant)}, {pcall(computed)}\n" +
		"  -- an error names the variable it found the value in, which a constant is not.\n" +
		"  first[2], second[2] = tostring(first[2]):gsub(' %b()', ''), tostring(second[2]):gsub(' %b()', '')\n" +
		"  local same = first[1] == second[1] and first[2] == second[2]\n" +
		"  if not same then differences[#differences + 1] = what .. ': ' .. first[2] .. ' and ' .. second[2] end\n" +
		"end\n"
	// one chunk for each left operand: a chunk has a limit of size.
	for _, left := range operands {
		var source strings.Builder
		source.WriteString(compare)
		for _, unary := range []string{"-", "~", "not "} {
			fmt.Fprintf(&source, "do local a = %s compare(%q, function() return %s(%s) end, "+
				"function() return %sa end) end\n", left, unary+left, unary, left, unary)
		}
		for _, right := range operands {
			for _, operator := range operators {
				what := left + " " + operator + " " + right
				fmt.Fprintf(&source, "do local a, b = %s, %s compare(%q, function() return (%s) %s (%s) end, "+
					"function() return a %s b end) end\n", left, right, what, left, operator, right, operator)
			}
		}
		source.WriteString("return #differences, differences[1]")
		results, err := runHostSource(test, state, environment, source.String())
		if err != nil {
			test.Fatal(err)
		}
		if results[0] != lua.Integer(0) {
			test.Fatalf("%v expressions differ, the first: %s", results[0], hostText(test, state, results[1]))
		}
	}
}
