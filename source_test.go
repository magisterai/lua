package lua

import (
	"errors"
	"strings"
	"testing"
)

type sourceCase struct {
	name     string
	source   string
	expected []Value
}

var sourceCases = []sourceCase{
	{"fused comparisons", `local a,b=3,4; local result=0
		if a<b then result=result+1 end; if a<=b then result=result+2 end
		if b>a then result=result+4 end; if b>=a then result=result+8 end
		if a~=b then result=result+16 end; if a==3 then result=result+32 end
		if not (b==4) then result=0 end; return result`, []Value{Integer(63)}},
	{"fused branch operand mutation", `local value=1; local function change() value=9; return 9 end
		if value==change() then return value end; return 0`, []Value{Integer(9)}},
	{"while condition scope", `local value=1; local result=0
		while value<4 do local value=value+5; result=result+value; if result>10 then break end end
		return result,value`, []Value{Integer(12), Integer(1)}},
	{"deep captured recursion", `local function recurse(depth)
		if depth==0 then return 0 end; local value=depth; local function read() return value end
		return recurse(depth-1)+read() end; return recurse(4000)`, []Value{Integer(8002000)}},
	{"nested loop constant lifetimes", `local total,index=0,0; while index<3 do local inside=0
		repeat total=total+2; inside=inside+1 until inside==2; index=index+1 end
		local later=9; while later<11 do total=total+3; later=later+1 end; return total,later`,
		[]Value{Integer(18), Integer(11)}},
	{"loop constant capture lifetime", `local read; local index=0; repeat local value=index+7
		read=function() return value+1 end; index=index+1 until index==2
		local replacement=100; return read(),replacement`, []Value{Integer(9), Integer(100)}},
	{"loop constants with open results", `local function pass(...) return ... end
		local index,total=0,0; while index<3 do local items={pass(7,8,9)}
		total=total+items[2]; index=index+1 end; return total`, []Value{Integer(24)}},
	{"assignment observes old local", `local x=10; local function read() return x end
		x=(false or read())+x; return x`, []Value{Integer(20)}},
	{"assignment call window", `local x,y=5,7; local function add(a,b) return a+b+x end
		x=add(x,y); return x,y`, []Value{Integer(17), Integer(7)}},
	{"assignment short circuit", `local x=10; local function read() return x end
		x=false or read(); local a=x; x=true and read(); return a,x`, []Value{Integer(10), Integer(10)}},
	{"assignment constructor", `local x=11; local function read() return x end
		x={x,read()}; return x[1],x[2]`, []Value{Integer(11), Integer(11)}},
	{"assignment table key mutation", `local x={first=1,second=9}; local function key()
		x={first=3,second=7}; return "second" end; x=x[key()]; return x`, []Value{Integer(7)}},
	{"assignment expression mutation", `local x=1; local function change() x=10; return 2 end
		x=x+change(); return x`, []Value{Integer(12)}},
	{"assignment closure creation", `local x=1; x=function() return x end; return x()==x`, []Value{Boolean(true)}},
	{"assignment discarded mutation", `local x=1; local function change() x=9 end
		x=2,change(); return x`, []Value{Integer(2)}},
	{"assignment result adjustment", `local x,y=1,2; local function results() return 7,8,9 end
		x=results(); y=(results()); return x,y`, []Value{Integer(7), Integer(7)}},
	{"assignment variable arguments", `local function run(...) local x,y=1,2; x=...; return x,y end
		local a,b=run(); return a,b,run(7,8,9)`, []Value{Nil(), Integer(2), Integer(7), Integer(2)}},
	{"assignment environment lookup", `local _ENV={answer=42}; _ENV=answer; return _ENV`, []Value{Integer(42)}},
	{"assignment parenthesized constructor", `local x=9; x=({x}); return x[1]`, []Value{Integer(9)}},
	{"operand mutation", `local left=1; local function change() left=10; return 2 end
		return left+change(),left`, []Value{Integer(12), Integer(10)}},
	{"index mutation", `local first={a=1}; local second={a=2}; local object=first
		local function change() object=second; return "a" end; return object[change()],object.a`,
		[]Value{Integer(2), Integer(2)}},
	{"parenthesized operand mutation", `local left=1; local function change() left=10; return 2 end
		return (left)+change(),left`, []Value{Integer(12), Integer(10)}},
	{"argument mutation", `local function first(x) return 1 end; local function second(x) return 2 end
		local f=first; local function change() f=second; return 0 end; return f(change()),f(0)`,
		[]Value{Integer(1), Integer(2)}},
	{"hexadecimal expressions", `return 0x1e+2, 0x1E-2, 0x1p+2, 0x1.8P-1`,
		[]Value{Integer(32), Integer(28), Float(4), Float(0.75)}},
	{"parenthesized results", `local function f() return 1,2 end; local function g(...) return ... end
		local a,b=(f()); return a,b,g((f()))`, []Value{Integer(1), Nil(), Integer(1)}},
	{"capture before shadowing", `local x=4; local a=function() return x end; local x=7
		local b=function() return x end; return a(),b()`, []Value{Integer(4), Integer(7)}},
	{"scope register reuse", `local a,b; do local x=3; a=function() return x end end
		do local x=9; b=function() return x end end; return a(),b()`, []Value{Integer(3), Integer(9)}},
	{"variadic parameters", `local function f(a,b,...) return a,b,... end
		local x,y=f(1); return x,y,f(1,2,3,4)`,
		[]Value{Integer(1), Nil(), Integer(1), Integer(2), Integer(3), Integer(4)}},
	{"nested call arguments", `local function f(x,y) return x*10+y end
		return f(f(1,2),f(3,4)),f(7,(f(1,2)))`, []Value{Integer(154), Integer(82)}},
	{"precedence", `return 2 + 3 * 4, -7 // 3, -7 % 3, 7 / 2`,
		[]Value{Integer(14), Integer(-3), Integer(2), Float(3.5)}},
	{"numeric boundaries", `return 0xffffffffffffffff, 9223372036854775807 + 1,
		9007199254740993 == 9007199254740992.0, 9007199254740993 > 9007199254740992.0,
		0x1.8p1, 0x1.8, 1e2`,
		[]Value{Integer(-1), Integer(-9223372036854775808), Boolean(false), Boolean(true), Float(3), Float(1.5), Float(100)}},
	{"shadowing", `local x = 3; do local x = x + 4; x = x + 1 end; return x`, []Value{Integer(3)}},
	{"assignment", `local i, t = 1, {}; i, t[i] = i + 1, 20; return i, t[1], t[2]`,
		[]Value{Integer(2), Integer(20), Nil()}},
	{"assignment alias", `local a; a,a = 1,2; return a`, []Value{Integer(1)}},
	{"initializers", `local x=4; local x,y=x+1,x; local a,b,c=7; return x,y,a,b,c`,
		[]Value{Integer(5), Integer(4), Integer(7), Nil(), Nil()}},
	{"truth and short circuit", `local x=0; local function f() x=x+1; return 9 end
		local a=false and f(); local b=0 or f(); local c=nil or f(); return a,b,c,x,not 0`,
		[]Value{Boolean(false), Integer(0), Integer(9), Integer(1), Boolean(false)}},
	{"branches", `local x=0; if false then x=1 elseif 3>2 then x=2 else x=3 end; return x`, []Value{Integer(2)}},
	{"loops", `local x=0; while x<20 do x=x+1; if x==7 then break end end
		repeat local y=x+1; x=y until y==10; return x`, []Value{Integer(10)}},
	{"recursive local", `local function sum(n) if n==0 then return 0 end; return n+sum(n-1) end
		return sum(100)`, []Value{Integer(5050)}},
	{"shared captures", `local function make() local n=0
		return function() n=n+1; return n end, function() return n end end
		local increment,read=make(); local a=increment(); return a,read(),increment(),read()`,
		[]Value{Integer(1), Integer(1), Integer(2), Integer(2)}},
	{"transitive captures", `local function outer(x) return function() return function() x=x+1; return x end end end
		local middle=outer(9); local f=middle(); return f(),f()`, []Value{Integer(10), Integer(11)}},
	{"independent captures", `local function make(x) return function() x=x+1; return x end end
		local a,b=make(0),make(10); return a(),b(),a(),b()`, []Value{Integer(1), Integer(11), Integer(2), Integer(12)}},
	{"loop captures", `local t={}; local i=1; while i<=3 do local x=i; t[i]=function() return x end; i=i+1 end
		return t[1](),t[2](),t[3]()`, []Value{Integer(1), Integer(2), Integer(3)}},
	{"break captures", `local f; while true do local x=7; f=function() return x end; break end
		local y=99; return f(),y`, []Value{Integer(7), Integer(99)}},
	{"repeat captures", `local t={}; local i=0; repeat local x=i; i=i+1; t[i]=function() return x end until i==3
		return t[1](),t[2](),t[3]()`, []Value{Integer(0), Integer(1), Integer(2)}},
	{"tail capture", `local function f(x) return (function() return x end)() end; return f(37)`, []Value{Integer(37)}},
	{"multiple results", `local function f() return 1,2,3 end; local a,b,c,d=f(); return a,b,c,d,(f())`,
		[]Value{Integer(1), Integer(2), Integer(3), Nil(), Integer(1)}},
	{"open arguments", `local function f() return 2,3 end; local function g(a,b,c) return a,b,c end
		return g(1,f())`, []Value{Integer(1), Integer(2), Integer(3)}},
	{"varargs", `local function f(a,...) local x,y,z=...; return a,x,y,z,... end; return f(1,2,3)`,
		[]Value{Integer(1), Integer(2), Integer(3), Nil(), Integer(2), Integer(3)}},
	{"empty results", `local function f() end; local function g(...) return ... end; local x,y=f()
		return x,y,7,g(f())`, []Value{Nil(), Nil(), Integer(7)}},
	{"discarded expressions", `local n=0; local function f() n=n+1; return 8,9 end
		local a=1,f(),f(); return a,n`, []Value{Integer(1), Integer(2)}},
	{"table results", `local function f() return 2,3,4 end; local t={1,field=9,f()}; return #t,t[2],t[4],t.field`,
		[]Value{Integer(4), Integer(2), Integer(4), Integer(9)}},
	{"method receiver once", `local n=0; local t={x=7}; function t:add(y) return self.x+y end
		local function get() n=n+1; return t end; return get():add(5),n`, []Value{Integer(12), Integer(1)}},
	{"environment", `x=2; local original=_ENV; local _ENV={x=9}; local function f() return x end
		x=10; return original.x,f()`, []Value{Integer(2), Integer(10)}},
	{"environment assignment", `local old=_ENV; x,_ENV=7,{}; return old.x,x`, []Value{Integer(7), Nil()}},
	{"strings", `return #"a\0b", #"\x41\065\u{1f600}", "a" < "b", "x"..3 == "x3"`,
		[]Value{Integer(3), Integer(6), Boolean(true), Boolean(true)}},
	{"long strings", "--[=[ comment ]=]\r\nreturn #[=[\r\nhello\r\nworld]=], #\"a\\z \r\n b\"",
		[]Value{Integer(11), Integer(2)}},
}

