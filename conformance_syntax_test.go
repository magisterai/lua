package lua

import "strings"

func init() {
	var chunks []string
	for _, source := range []string{
		// what the scanner refuses
		`x = "abc`, "x = \"abc\ny = 1", `x = 'abc\q'`, `x = "a\xg1"`, `x = "a\x1"`, `x = "\u123"`, `x = "\u{}"`,
		`x = "\u{80000000}"`, `x = "\u{12"`, `x = "\300"`, `x = "\256x"`,
		`x = "\999`, `x = [[abc`, "x = 1\n--[[ never closed\n\n",
		`x = [==[ abc ]=]`, `x = [= 1`, `x = [==`, `x = 3x`, `x = 0x`,
		`x = 1e`, `x = 1..2`, `x = 0x1p`, `x = 1e+`, `x = 12abc`,
		`x = .5.`, `x = 3 @ 4`, `x = $`, `x = 1 ? 2`, "x = \x01",
		"x = \"a\x00b\" y", `x = "abc\`, `x = "\z`, `x = '\u{110000}' +`,
		"x = [[\n\n\n", "--[==[\n\n", `x = "\xZZ"`, `x = "a\u{FFFFFFFFF}"`,
		`x = 'it''s' =`, `x = ~`, "x = `a`", `x = \`,
		// what the parser refuses
		`x =`, `x = = 2`, `x = 1 1`, `local`, `local 1`, `local x =`,
		`local x y`, `local function`, `local function 1() end`,
		`if x`, `if x then`, "if x then\ny = 1", `if x then else`,
		"if x then\nelse\n", `if x then elseif`, `if then end`,
		`while x`, `while x do`, "while x do\n\n", `while do end`,
		`for`, `for x`, `for x =`, `for x = 1`, `for x = 1, 2`,
		"for x = 1, 2 do\n", `for x, y`, `for x in`, `for x in y`,
		"for x in y do\n\n", `for 1 = 1, 2 do end`, `for x 1`,
		`repeat`, "repeat\nx = 1\n", `repeat until`, `do`, "do\nx = 1\n", "do x = 1 end end", `function`, `function f`,
		`function f(`, `function f(a`, `function f(a,`, `function f(a, 1) end`, `function f(...,a) end`, `function f()`,
		"function f()\nx = 1\n", `function f.1() end`,
		`function f:g.h() end`, `function 1() end`, `function f() end end`,
		`x = function`, `x = function(`, "x = function()\n\n", `return return`, `return 1 x = 2`, `return; x = 1`,
		"do return 1; x = 1 end", `x = (1`, "x = (1\n+ 2", `x = {`, `x = {1, 2`, "x = {1,\n2\n", `x = {1 2}`,
		`x = {[1] 2}`, `x = {[1 = 2}`, `x = {a = }`, `x = a[1`,
		`x = a.`, `x = a:`, `x = a:b`, `x = a.1`, `x = f(`, `x = f(1`,
		"x = f(1,\n2\n", `x = f(1 2)`, `x = 1 +`, `x = not`, `x = -`,
		`x = #`, `x = 1 + * 2`, `x = a b`, `x`, `x y`, `x.y`,
		`x:y`, `f() = 1`, `x, f() = 1, 2`, `(x) = 1`, `x + 1 = 2`,
		`1 = 2`, `"a" = 1`, `x, 1 = 2`, `x, y`, `x, = 1`, `= 1`,
		`x = end`, `end`, `else`, `until x`, `elseif`, `then`,
		`x = }`, `)`, `x = 1)`, `x = {})`, `x = ]`, `goto`, `goto 1`,
		`::`, `::a`, `::a:`, `::1::`, `x = ...,`, `local x <const`, `local x <const> y`, `local <const`, `local x <1>`,
		`a.b:c = 1`, `a:b() = 1`, `x = a..`, `x = "a" "b"`, `f{} = 1`,
		`local function f() end = 1`, `x = function() end()`,
		`local a <const>, b <close>, c <close>`, `x = 1 until`, `break x`,
		// what the program says rather than how it is written
		`break`, `do break end`, `local x <const> = 1; x = 2`,
		`local x <unknown> = 1`, `local x <close>, y <close> = 1, 2`,
		`goto nowhere`, `::a:: ::a::`, `do goto f; local x; ::f:: x = 1 end`, `x = ...; function f() return ... end`,
		`function f() return ... end`, `global <close> x`, `global x <close>`, `local x <const> = 1; x, y = 2, 3`,
		`for i = 1, 2 do i = 3 end`, `local function f(...t) t = 1 end`, `global <const> *; x = 1`, `global x; y = 1`,
		"x = 1\n\nbreak\n", "while true do end break",
		"function f() break end", `local x <const> = 1; function x() end`,
		"local a <const> = 1\n\n\na = 2", "break\n\n\nx = 1", "if x then break end", `repeat break until true; break`,
		"x = 1 [[a\nb]]", "x = = y \"abc", "x = = \"abc", "x = = y 3x4 [[",
		"while true do local f = function() break end end",
		"x = 1 \"a\x00b\"", "x = 1 'tail\x00'",
		"for i = 1, 2 do repeat local g = function() if x then break end end until x end",
		// several lines, to compare the line that is reported
		"x = 1\ny = 2\nz = = 3", "x = {\n1,\n2\n3}", "f(\n\n1\n2)", "\n\n\nx = ", "x = [[\n\n]] y", "if x then\n\n\n",
		"x = \"a\n", "x = 1 -- comment\ny = ", "local t = {\n  a = 1,\n  b = \n}",
		"function f()\n  if x then\n  end\n", "x = 1 +\n\n",
	} {
		chunks = append(chunks, "return load("+quoteLua(source)+")")
	}
	// named chunks and the limit on how much of a chunk's text names it
	chunks = append(chunks,
		`return load("x = = 1", "=named")`, `return load("x = = 1", "@file.lua")`, `return load("x = = 1", "plain")`,
		`return load("x = = 1", "")`, `return load(("x"):rep(100) .. " = = 1")`, `return load("x = 1\ny = = 2")`,
		`return load("\n\nx = = 1")`, `return load("x = = 1", ("n"):rep(100))`,
		`return load("x = = 1", "=" .. ("n"):rep(100))`,
		`return load("x = = 1", "@" .. ("n"):rep(100))`, `return type(load(function() return nil end))`,
		`local parts = {"x = ", "= 1"}; local i = 0; return load(function() i = i + 1; return parts[i] end)`,
		`return load("x = = 1", "=(load)")`, `return load("return 1",
		"name", "b")`, `return pcall(load, "x = = 1", {})`,
	)
	// a metamethod that cannot be called is named in the message
	for _, body := range []string{
		`return a + 1`, `return 1 - a`, `return a * a`, `return a / 2`, `return a // 2`, `return a % 2`, `return a ^ 2`,
		`return -a`, `return a .. "x"`, `return #a`, `return a == b`, `return a < b`, `return a <= b`, `return a > 1`,
		`return a.field`, `return a[1]`, `a.field = 1`, `a[1] = 2`, `return a & 1`, `return a | 1`, `return a ~ 1`,
		`return a << 1`, `return a >> 1`, `return ~a`, `return a()`, `if a < b then end`, `if a == b then end`,
		`local x <close> = a`, `return a ~= b`, `while a <= b do end`,
	} {
		chunks = append(chunks, `local events = {}
			for _, name in ipairs{"add", "sub", "mul", "div", "idiv", "mod", "pow", "unm", "concat", "len", "eq", "lt",
				"le", "index", "newindex", "band", "bor", "bxor", "shl", "shr", "bnot", "call", "close"} do
				events["__" .. name] = 34
			end
			local a, b = setmetatable({}, events), setmetatable({}, events)
			return pcall(function() `+body+` end)`)
	}
	conformanceSources["syntax"] = chunks
	// a return statement lists at most 254 values, as in the reference, whose message goes on to
	// say what token the statement was near.
	conformanceSources["limits of a statement"] = []string{
		`local f, m = load("return 10" .. string.rep(",10", 254))
			return f, m:find("too many returns (limit is 255) in main function", 1, true) ~= nil`,
		`local f, m = load("local function g() return 10" .. string.rep(",10", 254) .. " end")
			return f, m:find("too many returns (limit is 255) in function at line 1", 1, true) ~= nil`,
		`return #{load("return 10" .. string.rep(",10", 253))()}`,
	}
	// a chain of operators that group to the left, or of field accesses, is as long as the
	// program likes: it takes one register. the reference stops deep nesting near 200 levels and
	// so does this runtime, not always at the same level, so only chains are compared.
	const run = `local function run(source)
				local f, m = load(source)
				if not f then return (m:gsub("^.-:%d+: ", ""):gsub(" near .*", "")) end
				return f()
			end
			`
	chains := []string{
		`return run("local a = 2 return " .. ("a+"):rep(COUNT) .. "a")`,
		`return run("local t = {v = 'v'} t.t = t return t" .. (".t"):rep(COUNT) .. ".v")`,
		`return run("local a = 1 return " .. ("a*"):rep(COUNT) .. "1 == 1")`,
		`return run("local a = true return " .. ("a and "):rep(COUNT) .. "'last'")`,
		`return run("local a = false return " .. ("a or "):rep(COUNT) .. "'last'")`,
		`return run("local t = {} t[1] = t return #t" .. ("[1]"):rep(COUNT))`,
		`return run("x = 3 return " .. ("x-"):rep(COUNT) .. "x")`,
		`return run("local a = 1 return " .. ("a<<0|"):rep(COUNT) .. "a")`,
		`return run("local a = 5 a = " .. ("a//1+"):rep(COUNT) .. "a return a")`,
		`local source = "local t = setmetatable({}, {__index = function(t, k) return t end}) return t"
			return run(source .. (".k"):rep(COUNT) .. " == t")`,
	}
	for _, count := range []string{"150", "250", "300", "5000"} {
		for _, chain := range chains {
			conformanceSources["limits of a statement"] = append(conformanceSources["limits of a statement"],
				run+strings.ReplaceAll(chain, "COUNT", count))
		}
	}
	// an operand computed where the result goes must not be read again by what follows it.
	conformanceSources["limits of a statement"] = append(conformanceSources["limits of a statement"],
		`local x, y = 5, 7; x = x * 2 + x; y = y - 1 - y; return x, y`,
		`local u = {n = 1}; u = u.n + u.n; local v = {w = {z = 3}}; v = v.w.z + #v.w; return u, v`,
		`local function f(p, q) p = p + q + p; q = q .. p .. q; return p, q end; return f(1, 2)`,
		`local c = {}; c.c = c; c = c.c.c.c == c; local d = {e = {5}}; d = d.e[1] + d.e[1] * d.e[1]; return c, d`,
		`local t = {1, 2, 3}; local i = 1; i = t[i] + t[i + 1] + t[i + 2] + i; return i`,
		`local a = {b = {c = function(self, n) return n + 1 end}}; return a.b.c(a.b, 1) + a.b.c(a.b, 2) + a.b:c(3)`,
	)
	// a function has at most 200 local variables in scope at once, as in the reference. what a
	// loop keeps to itself and a parameter list that ends in ... are among them.
	const declare = `local function try(source) return (load(source)) ~= nil, select(2, load(source)) end
			local function locals(count, before)
				local names = {}
				for index = 1, count do names[index] = "v" .. index end
				return (before or "") .. "local " .. table.concat(names, ",")
			end
			`
	for _, source := range []string{
		`locals(200)`, `locals(201)`, `locals(197) .. " for i = 1, 2 do end"`, `locals(198) .. " for i = 1, 2 do end"`,
		`locals(195) .. " for k, v in pairs({}) do end"`, `locals(196) .. " for k, v in pairs({}) do end"`,
		`"function f(...) " .. locals(199) .. " end"`, `"function f(...) " .. locals(200) .. " end"`,
		`"function f(a, b) " .. locals(198) .. " end"`, `"\n\nfunction f(a, b)\n " .. locals(199) .. " end"`,
		`"function f(...t) " .. locals(199) .. " end"`, `"local function f() " .. locals(200) .. " end"`,
		`locals(199) .. " local function f() end"`, `locals(200) .. " local function f() end"`,
		`locals(100) .. " do " .. locals(100) .. " end " .. locals(100)`, `locals(100) .. " do " .. locals(101) .. " end"`,
		`locals(200) .. " local function inner() " .. locals(200) .. " end"`,
		`locals(200, "local c <const> = 1 ")`, `locals(199, "local c <close> = nil ")`,
		`locals(200, "local c <close> = nil ")`, `locals(200) .. " = ="`,
		`"global g1, g2; " .. locals(200) .. " global g3"`,
	} {
		conformanceSources["limits of a statement"] = append(conformanceSources["limits of a statement"],
			declare+"return try("+source+")")
	}
	conformanceSources["limits of a statement"] = append(conformanceSources["limits of a statement"],
		`local code = {}
			for index = 1, 1000 do code[index] = "global x" .. index end
			code[#code + 1] = "return x990"
			x990 = 11
			return load(table.concat(code, ";"))()`,
		`local names = {}
			for index = 1, 127 do names[index] = "a" .. index end
			local outer = table.concat(names, ",")
			local source = "local function one()\n local " .. outer .. ",b,c\n local function two()\n local " ..
				outer:gsub("a", "d") .. ",e\n function three() return b+c+e+" .. outer:gsub(",", "+") .. "+" ..
				outer:gsub("a", "d"):gsub(",", "+") .. "\n end end end"
			local f, m = load(source)
			return f, (m:gsub("^.-:%d+: ", ""):gsub(" near .*", ""))`,
	)
}

// quoteLua writes text as a Lua string literal that any byte survives.
func quoteLua(text string) string {
	quoted := []byte{'"'}
	for _, character := range []byte(text) {
		quoted = append(quoted, '\\', '0'+character/100, '0'+character/10%10, '0'+character%10)
	}
	return string(append(quoted, '"'))
}
