package lua

import (
	"errors"
	"testing"

	"github.com/magisterai/lua/internal/conformance"
)

var metamethodCases = []sourceCase{
	{"constructors", `local text = ""
		for round = 1, 30 do
			local list = {{round}, {round + 1}, "s" .. round, {x = round, y = {round}, round, round * 2},
				{[round] = "k", n = round, "a", "b", {}}, round, nil, {round, {round, {round}}}}
			local record = {name = "n" .. round, value = {round}, nested = {deep = {round}}, 1, 2, 3}
			text = text .. #list .. list[1][1] .. list[3] .. list[4].y[1] .. list[4][2] .. list[5].n .. #list[5] ..
				list[8][2][2][1] .. record.name .. record.value[1] .. record.nested.deep[1] .. #record .. ";"
		end
		return text`, nil},
	{"concatenation chain", `local made = 0
		local function object(name)
			made = made + 1
			return setmetatable({name = name, filler = {made}}, {__concat = function(a, b)
				local left = type(a) == "table" and a.name or tostring(a)
				local right = type(b) == "table" and b.name or tostring(b)
				return object(left .. "|" .. right .. "|" .. made)
			end})
		end
		local text = ""
		for round = 1, 20 do
			local joined = "x" .. object("A") .. round .. "y" .. object("B") .. 1.5 .. round * 2 .. object("C") .. "end"
			text = text .. joined.name .. ";" .. round .. "," .. #text .. "\n"
		end
		return text, made`, nil},
	{"index function", `local proxy=setmetatable({present=1},{__index=function(_,key) return key.."!" end})
		return proxy.present,proxy.missing,rawget(proxy,"missing")`, nil},
	{"index table chain", `local base={a=1}; local middle=setmetatable({b=2},{__index=base})
		local top=setmetatable({c=3},{__index=middle}); return top.a,top.b,top.c,top.d`,
		[]Value{Integer(1), Integer(2), Integer(3), Nil()}},
	{"index without handler", `local plain=setmetatable({},{}); return plain.missing,plain[1]`,
		[]Value{Nil(), Nil()}},
	{"index array holes", `local calls=0; local list=setmetatable({1,nil,3},{__index=function(_,key)
		calls=calls+1; return key*10 end}); return list[1],list[2],list[3],list[4],calls`,
		[]Value{Integer(1), Integer(20), Integer(3), Integer(40), Integer(2)}},
	{"index result count", `local none=setmetatable({},{__index=function() end})
		local many=setmetatable({},{__index=function() return 1,2,3 end}); local a,b=many.x,none.x; return a,b`,
		[]Value{Integer(1), Nil()}},
	{"index non-table", `return (pcall(function() local value=5; return value.field end)),
		(pcall(function() local value; return value[1] end))`, []Value{Boolean(false), Boolean(false)}},
	{"index loop", `local first,second={},{}; setmetatable(first,{__index=second})
		setmetatable(second,{__index=first}); return (pcall(function() return first.missing end))`,
		[]Value{Boolean(false)}},
	{"newindex function", `local log={}; local proxy=setmetatable({kept=1},{__newindex=function(target,key,value)
		rawset(target,key,value*2); log[#log+1]=key end}); proxy.kept=5; proxy.added=6
		return proxy.kept,proxy.added,#log,log[1]`, nil},
	{"newindex table", `local store={}; local proxy=setmetatable({},{__newindex=store}); proxy.a=1; proxy[1]=2
		return rawget(proxy,"a"),store.a,rawget(proxy,1),store[1]`, []Value{Nil(), Integer(1), Nil(), Integer(2)}},
	{"newindex array hole", `local calls=0; local list=setmetatable({1,nil,3},{__newindex=function(target,key,value)
		calls=calls+1; rawset(target,key,value) end}); list[1]=10; list[2]=20; list[4]=40
		return list[1],list[2],list[4],calls`, []Value{Integer(10), Integer(20), Integer(40), Integer(2)}},
	{"newindex without handler", `local plain=setmetatable({},{}); plain.x=1; plain[1]=2; return plain.x,plain[1]`,
		[]Value{Integer(1), Integer(2)}},
	{"arithmetic", `local meta={}; local function box(value) return setmetatable({value=value},meta) end
		meta.__add=function(a,b) return box(a.value+b.value) end
		meta.__sub=function(a,b) return box(a.value-b.value) end
		meta.__mul=function(a,b) return box(a.value*b.value) end
		meta.__div=function(a,b) return box(a.value/b.value) end
		meta.__mod=function(a,b) return box(a.value%b.value) end
		meta.__idiv=function(a,b) return box(a.value//b.value) end
		meta.__unm=function(a) return box(-a.value) end
		local a,b=box(7),box(2)
		return (a+b).value,(a-b).value,(a*b).value,(a/b).value,(a%b).value,(a//b).value,(-a).value`,
		[]Value{Integer(9), Integer(5), Integer(14), Float(3.5), Integer(1), Integer(3), Integer(-7)}},
	{"arithmetic operand order", `local meta={__add=function(a,b)
		if getmetatable(a) then return "left" end; return "right" end}
		local value=setmetatable({},meta); return value+1,1+value,value+value`, nil},
	{"arithmetic constant operand", `local value=setmetatable({},{__add=function(_,other) return other end})
		local total=0; for _=1,3 do total=total+(value+5) end; return total`, []Value{Integer(15)}},
	{"arithmetic without handler", `local value=setmetatable({},{})
		return (pcall(function() return value+1 end)),(pcall(function() return -value end)),
			(pcall(function() return 1//0 end))`, []Value{Boolean(false), Boolean(false), Boolean(false)}},
	{"concatenation", `local meta={__concat=function(a,b)
		local left=type(a)=="table" and a.text or a; local right=type(b)=="table" and b.text or b
		return left..right end}
		local value=setmetatable({text="x"},meta); return value.."a","b"..value,value..value,1 ..value`, nil},
	{"length", `local sized=setmetatable({1,2,3},{__len=function() return 42 end})
		local plain=setmetatable({1,2,3},{}); return #sized,#plain,rawlen(sized)`,
		[]Value{Integer(42), Integer(3), Integer(3)}},
	{"equality", `local calls=0; local meta={__eq=function(a,b) calls=calls+1; return a.id==b.id end}
		local a,b,c=setmetatable({id=1},meta),setmetatable({id=1},meta),setmetatable({id=2},meta)
		return a==b,a==c,a~=b,a~=c,a==a,rawequal(a,b),a==1,calls`,
		[]Value{Boolean(true), Boolean(false), Boolean(false), Boolean(true), Boolean(true), Boolean(false),
			Boolean(false), Integer(4)}},
	{"equality result is a boolean", `local a=setmetatable({},{__eq=function() return "yes" end})
		local b=setmetatable({},{__eq=function() return nil end}); local plain,other={},{}
		return a=={},{}==a,b=={},plain==other`, []Value{Boolean(true), Boolean(true), Boolean(false), Boolean(false)}},
	{"equality branches", `local meta={__eq=function(a,b) return a.id==b.id end}
		local a,b,c=setmetatable({id=1},meta),setmetatable({id=1},meta),setmetatable({id=2},meta)
		local score=0; if a==b then score=score+1 end; if a==c then score=score+10 end
		if a~=c then score=score+100 end; if a~=b then score=score+1000 end
		while a~=b do score=-1 end; return score`, []Value{Integer(101)}},
	{"ordering", `local meta={__lt=function(a,b) return a.rank<b.rank end,
		__le=function(a,b) return a.rank<=b.rank end}
		local low,high=setmetatable({rank=1},meta),setmetatable({rank=2},meta)
		return low<high,high<low,low<=high,high<=low,low>high,low>=high,low<=low`,
		[]Value{Boolean(true), Boolean(false), Boolean(true), Boolean(false), Boolean(false), Boolean(false),
			Boolean(true)}},
	{"ordering branches and loops", `local meta={__lt=function(a,b) return a.rank<b.rank end,
		__le=function(a,b) return a.rank<=b.rank end}
		local low,high=setmetatable({rank=1},meta),setmetatable({rank=4},meta)
		local steps=0; while low<high do low.rank=low.rank+1; steps=steps+1 end
		if low<=high then steps=steps+10 end; if low>high then steps=steps+100 end
		repeat steps=steps+1000 until low>=high; return steps`, []Value{Integer(1013)}},
	{"ordering mixed operands", `local meta={__lt=function(a,b)
		local left=type(a)=="table" and a.rank or a; local right=type(b)=="table" and b.rank or b
		return left<right end}
		local value=setmetatable({rank=5},meta); return value<9,3<value,value<2`, nil},
	{"ordering without handler", `local a,b=setmetatable({},{}),{}
		return (pcall(function() return a<b end)),(pcall(function() return a<=1 end)),
			(pcall(function() if {}<{} then return 1 end end))`, []Value{Boolean(false), Boolean(false), Boolean(false)}},
	{"call", `local callable=setmetatable({base=10},{__call=function(self,a,b) return self.base+a+b end})
		return callable(1,2),(callable(5,5))`, []Value{Integer(13), Integer(20)}},
	{"call forms", `local callable=setmetatable({},{__call=function(self,...) return select_count(...),... end})
		local function tail(...) return callable(...) end
		local holder={method=callable}
		local a,b=tail(7,8); local c=holder:method("x"); local ok,d=pcall(callable,1,2,3)
		return a,b,c,ok,d`, nil},
	{"call chain", `local inner=setmetatable({},{__call=function(self,first,second) return first==nil,second end})
		local outer=setmetatable({},{__call=inner}); local isNil,value=outer(5); return isNil,value`, nil},
	{"call as iterator", `local count=setmetatable({},{__call=function(_,limit,current)
		if current<limit then return current+1 end end})
		local total=0; for value in count,3,0 do total=total+value end; return total`, []Value{Integer(6)}},
	{"call without handler", `return (pcall(function() local value=setmetatable({},{}); return value() end)),
		(pcall(function() return (5)() end))`, []Value{Boolean(false), Boolean(false)}},
	{"classes", `local Animal={}; Animal.__index=Animal
		function Animal.new(name) return setmetatable({name=name},Animal) end
		function Animal:describe() return self.name.." "..self:sound() end
		function Animal:sound() return "..." end
		local Dog=setmetatable({},{__index=Animal}); Dog.__index=Dog
		function Dog.new(name) local dog=Animal.new(name); return setmetatable(dog,Dog) end
		function Dog:sound() return "woof" end
		return Animal.new("cat"):describe(),Dog.new("rex"):describe()`, nil},
	{"metatable access", `local meta={}; local value=setmetatable({},meta); local same=getmetatable(value)==meta
		local cleared=setmetatable(value,nil); return same,getmetatable(value),cleared==value,getmetatable(5)`,
		[]Value{Boolean(true), Nil(), Boolean(true), Nil()}},
	{"protected metatable", `local value=setmetatable({},{__metatable="locked"})
		return getmetatable(value),(pcall(setmetatable,value,{}))`, nil},
	{"setmetatable arguments", `return (pcall(setmetatable,1,{})),(pcall(setmetatable,{},1)),(pcall(setmetatable,{}))`,
		[]Value{Boolean(false), Boolean(false), Boolean(false)}},
	{"handler failure", `local value=setmetatable({},{__add=function() error("boom",0) end,
		__index=function() error({code=7}) end})
		local ok,message=pcall(function() return value+1 end)
		local second,payload=pcall(function() return value.field end)
		return ok,message,second,payload.code`, nil},
	{"handler result into captured local", `local value=setmetatable({},{__add=function() return 9 end})
		local captured=1; local function read() return captured end; captured=value+1; return read()`,
		[]Value{Integer(9)}},
	{"failed handler preserves local", `local value=setmetatable({},{__add=function() error("no") end})
		local kept=23; local function read() return kept end
		pcall(function() kept=value+1 end); return read()`, []Value{Integer(23)}},
	{"nested handler recursion", `local depth=0; local value; value=setmetatable({},{__index=function(_,key)
		if key==0 then return 0 end; depth=depth+1; return value[key-1]+1 end}); return value[100],depth`,
		[]Value{Integer(100), Integer(100)}},
	{"pairs handler", `local value=setmetatable({},{__pairs=function(self)
		return function(_,key) if key<3 then return key+1,key*key end end,self,0 end})
		local total=0; for key,square in pairs(value) do total=total+key+square end; return total`,
		[]Value{Integer(11)}},
	{"ipairs follows index", `local value=setmetatable({},{__index=function(_,key) if key<=3 then return key*2 end end})
		local total=0; for _,double in ipairs(value) do total=total+double end; return total`, []Value{Integer(12)}},
	{"ipairs follows index tables", `local base={10,20,30}; local middle=setmetatable({},{__index=base})
		local top=setmetatable({[2]=99},{__index=middle}); local total,count=0,0
		for index,value in ipairs(top) do total=total+value*index; count=count+1 end; return total,count`,
		[]Value{Integer(298), Integer(3)}},
	{"inherited values", `local base=setmetatable({shared=1},{__index=function(_,key) return key.."?" end})
		local derived=setmetatable({own=2},{__index=base})
		return derived.own,derived.shared,derived.missing,rawget(derived,"shared")`, nil},
	{"explicit iterators", `local items={5,6,7}; local total=0
		for key,value in next,items do total=total+key*value end
		local step=ipairs(items); for index,value in step,items,1 do total=total+index*value end
		for key in next,items,2 do total=total+key end; for key in pairs(items) do total=total+key end
		return total,(pcall(function() for _ in next,5 do end end)),
			(pcall(function() for _ in ipairs(5) do end end))`, nil},
	{"raw access", `local value=setmetatable({},{__index=function() return 1 end,
		__newindex=function() error("blocked") end})
		rawset(value,"a",2); return rawget(value,"a"),rawget(value,"b"),value.b,rawequal(value,value)`, nil},
}

