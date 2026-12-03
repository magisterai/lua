package lua

func init() {
	closer := `local log = ""
		local function closer(name)
			return setmetatable({}, {__close = function(self, err) log = log .. name .. ":" .. tostring(err) .. " " end})
		end
		`
	conformanceSources["statements"] = []string{
		// goto and labels
		`local i = 0; ::top:: i = i + 1; if i < 5 then goto top end; return i`,
		`for i = 1, 3 do for j = 1, 3 do if j == 2 then goto continue end end ::continue:: end return "ok"`,
		`local total = 0
			for i = 1, 10 do
				if i % 2 == 0 then goto continue end
				total = total + i
				::continue::
			end
			return total`,
		`local total = 0
			for i = 1, 5 do
				local doubled = i * 2
				if doubled == 6 then goto continue end
				total = total + doubled
				::continue::
			end
			return total`,
		`do goto f; local x = 1; ::f:: ; end return 7`, `goto f; local x = 1; ::f::`,
		`goto f; local x = 1; ::f:: return x`, `goto missing`, `::a:: ::a::`, `do ::a:: end ::a:: return 1`,
		`::a:: do ::a:: end`, `repeat local x = 1; goto e; ::e:: until x; return 2`,
		`repeat goto e; local x = 1; ::e:: until x`, `do goto inner end; do ::inner:: end`,
		`local function f() goto outer end; ::outer::`, `goto done; do ::done:: end`,
		`local result = ""
			for i = 1, 3 do
				for j = 1, 3 do
					if j == 2 then goto next_i end
					result = result .. i .. j .. " "
				end
				::next_i::
			end
			return result`,
		`local functions = {}
			local i = 1
			::again::
			local captured = i
			functions[i] = function() return captured end
			i = i + 1
			if i <= 3 then goto again end
			return functions[1](), functions[2](), functions[3]()`,
		`local n, result = 0, 0
			::start::
			do
				local x = n * 10
				n = n + 1
				if n < 4 then goto start end
				result = x
			end
			return result, n`,
		`do local a = 1; goto skip; a = 2; ::skip:: return a end`,
		`local i = 0
			while true do
				i = i + 1
				if i > 3 then goto out end
			end
			::out::
			return i`,
		`if true then goto yes else goto no end; ::yes:: do return "yes" end; ::no:: return "no"`,
		`local x = 0; goto a; ::b:: x = x + 10; goto c; ::a:: x = x + 1; goto b; ::c:: return x`,
		`local functions = {}
			for i = 1, 3 do
				do
					local x = i * 10
					functions[i] = function() x = x + 1; return x end
					if i > 0 then goto skip end
				end
				::skip::
			end
			return functions[1](), functions[2](), functions[3](), functions[1]()`,
		`local functions = {}
			do
				local x = 1
				functions[1] = function() x = x + 1; return x end
				goto out
			end
			::out::
			local y = 100
			functions[2] = function() y = y + 1; return y end
			return functions[1](), functions[2](), functions[1]()`,
		// const
		`local x <const> = 5; return x + 1`, `local x <const> = 1; x = 2`, `local <const> a, b = 1, 2; return a + b`,
		`local <const> a, b = 1, 2; b = 3`, `local a <const>, b = 1, 2; b = 3; return a, b`,
		`local x <const> = 1; local function f() x = 2 end`, `local x <const> = 1; return (function() return x end)()`,
		`local x <foo> = 1`, `local x <const>`, `local t <const> = {}; t.field = 1; return t.field`,
		`local x <const> = 1; do local x = 2; x = 3; return x end`, `for i = 1, 2 do i = 5 end`,
		// to-be-closed
		closer + `do local a <close> = closer("a"); local b <close> = closer("b") end; return log`,
		closer + `local function f() local c <close> = closer("c"); return "r" end; local r = f(); return log .. r`,
		closer + `local function f() local c <close> = closer("c"); return 1, 2, 3 end; return log, f()`,
		closer + `pcall(function() local d <close> = closer("d"); error("boom", 0) end); return log`,
		closer + `pcall(function() local d <close> = closer("d"); local e <close> = closer("e"); error(42, 0) end)
			return log`,
		closer + `for i = 1, 3 do local e <close> = closer("e" .. i); if i == 2 then break end end; return log`,
		closer + `for i = 1, 2 do local e <close> = closer("e" .. i); if i == 1 then goto cont end; break; ::cont:: end
			return log`,
		closer + `local i = 0
			::top::
			do local a <close> = closer("a" .. i); i = i + 1; if i < 3 then goto top end end
			return log`,
		closer + `while true do local a <close> = closer("w"); do local b <close> = closer("x"); break end end; return log`,
		closer + `local function inner() local a <close> = closer("inner"); error("fail", 0) end
			local function outer() local b <close> = closer("outer"); inner() end
			local ok, message = pcall(outer); return ok, message, log`,
		closer + `local function f() local a <close> = closer("a"); local function g() return a end; return g end
			return type(f()), log`,
		closer + `local function recurse(n) local a <close> = closer(n); if n > 1 then return recurse(n - 1) end; return n end
			return recurse(3), log`,
		closer + `local a <close> = closer("chunk"); return log`,
		closer + `do local a <close> = closer("a"); goto out end; ::out:: return log`,
		closer + `do local a <close> = closer("a"); do local b <close> = closer("b"); goto out end end; ::out:: return log`,
		closer + `for i = 1, 2 do do local a <close> = closer("a" .. i); if i < 3 then goto next end end; ::next:: end
			return log`,
		closer + `do local a <close> = nil; local b <close> = false; local c <close> = closer("c") end; return log`,
		`local x <close> = 5`, `local x <close> = {}`, `local x <close> = "text"`,
		`local x <close>, y <close> = nil, nil`, `local x <close> = nil; x = 1`,
		`local x <close> = false; local y <close> = nil; return 1`,
		`local a <close> = setmetatable({}, {__close = function(self, e) return 1, 2 end}); return "v1", "v2"`,
		`local t <close> = setmetatable({}, {__close = function() error("in close", 0) end}); error("first", 0)`,
		`return pcall(function()
				local t <close> = setmetatable({}, {__close = function() error("in close", 0) end})
				return "value"
			end)`,
		`return pcall(function()
				local a <close> = setmetatable({}, {__close = function(_, e) error("a saw " .. tostring(e), 0) end})
				local b <close> = setmetatable({}, {__close = function(_, e) error("b saw " .. tostring(e), 0) end})
				error("original", 0)
			end)`,
		`local order = ""
			local function mark(name) return setmetatable({}, {__close = function() order = order .. name end}) end
			do local a <close> = mark("a"); do local b <close> = mark("b") end; local c <close> = mark("c") end
			return order`,
		`local closed = 0
			local resource = setmetatable({}, {__close = function() closed = closed + 1 end})
			for i = 1, 10 do local r <close> = resource end
			return closed`,
		`local seen
			do local r <close> = setmetatable({}, {__close = function(self, err) seen = self end}); seen = r end
			return type(seen)`,
		`local meta = {__close = function() end}; local value = setmetatable({}, meta)
			do local r <close> = value; meta.__close = nil end`,
		closer + `local ok = pcall(function() local a <close> = closer("a"); local b <close> = 5 end); return ok, log`,
		closer + `local function iterate()
				return function(_, c) if c < 2 then return c + 1 end end, nil, 0, closer("iterator")
			end
			for i in iterate() do log = log .. i .. " " end
			for i in iterate() do break end
			return log`,
		closer + `local function iterate() return function(_, c) if c < 3 then return c + 1 end end, nil, 0, closer("it") end
			local function find() for i in iterate() do if i == 2 then return i end end end
			return find(), log`,
		closer + `local function iterate() return function() error("iterating", 0) end, nil, 0, closer("it") end
			local ok, message = pcall(function() for i in iterate() do end end)
			return ok, message, log`,
		`for i in function() end, nil, nil, 5 do end`, `for i in function() end, nil, nil, nil do end; return 1`,
		`local n = 0
			for a, b, c in function(_, i) if i < 3 then return i + 1, i * 2, i * 3 end end, nil, 0 do n = n + a + b + c end
			return n`,
		// global declarations
		`global X = 1; return X`, `global X = 1; global X = 2`, `X = 1; global X = 2`, `X = false; global X = 2`,
		`global function f() return 1 end; return f()`, `global function f() end; global function f() end`,
		`global function fact(n) if n <= 1 then return 1 end; return n * fact(n - 1) end; return fact(5)`,
		`global Y; Y = 1; Z = 2`, `global Y; return Z`, `global Y; Y = 3; return Y`, `global Y; return Y`,
		`global <const> *; type = 1`, `global <const> *; return type(type)`, `global X <const>; X = 1`,
		`global X <close>`, `global none; local x = 1; return x`, `global none; return type`,
		`global type; do global *; x = 1 end; return type(x)`, `global type; do global *; x = 1 end; return x`,
		`local function f() global X; X = 5 end; f(); return X`, `global X; local function f() return Y end`,
		`do global X end; Y = 1; return Y`, `local x = 1; do global x; x = 2 end; return x, _ENV.x`,
		`global *; local function f() return undefined end; return f()`, `global a, b = 1; return a, b`,
		`global a, b = 1, 2; return a, b`, `global <const> K = 5; return K`, `global <const> K = 5; K = 6`,
		`global X; X = 1; do local X = 2; X = 3 end; return X`, `global X <const>, type; _ENV.X = 4; return X`,
		`global type; local function f() return type(1) end; return f()`,
		`global type; local function f() return tostring(1) end`,
		`global *; global X; return type(X)`, `global X; global *; Y = 1; return Y`,
		`global <const> *; global X; X = 1; return X`, `global X; global <const> *; X = 1; return X`,
		`global X; global <const> *; Y = 1`, `global a; a = 1; local a = 2; return a, _ENV.a`,
		`global _ENV`, `global x; local _ENV = {x = 9}; return x`,
		`global function f() end; return type(f)`, `local global = 1; return global`, `global`, `global = 5; return global`,
		`local t = {global = 1}; return t.global`, `local function global() return 3 end; return global()`,
		`global = {}; global.x = 2; return global.x`, `local global = 2; local x = global < 3; return x`,
	}
}
