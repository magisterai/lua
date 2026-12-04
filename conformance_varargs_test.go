package lua

func init() {
	conformanceSources["varargs"] = []string{
		`local function f(...t) return t.n, t[1], t[2], t[3], t[0], t[-1], t.x, t[1.0], t[1.5], t["1"] end
			return f(10, 20)`,
		`local function f(...t) return t.n end; return f(), f(nil), f(nil, nil), f(1, nil, 3)`,
		`local function f(a, b, ...rest) return a, b, rest.n, rest[1] end; return f(1), f(1, 2, 3, 4)`,
		`local function f(... t) return t end; local t = f(1, nil, 3); return type(t), t.n, t[1], t[2], t[3], #t >= 1`,
		`local function f(...t) t[1] = t[1] + 10; return t[1], ... end; return f(10, 30)`,
		`local function f(n, ...t) t.n = n; return ... end; return select("#", f(5, 1, 2)), f(1, 7, 8, 9)`,
		`local function f(n, ...t) t.n = n; return ... end; return pcall(f, -1)`,
		`local function f(n, ...t) t.n = n; return ... end; return pcall(f, "x")`,
		`local function f(n, ...t) t.n = n; return ... end; return pcall(f, 1.5)`,
		`local function f(n, ...t) t.n = n; local a, b = ...; return a, b end; return pcall(f, nil, 1)`,
		`local function f(v, ...t) for k, x in pairs(v) do t[k] = x end; return ... end
			return f({11, [3] = 33}, 1, 2, 3, 4)`,
		`local function f(...t) return function(...u) return t.n, u.n, t[1], u[1] end end; return f(1, 2, 3)("a")`,
		`local function f(...t) local n = 0; for k in pairs(t) do n = n + 1 end; return n end; return f(), f(1, 2)`,
		`local function f(...t) return select("#", ...), t.n, ... end; return f(1, nil, nil)`,
		`local function f(...t) local t <const> = {n = "shadow"}; return t.n, ... end; return f(1, 2)`,
		`local function f(...t) do local t = 5; return t, ... end end; return f(1, 2)`,
		`local function f(...t) return #t, rawlen(t), rawequal(t, t), next(t) ~= nil end; return f(1, 2, 3)`,
		`local function f(...t) setmetatable(t, {__index = function(_, k) return "missing " .. k end})
			return t[1], t[5], t.n end; return f("a")`,
		`local function f(...t) local x = t; x[1] = "changed"; x.n = 1; return ... end; return f(1, 2, 3)`,
		`local function f(...t) return t:n() end; return pcall(f, 1)`,
		`local function f(..._ENV) return n end; return f(1, 2, 3)`,
		`local function f(..._ENV) global a; a = 10; return a end; return f()`,
		`local function f(...t) local s = 0; for i = 1, t.n do s = s + t[i] end; return s end; return f(1, 2, 3, 4)`,
		`local function f(...t) local i = 2; local k = "n"; return t[i], t[k], t[i + 1] end; return f(1, 2)`,
		`local function f(...t) return {...}, t end; local a, b = f(1, 2); return a ~= b, #a, b.n`,
		`local function f(...t) return (function() return t.n end)() end; return f(1, 2, 3, 4)`,
		`local function f(...t) return table.unpack(t, 1, t.n) end; return f(1, nil, 3)`,
		`local function f(...t) return (...) end; return f(7, 8)`,
		`local function f(...t) return t.xx + 1 end; return pcall(f)`,
		`local function f(...t) return t[1].y end; return pcall(f)`,
		`local function f(...t) return t.n() end; return pcall(f)`,
		`local function f(...t) local u = t; return t.xx.y end; return pcall(f)`,
		`local function f(...t) t.n = 1; do local p, q, r = 7, 8, 9 end; local a, b, c = ...; return a, b, c end
			return f(1, 2, 3)`,
		`return (load("return function(...t) t = 10 end"))`, `return (load("return function(...t, a) end"))`,
		`return (load("local function f(...t) return function() t = nil end end"))`,
		`return (load("return function(... 5) end"))`,
		`return type(load("local function f(...t) local t <const> = 1 end"))`,
		`local f = load("local t = ...; return t"); return f(5)`,
		`local function f(...t) local big = t; return big.n, select("#", ...) end
			local a = {}; for i = 1, 300 do a[i] = i end; return f(table.unpack(a))`,
	}
}