func metamethodEnvironment(test *testing.T, state *State) map[string]Value {
	environment := map[string]Value{}
	for name, function := range map[string]HostFunction{
		"type": func(call CallContext) (int, error) {
			names := map[Kind]string{NilKind: "nil", BooleanKind: "boolean", IntegerKind: "number",
				FloatKind: "number", StringKind: "string", TableKind: "table", FunctionKind: "function"}
			return call.setResults(call.thread.intern(names[call.Argument(0).Kind()]))
		},
		"select_count": func(call CallContext) (int, error) {
			return call.setResults(Integer(int64(call.ArgumentCount())))
		},
	} {
		value, err := state.NewHostFunction(function)
		if err != nil {
			test.Fatal(err)
		}
		environment[name] = value
	}
	return environment
}

func TestMetamethods(test *testing.T) {
	for _, example := range metamethodCases {
		test.Run(example.name, func(test *testing.T) {
			state := newTestState(test)
			function := compileControlSource(test, state, example.source, metamethodEnvironment(test, state))
			values, err := state.Call(function, nil, nil)
			if err != nil {
				test.Fatal(err)
			}
			if example.expected != nil {
				requireResults(test, values, example.expected, nil)
			}
			collectTestState(test, state)
			if thread := &state.thread; len(thread.frames) != 0 || thread.stackTop != 0 {
				test.Fatal("execution state survived the call")
			}
		})
	}
}