func compileTestSource(test testing.TB, state *State, source string) (*LoadedProgram, Value) {
	test.Helper()
	program, err := Compile("test.lua", source)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.Load(program)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(loaded.Close)
	function, err := loaded.Function(0)
	if err != nil {
		test.Fatal(err)
	}
	return loaded, function
}

func requireResults(test testing.TB, actual, expected []Value, err error) {
	test.Helper()
	if err != nil || len(actual) != len(expected) {
		test.Fatalf("result count %d, want %d; error: %v", len(actual), len(expected), err)
	}
	for index, value := range actual {
		if value.Kind() != expected[index].Kind() || !value.Equal(expected[index]) {
			test.Fatalf("result %d = %#v, want %#v", index, value, expected[index])
		}
	}
}

func TestSourceSemantics(test *testing.T) {
	for _, example := range sourceCases {
		test.Run(example.name, func(test *testing.T) {
			state := newTestState(test)
			_, function := compileTestSource(test, state, example.source)
			results, err := state.Call(function, nil, nil)
			requireResults(test, results, example.expected, err)
		})
	}
}

func TestSourceDiagnostics(test *testing.T) {
	for _, source := range []string{
		"local = 1", "return 1..2", "return 12abc", "return 0x", "return 1_2", "return 'unterminated",
		"return '\\q'", "return '\\300'", "return '\\xq0'", "return '\\u{80000000}'", "return [=[unfinished",
		"return ... + (function() return ... end)()", "break", "goto label", "::label:: ::label::",
		"for i=1,2 end", "for i=1 do end", "for 1=1,2 do end", "for a,b=1,2 do end", "for a in do end",
		"local x <close>, y <close> = nil, nil", "return 1 ^", "return 1; local x=2",
		"local f=function(...) return ... end()", "global x <close>", "local x <unknown> = 1",
		"global x; y = 1", "local x <const> = 1; x = 2", "goto skip; local x; ::skip:: x = 1",
		"return " + strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300),
		"return " + strings.Repeat("1+", 70_000) + "1",
		"return x" + strings.Repeat(".x", 70_000),
		"return 1" + strings.Repeat("..1", 300),
	} {
		if _, err := Compile("invalid.lua", source); err == nil {
			test.Errorf("accepted invalid or unsupported source: %s", source)
		}
	}
	_, err := Compile("location.lua", "local x=1\nreturn )")
	var failure *SourceError
	if !errors.As(err, &failure) || failure.Location.Line != 2 || failure.Location.Column != 8 {
		test.Fatalf("missing syntax location: %v", err)
	}
	state := newTestState(test)
	_, function := compileTestSource(test, state, "local x=nil\nreturn x+1")
	_, err = state.Call(function, nil, nil)
	if !errors.As(err, &failure) || failure.Location.Line != 2 || !errors.Is(err, ErrNumberExpected) {
		test.Fatalf("missing runtime location or error identity: %v", err)
	}
}

func FuzzSourceCompilation(fuzz *testing.F) {
	for _, examples := range [][]sourceCase{sourceCases, loopCases} {
		for _, example := range examples {
			fuzz.Add(example.source)
		}
	}
	fuzz.Fuzz(func(test *testing.T, source string) {
		if len(source) > 4096 {
			return
		}
		program, err := Compile("fuzz.lua", source)
		if err != nil {
			return
		}
		state := newTestState(test)
		if err := state.SetLimits(500, 16); err != nil {
			test.Fatal(err)
		}
		loaded, err := state.Load(program)
		if err != nil {
			test.Fatal(err)
		}
		defer loaded.Close()
		function, _ := loaded.Function(0)
		_, _ = state.Call(function, nil, nil)
		collectTestState(test, state)
	})
}
