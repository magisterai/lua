package lua

// each chunk returns the message of one failure whose operand C Lua can name.
func init() {
	message := func(body string) string {
		return "local ok, message = pcall(function() " + body + " end); return message"
	}
	bodies := []string{
		// locals, parameters, and upvalues
		`local t; return t.x`, `local t; t.x = 1`, `local t; return t[1]`, `local t = 5; return t.x.y`,
		`local a, b = 1, nil; return a + b`, `local a, b = nil, 1; return a + b`, `local s = {}; return s .. "x"`,
		`local s = {}; return "x" .. s`, `local n = {}; return -n`, `local n = 5; return #n`, `local f; f()`,
		`local f = 5; return f(1, 2)`, `local t = {}; return t < 1`, `local x = 1.5; return x & 1`,
		`local x = 1.5; return 1 | x`, `local x = 1.5; return ~x`, `local x = {}; return x & 1`,
		`local x = {}; return ~x`, `local a = "x"; return a & 1`, `local a = {}; return a ^ 2`,
		`local a = true; return a // 2`, `local a; return a % 2`, `local a; return 2 / a`,
		`local function f(p) return p.x end; f()`, `local function f(p, q) return p + q end; f(1)`,
		`local function f(...) local a = ...; return a.b end; f()`,
		`local up; local function f() return up.x end; f()`, `local up; local function f() up.x = 1 end; f()`,
		`local up; local function f() return up + 1 end; f()`, `local up; local function f() up() end; f()`,
		`local up = {}; local function f() return up .. "" end; f()`,
		`local up; local function f() local function g() return up.x end; g() end; f()`,
		// globals
		`return undefinedvariable.x`, `undefinedvariable.x = 1`, `undefinedfunction()`, `return undefinedvariable + 1`,
		`return #undefinedvariable`, `return undefinedvariable .. "x"`, `return -undefinedvariable`,
		`undefinedvariable.a.b = 1`, `x = 5; return x.y.z`, `x = 5; x()`,
		`local _ENV = {}; return y.z`, `local _ENV = {}; y()`, `local _ENV = {y = {}}; return y.z.w`,
		`local function f() local _ENV = {}; return g.x end; f()`,
		// fields and methods
		`local t = {}; return t.x.y`, `local t = {}; t.x.y = 1`, `local t = {}; t.x()`, `local t = {}; t:method()`,
		`local t = {}; return t.a.b.c`, `local t = {a = {}}; return t.a.b.c`, `local t = {x = 5}; return t.x.y`,
		`local t = {}; return t.x + 1`, `local t = {}; return #t.x`, `local t = {}; return t.x .. "s"`,
		`local t = {}; return t[1].x`, `local t = {}; return t[1]()`, `local t = {}; local k = "key"; return t[k].x`,
		`local t = {}; local k = "key"; t[k]()`, `local t = {}; return t["literal"].x`, `local t = {}; return t[1.5].x`,
		`local t = {}; return t[true].x`, `local t = {}; local i = 1; return t[i].x`,
		`local t = {}; return t.x.y.z`, `local t = {}; t.method(t)`, `local t = {a = {}}; t.a:go()`,
		`local t = {a = {}}; t.a.go()`, `local t = {}; return (t.x)()`, `local t = {}; return t.f(1)(2)`,
		`return ({}).x.y`, `return ({}).x()`, `return ({}):method()`, `local s = "str"; return s.x.y`,
		`return ("a").b.c`, `return ("x"):bad()`, `local s = "x"; s:missing()`, `return ("x").len.y.z`,
		`up = {}; return up.field.sub`, `up = {}; up.method()`, `up = {}; up:method()`,
		// constants and temporaries
		`return ("x")()`, `return ("x") & 1`, `return 1 & "y"`, `return ~"z"`,
		`return (1)()`, `return (nil).x`, `return ({} + 1)`, `return (function() end) + 1`, `return #5`,
		`local a = "text"; return a()`, `local a = "text"; return -a`, `return ("x") .. {}`,
		// moves, branches, and loops
		`local a; local b = a; return b.x`, `local a; local b; b = a; return b.x`,
		`local t = {}; local v = t.missing; return v.x`, `local v; if true then v = nil end; return v.x`,
		`local v; for i = 1, 2 do v = nil end; return v.x`, `for i = 1, 2 do local t; return t.x end`,
		`for i = 1, 2 do return i.x.y end`, `for k, v in pairs({1}) do return v.x.y end`,
		`for k, v in pairs({1}) do return k() end`, `local t = {}; for i = 1, 1 do t.x.y = i end`,
		`local a = 1; local function f() return a end; local b; return b.x`,
		`local x = nil; do local x = {}; end; return x.y`, `do local inner; end; local outer; return outer.x`,
		`do local gone = 1 end; return ({}).x.y`, `do local gone = 1 end; return (nil)()`,
		`for i = 1, 1 do local scoped = i end; local t = {}; return t.a.b`,
		`local a; a = a or nil; return a.x`, `local a = false and 1; return a.x`,
		`local t = {}; local a = t.x or t.y; return a.z`, `local t = {}; return (t.x or t.y).z`,
		`for a in 5 do end`, `for a in nil do end`, `for a in {} do end`, `local it; for a in it do end`,
		`local t = {}; t.x = t.y.z`, `local a, b; a.x, b.y = 1, 2`, `local t = {}; t[t.k.j] = 1`,
		`local a = {}; a.b.c.d = 1`, `local a = {b = {}}; a.b.c.d = 1`,
		`local s = setmetatable({}, {__index = function() return nil end}); return s.a.b`,
		`local s = setmetatable({}, {__index = 5}); return s.a`, `local s = setmetatable({}, {__newindex = 5}); s.a = 1`,
		`local s = setmetatable({}, {__call = 5}); s()`, `local t = setmetatable({}, {__name = "Named"}); t()`,
		`local t = setmetatable({}, {__name = "Named"}); return t + 1`,
		`local function f() return nil end; return f().x`, `local function f() return nil end; f()()`,
		`local function f() return nil end; local v = f(); return v.x`,
		`local function f(...) return ... end; return (f()).x`,
		`local a <close> = nil; return a.x`, `global g; return g.x`, `global <const> *; return undefinedname.x`,
		// a global declaration can put _ENV itself out of reach, and the message says for which variable.
		`return load("global _ENV, a; a = 10")`, `return load("global _ENV; return undeclared")`,
	}
	sources := make([]string, 0, len(bodies))
	for _, body := range bodies {
		sources = append(sources, message(body))
	}
	conformanceSources["variables"] = sources
}