func TestReferenceMetamethods(test *testing.T) {
	executable := conformance.ReferenceExecutable(test)
	for _, example := range metamethodCases {
		test.Run(example.name, func(test *testing.T) {
			state := newTestState(test)
			function := compileControlSource(test, state, example.source, metamethodEnvironment(test, state))
			values, err := state.Call(function, nil, nil)
			if err != nil {
				test.Fatal(err)
			}
			source := "local function select_count(...) return select('#',...) end\n" + example.source
			conformance.RequireReferenceOutput(test, executable, source, encodeResults(state, values))
		})
	}
}

// handlers run on explicit frames. c lua stops this recursion at its c stack limit; here only the
// frame limit applies.
func TestHandlerRecursionUsesExplicitFrames(test *testing.T) {
	state := newTestState(test)
	function := compileControlSource(test, state, `local value; value=setmetatable({},{
		__index=function(_,key) if key==0 then return 0 end; return value[key-1]+1 end,
		__call=function(self,depth) if depth==0 then return 0 end; return self(depth-1)+1 end,
		__lt=function(a,b) if b.depth==0 then return true end; b.depth=b.depth-1; return a<b end})
		value.depth=4000; return value[4000],value(4000),value<value`, nil)
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(4000), Integer(4000), Boolean(true)}, err)
}

func TestMetatableHostInterface(test *testing.T) {
	state := newTestState(test)
	table, metatable := newTestTable(test, state, 0), newTestTable(test, state, 0)
	if value, err := state.Metatable(table); err != nil || value.Kind() != NilKind {
		test.Fatalf("new table metatable: %v, %v", value, err)
	}
	if err := state.SetMetatable(table, metatable); err != nil {
		test.Fatal(err)
	}
	if value, err := state.Metatable(table); err != nil || !value.Equal(metatable) {
		test.Fatalf("assigned metatable: %v, %v", value, err)
	}
	// a value that is no table shares its metatable with every value of its type.
	shared := newTestTable(test, state, 0)
	if err := state.SetMetatable(Integer(1), shared); err != nil {
		test.Fatal(err)
	}
	if value, err := state.Metatable(Float(2.5)); err != nil || !value.Equal(shared) {
		test.Fatalf("the metatable of numbers: %v, %v", value, err)
	}
	if value, err := state.Metatable(Boolean(true)); err != nil || value.Kind() != NilKind {
		test.Fatalf("the metatable of numbers reached booleans: %v, %v", value, err)
	}
	if err := state.SetMetatable(Float(0), Nil()); err != nil {
		test.Fatal(err)
	}
	if value, err := state.Metatable(Integer(7)); err != nil || value.Kind() != NilKind {
		test.Fatalf("a removed metatable of numbers: %v, %v", value, err)
	}
	if err := state.SetMetatable(Integer(1), Integer(1)); !errors.Is(err, ErrTableExpected) {
		test.Fatalf("non-table metatable for a number: %v", err)
	}
	if err := state.SetMetatable(table, Integer(1)); !errors.Is(err, ErrTableExpected) {
		test.Fatalf("non-table metatable: %v", err)
	}
	// the table is the only path to its metatable, and the state the only one to a shared one.
	retainTestValue(test, state, table)
	if err := state.SetMetatable(Boolean(false), shared); err != nil {
		test.Fatal(err)
	}
	collectTestState(test, state)
	if err := state.validate(shared); err != nil {
		test.Fatalf("the state did not keep a shared metatable alive: %v", err)
	}
	if err := state.validate(metatable); err != nil {
		test.Fatalf("a table did not keep its metatable alive: %v", err)
	}
	if err := state.SetMetatable(table, Nil()); err != nil {
		test.Fatal(err)
	}
	collectTestState(test, state)
	if err := state.validate(metatable); !errors.Is(err, ErrInvalidValue) {
		test.Fatal("a removed metatable stayed alive")
	}
}

func TestMetatableModeMakesTablesWeak(test *testing.T) {
	state := newTestState(test)
	function := compileControlSource(test, state, `local values=setmetatable({},{__mode="v"})
		local keys=setmetatable({},{__mode="k"}); local kept={}
		values[1]={}; values[2]=kept; keys[{}]=1; keys[kept]=2
		return function() local count=0; for _ in pairs(keys) do count=count+1 end
			return values[1]==nil,values[2]==kept,count end`, nil)
	created, err := state.Call(function, nil, nil)
	if err != nil || len(created) != 1 {
		test.Fatalf("factory: %v", err)
	}
	retainTestValue(test, state, created[0])
	collectTestState(test, state)
	values, err := state.Call(created[0], nil, nil)
	requireResults(test, values, []Value{Boolean(true), Boolean(true), Integer(1)}, err)
}

func TestMetamethodErrorsAreIdentifiable(test *testing.T) {
	for source, expected := range map[string]error{
		`local value=setmetatable({},{}); return value+1`:                                      ErrNumberExpected,
		`local value=setmetatable({},{}); return value<value`:                                  ErrNumberExpected,
		`local value=setmetatable({},{}); return value..""`:                                    ErrConcatenateOperands,
		`local value=setmetatable({},{}); return value()`:                                      ErrFunctionExpected,
		`local value=5; return value.field`:                                                    ErrTableExpected,
		`local value=5; value.field=1`:                                                         ErrTableExpected,
		`local value=5; return #value`:                                                         ErrTableExpected,
		`local a={}; setmetatable(a,{__index=a}); return a.missing`:                            ErrHandlerChain,
		`local a={}; setmetatable(a,{__newindex=a}); a.missing=1`:                              ErrHandlerChain,
		`local a={}; setmetatable(a,{__call=a}); return a()`:                                   ErrHandlerChain,
		`return setmetatable(setmetatable({},{__metatable=false}),{})`:                         ErrProtectedMetatable,
		`local value=setmetatable({},{__index=function(t,k) return t[k] end}); return value.x`: ErrFrameLimit,
	} {
		state := newTestState(test)
		function := compileControlSource(test, state, source, nil)
		_, err := state.Call(function, nil, nil)
		if !errors.Is(err, expected) {
			test.Errorf("%s: %v, want %v", source, err, expected)
		}
		var failure *Error
		if errors.As(err, &failure) {
			failure.Close()
		}
	}
}
